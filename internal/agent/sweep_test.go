package agent

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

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
