package test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"net/http/httptest"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"computemesh/internal/agent"
	"computemesh/internal/api"
	"computemesh/internal/blob"
	"computemesh/internal/scheduler"
	"computemesh/internal/store"
)

// shelled stands in for a container: its shell is this computer's.
type shelled struct{ server }

func (shelled) Shell(ctx context.Context, _ string, _ bool, command string) *exec.Cmd {
	return exec.CommandContext(ctx, "sh", "-c", command)
}

// The owner of a pod opens a shell straight to the machine; others cannot.
func pods(t *testing.T, st *store.Store, blobs *blob.Store, sched scheduler.Scheduler) {
	ctx := context.Background()
	web := httptest.NewServer((&api.Server{Sched: sched, Blobs: blobs, AdminKey: "k"}).Handler())
	defer web.Close()
	_, err := st.DB.Exec(ctx, `UPDATE jobs SET state='cancelled' WHERE state IN ('pending','assigned','running')`)
	must(t, err)
	id, err := st.Enroll(ctx, store.Node{Owner: "podhost", Arch: "amd64", CPU: 2, MemMB: 1024, DiskMB: 1024}, api.Hash("podhost"))
	must(t, err)
	must(t, blobs.Put("in-pod", strings.NewReader("")))
	signer := func() (ssh.Signer, string) {
		_, private, err := ed25519.GenerateKey(rand.Reader)
		must(t, err)
		s, err := ssh.NewSignerFromKey(private)
		must(t, err)
		return s, strings.TrimSpace(string(ssh.MarshalAuthorizedKey(s.PublicKey())))
	}
	mine, public := signer()
	other, _ := signer()
	job, err := st.CreateJob(ctx, store.Job{Image: "x", CPU: 1, MemMB: 64, DiskMB: 1, TimeoutS: 8, Arch: "amd64", InputKey: "in-pod", SSHKey: public})
	must(t, err)

	// A machine whose agent cannot serve pods never gets one.
	if _, err := sched.Claim(ctx, id); err == nil {
		t.Fatal("claimed without being able to serve a pod")
	}
	a := &agent.Agent{Server: web.URL, ID: id, Token: "podhost", Home: t.TempDir(), Runtime: shelled{}, Interval: time.Second}
	must(t, st.SetPods(ctx, id, true, false))
	// Nor one whose owner gave no address.
	if _, err := sched.Claim(ctx, id); err == nil {
		t.Fatal("claimed without an SSH address")
	}
	free, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	port := free.Addr().(*net.TCPAddr).Port
	free.Close()
	_, err = st.DB.Exec(ctx, `UPDATE nodes SET ssh_host='127.0.0.1', ssh_port=$2 WHERE id=$1`, id, port)
	must(t, err)
	done := make(chan error)
	go func() { done <- a.Once(ctx) }()

	// dial connects as plain ssh does: to the address the job shows, trusting
	// only the host key with the fingerprint the job shows.
	dial := func(key ssh.Signer) (*ssh.Client, error) {
		j, err := st.Job(ctx, job)
		must(t, err)
		return ssh.Dial("tcp", net.JoinHostPort(j.SSHHost, strconv.Itoa(j.SSHPort)), &ssh.ClientConfig{User: "pod", Timeout: 10 * time.Second,
			Auth: []ssh.AuthMethod{ssh.PublicKeys(key)}, HostKeyCallback: func(_ string, _ net.Addr, host ssh.PublicKey) error {
				if ssh.FingerprintSHA256(host) != j.SSHFingerprint {
					return errors.New("another host key")
				}
				return nil
			}})
	}
	for range 40 {
		if j, _ := st.Job(ctx, job); j.State == "running" && j.SSHHost != "" {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if _, err := dial(other); err == nil {
		t.Fatal("another key got in")
	}
	client, err := dial(mine)
	must(t, err)
	defer client.Close()
	session, err := client.NewSession()
	must(t, err)
	// More than one message's worth, so the stream is put back together.
	session.Stdin = strings.NewReader(strings.Repeat("a", 200_000))
	out, err := session.Output("wc -c; exit 0")
	must(t, err)
	if strings.TrimSpace(string(out)) != "200000" {
		t.Fatalf("through the pod: %q", out)
	}
	session, err = client.NewSession()
	must(t, err)
	if err := session.Run("exit 3"); err == nil || !strings.Contains(err.Error(), "3") {
		t.Fatal("exit status: ", err)
	}
	if _, err := client.Dial("tcp", "127.0.0.1:22"); err == nil {
		t.Fatal("forwarding was allowed")
	}
	must(t, <-done)
	if c, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(port), time.Second); err == nil {
		c.Close()
		t.Fatal("the port stayed open after the pod")
	}
	j, err := st.Job(ctx, job)
	must(t, err)
	if j.State != "succeeded" {
		t.Fatal("a pod that ran its time: ", j.State)
	}
}
