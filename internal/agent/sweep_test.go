package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"computemesh/internal/api"
	"computemesh/internal/runtime"
)

type stopped struct {
	runtime.Runtime
	names *[]string
}

func (s stopped) Stop(_ context.Context, name string) error {
	*s.names = append(*s.names, name)
	return nil
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// After a crash nothing of a customer's job is left, and nothing else is touched.
func TestSweep(t *testing.T) {
	home := t.TempDir()
	for _, f := range []string{"scratch/lease-7/in/input", "scratch/lease-12/volume/x", "scratch/notes/mine", "models/a/m.gguf", "kept-models/b/m.gguf", "agent.json"} {
		write(t, filepath.Join(home, f), "x")
	}
	var names []string
	a := &Agent{Home: home, Runtime: stopped{names: &names}}
	left := func() (out []string) {
		_ = filepath.WalkDir(home, func(p string, d os.DirEntry, _ error) error {
			if !d.IsDir() {
				out = append(out, strings.TrimPrefix(p, home+"/"))
			}
			return nil
		})
		return out
	}
	a.sweep(context.Background())
	if slices.Sort(names); !slices.Equal(names, []string{"mesh-lease-12", "mesh-lease-7"}) {
		t.Error("stopped ", names)
	}
	if got := left(); !slices.Equal(got, []string{"agent.json", "kept-models/b/m.gguf", "scratch/notes/mine"}) {
		t.Error("left ", got)
	}
	a.erase()
	if got := left(); !slices.Equal(got, []string{"agent.json"}) {
		t.Error("left on a removed machine: ", got)
	}
}

// A model is deleted with its job, unless the customer asks to keep it.
func TestModelKept(t *testing.T) {
	fetched := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/model" {
			fetched++
			_, _ = w.Write([]byte("weights"))
		}
	}))
	defer srv.Close()
	a := &Agent{Home: t.TempDir(), Server: srv.URL}
	seen := ""
	a.Runtime = reads{seen: &seen}
	kept := filepath.Join(a.Home, keptModels, strings.Repeat("a", 64), "m.gguf")
	for i, x := range []struct {
		keep    bool
		fetched int
	}{{false, 1}, {true, 2}, {true, 2}, {false, 2}, {false, 3}} { // the fourth uses up the kept copy
		c := api.ClaimResponse{InputURL: "/in", ModelURL: "/model"}
		c.ID = int64(i + 1)
		c.Job.ModelObject, c.Job.ModelID, c.Job.KeepModel, c.Job.DiskMB, c.Job.TimeoutS = "x/m.gguf", strings.Repeat("a", 64), x.keep, 10, 60
		seen = ""
		if _, err := a.execute(context.Background(), c, &orders{}); err != nil {
			t.Fatal(i, err)
		}
		_, err := os.Stat(kept)
		if seen != "weights" || fetched != x.fetched || (err == nil) != x.keep {
			t.Errorf("run %d: the job read %q, %d downloads, kept: %v", i, seen, fetched, err == nil)
		}
		if left, _ := os.ReadDir(filepath.Join(a.Home, "scratch")); len(left) > 0 {
			t.Errorf("run %d left files", i)
		}
	}
}

type reads struct {
	runtime.Runtime
	seen *string
}

func (r reads) Run(_ context.Context, s runtime.Spec) (string, error) {
	b, err := os.ReadFile(filepath.Join(s.ModelDir, s.ModelFile))
	*r.seen = string(b)
	return "", err
}

// locks leaves a file that only the runtime can delete.
type locks struct {
	runtime.Runtime
	works *atomic.Bool
}

func (locks) Run(_ context.Context, s runtime.Spec) (string, error) {
	dir := filepath.Join(s.OutDir, "secret")
	if err := os.MkdirAll(filepath.Join(dir, "of-customer-a"), 0o755); err != nil {
		return "", err
	}
	return "", os.Chmod(dir, 0)
}
func (locks) Used(context.Context, string) (int64, error) { return 0, nil }
func (l locks) Open(_ context.Context, dir string) error {
	if !l.works.Load() {
		return errors.New("the helper does not start")
	}
	return filepath.WalkDir(dir, func(p string, d os.DirEntry, _ error) error { return os.Chmod(p, 0o700) })
}

// While a customer's files cannot be deleted, nobody else gets the machine.
func TestNoJobOnUncleanMachine(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can delete everything")
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	var claims, beats atomic.Int32
	var works atomic.Bool
	var said atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/heartbeat"):
			b, _ := io.ReadAll(r.Body)
			said.Store(string(b))
			beats.Add(1)
		case strings.HasSuffix(r.URL.Path, "/claim"):
			if claims.Add(1) > 1 {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			fmt.Fprint(w, `{"id":1,"job":{"timeout_s":60,"disk_mb":10}}`)
		}
	}))
	defer srv.Close()
	a := &Agent{Home: t.TempDir(), Server: srv.URL, ID: 1, Runtime: locks{works: &works}, Interval: 50 * time.Millisecond}
	done := make(chan error, 1)
	go func() { done <- a.Run(ctx) }()
	await := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal(what)
			}
		}
	}
	await("the job did not run", func() bool { return claims.Load() == 1 })
	seen := beats.Load()
	await("no more heartbeats", func() bool { return beats.Load() > seen+8 })
	if claims.Load() != 1 || !strings.Contains(said.Load().(string), `"paused":true`) {
		t.Fatalf("%d claims while files were left; said %s", claims.Load(), said.Load())
	}
	works.Store(true)
	await("it did not take jobs again", func() bool { return claims.Load() > 1 })
	if left, _ := os.ReadDir(filepath.Join(a.Home, "scratch")); len(left) > 0 {
		t.Fatal("files left")
	}
	stop()
	<-done
}
