package agent

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"computemesh/internal/runtime"
	"computemesh/internal/store"
)

// box is a runtime that copies the input, or fails.
type box struct {
	err  error
	left string
	spec *runtime.Spec
}

func (b box) Run(_ context.Context, s runtime.Spec) (string, error) {
	*b.spec = s
	if b.err != nil {
		return "noise\nno such device", b.err
	}
	return "", os.WriteFile(filepath.Join(s.OutDir, "result"), []byte(b.left), 0o644)
}
func (box) Stop(context.Context, string) error                   { return nil }
func (box) Stats(context.Context, string) (runtime.Stats, error) { return runtime.Stats{}, nil }

// A machine reports what its check found, and leaves nothing behind.
func TestCheck(t *testing.T) {
	var got store.Check
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/nodes/7/checked":
			got = store.Check{}
			_ = json.NewDecoder(r.Body).Decode(&got)
		case "/downloads/agent-linux-amd64":
			_, _ = w.Write(make([]byte, 2<<20))
		}
	}))
	defer web.Close()
	for _, x := range []struct {
		name string
		box  box
		gpu  *GPU
		ok   bool
		seen string
	}{
		{"it works", box{left: "computemesh"}, nil, true, ""},
		{"a wrong result", box{left: "x"}, nil, false, ""},
		{"a job that fails", box{err: errors.New("exit status 1")}, nil, false, ""},
		{"a graphics card", box{left: "Tesla T4, 550.1\n"}, &GPU{"Tesla T4", 15360}, true, "Tesla T4, 550.1"},
		{"no graphics card in the job", box{left: ""}, &GPU{"Tesla T4", 15360}, false, ""},
	} {
		x.box.spec = &runtime.Spec{}
		a := &Agent{Server: web.URL, ID: 7, Home: t.TempDir(), Runtime: x.box, Interval: time.Minute, CheckImage: "img", GPU: x.gpu}
		if err := a.test(context.Background()); err != nil {
			t.Fatal(x.name, err)
		}
		if got.OK != x.ok || (got.Error == "") != x.ok || got.GPU != x.seen || got.Down <= 0 {
			t.Errorf("%s: %+v", x.name, got)
		}
		if s := x.box.spec; s.Network || s.Image != "img" || (s.GPUs == 1) != (x.gpu != nil) {
			t.Errorf("%s ran as %+v", x.name, s)
		}
		left, _ := os.ReadDir(filepath.Join(a.Home, "scratch"))
		files, _ := filepath.Glob(filepath.Join(a.Home, "check-*"))
		if len(left)+len(files) > 0 {
			t.Errorf("%s left %v %v", x.name, left, files)
		}
	}
	// Without an image there is no check.
	if err := (&Agent{}).test(context.Background()); err != nil {
		t.Fatal(err)
	}
}
