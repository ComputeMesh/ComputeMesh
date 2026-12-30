package test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"computemesh/internal/agent"
	"computemesh/internal/api"
	"computemesh/internal/blob"
	"computemesh/internal/runtime"
	"computemesh/internal/scheduler"
	"computemesh/internal/store"
)

// picky fails on a file that says "bad".
type picky struct{ fake }

func (p picky) Run(ctx context.Context, s runtime.Spec) (string, error) {
	if in, _ := os.ReadFile(filepath.Join(s.InDir, "input")); string(in) == "bad" {
		return "", errors.New("bad file")
	}
	return p.fake.Run(ctx, s)
}

// jobGroup runs a folder of the customer's storage on two machines.
func jobGroup(t *testing.T, st *store.Store, blobs *blob.Store, sched scheduler.Scheduler) {
	ctx := context.Background()
	_, err := st.DB.Exec(ctx, `UPDATE jobs SET state='cancelled' WHERE state IN ('pending','assigned','running')`)
	must(t, err)
	var lock sync.Mutex
	files := map[string]string{"in/": "", "in/a.txt": "a", "in/b.txt": "bad", "in/sub/c.txt": "ccc", "in/d.txt": "d", "inside.txt": "x"}
	storage := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lock.Lock()
		defer lock.Unlock()
		key := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, "/bucket"), "/")
		switch {
		case r.Method == "PUT":
			data, _ := io.ReadAll(r.Body)
			files[key] = string(data)
		case key == "":
			fmt.Fprint(w, "<ListBucketResult>")
			for k, v := range files {
				if strings.HasPrefix(k, r.URL.Query().Get("prefix")) {
					fmt.Fprintf(w, "<Contents><Key>%s</Key><Size>%d</Size></Contents>", k, len(v))
				}
			}
			fmt.Fprint(w, "</ListBucketResult>")
		default:
			fmt.Fprint(w, files[key])
		}
	}))
	defer storage.Close()
	srv := &api.Server{Sched: sched, Blobs: blobs, AdminKey: "k", SignalOnly: true, MaxJobs: 5, Secret: bytes.Repeat([]byte{1}, 32), StorageClient: storage.Client()}
	web := httptest.NewServer(srv.Handler())
	defer web.Close()
	must(t, st.CreateAccount(ctx, "group-owner", api.Hash("group-key")))
	must(t, st.CreateAccount(ctx, "group-other", api.Hash("other-key")))
	call := func(who, method, path string, in, out any) (int, string) {
		data, _ := json.Marshal(in)
		req, _ := http.NewRequest(method, web.URL+path, bytes.NewReader(data))
		req.Header.Set("Authorization", "Bearer "+who)
		res, err := http.DefaultClient.Do(req)
		must(t, err)
		defer res.Body.Close()
		text, _ := io.ReadAll(res.Body)
		if out != nil && res.StatusCode == 200 {
			must(t, json.Unmarshal(text, out))
		}
		return res.StatusCode, string(text)
	}
	spec := func(extra map[string]any) map[string]any {
		body := map[string]any{"image": "alpine@sha256:" + strings.Repeat("a", 64), "command": []string{"x"}, "name": "letters",
			"cpu": 1, "mem_mb": 64, "disk_mb": 1, "timeout_s": 30, "arch": "amd64"}
		for k, v := range extra {
			body[k] = v
		}
		return body
	}
	const key = "group-key"
	if code, out := call(key, "POST", "/v1/jobs", spec(map[string]any{"input_folder": "in"}), nil); code != 400 || !strings.Contains(out, "connect your storage") {
		t.Fatal("a folder without storage: ", code, out)
	}
	if code, out := call(key, "POST", "/v1/storage", map[string]string{"endpoint": storage.URL, "bucket": "bucket", "access_key": "a", "secret_key": "s"}, nil); code != 200 {
		t.Fatal(code, out)
	}
	for why, extra := range map[string]map[string]any{
		"empty folder":               {"input_folder": "nothing"},
		"whole bucket":               {"input_folder": "/"},
		"results in the input":       {"input_folder": "in", "output_folder": "in/results"},
		"another folder by dots":     {"input_folder": "in/../secret"},
		"folder and file":            {"input_folder": "in", "input_object": "in/a.txt"},
		"folder and volume":          {"input_folder": "in", "volume": "v"},
		"folder that is always on":   {"input_folder": "in", "always": true, "network": true},
		"folder and an endpoint":     {"input_folder": "in", "endpoint": 8080},
		"folder and an uploaded one": {"input_folder": "in", "input": []byte("x")},
	} {
		if code, out := call(key, "POST", "/v1/jobs", spec(extra), nil); code != 400 {
			t.Fatal(why, ": ", code, out)
		}
	}
	var made struct{ ID, Parts int64 }
	if code, out := call(key, "POST", "/v1/jobs", spec(map[string]any{"input_folder": "/in/", "output_folder": "out"}), &made); code != 200 || made.Parts != 4 {
		t.Fatal("group: ", code, out)
	}
	if code, out := call(key, "POST", "/v1/jobs", spec(map[string]any{"input_folder": "in"}), nil); code != http.StatusTooManyRequests {
		t.Fatal("a second group over the limit: ", code, out)
	}
	// A single job that came later goes before the rest of a group that runs already.
	var single struct{ ID int64 }
	if code, out := call(key, "POST", "/v1/jobs", spec(map[string]any{"name": "single"}), &single); code != 200 {
		t.Fatal(code, out)
	}
	owner, err := st.UserByKey(ctx, api.Hash(key))
	must(t, err)
	machine := func(token string) *agent.Agent {
		id, err := st.Enroll(ctx, store.Node{Owner: token, Arch: "amd64", CPU: 4, MemMB: 4096, DiskMB: 4096}, api.Hash(token))
		must(t, err)
		_, err = st.DB.Exec(ctx, `UPDATE nodes SET account_id=$2 WHERE id=$1`, id, owner.ID)
		must(t, err)
		return &agent.Agent{Server: web.URL, ID: id, Token: token, Home: t.TempDir(), Runtime: picky{}, Interval: time.Second,
			StorageHosts: []string{"127.0.0.1"}, StorageTLS: storage.Client().Transport.(*http.Transport).TLSClientConfig}
	}
	fast, slow := machine("group-fast"), machine("group-slow")
	held, err := sched.Claim(ctx, slow.ID)
	must(t, err)
	next, err := sched.Claim(ctx, fast.ID)
	must(t, err)
	if held.Job.InputObject == "" || next.Job.ID != single.ID {
		t.Fatalf("order: %q, then job %d instead of %d", held.Job.InputObject, next.Job.ID, single.ID)
	}
	must(t, sched.Release(ctx, held.ID, slow.ID))
	must(t, sched.Release(ctx, next.ID, fast.ID))
	type group struct {
		Parts []store.Part `json:"parts"`
	}
	view := func(state string) (g group, n int) {
		if code, out := call(key, "GET", fmt.Sprintf("/v1/jobs/%d", made.ID), nil, &g); code != 200 {
			t.Fatal(code, out)
		}
		for _, p := range g.Parts {
			if p.State == state {
				n++
			}
		}
		return g, n
	}
	must(t, slow.Once(ctx))
	for range 9 { // enough for every file, the bad one included
		must(t, fast.Once(ctx))
	}
	g, done := view("succeeded")
	if len(g.Parts) != 4 || done != 3 {
		t.Fatalf("parts: %+v", g.Parts)
	}
	lock.Lock()
	if files["out/a.txt.result"] != "A" || files["out/sub/c.txt.result"] != "CCC" || files["out/b.txt.result"] != "" {
		t.Fatalf("results: %v", files)
	}
	files["in/b.txt"] = "good now"
	lock.Unlock()
	// Nobody else can touch the group, and the server holds no results to hand out.
	path := fmt.Sprintf("/v1/batches/%d", made.ID)
	for _, action := range []string{"/cancel", "/retry"} {
		if code, _ := call("other-key", "POST", path+action, nil, nil); code != 404 {
			t.Fatal("another account: ", action, code)
		}
	}
	if code, out := call(key, "GET", path+"/result", nil, nil); code != http.StatusConflict {
		t.Fatal("result: ", code, out)
	}
	told, err := st.Notices(ctx)
	must(t, err)
	if n := slices.IndexFunc(told, func(n store.Notice) bool { return n.ID == made.ID }); n < 0 || !strings.Contains(told[n].Title, "3 of 4") || told[n].Status != "Failed" {
		t.Fatalf("message: %+v", told)
	}
	// The failed file alone runs again and completes the group.
	var again struct{ Parts int }
	if code, out := call(key, "POST", path+"/retry", nil, &again); code != 200 || again.Parts != 1 {
		t.Fatal("retry: ", code, out)
	}
	must(t, fast.Once(ctx))
	if g, done = view("succeeded"); len(g.Parts) != 4 || done != 4 {
		t.Fatalf("after the retry: %+v", g.Parts)
	}
	if code, _ := call(key, "POST", path+"/retry", nil, nil); code != http.StatusConflict {
		t.Fatal("retry of a complete group: ", code)
	}
	if told, err = st.Notices(ctx); err != nil || len(told) != 1 || !strings.Contains(told[0].Title, "1 of 1") {
		t.Fatalf("second message: %+v %v", told, err)
	}
	// Cancel stops everything that is left.
	if code, out := call(key, "POST", "/v1/jobs", spec(map[string]any{"input_folder": "in"}), &made); code != 200 {
		t.Fatal(code, out)
	}
	if code, out := call(key, "POST", fmt.Sprintf("/v1/batches/%d/cancel", made.ID), nil, nil); code != 200 || !strings.Contains(out, "4") {
		t.Fatal("cancel: ", code, out)
	}
	if _, n := view("cancelled"); n != 4 {
		t.Fatal("cancelled: ", n)
	}
}
