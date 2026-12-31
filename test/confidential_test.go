package test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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

// sealedBox stands in for a confidential virtual machine: it shows evidence and
// writes the key it gets as the result.
type sealedBox struct{ fake }

func (sealedBox) Run(ctx context.Context, s runtime.Spec) (string, error) {
	if s.Unlock == nil {
		return "", errors.New("not a confidential job")
	}
	key, err := s.Unlock(ctx, []byte("evidence"))
	if err != nil {
		return "", err
	}
	return "", os.WriteFile(filepath.Join(s.OutDir, "result"), key, 0o644)
}

func confidentialJobs(t *testing.T, st *store.Store, blobs *blob.Store, sched scheduler.Scheduler) {
	ctx := context.Background()
	srv := &api.Server{Sched: sched, Blobs: blobs, AdminKey: "k"}
	web := httptest.NewServer(srv.Handler())
	defer web.Close()
	call := func(key, method, path string, in any) (int, []byte) {
		data, _ := json.Marshal(in)
		req, _ := http.NewRequest(method, web.URL+path, bytes.NewReader(data))
		req.Header.Set("Authorization", "Bearer "+key)
		res, err := http.DefaultClient.Do(req)
		must(t, err)
		defer res.Body.Close()
		out, _ := io.ReadAll(res.Body)
		return res.StatusCode, out
	}
	job := func(more map[string]any) map[string]any {
		j := map[string]any{"image": "a@sha256:" + strings.Repeat("a", 64), "cpu": 1, "mem_mb": 64, "disk_mb": 1, "timeout_s": 60, "arch": "amd64", "confidential": true, "input": []byte("sealed")}
		for k, v := range more {
			j[k] = v
		}
		return j
	}
	enroll := func() int {
		must(t, st.CreateEnrollToken(ctx, store.User{}, api.Hash("secret-place"), 1, "", ""))
		code, _ := call("", "POST", "/v1/nodes/enroll", map[string]any{"token": "secret-place", "owner": "s", "arch": "amd64", "cpu": 2, "mem_mb": 1024, "disk_mb": 1024, "isolated": true, "batch_only": true, "confidential": true})
		return code
	}
	// Off unless the operator turns it on.
	if code, out := call("k", "POST", "/v1/jobs", job(nil)); code != 400 || !strings.Contains(string(out), "not available") {
		t.Fatal("while off: ", code, string(out))
	}
	if code := enroll(); code != 400 {
		t.Fatal("a machine was added while off: ", code)
	}
	srv.Confidential = true
	for name, more := range map[string]map[string]any{"command": {"command": []string{"x"}}, "variables": {"env": []string{"A=1"}}, "gpu": {"gpus": 1},
		"network": {"network": true}, "arm": {"arch": "arm64"}, "size": {"cpu": 65}, "type": {"type": "python"}, "endpoint": {"endpoint": 80}, "check": {"verify": true}} {
		if code, out := call("k", "POST", "/v1/jobs", job(more)); code != 400 {
			t.Errorf("%s: %d %s", name, code, out)
		}
	}
	machine := func(token string, confidential bool) int64 {
		hash := fmt.Sprintf("%x", sha256.Sum256([]byte(token)))
		must(t, st.CreateEnrollToken(ctx, store.User{}, "enroll-"+token, 1, "", ""))
		id, err := st.Redeem(ctx, "enroll-"+token, store.Node{Owner: token, Arch: "amd64", CPU: 2, MemMB: 1024, DiskMB: 1024, Isolated: true, BatchOnly: confidential, Confidential: confidential}, hash)
		must(t, err)
		return id
	}
	plain, sealed := machine("plain-box", false), machine("sealed-box", true)
	code, out := call("k", "POST", "/v1/jobs", job(nil))
	if code != 200 {
		t.Fatal(code, string(out))
	}
	var made struct{ ID int64 }
	must(t, json.Unmarshal(out, &made))
	at := fmt.Sprintf("/v1/jobs/%d", made.ID)
	// An ordinary machine never gets a sealed job, and the reverse.
	if _, err := sched.Claim(ctx, plain); !errors.Is(err, store.ErrNoJob) {
		t.Fatalf("an ordinary machine took a confidential job: %v", err)
	}
	ordinary, err := st.CreateJob(ctx, store.Job{Image: "x", CPU: 1, MemMB: 64, DiskMB: 1, TimeoutS: 30, Arch: "amd64", InputKey: "in", Target: sealed})
	must(t, err)
	if why, err := sched.Waiting(ctx, []int64{ordinary}); err != nil || !strings.Contains(why[ordinary], "isolation") {
		t.Fatalf("why it waits: %v %v", why, err)
	}

	a := &agent.Agent{Server: web.URL, ID: sealed, Token: "sealed-box", Home: t.TempDir(), Runtime: sealedBox{}, Interval: 200 * time.Millisecond}
	done := make(chan error, 1)
	go func() { done <- a.Once(ctx) }()
	var shown struct {
		Lease    int64
		Evidence []byte
	}
	for i := 0; len(shown.Evidence) == 0; i++ {
		if i > 100 {
			t.Fatal("no evidence arrived")
		}
		time.Sleep(50 * time.Millisecond)
		_, out := call("k", "GET", at+"/evidence", nil)
		must(t, json.Unmarshal(out, &shown))
	}
	if string(shown.Evidence) != "evidence" {
		t.Fatalf("evidence: %q", shown.Evidence)
	}
	// Nobody else sees the evidence or answers it, and not for another run.
	must(t, st.CreateAccount(ctx, "nosy", api.Hash("nosy-key")))
	give := map[string]any{"lease": shown.Lease, "key": []byte("wrapped")}
	if code, _ := call("nosy-key", "GET", at+"/evidence", nil); code != 404 {
		t.Error("another account saw the evidence: ", code)
	}
	if code, _ := call("nosy-key", "POST", at+"/key", give); code != 404 {
		t.Error("another account sent a key: ", code)
	}
	if code, _ := call("plain-box", "POST", fmt.Sprintf("/v1/leases/%d/key", shown.Lease), nil); code != 409 {
		t.Error("another machine asked for the key: ", code)
	}
	if code, _ := call("plain-box", "POST", fmt.Sprintf("/v1/leases/%d/evidence", shown.Lease), map[string]any{"evidence": []byte("mine")}); code != 409 {
		t.Error("another machine replaced the evidence: ", code)
	}
	if code, _ := call("k", "POST", at+"/key", map[string]any{"lease": shown.Lease + 1, "key": []byte("wrapped")}); code != 409 {
		t.Error("a key for another run: ", code)
	}
	if code, out := call("k", "POST", at+"/key", give); code != 200 {
		t.Fatal(code, string(out))
	}
	must(t, <-done)
	j, err := st.Job(ctx, made.ID)
	must(t, err)
	if j.State != "succeeded" || j.Logs != "" || !j.Confidential {
		t.Fatalf("%s %q", j.State, j.Logs)
	}
	if code, _ := call("k", "POST", at+"/key", give); code != 409 {
		t.Error("a second key was taken: ", code)
	}
	if code, _ := call("k", "POST", at+"/rerun", nil); code != 400 {
		t.Error("run again without its key: ", code)
	}
	must(t, st.Cancel(ctx, ordinary))
	must(t, st.RemoveNode(ctx, store.User{}, plain, 0))
	must(t, sched.Expire(ctx))
	must(t, st.RemoveNode(ctx, store.User{}, sealed, 0))
	must(t, sched.Expire(ctx))
}
