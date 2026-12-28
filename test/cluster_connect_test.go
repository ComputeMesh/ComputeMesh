package test

import (
	"context"
	"io"
	"net"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"computemesh/internal/agent"
	"computemesh/internal/api"
	"computemesh/internal/blob"
	"computemesh/internal/kube"
	"computemesh/internal/runtime"
	"computemesh/internal/scheduler"
	"computemesh/internal/store"
)

// rented stands in for a cluster: it hands over an access file and keeps running.
type rented struct {
	fake
	port  string
	ready chan struct{}
}

func (c rented) Run(ctx context.Context, s runtime.Spec) (string, error) {
	if err := s.Ready("server: https://127.0.0.1:" + c.port + "\n"); err != nil {
		return "", err
	}
	close(c.ready)
	<-ctx.Done()
	return "", ctx.Err()
}

func clusters(t *testing.T, st *store.Store, blobs *blob.Store, sched scheduler.Scheduler) {
	ctx, stop := context.WithTimeout(context.Background(), 20*time.Second)
	defer stop()
	web := httptest.NewServer((&api.Server{Sched: sched, Blobs: blobs, AdminKey: "k", Secret: make([]byte, 32)}).Handler())
	defer web.Close()
	_, err := st.DB.Exec(ctx, `UPDATE jobs SET state='cancelled' WHERE state IN ('pending','assigned','running')`)
	must(t, err)
	// The cluster's API: it repeats what it is sent.
	echo, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	defer echo.Close()
	go func() {
		for {
			c, err := echo.Accept()
			if err != nil {
				return
			}
			go func() { io.Copy(c, c); c.Close() }()
		}
	}()
	_, port, err := net.SplitHostPort(echo.Addr().String())
	must(t, err)
	node, err := st.Enroll(ctx, store.Node{Owner: "clusters", Arch: "amd64", CPU: 2, MemMB: 4096, DiskMB: 8192, Isolated: true}, api.Hash("clusters"))
	must(t, err)
	_, err = st.DB.Exec(ctx, `UPDATE nodes SET isolated=true WHERE id=$1`, node)
	must(t, err)
	must(t, blobs.Put("in-cluster", strings.NewReader("")))
	job, err := st.CreateJob(ctx, store.Job{Image: "kubernetes", Cluster: true, Target: node, CPU: 1, MemMB: 2048, DiskMB: 4096, TimeoutS: 8, Arch: "amd64", InputKey: "in-cluster"})
	must(t, err)
	box := rented{port: port, ready: make(chan struct{})}
	a := &agent.Agent{Server: web.URL, ID: node, Token: "clusters", Home: t.TempDir(), Runtime: box, Interval: time.Second}
	running, end := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- a.Once(running) }()
	defer func() {
		end()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
	}()
	select {
	case <-box.ready:
	case err := <-done:
		j, _ := st.Job(ctx, job)
		t.Fatalf("the agent stopped early: %v; job %s attempts %d logs %q", err, j.State, j.Attempts, j.Logs)
	case <-ctx.Done():
		t.Fatal("the cluster was not claimed")
	}
	conn, err := kube.Connect(ctx, web.URL, "k", job)
	must(t, err)
	defer conn.Close()
	_, err = conn.Write([]byte("hello"))
	must(t, err)
	got := make([]byte, 5)
	_, err = io.ReadFull(conn, got)
	must(t, err)
	if string(got) != "hello" {
		t.Fatal("through the tunnel: ", string(got))
	}
	must(t, st.CreateAccount(ctx, "outsider", api.Hash("outsider-key")))
	if _, err := kube.Connect(ctx, web.URL, "outsider-key", job); err == nil {
		t.Fatal("another account reached the cluster")
	}
	if got := kube.Point("server: https://127.0.0.1:6000\n", 7000); got != "server: https://127.0.0.1:7000\n" {
		t.Fatal(got)
	}
}
