// Command demo runs the API, dashboard and one agent with a temporary database.
// Jobs are SIMULATED: no container runs; the input is returned upper-cased.
package main

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"syscall"
	"time"

	"computemesh/internal/agent"
	"computemesh/internal/api"
	"computemesh/internal/blob"
	"computemesh/internal/mcp"
	"computemesh/internal/runtime"
	"computemesh/internal/scheduler"
	"computemesh/internal/store"

	embedded "github.com/fergusstrange/embedded-postgres"
)

type simulated struct{}

func (simulated) Run(ctx context.Context, s runtime.Spec) (string, error) {
	select {
	case <-time.After(5 * time.Second):
	case <-ctx.Done():
		return "", ctx.Err()
	}
	in, err := os.ReadFile(filepath.Join(s.InDir, "input"))
	if err != nil {
		return "", err
	}
	return "SIMULATED run: no container was started, your command was not executed.",
		os.WriteFile(filepath.Join(s.OutDir, "result"), []byte(strings.ToUpper(string(in))), 0o644)
}
func (simulated) Stop(context.Context, string) error { return nil }
func (simulated) Stats(context.Context, string) (runtime.Stats, error) {
	return runtime.Stats{}, nil
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	dir, err := os.MkdirTemp("", "mesh-demo-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)

	listener, err := net.Listen("tcp", "127.0.0.1:8080")
	if err != nil {
		return err
	}
	defer listener.Close()

	password := api.Token()
	pg := embedded.NewDatabase(embedded.DefaultConfig().Port(54330).Password(password).
		RuntimePath(filepath.Join(dir, "pg")))
	if err := pg.Start(); err != nil {
		return err
	}
	defer pg.Stop()
	st, err := store.Open(ctx, "postgres://postgres:"+password+"@localhost:54330/postgres", time.Minute)
	if err != nil {
		return err
	}
	defer st.DB.Close()
	blobs, err := blob.New(filepath.Join(dir, "blobs"))
	if err != nil {
		return err
	}
	srv := &api.Server{Sched: scheduler.Scheduler{Store: st}, Blobs: blobs, AdminKey: api.Token()}
	app := srv.Handler()
	routes := http.NewServeMux()
	routes.Handle("/mcp", mcp.HTTP(app, false))
	routes.Handle("/", app)
	server := &http.Server{Handler: routes, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = server.Serve(listener) }()
	defer server.Close()

	token := api.Token()
	id, err := st.Enroll(ctx, store.Node{Owner: "demo-node (simulated)", Arch: goruntime.GOARCH,
		CPU: 2, MemMB: 2048, DiskMB: 4096}, api.Hash(token))
	if err != nil {
		return err
	}
	a := &agent.Agent{Server: "http://127.0.0.1:8080", ID: id, Token: token, Home: dir,
		Runtime: simulated{}, Interval: 2 * time.Second}

	fmt.Printf("\nDEMO (jobs are simulated). Open:\n\n  http://127.0.0.1:8080/#key=%s\n\n"+
		"Image to paste in New job:\n\n  sha256:%s\n\nCtrl+C to stop.\n", srv.AdminKey, strings.Repeat("0", 64))
	a.Run(ctx)
	return nil
}
