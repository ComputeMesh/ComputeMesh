package agent

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"computemesh/internal/api"
)

// execer is a runtime that can run a command inside a job's container.
type execer interface {
	Exec(ctx context.Context, name string, stdin io.Reader, stdout io.Writer, args ...string) error
}

type capped struct {
	b    []byte
	left int
}

func (c *capped) Write(p []byte) (int, error) {
	if len(p) > c.left {
		return 0, errors.New("answer too large")
	}
	c.left -= len(p)
	c.b = append(c.b, p...)
	return len(p), nil
}

// serve answers requests for a running endpoint until ctx ends. It reaches the
// model server from inside its container, which has no network of its own.
func (a *Agent) serve(ctx context.Context, box execer, lease int64, name string, port int) {
	base := fmt.Sprintf("/v1/leases/%d/", lease)
	for ctx.Err() == nil {
		var ask api.Ask
		status, err := a.post(ctx, base+"next", struct{}{}, &ask)
		if err != nil {
			select {
			case <-ctx.Done():
			case <-time.After(2 * time.Second):
			}
			continue
		}
		if status != http.StatusOK {
			continue
		}
		if ask.Method == api.TunnelMethod {
			// Each connection lives on its own, as long as the browser keeps it.
			go func(id int64) {
				if err := a.tunnel(ctx, box, lease, name, port, id); err != nil && ctx.Err() == nil {
					log.Print("notebook: ", err)
				}
			}(ask.ID)
			continue
		}
		if ask.Stream {
			go func() {
				if err := a.stream(ctx, box, lease, name, port, ask); err != nil && ctx.Err() == nil {
					log.Print("endpoint: ", err)
				}
			}()
			continue
		}
		answer := forward(ctx, box, name, port, ask)
		if _, err := a.post(ctx, base+"reply", answer, nil); err != nil && ctx.Err() == nil {
			log.Print("endpoint: ", err)
		}
	}
}

func forward(ctx context.Context, box execer, name string, port int, ask api.Ask) api.Answer {
	ctx, stop := context.WithTimeout(ctx, 110*time.Second)
	defer stop()
	out := &capped{left: 4<<20 + 16}
	method := ask.Method
	if !slices.Contains([]string{"GET", "POST"}, method) {
		method = "POST"
	}
	err := box.Exec(ctx, name, strings.NewReader(string(ask.Body)), out, "curl", "-sS", "-X", method,
		"-H", "Content-Type: application/json", "--data-binary", "@-", "-w", "\n%{http_code}",
		"http://127.0.0.1:"+strconv.Itoa(port)+ask.Path)
	i := strings.LastIndexByte(string(out.b), '\n')
	if err == nil && i >= 0 {
		if code, convErr := strconv.Atoi(string(out.b[i+1:])); convErr == nil {
			return api.Answer{ID: ask.ID, Status: code, Body: out.b[:i]}
		}
	}
	return api.Answer{ID: ask.ID, Status: http.StatusBadGateway,
		Body: []byte(`{"error":"the model server is not answering yet; it may still be loading"}`)}
}

// stream sends the model server's answer back while it is still being written.
func (a *Agent) stream(ctx context.Context, box execer, lease int64, name string, port int, ask api.Ask) error {
	ctx, stop := context.WithTimeout(ctx, 10*time.Minute)
	defer stop() // ends curl when the server stops listening
	method := ask.Method
	if !slices.Contains([]string{"GET", "POST"}, method) {
		method = "POST"
	}
	from, to := io.Pipe()
	defer from.Close()
	go func() {
		// -N passes each piece on at once; -i puts the status first.
		to.CloseWithError(box.Exec(ctx, name, bytes.NewReader(ask.Body), to, "curl", "-sS", "-N", "-i", "-X", method,
			"-H", "Content-Type: application/json", "-H", "Expect:", "--data-binary", "@-",
			"http://127.0.0.1:"+strconv.Itoa(port)+ask.Path))
	}()
	status, body := head(bufio.NewReader(from))
	client, full := a.client(fmt.Sprintf("/v1/leases/%d/stream/%d?status=%d", lease, ask.ID, status))
	req, err := http.NewRequestWithContext(ctx, "POST", full, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+a.Token)
	res, err := (&http.Client{Transport: client.Transport}).Do(req)
	if err != nil {
		return quiet(err)
	}
	res.Body.Close()
	return nil
}

// head reads the status line and headers curl printed, and returns the status
// and what follows them.
func head(r *bufio.Reader) (int, io.Reader) {
	line, err := r.ReadString('\n')
	fields := strings.Fields(line)
	if err == nil && len(fields) >= 2 && strings.HasPrefix(fields[0], "HTTP/") {
		if status, err := strconv.Atoi(fields[1]); err == nil {
			for {
				line, err := r.ReadString('\n')
				if err != nil {
					break
				}
				if strings.TrimSpace(line) == "" {
					return status, r
				}
			}
		}
	}
	return http.StatusBadGateway, strings.NewReader(`{"error":"the model server is not answering yet; it may still be loading"}`)
}

var plainName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// model returns the folder holding a model file, downloading it only the first
// time. id names the file's exact content within one account.
func (a *Agent) model(ctx context.Context, c api.ClaimResponse, scratch string) (dir, file string, err error) {
	id := c.Job.ModelID
	if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(id) {
		return "", "", errors.New("bad model identifier")
	}
	cache := filepath.Join(a.Home, keptModels)
	dir = filepath.Join(cache, id)
	if !c.Job.KeepModel {
		// Among the job's own files, so it is deleted with them. So is the copy an
		// earlier job kept: this one asks not to.
		kept := dir
		dir = filepath.Join(scratch, "model")
		if err := os.Rename(kept, dir); err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", "", err
		}
	}
	file = plainName.ReplaceAllString(filepath.Base(c.Job.ModelObject), "_")
	path := filepath.Join(dir, file)
	if _, err := os.Stat(path); err == nil {
		now := time.Now()
		_ = os.Chtimes(dir, now, now) // so it is the last to be dropped
		return dir, file, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", "", err
	}
	if err := retry(ctx, func() (int, error) { return a.download(ctx, c.ModelURL, path+".part", maxExternal) }); err != nil {
		os.RemoveAll(dir)
		return "", "", err
	}
	if err := os.Rename(path+".part", path); err != nil {
		return "", "", err
	}
	if c.Job.KeepModel {
		trim(cache, id, a.ModelCache)
	}
	return dir, file, nil
}

// trim removes the models used longest ago until the rest fit in limit bytes.
func trim(cache, keep string, limit int64) {
	if limit <= 0 {
		limit = 30 << 30
	}
	type held struct {
		path string
		size int64
		used time.Time
	}
	var all []held
	var total int64
	entries, _ := os.ReadDir(cache)
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !e.IsDir() {
			continue
		}
		h := held{path: filepath.Join(cache, e.Name()), used: info.ModTime()}
		files, _ := os.ReadDir(h.path)
		for _, f := range files {
			if fi, err := f.Info(); err == nil {
				h.size += fi.Size()
			}
		}
		total += h.size
		if e.Name() != keep {
			all = append(all, h)
		}
	}
	slices.SortFunc(all, func(x, y held) int { return x.used.Compare(y.used) })
	for _, h := range all {
		if total <= limit {
			return
		}
		if os.RemoveAll(h.path) == nil {
			total -= h.size
		}
	}
}
