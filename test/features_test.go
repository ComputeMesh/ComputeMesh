package test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"computemesh/internal/agent"
	"computemesh/internal/api"
	"computemesh/internal/blob"
	"computemesh/internal/scheduler"
	"computemesh/internal/store"
)

// features covers split jobs, result checks and the customer's own storage.
func features(t *testing.T, st *store.Store, blobs *blob.Store, sched scheduler.Scheduler) {
	ctx := context.Background()
	web := httptest.NewServer((&api.Server{Sched: sched, Blobs: blobs, AdminKey: "k"}).Handler())
	defer web.Close()
	_, err := st.DB.Exec(ctx, `UPDATE jobs SET state='cancelled' WHERE state IN ('pending','assigned','running')`)
	must(t, err)

	call := func(method, path string, in any) (int, []byte) {
		data, _ := json.Marshal(in)
		req, _ := http.NewRequest(method, web.URL+path, bytes.NewReader(data))
		req.Header.Set("Authorization", "Bearer k")
		res, err := http.DefaultClient.Do(req)
		must(t, err)
		defer res.Body.Close()
		out, _ := io.ReadAll(res.Body)
		return res.StatusCode, out
	}
	machine := func(token string) *agent.Agent {
		id, err := st.Enroll(ctx, store.Node{Owner: token, Arch: "amd64", CPU: 4, MemMB: 4096, DiskMB: 4096}, api.Hash(token))
		must(t, err)
		return &agent.Agent{Server: web.URL, ID: id, Token: token, Home: t.TempDir(), Runtime: fake{}, Interval: time.Second}
	}
	one, two := machine("first"), machine("second")
	submit := func(extra map[string]any) (int, map[string]int64) {
		body := map[string]any{"image": "alpine@sha256:" + strings.Repeat("a", 64), "command": []string{"x"},
			"cpu": 1, "mem_mb": 64, "disk_mb": 1, "timeout_s": 30, "arch": "amd64"}
		for k, v := range extra {
			body[k] = v
		}
		code, data := call("POST", "/v1/jobs", body)
		out := map[string]int64{}
		_ = json.Unmarshal(data, &out)
		return code, out
	}
	view := func(id int64) (j struct {
		State string     `json:"state"`
		Check *api.Check `json:"check"`
	}) {
		_, data := call("GET", "/v1/jobs/"+itoa(id), nil)
		must(t, json.Unmarshal(data, &j))
		return j
	}

	// Split: the parts run anywhere and join up in the original order.
	code, made := submit(map[string]any{"split": 3, "input": []byte("a\nb\n\nc\nd\ne")})
	if code != 200 || made["parts"] != 3 {
		t.Fatal("split: ", code, made)
	}
	if code, _ = call("GET", "/v1/batches/"+itoa(made["id"])+"/result", nil); code != http.StatusConflict {
		t.Fatal("result of an unfinished batch: ", code)
	}
	for range 2 {
		must(t, one.Once(ctx))
		must(t, two.Once(ctx))
	}
	if code, data := call("GET", "/v1/batches/"+itoa(made["id"])+"/result", nil); code != 200 || string(data) != "A\nB\nC\nD\nE\n" {
		t.Fatalf("batch result: %d %q", code, data)
	}

	// Check: the second run waits, then goes to another machine.
	_, made = submit(map[string]any{"verify": true, "input": []byte("same")})
	must(t, one.Once(ctx))
	must(t, one.Once(ctx)) // the same machine must not take the check
	if s := view(made["check"]).State; s != "pending" {
		t.Fatal("check ran on the same machine: ", s)
	}
	must(t, two.Once(ctx))
	if c := view(made["id"]).Check; c == nil || c.Verdict != "match" {
		t.Fatalf("check: %+v", c)
	}

	// Customer storage: the agent reads and writes through the signed links.
	var stored []byte
	storage := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "PUT" {
			stored, _ = io.ReadAll(r.Body)
			return
		}
		_, _ = io.WriteString(w, "from my storage")
	}))
	defer storage.Close()
	links := map[string]any{"input_url": storage.URL + "/in?sig=secret", "output_url": storage.URL + "/out?sig=secret"}
	for _, bad := range []string{"http://example.com/x", "https://user:pw@example.com/x", "file:///etc/passwd"} {
		if code, _ := submit(map[string]any{"input_url": bad}); code != http.StatusBadRequest {
			t.Fatal("accepted ", bad)
		}
	}
	one.StorageTLS = storage.Client().Transport.(*http.Transport).TLSClientConfig

	// A private address is refused unless the machine's owner allows it.
	_, made = submit(links)
	quick, stop := context.WithTimeout(ctx, 3*time.Second)
	_ = one.Once(quick)
	stop()
	if stored != nil {
		t.Fatal("reached a private address")
	}
	_, _ = call("POST", "/v1/jobs/"+itoa(made["id"])+"/cancel", nil)

	one.StorageHosts = []string{"127.0.0.1"}
	_, made = submit(links)
	must(t, one.Once(ctx))
	if string(stored) != "FROM MY STORAGE" {
		t.Fatalf("stored %q, job %s", stored, view(made["id"]).State)
	}
	if _, data := call("GET", "/v1/jobs/"+itoa(made["id"]), nil); bytes.Contains(data, []byte("secret")) {
		t.Fatal("the signed link was returned")
	}
	j, err := st.Job(ctx, made["id"])
	must(t, err)
	if j.InputURL != "erased" || j.OutputURL != "erased" {
		t.Fatal("links kept after the job ended")
	}

	// Signal only, end to end: the job runs, and the server never sees its data.
	var seen bytes.Buffer
	var lock sync.Mutex
	handler := (&api.Server{Sched: sched, Blobs: blobs, AdminKey: "k", SignalOnly: true}).Handler()
	signal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(body))
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, r)
		lock.Lock()
		seen.Write(body)
		seen.Write(rec.Body.Bytes())
		lock.Unlock()
		maps.Copy(w.Header(), rec.Header())
		w.WriteHeader(rec.Code)
		_, _ = w.Write(rec.Body.Bytes())
	}))
	defer signal.Close()
	stored = nil
	spec := map[string]any{"image": "sha256:" + strings.Repeat("0", 64), "command": []string{"true"}, "cpu": 1, "mem_mb": 64, "disk_mb": 10, "timeout_s": 60, "arch": runtime.GOARCH}
	maps.Copy(spec, links)
	raw, _ := json.Marshal(spec)
	req, _ := http.NewRequest("POST", signal.URL+"/v1/jobs", bytes.NewReader(raw))
	req.Header.Set("Authorization", "Bearer k")
	res, err := http.DefaultClient.Do(req)
	must(t, err)
	var accepted struct{ ID int64 }
	must(t, json.NewDecoder(res.Body).Decode(&accepted))
	res.Body.Close()
	through := &agent.Agent{Server: signal.URL, ID: one.ID, Token: one.Token, Home: t.TempDir(), Runtime: one.Runtime, Interval: time.Second,
		StorageHosts: []string{"127.0.0.1"}, StorageTLS: one.StorageTLS}
	must(t, through.Once(ctx))
	done, err := st.Job(ctx, accepted.ID)
	must(t, err)
	if done.State != "succeeded" || string(stored) != "FROM MY STORAGE" || done.Logs != "" {
		t.Fatalf("signal only: %s, stored %q, logs %q", done.State, stored, done.Logs)
	}
	// Without storage a job can still run: nothing is uploaded, and its logs are
	// kept only when asked for.
	for _, keep := range []bool{true, false} {
		plain := map[string]any{"image": "sha256:" + strings.Repeat("0", 64), "command": []string{"true"}, "cpu": 1, "mem_mb": 64, "disk_mb": 10, "timeout_s": 60, "arch": runtime.GOARCH, "keep_logs": keep}
		raw, _ := json.Marshal(plain)
		req, _ := http.NewRequest("POST", signal.URL+"/v1/jobs", bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer k")
		res, err := http.DefaultClient.Do(req)
		must(t, err)
		must(t, json.NewDecoder(res.Body).Decode(&accepted))
		res.Body.Close()
		must(t, through.Once(ctx))
		ran, err := st.Job(ctx, accepted.ID)
		must(t, err)
		if ran.State != "succeeded" || ran.OutputKey != "" || (ran.Logs != "") != keep {
			t.Fatalf("no storage, keep %v: %s, result %q, logs %q", keep, ran.State, ran.OutputKey, ran.Logs)
		}
	}
	lock.Lock()
	defer lock.Unlock()
	if traffic := strings.ToLower(seen.String()); strings.Contains(traffic, "from my storage") || strings.Contains(traffic, "znjvbsbtesbzdg9yywdl") || strings.Contains(traffic, "rljptsbnwsbtve9squdf") {
		t.Fatal("job data passed through the server")
	}
}

// operations covers limits, the activity log, notifications and monitoring.
func operations(t *testing.T, st *store.Store, blobs *blob.Store, sched scheduler.Scheduler) {
	ctx := context.Background()
	var heard []string
	hook := httptest.NewTLSServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		heard = append(heard, string(data))
	}))
	defer hook.Close()
	srv := &api.Server{Sched: sched, Blobs: blobs, AdminKey: "k", Secret: bytes.Repeat([]byte{1}, 32), StorageClient: hook.Client(), MaxJobs: 1}
	web := httptest.NewServer(srv.Handler())
	defer web.Close()
	const key = "tenant-key"
	must(t, st.CreateAccount(ctx, "tenant", api.Hash(key)))
	call := func(who, method, path string, in any) (int, string) {
		data, _ := json.Marshal(in)
		req, _ := http.NewRequest(method, web.URL+path, bytes.NewReader(data))
		req.Header.Set("Authorization", "Bearer "+who)
		res, err := http.DefaultClient.Do(req)
		must(t, err)
		defer res.Body.Close()
		out, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(out)
	}
	must(t, srv.Notify(ctx)) // swallow what earlier tests left
	if code, out := call(key, "POST", "/v1/webhook", map[string]string{"url": hook.URL}); code != 200 {
		t.Fatal("webhook: ", code, out)
	}
	// A storage check tries only what is asked, and nothing is saved.
	bucket := map[string]any{"endpoint": hook.URL, "bucket": "bucket", "access_key": "a", "secret_key": "very-secret", "folder": "/in/"}
	if code, out := call(key, "POST", "/v1/storage/check", bucket); code != 400 {
		t.Fatal("no check chosen: ", code, out)
	}
	bucket["write"], bucket["delete"] = true, true
	if code, out := call(key, "POST", "/v1/storage/check", bucket); code != 200 || strings.Count(out, `"ok":true`) != 2 || strings.Contains(out, "list") ||
		!strings.Contains(out, "Added in/computemesh-test-") || strings.Contains(out, "secret") || strings.Contains(out, "X-Amz") {
		t.Fatal("storage check: ", code, out)
	}
	if code, out := call(key, "POST", "/v1/storage/check", map[string]any{"saved": true, "list": true}); code < 400 || code >= 500 {
		t.Fatal("check without a connected bucket: ", code, out)
	}
	query := map[string]any{"type": "sql", "cpu": 1, "mem_mb": 64, "disk_mb": 1, "timeout_s": 30, "arch": "amd64", "env": []string{"SQL= "}}
	if code, out := call(key, "POST", "/v1/jobs", query); code != 400 || !strings.Contains(out, "query") {
		t.Fatal("SQL without a query: ", code, out)
	}
	job := map[string]any{"image": "a@sha256:" + strings.Repeat("a", 64), "command": []string{"x"}, "cpu": 1, "mem_mb": 64, "disk_mb": 1, "timeout_s": 30, "arch": "amd64"}
	if code, out := call(key, "POST", "/v1/jobs", job); code != 200 {
		t.Fatal(code, out)
	}
	if code, _ := call(key, "POST", "/v1/jobs", job); code != http.StatusTooManyRequests {
		t.Fatal("over the limit: ", code)
	}
	_, err := st.DB.Exec(ctx, `UPDATE jobs SET state='failed' WHERE state='pending'`)
	must(t, err)
	heard = nil
	must(t, srv.Notify(ctx))
	must(t, srv.Notify(ctx))
	if len(heard) != 1 || !strings.Contains(heard[0], "failed") {
		t.Fatal("notices: ", heard)
	}
	if _, out := call(key, "GET", "/v1/activity", nil); !strings.Contains(out, "POST /v1/jobs") || strings.Contains(out, hook.URL) {
		t.Fatal("activity: ", out)
	}
	if code, _ := call(key, "GET", "/metrics", nil); code != http.StatusForbidden {
		t.Fatal("metrics for a customer: ", code)
	}
	if _, out := call("k", "GET", "/metrics", nil); !strings.Contains(out, `computemesh_jobs{state="failed"}`) {
		t.Fatal(out)
	}
	if code, _ := call("", "GET", "/healthz", nil); code != 200 {
		t.Fatal("health: ", code)
	}
}
