package test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"computemesh/internal/agent"
	"computemesh/internal/api"
	"computemesh/internal/blob"
	"computemesh/internal/runtime"
	"computemesh/internal/scheduler"
	"computemesh/internal/store"
)

// server stands in for a model server: it runs until stopped, and answers.
type server struct{ fake }

func (server) Run(ctx context.Context, _ runtime.Spec) (string, error) {
	<-ctx.Done()
	return "served", ctx.Err()
}

func (server) Exec(_ context.Context, _ string, in io.Reader, out io.Writer, _ ...string) error {
	body, _ := io.ReadAll(in)
	_, err := io.WriteString(out, "you said "+string(body)+"\n200")
	return err
}

func endpoints(t *testing.T, st *store.Store, blobs *blob.Store, sched scheduler.Scheduler) {
	ctx := context.Background()
	web := httptest.NewServer((&api.Server{Sched: sched, Blobs: blobs, AdminKey: "k"}).Handler())
	defer web.Close()
	_, err := st.DB.Exec(ctx, `UPDATE jobs SET state='cancelled' WHERE state IN ('pending','assigned','running')`)
	must(t, err)
	call := func(key, path, body string) (int, string) {
		req, _ := http.NewRequest("POST", web.URL+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+key)
		res, err := http.DefaultClient.Do(req)
		must(t, err)
		defer res.Body.Close()
		out, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(out)
	}
	must(t, st.CreateAccount(ctx, "stranger", api.Hash("stranger-key")))
	id, err := st.Enroll(ctx, store.Node{Owner: "serving", Arch: "amd64", CPU: 2, MemMB: 1024, DiskMB: 1024}, api.Hash("serving"))
	must(t, err)
	must(t, blobs.Put("in-ep", strings.NewReader("")))
	job, err := st.CreateJob(ctx, store.Job{Image: "x", CPU: 1, MemMB: 64, DiskMB: 1, TimeoutS: 6, Arch: "amd64", InputKey: "in-ep", Endpoint: 8000})
	must(t, err)
	path := "/v1/endpoints/" + itoa(job) + "/v1/chat"
	if code, _ := call("k", path, "early"); code != http.StatusConflict {
		t.Fatal("before it runs: ", code)
	}
	a := &agent.Agent{Server: web.URL, ID: id, Token: "serving", Home: t.TempDir(), Runtime: server{}, Interval: time.Second}
	done := make(chan error)
	go func() { done <- a.Once(ctx) }()
	var code int
	var out string
	for range 20 {
		time.Sleep(200 * time.Millisecond)
		if code, out = call("k", path, "hello"); code == 200 {
			break
		}
	}
	if code != 200 || out != "you said hello" {
		t.Fatal("answer: ", code, out)
	}
	if code, _ := call("stranger-key", path, "mine?"); code != http.StatusNotFound {
		t.Fatal("another account reached the endpoint: ", code)
	}
	must(t, <-done)
	j, err := st.Job(ctx, job)
	must(t, err)
	if j.State != "succeeded" {
		t.Fatal("an endpoint that ran its time: ", j.State)
	}
}
