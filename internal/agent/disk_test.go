package agent

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"computemesh/internal/api"
	"computemesh/internal/runtime"
)

type container struct {
	runtime.Runtime
	result string // what the job writes
}

func (c container) Run(_ context.Context, s runtime.Spec) (string, error) {
	return "", os.WriteFile(filepath.Join(s.OutDir, "result"), []byte(c.result), 0o600)
}

func (container) Volumes() bool { return true }

// A job that writes more than it asked for is stopped, and a smaller one is not.
func TestLimitDisk(t *testing.T) {
	dir := t.TempDir()
	a := &Agent{Home: dir, Runtime: container{}}
	ctx, stop := a.limitDisk(context.Background(), 4<<20, dir)
	defer stop(nil)
	write := func(name string, size int) {
		if err := os.WriteFile(filepath.Join(dir, name), make([]byte, size), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("small", 1<<20)
	select {
	case <-ctx.Done():
		t.Fatal("stopped within its limit: ", context.Cause(ctx))
	case <-time.After(diskCheck + time.Second):
	}
	write("big", 6<<20)
	select {
	case <-ctx.Done():
	case <-time.After(3 * diskCheck):
		t.Fatal("not stopped")
	}
	if !errors.Is(context.Cause(ctx), errDiskFull) {
		t.Fatal(context.Cause(ctx))
	}
}

// A result our own server does not take is not the customer's fault. One that
// is too large, or that their own storage refuses, is.
func TestWhoIsToBlame(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "PUT" {
			http.Error(w, "no", http.StatusForbidden)
		}
	}))
	defer srv.Close()
	for name, x := range map[string]struct {
		result string
		ran    bool
	}{"server refuses": {"x", false}, "too large": {strings.Repeat("x", 101<<20), true}} {
		a := &Agent{Home: t.TempDir(), Server: srv.URL, Runtime: container{result: x.result}}
		c := api.ClaimResponse{InputURL: "/in", OutputURL: "/out"}
		c.Job.DiskMB, c.Job.TimeoutS = 500, 60
		ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
		_, err := a.execute(ctx, c, &orders{})
		stop()
		var theirs runtime.Failed
		if err == nil || errors.As(err, &theirs) != x.ran {
			t.Errorf("%s: %v", name, err)
		}
	}
}
