package test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"computemesh/internal/agent"
	"computemesh/internal/api"
	"computemesh/internal/blob"
	"computemesh/internal/scheduler"
	"computemesh/internal/store"
)

func alwaysOn(t *testing.T, st *store.Store, blobs *blob.Store, sched scheduler.Scheduler) {
	ctx := context.Background()
	web := httptest.NewServer((&api.Server{Sched: sched, Blobs: blobs, AdminKey: "k"}).Handler())
	defer web.Close()
	_, err := st.DB.Exec(ctx, `UPDATE jobs SET state='cancelled' WHERE state IN ('pending','assigned','running')`)
	must(t, err)
	// Always-on without network access is refused.
	req, _ := http.NewRequest("POST", web.URL+"/v1/jobs", strings.NewReader(`{"image":"a@sha256:`+strings.Repeat("a", 64)+`","command":["x"],"cpu":1,"mem_mb":64,"disk_mb":1,"timeout_s":30,"arch":"amd64","always":true}`))
	req.Header.Set("Authorization", "Bearer k")
	res, err := http.DefaultClient.Do(req)
	must(t, err)
	res.Body.Close()
	if res.StatusCode != http.StatusBadRequest {
		t.Fatal("always-on without network: ", res.StatusCode)
	}

	node, err := st.Enroll(ctx, store.Node{Owner: "always", Arch: "amd64", CPU: 1, MemMB: 512, DiskMB: 512}, api.Hash("always"))
	must(t, err)
	must(t, blobs.Put("in-always", strings.NewReader("hi")))
	job, err := st.CreateJob(ctx, store.Job{Image: "x", Target: node, CPU: 1, MemMB: 64, DiskMB: 1, TimeoutS: 30, Arch: "amd64",
		InputKey: "in-always", Network: true, Always: true, Env: []string{"KEY=secret"}})
	must(t, err)
	a := &agent.Agent{Server: web.URL, ID: node, Token: "always", Home: t.TempDir(), Runtime: fake{}, Interval: time.Second}
	for run := 1; run <= 2; run++ {
		must(t, a.Once(ctx))
		j, err := st.Job(ctx, job)
		must(t, err)
		if j.State != "pending" || j.Restarts != run || len(j.Env) != 1 {
			t.Fatal("after run ", run, ": ", j.State, j.Restarts, j.Env)
		}
		// It waits a little before starting again.
		if _, err := sched.Claim(ctx, node); !errors.Is(err, store.ErrNotFound) && err == nil {
			t.Fatal("restarted at once")
		}
		_, err = st.DB.Exec(ctx, `UPDATE jobs SET restart_at=now() WHERE id=$1`, job)
		must(t, err)
	}
	must(t, st.Cancel(ctx, job))
	j, err := st.Job(ctx, job)
	must(t, err)
	if j.State != "cancelled" || len(j.Env) != 1 || j.Env[0] != store.Erased {
		t.Fatal("after stopping: ", j.State, j.Env)
	}
}
