package ci

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"computemesh/internal/store"
)

func TestConnector(t *testing.T) {
	private, removed := true, 0
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/repos/o/r":
			fmt.Fprintf(w, `{"private":%v}`, private)
		case strings.HasSuffix(r.URL.Path, "/actions/runners"):
			fmt.Fprint(w, `{}`)
		case strings.HasSuffix(r.URL.Path, "/actions/runs"):
			if r.URL.Query().Get("status") == "queued" {
				fmt.Fprint(w, `{"workflow_runs":[{"id":1}]}`)
			} else {
				fmt.Fprint(w, `{}`)
			}
		case strings.HasSuffix(r.URL.Path, "/runs/1/jobs"):
			fmt.Fprint(w, `{"jobs":[{"id":7,"name":"build","status":"queued","labels":["self-hosted","computemesh"]},
				{"id":8,"name":"other","status":"queued","labels":["ubuntu-latest"]}]}`)
		case strings.HasSuffix(r.URL.Path, "/generate-jitconfig"):
			fmt.Fprint(w, `{"runner":{"id":5},"encoded_jit_config":"abc"}`)
		case r.Method == "DELETE":
			removed++
		default:
			http.NotFound(w, r)
		}
	}))
	defer gh.Close()
	var sent []store.Job
	fail := true
	c := &Connector{API: gh.URL, Repo: "o/r", Label: "computemesh", Seen: map[int64]bool{},
		Deploy: func(_ context.Context, j store.Job) error {
			if fail {
				return errors.New("no")
			}
			sent = append(sent, j)
			return nil
		}}
	ctx := context.Background()

	// A job that cannot be deployed gives up its runner and is tried again.
	if err := c.Poll(ctx); err == nil || removed != 1 {
		t.Fatalf("err=%v removed=%d", err, removed)
	}
	fail = false
	for range 2 {
		if err := c.Poll(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if len(sent) != 1 || !sent[0].Network || sent[0].Env[0] != "JIT=abc" || sent[0].Image != RunnerImage {
		t.Fatalf("sent %+v", sent)
	}
	private = false
	if err := c.Poll(ctx); !errors.Is(err, ErrPublic) {
		t.Fatalf("a public repository was served: %v", err)
	}
	if ValidRepo("o/..") || ValidRepo("o/r/s") || ValidRepo("../r") || !ValidRepo("o/my.repo") {
		t.Fatal("repository names")
	}
}
