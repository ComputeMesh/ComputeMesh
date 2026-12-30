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
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"computemesh/internal/api"
	"computemesh/internal/runtime"
)

// works writes to its volume and then runs until it is stopped.
type works struct{ runtime.Runtime }

func (works) Volumes() bool { return true }
func (works) Run(ctx context.Context, s runtime.Spec) (string, error) {
	if err := os.WriteFile(filepath.Join(s.VolumeDir, "progress"), []byte("half"), 0o600); err != nil {
		return "", err
	}
	<-ctx.Done()
	return "", runtime.Failed{Err: errors.New("killed")}
}

// However a job is stopped, its volume is saved, unless the machine has lost it.
func TestVolumeSaved(t *testing.T) {
	soon := 5.0
	for name, x := range map[string]struct {
		limit int
		say   func(*orders)
		lost  bool
		saved bool
		want  error
	}{
		"machine taken back": {60, func(o *orders) { o.hear(&soon, false) }, false, true, errTakenBack},
		"finished by owner":  {60, func(o *orders) { o.hear(nil, true) }, false, true, nil},
		"out of time":        {1, func(*orders) {}, false, true, nil},
		"lost to another":    {60, func(*orders) {}, true, false, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var stored []byte
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/volume" {
					return
				}
				if r.Method == "PUT" {
					stored, _ = io.ReadAll(r.Body)
				} else {
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			a := &Agent{Home: t.TempDir(), Server: srv.URL, Runtime: works{}}
			c := api.ClaimResponse{InputURL: "/in", VolumeGet: "/volume", VolumePut: "/volume"}
			c.Job.DiskMB, c.Job.TimeoutS, c.Job.Volume = 10, x.limit, "v"
			ctx, stop := context.WithCancel(context.Background())
			defer stop()
			say := &orders{}
			x.say(say)
			if x.lost {
				time.AfterFunc(700*time.Millisecond, stop)
			}
			_, err := a.execute(ctx, c, say)
			if (len(stored) > 0) != x.saved {
				t.Fatalf("saved %d bytes, %v", len(stored), err)
			}
			if x.want == errTakenBack && !errors.Is(err, errTakenBack) {
				t.Fatal(err)
			}
			if !x.saved {
				return
			}
			got, archive := t.TempDir(), filepath.Join(t.TempDir(), "a")
			if err := os.WriteFile(archive, stored, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := unpackVolume(archive, got, 100); err != nil {
				t.Fatal(err)
			}
			if b, _ := os.ReadFile(filepath.Join(got, "progress")); string(b) != "half" {
				t.Fatalf("saved %q", b)
			}
		})
	}
}

// A countdown that is called off lets the job run on.
func TestCountdownCalledOff(t *testing.T) {
	o, ends := &orders{}, 21.0
	o.hear(&ends, false)
	o.hear(nil, false)
	ctx, stop := context.WithCancelCause(context.Background())
	defer stop(nil)
	go o.follow(ctx, t.TempDir(), stop)
	select {
	case <-ctx.Done():
		t.Fatal("stopped: ", context.Cause(ctx))
	case <-time.After(2 * time.Second):
	}
	o.hear(&ends, false)
	select {
	case <-ctx.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("not stopped in time to save its volume")
	}
}

// quick does nothing, at once.
type quick struct{ runtime.Runtime }

func (quick) Sweep(context.Context) error                       { return nil }
func (quick) Run(context.Context, runtime.Spec) (string, error) { return "", nil }

// Waiting jobs follow each other without a pause.
func TestNoPauseBetweenJobs(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	var claims atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/claim") {
			return
		}
		if claims.Add(1) > 3 {
			w.WriteHeader(http.StatusNoContent)
			stop()
			return
		}
		fmt.Fprint(w, `{"id":1,"job":{"timeout_s":60,"disk_mb":10}}`)
	}))
	defer srv.Close()
	a := &Agent{Home: t.TempDir(), Server: srv.URL, ID: 1, Runtime: quick{}, Interval: time.Minute}
	began := time.Now()
	if err := a.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if claims.Load() != 4 || time.Since(began) > 30*time.Second {
		t.Fatalf("%d claims in %s", claims.Load(), time.Since(began))
	}
}
