package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"computemesh/internal/runtime"
	"computemesh/internal/store"
)

const (
	checkAtMost  = 10 * time.Minute // the image may have to be downloaded first
	checkDisk    = 256 << 20        // written once and deleted
	checkDown    = 64 << 20         // read at most, for at most checkDownFor
	checkDownFor = 10 * time.Second
)

// test checks this machine as a customer's job would find it, and reports what it
// measured: one small job in the same isolation, writing to the disk, and a
// download from the server. It runs between jobs.
func (a *Agent) test(ctx context.Context) error {
	if a.CheckImage == "" {
		return nil
	}
	log.Print("checking this machine")
	doing, stop := context.WithTimeout(ctx, checkAtMost)
	defer stop()
	// The server must go on hearing from this machine meanwhile.
	quiet := make(chan error, 1)
	go func() {
		tick := time.NewTicker(a.Interval)
		defer tick.Stop()
		for {
			select {
			case <-doing.Done():
				quiet <- nil
				return
			case <-tick.C:
			}
			if err := a.heartbeat(doing); errors.Is(err, ErrRemoved) {
				quiet <- err
				stop()
				return
			}
			if a.Paused() { // the owner wants the machine
				stop()
			}
		}
	}()
	c := a.measure(doing)
	unfinished := doing.Err() != nil && !errors.Is(doing.Err(), context.DeadlineExceeded)
	stop()
	if err := <-quiet; err != nil {
		return err
	}
	if unfinished || ctx.Err() != nil {
		return nil // the server asks again
	}
	if c.OK {
		log.Print("the check went well")
	} else {
		log.Print("the check failed: ", c.Error)
	}
	_, err := a.post(ctx, fmt.Sprintf("/v1/nodes/%d/checked", a.ID), c, nil)
	return err
}

func (a *Agent) measure(ctx context.Context) (c store.Check) {
	if _, sealed := a.Runtime.(runtime.Confidential); sealed {
		c.OK = true // only a customer's sealed job can run there; adding it tried one
	} else {
		start := time.Now()
		seen, err := a.testJob(ctx)
		if c.OK = err == nil; err != nil {
			c.Error = err.Error()
		} else if c.Took = time.Since(start).Seconds(); a.GPU != nil {
			c.GPU = seen
		}
	}
	if _, cluster := a.Runtime.(runtime.Kube); !cluster { // its jobs use the nodes' disks, not this one
		c.Disk = a.diskSpeed()
	}
	c.Down = a.downloadSpeed(ctx)
	return c
}

// testJob runs one small job the way a customer's is run and returns its result.
func (a *Agent) testJob(ctx context.Context) (string, error) {
	scratch := filepath.Join(a.Home, "scratch", "check")
	defer a.clean(scratch)
	in, out := filepath.Join(scratch, "in"), filepath.Join(scratch, "out")
	for _, d := range []string{in, out} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return "", err
		}
	}
	const word = "computemesh"
	if err := errors.Join(os.Chmod(out, 0o777), os.WriteFile(filepath.Join(in, "input"), []byte(word), 0o644)); err != nil { // #nosec G302 G306 -- the job's own user reads and writes here
		return "", err
	}
	spec := runtime.Spec{Name: "mesh-check", Image: a.CheckImage, CPU: 1, MemMB: 256, DiskMB: 64, InDir: in, OutDir: out,
		Command: []string{"sh", "-c", "cat /in/input > /out/result"}}
	if a.GPU != nil {
		spec.GPUs = 1
		spec.Command[2] = "nvidia-smi --query-gpu=name,driver_version --format=csv,noheader > /out/result"
	}
	_ = a.Runtime.Stop(ctx, spec.Name) // left by a check that was cut off
	logs, err := a.Runtime.Run(ctx, spec)
	if err != nil {
		lines := strings.Split(strings.TrimSpace(logs), "\n")
		return "", fmt.Errorf("the test job failed: %w: %s", err, lines[len(lines)-1])
	}
	a.open(out)
	f, err := os.Open(filepath.Join(out, "result"))
	if err != nil {
		return "", errors.New("the test job left no result")
	}
	defer f.Close()
	got, err := io.ReadAll(io.LimitReader(f, 1000))
	result := strings.TrimSpace(string(got))
	if err != nil || result == "" || (a.GPU == nil && result != word) {
		return "", errors.New("the test job left a wrong result")
	}
	return result, nil
}

// diskSpeed writes a file where jobs keep theirs; MB/s, or 0 if there is no room.
func (a *Agent) diskSpeed() float64 {
	if n := free(a.Home); n < freeFloor+2*checkDisk {
		return 0
	}
	f, err := os.CreateTemp(a.Home, "check-")
	if err != nil {
		return 0
	}
	defer os.Remove(f.Name())
	defer f.Close()
	block := make([]byte, 1<<20)
	for i := range block {
		block[i] = byte(i * 7 >> 3) // not only zeros, which some disks do not write
	}
	start := time.Now()
	for range checkDisk / len(block) {
		if _, err := f.Write(block); err != nil {
			return 0
		}
	}
	if f.Sync() != nil {
		return 0
	}
	return checkDisk / 1e6 / time.Since(start).Seconds()
}

// downloadSpeed reads this program from the server; Mbit/s, or 0 if it is not there.
func (a *Agent) downloadSpeed(ctx context.Context) float64 {
	ctx, stop := context.WithTimeout(ctx, checkDownFor)
	defer stop()
	req, err := http.NewRequestWithContext(ctx, "GET", a.Server+"/downloads/agent-linux-amd64", nil)
	if err != nil {
		return 0
	}
	res, err := HTTP.Do(req)
	if err != nil {
		return 0
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return 0
	}
	start := time.Now()
	n, _ := io.Copy(io.Discard, io.LimitReader(res.Body, checkDown)) // time running out is fine
	if n < 1<<20 {
		return 0 // too little to say anything
	}
	return float64(n) * 8 / 1e6 / time.Since(start).Seconds()
}
