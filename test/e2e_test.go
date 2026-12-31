package test

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"computemesh/internal/agent"
	"computemesh/internal/api"
	"computemesh/internal/blob"
	"computemesh/internal/runtime"
	"computemesh/internal/scheduler"
	"computemesh/internal/store"

	embedded "github.com/fergusstrange/embedded-postgres"
)

// fake stands in for Docker: it upper-cases the input.
type fake struct{}

func (fake) Run(_ context.Context, s runtime.Spec) (string, error) {
	in, err := os.ReadFile(filepath.Join(s.InDir, "input"))
	if err != nil {
		return "", err
	}
	return "done", os.WriteFile(filepath.Join(s.OutDir, "result"), []byte(strings.ToUpper(string(in))), 0o644)
}
func (fake) Stop(context.Context, string) error                   { return nil }
func (fake) Stats(context.Context, string) (runtime.Stats, error) { return runtime.Stats{}, nil }

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestEndToEnd(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	pg := embedded.NewDatabase(embedded.DefaultConfig().Port(54329).RuntimePath(filepath.Join(dir, "pg")))
	must(t, pg.Start())
	defer func() { must(t, pg.Stop()) }()

	st, err := store.Open(ctx, "postgres://postgres:postgres@localhost:54329/postgres", time.Minute)
	must(t, err)
	defer st.DB.Close()
	blobs, err := blob.New(filepath.Join(dir, "blobs"))
	must(t, err)
	sched := scheduler.Scheduler{Store: st}
	web := httptest.NewServer((&api.Server{Sched: sched, Blobs: blobs, AdminKey: "k"}).Handler())
	defer web.Close()

	node := func(token string) int64 {
		id, err := st.Enroll(ctx, store.Node{Owner: "me", Arch: "amd64", CPU: 2, MemMB: 1024, DiskMB: 1024}, token)
		must(t, err)
		return id
	}
	job := func() int64 {
		must(t, blobs.Put("in-test", strings.NewReader("hello")))
		id, err := st.CreateJob(ctx, store.Job{Image: "x", CPU: 1, MemMB: 64, DiskMB: 1, TimeoutS: 30, Arch: "amd64", InputKey: "in-test"})
		must(t, err)
		return id
	}
	state := func(id int64) store.Job {
		j, err := st.Job(ctx, id)
		must(t, err)
		return j
	}

	t.Run("encrypted agent port", func(t *testing.T) { agentTLS(t, st, blobs, sched, job, state) })

	t.Run("job runs end to end", func(t *testing.T) {
		const token = "node-token"
		id := node(fmt.Sprintf("%x", sha256.Sum256([]byte(token)))) // the API stores hashes
		j := job()
		a := &agent.Agent{Server: web.URL, ID: id, Token: token, Home: t.TempDir(), Runtime: fake{}, Interval: time.Second}
		must(t, a.Once(ctx))
		if s := state(j); s.State != "succeeded" {
			t.Fatalf("state=%s logs=%s", s.State, s.Logs)
		}
		req, _ := http.NewRequest("GET", web.URL+"/v1/jobs/1", nil)
		req.Header.Set("Authorization", "Bearer k")
		res, err := http.DefaultClient.Do(req)
		must(t, err)
		defer res.Body.Close()
		var got struct {
			OutputURL string `json:"output_url"`
		}
		must(t, json.NewDecoder(res.Body).Decode(&got))
		out, err := http.Get(web.URL + got.OutputURL)
		must(t, err)
		defer out.Body.Close()
		buf := make([]byte, 5)
		_, _ = out.Body.Read(buf)
		if string(buf) != "HELLO" {
			t.Fatalf("output %q", buf)
		}
	})

	t.Run("lost node: job is retried and stale completion rejected", func(t *testing.T) {
		a, b, j := node("a"), node("b"), job()
		old, err := sched.Claim(ctx, a)
		must(t, err)
		_, err = st.DB.Exec(ctx, `UPDATE leases SET expiry=now()-interval '1s' WHERE id=$1`, old.ID)
		must(t, err)
		fresh, err := sched.Claim(ctx, b)
		must(t, err)
		if fresh.Job.ID != j || fresh.Job.Attempts != 2 {
			t.Fatalf("got %+v", fresh.Job)
		}
		err = sched.Complete(ctx, old.ID, a, scheduler.Result{Success: true}, "out-x")
		if !errors.Is(err, store.ErrLeaseGone) {
			t.Fatalf("stale completion: %v", err)
		}
		must(t, sched.Complete(ctx, fresh.ID, b, scheduler.Result{Success: true}, "out-y"))
	})

	t.Run("removing a machine stops its running job and its agent", func(t *testing.T) {
		const token = "removed-token"
		id := node(fmt.Sprintf("%x", sha256.Sum256([]byte(token))))
		j := job()
		started, stopped := make(chan struct{}), make(chan struct{})
		a := &agent.Agent{Server: web.URL, ID: id, Token: token, Home: t.TempDir(), Runtime: endless{started, stopped}, Interval: 100 * time.Millisecond}
		result := make(chan error, 1)
		go func() { result <- a.Run(ctx) }()
		<-started
		must(t, st.RemoveNode(ctx, store.User{}, id, 0))
		must(t, sched.Expire(ctx))
		select {
		case err := <-result:
			if !errors.Is(err, agent.ErrRemoved) {
				t.Fatal(err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("the agent kept running")
		}
		select {
		case <-stopped:
		default:
			t.Fatal("the job kept running")
		}
		if s := state(j); s.State != "pending" {
			t.Fatal(s.State)
		}
		must(t, st.Cancel(ctx, j))
	})

	t.Run("a machine says whether it can be reached", func(t *testing.T) {
		const token = "reach-token"
		id := node(fmt.Sprintf("%x", sha256.Sum256([]byte(token))))
		srv := &api.Server{Sched: sched, Blobs: blobs, AdminKey: "k", Secret: make([]byte, 32)}
		app := httptest.NewServer(srv.Handler())
		defer app.Close()
		running, stop := context.WithCancel(ctx)
		ended := make(chan struct{})
		a := &agent.Agent{Server: app.URL, ID: id, Token: token, Home: t.TempDir(), Runtime: endless{make(chan struct{}), make(chan struct{})}, Interval: 50 * time.Millisecond, Places: []agent.Place{{Name: "Images", URL: app.URL}}}
		go func() { defer close(ended); _ = a.Run(running) }()
		defer func() { stop(); <-ended }()
		free := func() int {
			l, err := net.Listen("tcp", "127.0.0.1:0")
			must(t, err)
			defer l.Close()
			return l.Addr().(*net.TCPAddr).Port
		}
		check := func(port int) store.NodeSummary {
			must(t, st.AskReach(ctx, store.User{}, id, port))
			for range 200 {
				list, err := st.Nodes(ctx, store.User{})
				must(t, err)
				for _, n := range list {
					if n.ID == id && n.Reach != "" {
						return n
					}
				}
				time.Sleep(50 * time.Millisecond)
			}
			t.Fatal("no answer")
			return store.NodeSummary{}
		}
		// This server never connects to a private address.
		if n := check(free()); n.Reach != "private" || n.ReachSSH {
			t.Fatalf("private address: %+v", n)
		}
		srv.ReachAny = true
		n := check(free())
		if n.Reach != "open" || n.ReachAsked {
			t.Fatalf("open port: %+v", n)
		}
		// Nothing stands between the two here, so the unused ports answer as well.
		if r := n.ReachReport; r == nil || r.Spare != 3 || r.SpareOpen != 3 || r.Host != "" || len(r.Out) != 1 || r.Out[0].Error != "" {
			t.Fatalf("report: %+v", r)
		}
		// An address that belongs to somebody else is a mistake the owner hears about.
		for host, want := range map[string]string{"127.0.0.1": "ok", "203.0.113.9": "other"} {
			must(t, st.SetSSH(ctx, store.User{}, id, host, 22001, false, nil))
			if n := check(free()); n.ReachReport.Host != want {
				t.Fatalf("%s leads to the machine: %q", host, n.ReachReport.Host)
			}
		}
		must(t, st.SetSSH(ctx, store.User{}, id, "", 0, false, nil))
		// A well-known service that is open to everyone is reported.
		if ollama, err := net.Listen("tcp", ":11434"); err == nil {
			n := check(free())
			ollama.Close()
			if !slices.Contains(n.ReachOpen, 11434) {
				t.Fatalf("open service not found: %+v", n)
			}
			if n := check(free()); slices.Contains(n.ReachOpen, 11434) {
				t.Fatalf("closed service reported: %+v", n)
			}
		}
		taken, err := net.Listen("tcp", ":0")
		must(t, err)
		defer taken.Close()
		if n := check(taken.Addr().(*net.TCPAddr).Port); n.Reach != "busy" {
			t.Fatalf("port in use: %+v", n)
		}
		report := func(body string) int {
			req, err := http.NewRequest("POST", fmt.Sprintf("%s/v1/nodes/%d/reached", app.URL, id), strings.NewReader(body))
			must(t, err)
			req.Header.Set("Authorization", "Bearer "+token)
			res, err := http.DefaultClient.Do(req)
			must(t, err)
			res.Body.Close()
			return res.StatusCode
		}
		stop()
		<-ended
		// Other programs are tried only once a word was read at this address, which
		// shows that it is the machine's. Otherwise they are listed, not tried.
		word := "aaaaaaaaaaaaaaaaaaaa"
		says, err := net.Listen("tcp", ":0")
		must(t, err)
		defer says.Close()
		go func() {
			for {
				c, err := says.Accept()
				if err != nil {
					return
				}
				fmt.Fprint(c, word)
				c.Close()
			}
		}()
		other := taken.Addr().(*net.TCPAddr).Port
		for port, want := range map[int]string{free(): "", says.Addr().(*net.TCPAddr).Port: "open"} {
			must(t, st.AskReach(ctx, store.User{}, id, port))
			if code := report(fmt.Sprintf(`{"port":%d,"word":%q,"listens":[%d]}`, port, word, other)); code != 200 {
				t.Fatal("report: ", code)
			}
			list, err := st.Nodes(ctx, store.User{})
			must(t, err)
			i := slices.IndexFunc(list, func(n store.NodeSummary) bool { return n.ID == id })
			if l := list[i].ReachReport.Listens; len(l) != 1 || l[0].Port != other || l[0].State != want {
				t.Fatalf("programs, want %q: %+v", want, l)
			}
		}
		if code := report(`{"port":22001,"out":[{"error":"<b>"}]}`); code != 400 {
			t.Fatal("made-up error taken: ", code)
		}
		// Without its owner asking, a machine cannot make the server connect anywhere.
		req, err := http.NewRequest("POST", fmt.Sprintf("%s/v1/nodes/%d/reached", app.URL, id), strings.NewReader(`{"port":22001,"word":"aaaaaaaaaaaaaaaaaaaa"}`))
		must(t, err)
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := http.DefaultClient.Do(req)
		must(t, err)
		res.Body.Close()
		if res.StatusCode != http.StatusNotFound {
			t.Fatal("unasked check: ", res.StatusCode)
		}
		stop()
		<-ended
		must(t, st.RemoveNode(ctx, store.User{}, id, 0))
		must(t, sched.Expire(ctx))
	})

	t.Run("a connected repository gets builds, and its token stays secret", func(t *testing.T) {
		gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.URL.Path == "/repos/o/r":
				fmt.Fprint(w, `{"private":true}`)
			case strings.HasSuffix(r.URL.Path, "/actions/runs"):
				fmt.Fprint(w, `{"workflow_runs":[{"id":1}]}`)
			case strings.HasSuffix(r.URL.Path, "/runs/1/jobs"):
				fmt.Fprint(w, `{"jobs":[{"id":7,"name":"build","status":"queued","labels":["computemesh"]}]}`)
			default:
				fmt.Fprint(w, `{"runner":{"id":5},"encoded_jit_config":"abc"}`)
			}
		}))
		defer gh.Close()
		srv := &api.Server{Sched: sched, Blobs: blobs, AdminKey: "k", Secret: make([]byte, 32), GitHub: gh.URL}
		app := httptest.NewServer(srv.Handler())
		defer app.Close()
		call := func(method, path, body string) (int, string) {
			req, err := http.NewRequest(method, app.URL+path, strings.NewReader(body))
			must(t, err)
			req.Header.Set("Authorization", "Bearer k")
			res, err := http.DefaultClient.Do(req)
			must(t, err)
			defer res.Body.Close()
			data, err := io.ReadAll(res.Body)
			must(t, err)
			return res.StatusCode, string(data)
		}
		if status, body := call("POST", "/v1/ci", `{"repo":"https://github.com/o/r","token":"secret-token","cpu":1,"mem_mb":1024,"arch":"amd64"}`); status != 200 {
			t.Fatal(status, body)
		}
		var stored []byte
		must(t, st.DB.QueryRow(ctx, `SELECT token FROM ci_connections`).Scan(&stored))
		seen := map[int64]map[int64]bool{}
		srv.PollCI(ctx, seen)
		srv.PollCI(ctx, seen)
		_, list := call("GET", "/v1/ci", "")
		if strings.Contains(string(stored), "secret-token") || strings.Contains(list, "secret-token") || !strings.Contains(list, `"builds":1`) {
			t.Fatal(list)
		}
		var id int64
		must(t, st.DB.QueryRow(ctx, `SELECT id FROM jobs WHERE network`).Scan(&id))
		must(t, st.Cancel(ctx, id))
		conns, err := st.CIConnections(ctx, store.User{})
		must(t, err)
		if status, _ := call("DELETE", fmt.Sprintf("/v1/ci/%d", conns[0].ID), ""); status != 200 {
			t.Fatal(status)
		}
	})

	t.Run("a GitLab project gets builds, and its runner is removed on disconnect", func(t *testing.T) {
		removed := 0
		gl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == "DELETE":
				removed++
			case r.URL.Path == "/api/v4/user/runners":
				fmt.Fprint(w, `{"id":3,"token":"glrt-secret"}`)
			case strings.HasSuffix(r.URL.Path, "/jobs"):
				fmt.Fprint(w, `[{"id":9,"name":"build","tag_list":["computemesh"]},{"id":10,"tag_list":["other"]}]`)
			case r.URL.EscapedPath() == "/api/v4/projects/g%2Fsub%2Fp":
				fmt.Fprint(w, `{"id":1,"visibility":"private"}`)
			default:
				http.NotFound(w, r)
			}
		}))
		defer gl.Close()
		srv := &api.Server{Sched: sched, Blobs: blobs, AdminKey: "k", Secret: make([]byte, 32), GitLab: gl.URL}
		app := httptest.NewServer(srv.Handler())
		defer app.Close()
		call := func(method, path, body string) (int, string) {
			req, err := http.NewRequest(method, app.URL+path, strings.NewReader(body))
			must(t, err)
			req.Header.Set("Authorization", "Bearer k")
			res, err := http.DefaultClient.Do(req)
			must(t, err)
			defer res.Body.Close()
			data, err := io.ReadAll(res.Body)
			must(t, err)
			return res.StatusCode, string(data)
		}
		if status, body := call("POST", "/v1/ci", `{"provider":"gitlab","repo":"https://gitlab.com/g/sub/p","token":"pat","cpu":1,"mem_mb":1024,"arch":"amd64"}`); status != 200 {
			t.Fatal(status, body)
		}
		seen := map[int64]map[int64]bool{}
		srv.PollCI(ctx, seen)
		srv.PollCI(ctx, seen)
		var id int64
		var n int
		must(t, st.DB.QueryRow(ctx, `SELECT max(id), count(*) FROM jobs WHERE network AND state='pending'`).Scan(&id, &n))
		if n != 1 {
			t.Fatal("jobs: ", n)
		}
		_, job := call("GET", fmt.Sprintf("/v1/jobs/%d", id), "")
		if strings.Contains(job, "glrt-secret") {
			t.Fatal("the runner token can be read back")
		}
		if status, _ := call("POST", fmt.Sprintf("/v1/jobs/%d/rerun", id), ""); status != http.StatusBadRequest {
			t.Fatal("rerun: ", status)
		}
		must(t, st.Cancel(ctx, id))
		conns, err := st.CIConnections(ctx, store.User{})
		must(t, err)
		call("DELETE", fmt.Sprintf("/v1/ci/%d", conns[0].ID), "")
		if removed != 1 {
			t.Fatal("runners removed: ", removed)
		}
	})

	t.Run("an access key works with jobs and nothing else, until revoked", func(t *testing.T) {
		call := func(method, path, key, body string) (int, string) {
			req, err := http.NewRequest(method, web.URL+path, strings.NewReader(body))
			must(t, err)
			req.Header.Set("Authorization", "Bearer "+key)
			res, err := http.DefaultClient.Do(req)
			must(t, err)
			defer res.Body.Close()
			data, err := io.ReadAll(res.Body)
			must(t, err)
			return res.StatusCode, string(data)
		}
		status, body := call("POST", "/v1/keys", "k", `{"name":"laptop"}`)
		var made struct {
			Key string `json:"key"`
		}
		must(t, json.Unmarshal([]byte(body), &made))
		if status != 200 || made.Key == "" {
			t.Fatal(status, body)
		}
		for _, path := range []string{"/v1/jobs", "/v1/nodes", "/v1/capacity"} {
			if status, _ := call("GET", path, made.Key, ""); status != 200 {
				t.Fatal(path, status)
			}
		}
		for _, r := range [][2]string{{"POST", "/v1/keys"}, {"POST", "/v1/enroll-tokens"}, {"POST", "/v1/nodes/1/remove"}, {"POST", "/v1/billing/credit"}, {"POST", "/v1/jobs/1/rerun"}} {
			if status, _ := call(r[0], r[1], made.Key, `{}`); status != http.StatusForbidden {
				t.Fatal(r, status)
			}
		}
		if status, _ := call("POST", "/v1/jobs", made.Key, `{"network":true}`); status != http.StatusForbidden {
			t.Fatal("network job: ", status)
		}
		keys, err := st.AccessKeys(ctx, store.User{})
		must(t, err)
		if status, _ := call("DELETE", fmt.Sprintf("/v1/keys/%d", keys[0].ID), "k", ""); status != 200 {
			t.Fatal(status)
		}
		if status, _ := call("GET", "/v1/jobs", made.Key, ""); status != http.StatusUnauthorized {
			t.Fatal("revoked key: ", status)
		}
	})

	t.Run("a key does only what its role allows", func(t *testing.T) {
		call := func(method, path, key, body string) (int, string) {
			req, err := http.NewRequest(method, web.URL+path, strings.NewReader(body))
			must(t, err)
			req.Header.Set("Authorization", "Bearer "+key)
			res, err := http.DefaultClient.Do(req)
			must(t, err)
			defer res.Body.Close()
			data, err := io.ReadAll(res.Body)
			must(t, err)
			return res.StatusCode, string(data)
		}
		key := func(role string) string {
			_, body := call("POST", "/v1/keys", "k", `{"name":"x","role":"`+role+`"}`)
			var made struct {
				Key string `json:"key"`
			}
			must(t, json.Unmarshal([]byte(body), &made))
			return made.Key
		}
		m := node("roles")
		price := fmt.Sprintf("/v1/nodes/%d/price", m)
		viewer, manager := key("viewer"), key("manager")
		for _, c := range []struct {
			method, path, key string
			want              int
		}{
			{"GET", "/v1/billing", viewer, 200}, {"POST", "/v1/jobs", viewer, 403}, {"POST", price, viewer, 403},
			{"POST", price, manager, 200}, {"GET", "/v1/billing", manager, 200},
			{"POST", "/v1/enroll-tokens", manager, 403}, {"POST", "/v1/keys", manager, 403},
			{"POST", fmt.Sprintf("/v1/nodes/%d/remove", m), manager, 403}, {"POST", "/v1/market/incoming", manager, 403},
			{"POST", fmt.Sprintf("/v1/nodes/%d/test", m), viewer, 403}, {"POST", fmt.Sprintf("/v1/nodes/%d/test", m), manager, 200},
			{"POST", fmt.Sprintf("/v1/nodes/%d/maintenance", m), viewer, 403}, {"POST", fmt.Sprintf("/v1/nodes/%d/maintenance", m), manager, 400},
			{"POST", "/v1/trials", viewer, 403}, {"GET", "/v1/trials", viewer, 200}, {"POST", fmt.Sprintf("/v1/nodes/%d/trials", m), viewer, 403}, {"POST", fmt.Sprintf("/v1/nodes/%d/trials", m), manager, 200}, {"POST", "/v1/watches", viewer, 403}, {"POST", "/v1/billing/warning", manager, 403},
		} {
			if got, _ := call(c.method, c.path, c.key, `{"price":1000}`); got != c.want {
				t.Fatalf("%s %s: %d, want %d", c.method, c.path, got, c.want)
			}
		}
		if _, me := call("GET", "/v1/me", viewer, ""); !strings.Contains(me, `"key_role":"viewer"`) {
			t.Fatal(me)
		}
		acme, err := st.SSOAccount(ctx, "company:keys-co", "keys-co")
		must(t, err)
		boss := store.User{ID: &acme, Name: "boss", Company: true, CompanyAdmin: true, Consumer: true, Provider: true}
		must(t, st.CreateAccessKey(ctx, boss, "x", "admin", api.Hash("cm_admin"), 0))
		for _, c := range []struct {
			method, path string
			want         int
		}{
			{"POST", "/v1/market/incoming", 404}, // allowed, and there is no such request
			{"POST", "/v1/enroll-tokens", 200}, {"GET", "/v1/keys", 200},
			{"POST", "/v1/billing/credit", 403}, {"GET", "/v1/admin/companies", 403}, {"GET", "/metrics", 403},
		} {
			if got, body := call(c.method, c.path, "cm_admin", `{"company":"nobody","accept":true,"terms":true}`); got != c.want {
				t.Fatalf("admin %s: %d %s, want %d", c.path, got, body, c.want)
			}
		}
		if got, _ := call("POST", "/v1/keys", "k", `{"name":"x","role":"admin"}`); got != http.StatusForbidden {
			t.Fatal("the operator made an admin key: ", got)
		}
		must(t, st.CreateAccessKey(ctx, boss, "j", "jobs", api.Hash("cm_jobs"), 0))
		// A key reaches only its own folders of the account's storage.
		job := `"image":"a@sha256:` + strings.Repeat("a", 64) + `","command":["x"],"cpu":1,"mem_mb":64,"disk_mb":1,"timeout_s":30,"arch":"amd64"`
		for _, objects := range []string{
			`"input_object":"private/data","output_object":"computemesh-results/r"`,
			`"input_object":"assistant/../private/data"`,
			`"input_object":"assistant/data","output_object":"private/data"`,
			`"model_object":"assistant/model","endpoint":80`,
		} {
			if got, body := call("POST", "/v1/jobs", "cm_jobs", "{"+job+","+objects+"}"); got != http.StatusForbidden {
				t.Fatalf("%s: %d %s", objects, got, body)
			}
		}
		// Its own folders pass, and then fail only for lack of connected storage.
		if got, body := call("POST", "/v1/jobs", "cm_jobs", "{"+job+`,"input_object":"assistant/data"}`); got != http.StatusBadRequest || !strings.Contains(body, "storage") {
			t.Fatal("assistant folder: ", got, body)
		}
		boss.CompanyAdmin = false
		if err := st.CreateAccessKey(ctx, boss, "x", "admin", "h2", 0); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("a member made an admin key: %v", err)
		}
		member := store.User{ID: new(int64), Company: true, Provider: true}
		if err := st.CreateAccessKey(ctx, member, "x", "manager", "h", 0); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("a member made a manager key: %v", err)
		}
	})

	t.Run("no job for a removed machine", func(t *testing.T) {
		m := node("gone")
		must(t, st.RemoveNode(ctx, store.User{}, m, 0))
		must(t, sched.Expire(ctx))
		_, err := st.CreateJob(ctx, store.Job{Image: "x", Target: m, Arch: "amd64", CPU: 1, MemMB: 1, TimeoutS: 1})
		if !errors.Is(err, store.ErrGone) {
			t.Fatal(err)
		}
		// A pending job says why.
		waiting := node("waiting")
		id, err := st.CreateJob(ctx, store.Job{Image: "x", Target: waiting, Arch: "amd64", CPU: 1, MemMB: 1, TimeoutS: 60})
		must(t, err)
		for _, step := range []struct{ change, want string }{
			{"UPDATE nodes SET last_heartbeat=NULL WHERE id=$1", "is offline"},
			{"UPDATE nodes SET last_heartbeat=now(), paused=true WHERE id=$1", "is paused"},
			{"UPDATE nodes SET paused=false, mem_mb=0 WHERE id=$1", "too small"},
			{"UPDATE nodes SET removed=true WHERE id=$1", "was removed"},
		} {
			_, err := st.DB.Exec(ctx, step.change, waiting)
			must(t, err)
			why, err := sched.Waiting(ctx, []int64{id})
			must(t, err)
			if !strings.Contains(why[id], step.want) {
				t.Fatalf("want %q, got %q", step.want, why[id])
			}
		}
		must(t, st.Cancel(ctx, id))
	})

	t.Run("jobs come in pages, filtered and counted", func(t *testing.T) {
		owner := int64(0)
		must(t, st.DB.QueryRow(ctx, `INSERT INTO accounts (name, key_hash) VALUES ('pager', 'pager') RETURNING id`).Scan(&owner))
		u := store.User{ID: &owner}
		for _, name := range []string{"report-1", "report-2", "report-3", "100%_done"} {
			_, err := st.CreateJob(ctx, store.Job{Name: name, Image: "x", AccountID: &owner, Arch: "amd64", CPU: 1, MemMB: 1, TimeoutS: 60})
			must(t, err)
		}
		list, counts, err := st.Jobs(ctx, u, store.JobFilter{Query: "REPORT", Limit: 2, Offset: 2})
		must(t, err)
		if len(list) != 1 || list[0].Name != "report-1" || counts["pending"] != 3 {
			t.Fatal(list, counts)
		}
		// The search text is not a pattern.
		list, _, err = st.Jobs(ctx, u, store.JobFilter{Query: "%_", State: "pending", Limit: 10})
		must(t, err)
		if len(list) != 1 {
			t.Fatal(list)
		}
		for _, j := range list {
			must(t, st.Cancel(ctx, j.ID))
		}
		all, _, err := st.Jobs(ctx, u, store.JobFilter{State: "pending", Limit: 10})
		must(t, err)
		for _, j := range all {
			must(t, st.Cancel(ctx, j.ID))
		}
	})

	t.Run("a networked job's keys are erased when it ends", func(t *testing.T) {
		id, err := st.CreateJob(ctx, store.Job{Image: "x", Network: true, Env: []string{"API_KEY=secret"}, Arch: "amd64", CPU: 1, MemMB: 1, TimeoutS: 60})
		must(t, err)
		j, err := st.Job(ctx, id)
		must(t, err)
		if len(j.Env) != 1 {
			t.Fatal(j.Env)
		}
		must(t, st.Cancel(ctx, id))
		j, err = st.Job(ctx, id)
		must(t, err)
		if len(j.Env) != 1 || j.Env[0] != store.Erased {
			t.Fatal("kept", j.Env)
		}
	})

	t.Run("a cluster goes only to a machine that offers it", func(t *testing.T) {
		m := node("cluster-host")
		var owner int64
		must(t, st.DB.QueryRow(ctx, `INSERT INTO accounts (name, key_hash) VALUES ('renter', 'renter') RETURNING id`).Scan(&owner))
		_, err := st.DB.Exec(ctx, `UPDATE nodes SET isolated=true, account_id=NULL WHERE id=$1`, m)
		must(t, err)
		id, err := st.CreateJob(ctx, store.Job{Image: "kubernetes", Cluster: true, AccountID: &owner, Target: m, Arch: "amd64", CPU: 1, MemMB: 1, TimeoutS: 3600})
		must(t, err)
		open := scheduler.Scheduler{Store: st, Share: true, Community: true}
		_, err = st.DB.Exec(ctx, `UPDATE jobs SET public=true WHERE id=$1`, id)
		must(t, err)
		if _, err := open.Claim(ctx, m); !errors.Is(err, store.ErrNoJob) {
			t.Fatal("claimed without the owner offering clusters:", err)
		}
		must(t, st.SetClusters(ctx, store.User{}, m, true))
		lease, err := open.Claim(ctx, m)
		must(t, err)
		if !lease.Job.Cluster {
			t.Fatal("not marked as a cluster")
		}
		if err := st.SetKubeconfig(ctx, lease.ID, m+1, []byte("x")); !errors.Is(err, store.ErrLeaseGone) {
			t.Fatal("another machine set the kubeconfig:", err)
		}
		must(t, st.SetKubeconfig(ctx, lease.ID, m, []byte("x")))
		must(t, open.Renew(ctx, lease.ID, m))
		if _, err := st.Kubeconfig(ctx, id); err != nil {
			t.Fatal(err)
		}
		// A job with no account is not a stranger's to read.
		if err := st.Owns(ctx, store.User{ID: &owner}, 1); err != nil && !errors.Is(err, store.ErrNotFound) {
			t.Fatal(err)
		}
		must(t, st.Cancel(ctx, id))
		var left bool
		must(t, st.DB.QueryRow(ctx, `SELECT kubeconfig IS NOT NULL FROM jobs WHERE id=$1`, id).Scan(&left))
		if left {
			t.Fatal("kubeconfig kept after release")
		}
	})

	t.Run("fails after three attempts", func(t *testing.T) {
		n, j := node("c"), job()
		for range 3 {
			l, err := sched.Claim(ctx, n)
			must(t, err)
			must(t, sched.Complete(ctx, l.ID, n, scheduler.Result{}, ""))
		}
		if s := state(j); s.State != "failed" {
			t.Fatal(s.State)
		}
	})

	t.Run("release keeps the attempt, cancel drops the lease", func(t *testing.T) {
		n, j := node("d"), job()
		l, err := sched.Claim(ctx, n)
		must(t, err)
		must(t, sched.Release(ctx, l.ID, n))
		if s := state(j); s.State != "pending" || s.Attempts != 0 {
			t.Fatalf("%+v", s)
		}
		l, err = sched.Claim(ctx, n)
		must(t, err)
		must(t, st.Cancel(ctx, j))
		if err := sched.Renew(ctx, l.ID, n); !errors.Is(err, store.ErrLeaseGone) {
			t.Fatal(err)
		}
	})

	t.Run("GPU jobs go only to GPU nodes", func(t *testing.T) {
		add := func(gpus int, token string) int64 {
			id, err := st.Enroll(ctx, store.Node{Owner: "g", Arch: "riscv64", CPU: 2, MemMB: 1024, DiskMB: 1024, GPUs: gpus}, token)
			must(t, err)
			return id
		}
		plain, gpu := add(0, "plain"), add(1, "gpu")
		_, err := st.CreateJob(ctx, store.Job{Image: "x", CPU: 1, MemMB: 64, DiskMB: 1, TimeoutS: 30, Arch: "riscv64", InputKey: "in-test", GPUs: 1})
		must(t, err)
		if _, err := sched.Claim(ctx, plain); !errors.Is(err, store.ErrNoJob) {
			t.Fatal("node without a GPU got the job:", err)
		}
		l, err := sched.Claim(ctx, gpu)
		must(t, err)
		if l.Job.GPUs != 1 {
			t.Fatal(l.Job.GPUs)
		}
	})

	t.Run("a chosen machine is the only one that gets the job", func(t *testing.T) {
		add := func(token string) int64 {
			id, err := st.Enroll(ctx, store.Node{Owner: "p", Arch: "mips", CPU: 2, MemMB: 1024, DiskMB: 1024}, token)
			must(t, err)
			return id
		}
		other, chosen := add("other"), add("chosen")
		_, err := st.CreateJob(ctx, store.Job{Image: "x", CPU: 1, MemMB: 64, DiskMB: 1, TimeoutS: 30, Arch: "mips", InputKey: "in-test", Target: chosen})
		must(t, err)
		if _, err := sched.Claim(ctx, other); !errors.Is(err, store.ErrNoJob) {
			t.Fatal("wrong machine got the job:", err)
		}
		_, err = sched.Claim(ctx, chosen)
		must(t, err)
	})

	t.Run("accounts are isolated", func(t *testing.T) {
		call := func(key, method, path, body string, out any) int {
			req, _ := http.NewRequest(method, web.URL+path, strings.NewReader(body))
			req.Header.Set("Authorization", "Bearer "+key)
			res, err := http.DefaultClient.Do(req)
			must(t, err)
			defer res.Body.Close()
			if out != nil {
				must(t, json.NewDecoder(res.Body).Decode(out))
			}
			return res.StatusCode
		}
		var ann, bob struct{ Key string }
		call("k", "POST", "/v1/accounts", `{"name":"ann"}`, &ann)
		call("k", "POST", "/v1/accounts", `{"name":"bob"}`, &bob)
		if code := call(ann.Key, "POST", "/v1/accounts", `{"name":"x"}`, nil); code != 403 {
			t.Fatal("user could invite:", code)
		}
		var made struct{ ID int64 }
		call(ann.Key, "POST", "/v1/jobs", `{"image":"sha256:`+strings.Repeat("a", 64)+`","cpu":1,"mem_mb":64,"disk_mb":1,"timeout_s":9,"arch":"amd64"}`, &made)
		for _, path := range []string{"", "/logs"} {
			if code := call(bob.Key, "GET", fmt.Sprintf("/v1/jobs/%d%s", made.ID, path), "", nil); code != 404 {
				t.Fatal("bob read ann's job:", code)
			}
		}
		if code := call(bob.Key, "POST", fmt.Sprintf("/v1/jobs/%d/cancel", made.ID), "", nil); code != 404 {
			t.Fatal("bob cancelled ann's job:", code)
		}
		var jobs []store.JobSummary
		call(bob.Key, "GET", "/v1/jobs", "", &jobs)
		if len(jobs) != 0 {
			t.Fatal("bob lists", jobs)
		}

		// Each enrollment token works once and ties the node to its owner.
		join := func(key string) int64 {
			var tok struct{ Token string }
			call(key, "POST", "/v1/enroll-tokens", "", &tok)
			body := `{"token":"` + tok.Token + `","owner":"pc","arch":"amd64","cpu":2,"mem_mb":1024,"disk_mb":1024}`
			var n struct{ ID int64 }
			if code := call("", "POST", "/v1/nodes/enroll", body, &n); code != 200 {
				t.Fatal("enroll:", code)
			}
			if code := call("", "POST", "/v1/nodes/enroll", body, nil); code != 401 {
				t.Fatal("token reused:", code)
			}
			// Until its company approves it, it gets no work, and nobody else can do that.
			if _, err := sched.Claim(ctx, n.ID); !errors.Is(err, store.ErrNoJob) {
				t.Fatal("a machine nobody approved got a job:", err)
			}
			path := fmt.Sprintf("/v1/nodes/%d/approve", n.ID)
			for _, other := range []string{bob.Key, ann.Key} {
				if other != key && call(other, "POST", path, "", nil) != 404 {
					t.Fatal("somebody else approved the machine")
				}
			}
			if code := call(key, "POST", path, "", nil); code != 200 {
				t.Fatal("approve:", code)
			}
			return n.ID
		}
		bobNode, annNode := join(bob.Key), join(ann.Key)
		if _, err := sched.Claim(ctx, bobNode); !errors.Is(err, store.ErrNoJob) {
			t.Fatal("bob's machine got ann's job:", err)
		}
		l, err := sched.Claim(ctx, annNode)
		must(t, err)
		if l.Job.ID != made.ID {
			t.Fatal("wrong job", l.Job.ID)
		}
	})

	t.Run("split, check and own storage", func(t *testing.T) { features(t, st, blobs, sched) })
	t.Run("job group", func(t *testing.T) { jobGroup(t, st, blobs, sched) })
	t.Run("day to day", func(t *testing.T) { operations(t, st, blobs, sched) })
	t.Run("model endpoint", func(t *testing.T) { endpoints(t, st, blobs, sched) })
	t.Run("rented cluster", func(t *testing.T) { clusters(t, st, blobs, sched) })
	t.Run("always on", func(t *testing.T) { alwaysOn(t, st, blobs, sched) })
	t.Run("pod with ssh", func(t *testing.T) { pods(t, st, blobs, sched) })
	t.Run("web app", func(t *testing.T) { webApps(t, st, blobs, sched) })
	t.Run("confidential", func(t *testing.T) { confidentialJobs(t, st, blobs, sched) })
	t.Run("companies", func(t *testing.T) { companies(t, st, blobs, sched) })
}

func TestSchedule(t *testing.T) {
	if !agent.InSchedule("22-7", 23) || agent.InSchedule("22-7", 12) || agent.InSchedule("junk", 1) {
		t.Fatal("schedule")
	}
}

func TestBilling(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	pg := embedded.NewDatabase(embedded.DefaultConfig().Port(54391).RuntimePath(filepath.Join(dir, "pg")))
	must(t, pg.Start())
	defer func() { must(t, pg.Stop()) }()
	st, err := store.Open(ctx, "postgres://postgres:postgres@localhost:54391/postgres", time.Minute)
	must(t, err)
	defer st.DB.Close()
	st.Pricing = &store.Pricing{FeePercent: 20}
	sched := scheduler.Scheduler{Store: st, Share: true, Community: true}

	buyer, err := st.SSOAccount(ctx, "company:acme", "acme")
	must(t, err)
	seller, err := st.SSOAccount(ctx, "user:peter", "peter")
	must(t, err)
	must(t, st.CreateEnrollToken(ctx, store.User{ID: &seller}, "enroll", 1, "", ""))
	node, err := st.Redeem(ctx, "enroll", store.Node{Owner: "p", Arch: "amd64", CPU: 2, MemMB: 1024, DiskMB: 1024, Isolated: true}, "node")
	must(t, err)

	// A machine shows who added it by name, not by the email they sign in with.
	adder := store.User{ID: &seller, Name: "sam@example.com", FullName: "Sam Example"}
	addedBy := func(want string) {
		list, err := st.Nodes(ctx, adder)
		must(t, err)
		for _, n := range list {
			if n.AddedBy == want {
				return
			}
		}
		t.Fatalf("no machine added by %q: %+v", want, list)
	}
	must(t, st.CreateEnrollToken(ctx, store.User{ID: &seller, Name: adder.Name}, "older", 1, "", ""))
	_, err = st.Redeem(ctx, "older", store.Node{Owner: "old", Arch: "amd64", CPU: 1, MemMB: 64, DiskMB: 64}, "node-older")
	must(t, err)
	addedBy("sam@example.com")
	must(t, st.NameAdder(ctx, adder))
	addedBy("Sam Example")
	// Later tests count on one machine only.
	_, err = st.DB.Exec(ctx, `DELETE FROM nodes WHERE owner='old' AND account_id=$1`, seller)
	must(t, err)

	// 3_600_000 an hour is 1000 millionths a second.
	must(t, st.SetPrice(ctx, store.User{ID: &seller}, node, 3_600_000))
	must(t, st.SetPrivate(ctx, store.User{ID: &seller}, node, false))
	job := store.Job{Image: "x", CPU: 1, MemMB: 64, DiskMB: 1, TimeoutS: 100, Arch: "amd64", InputKey: "in", AccountID: &buyer, MaxPrice: 3_600_000}
	create := func() (int64, error) { return st.CreateJob(ctx, job) }
	if _, err := create(); !errors.Is(err, store.ErrFunds) {
		t.Fatalf("no credit: %v", err)
	}
	const limit = 120_000 // the most one job can cost: 100 seconds are two started minutes
	must(t, st.Credit(ctx, buyer, limit))
	_, err = create()
	must(t, err)
	if _, err := create(); !errors.Is(err, store.ErrFunds) {
		t.Fatalf("credit already reserved: %v", err)
	}

	// Without a partnership, another owner's machine gets nothing.
	if _, err := sched.Claim(ctx, node); !errors.Is(err, store.ErrNoJob) {
		t.Fatalf("machine without a partnership got a job: %v", err)
	}
	// An accepted request, as the marketplace records it.
	share := func() {
		_, err := st.DB.Exec(ctx, `INSERT INTO partners (owner, company, accepted) SELECT account_id, 'acme', true FROM nodes WHERE id=$1`, node)
		must(t, err)
	}
	share()
	l, err := sched.Claim(ctx, node)
	must(t, err)
	time.Sleep(1100 * time.Millisecond)
	// The agent claims far more time than passed.
	must(t, sched.Complete(ctx, l.ID, node, scheduler.Result{Success: true, Seconds: 90}, "out"))
	if err := sched.Complete(ctx, l.ID, node, scheduler.Result{Success: true, Seconds: 90}, "out"); !errors.Is(err, store.ErrLeaseGone) {
		t.Fatalf("second completion: %v", err)
	}
	_, err = st.DB.Exec(ctx, `UPDATE jobs SET name='forecast' WHERE account_id=$1`, buyer)
	must(t, err)
	b, err := st.Billing(ctx, store.User{ID: &buyer}, 100, 0)
	must(t, err)
	p, err := st.Billing(ctx, store.User{ID: &seller}, 100, 0)
	must(t, err)
	all, err := st.Billing(ctx, store.User{}, 100, 0)
	must(t, err)
	cost := b.Spent
	if cost != 60_000 || b.Balance != limit-cost || b.Reserved != 0 {
		t.Fatalf("buyer %+v", b)
	}
	if p.Earned != cost-cost*20/100 || p.Balance != p.Earned || all.Balance != cost-p.Earned {
		t.Fatalf("cost=%d seller=%d fee=%d", cost, p.Earned, all.Balance)
	}

	// Only the company that paid sees what its job was called.
	for _, e := range b.Entries {
		if (e.Kind == "charge") != (e.JobName == "forecast") {
			t.Fatalf("buyer's entry %+v", e)
		}
	}
	for _, e := range append(p.Entries, all.Entries...) {
		if e.JobName != "" {
			t.Fatalf("a job's name was shown to others: %+v", e)
		}
	}

	if b.MonthSpent != cost || len(b.ByJob) != 1 || b.ByJob[0].Amount != cost || len(p.ByJob) != 0 || all.ByJob != nil {
		t.Fatalf("this month: buyer %+v seller %+v operator %+v", b, p, all)
	}

	days, err := st.Stats(ctx, store.User{ID: &buyer}, "UTC")
	must(t, err)
	mine, err := st.Stats(ctx, store.User{ID: &seller}, "UTC")
	must(t, err)
	today, theirs := days[len(days)-1], mine[len(mine)-1]
	if len(days) != 14 || today.Succeeded != 1 || today.Spent != cost || today.Earned != 0 || today.Busy != 0 ||
		theirs.Succeeded != 0 || theirs.Spent != 0 || theirs.Earned != p.Earned || theirs.Busy < 1 {
		t.Fatalf("buyer %+v seller %+v", today, theirs)
	}

	must(t, st.Heartbeat(ctx, node, false, nil, 0))
	offered, err := st.Offers(ctx, store.User{ID: &buyer})
	must(t, err)
	own, err := st.Offers(ctx, store.User{ID: &seller})
	must(t, err)
	if len(offered) != 1 || offered[0].CPU != 2 || len(own) != 0 {
		t.Fatalf("offers: buyer %v seller %v", offered, own)
	}

	// The operator may stop a machine, but not set its terms or who may use it.
	for what, err := range map[string]error{
		"price":   st.SetPrice(ctx, store.User{}, node, 1),
		"privacy": st.SetPrivate(ctx, store.User{}, node, true),
		"partner": st.RemovePartner(ctx, store.User{}, node, "acme"),
	} {
		if !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("the operator changed a company's %s: %v", what, err)
		}
	}
	must(t, st.BlockNode(ctx, node, "misbehaving"))
	if list, err := st.Offers(ctx, store.User{ID: &buyer}); err != nil || len(list) != 0 {
		t.Fatalf("a blocked machine is offered: %v %v", list, err)
	}
	if _, err := sched.Claim(ctx, node); !errors.Is(err, store.ErrNoJob) {
		t.Fatalf("a blocked machine took a job: %v", err)
	}
	must(t, st.BlockNode(ctx, node, ""))

	// Only the owner can make the machine private, and then others cannot use it.
	if err := st.SetPrivate(ctx, store.User{ID: &buyer}, node, true); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("someone else changed the machine: %v", err)
	}
	must(t, st.SetPrivate(ctx, store.User{ID: &seller}, node, true))
	hidden, err := st.Offers(ctx, store.User{ID: &buyer})
	must(t, err)
	must(t, st.Credit(ctx, buyer, 100_000)) // every job holds at least one minute
	job.TimeoutS = 10
	waiting, err := create()
	must(t, err)
	if _, err := sched.Claim(ctx, node); len(hidden) != 0 || !errors.Is(err, store.ErrNoJob) {
		t.Fatalf("private machine was used: %v %v", hidden, err)
	}
	must(t, st.Cancel(ctx, waiting))
	must(t, st.SetPrivate(ctx, store.User{ID: &seller}, node, false))

	// The owner ends the partnership; with community on, public data still goes.
	must(t, st.RemovePartner(ctx, store.User{ID: &seller}, node, "acme"))
	job.Public, job.TimeoutS = true, 10
	open, err := create()
	must(t, err)
	got, err := sched.Claim(ctx, node)
	must(t, err)
	if got.Job.ID != open {
		t.Fatalf("claimed job %d, want %d", got.Job.ID, open)
	}
	must(t, st.Cancel(ctx, open))
	// With community off, public data needs a partnership too.
	closed, err := create()
	must(t, err)
	off := scheduler.Scheduler{Store: st, Share: true}
	if _, err := off.Claim(ctx, node); !errors.Is(err, store.ErrNoJob) {
		t.Fatalf("community is off: %v", err)
	}
	must(t, st.Cancel(ctx, closed))

	// A machine without a price takes no one else's job.
	share()
	job.Public = false
	unpriced, err := create()
	must(t, err)
	must(t, st.SetPrice(ctx, store.User{ID: &seller}, node, 0))
	must(t, st.Heartbeat(ctx, node, false, nil, 0))
	if list, err := st.Offers(ctx, store.User{ID: &buyer}); err != nil || len(list) != 0 {
		t.Fatalf("an unpriced machine is offered: %v %v", list, err)
	}
	if _, err := sched.Claim(ctx, node); !errors.Is(err, store.ErrNoJob) {
		t.Fatalf("an unpriced machine took a job: %v", err)
	}
	why, err := sched.Waiting(ctx, []int64{unpriced})
	must(t, err)
	if !strings.Contains(why[unpriced], "no price") {
		t.Fatal(why)
	}
	job.Target = node
	if _, err := create(); !errors.Is(err, store.ErrNoPrice) {
		t.Fatalf("deployed to an unpriced machine: %v", err)
	}
	job.Target = 0
	must(t, st.Cancel(ctx, unpriced))
	must(t, st.RemovePartner(ctx, store.User{ID: &seller}, node, "acme"))

	// A provider's own price applies to later jobs, up to the customer's maximum.
	must(t, st.Credit(ctx, buyer, 1_000_000))
	b, err = st.Billing(ctx, store.User{ID: &buyer}, 100, 0)
	must(t, err)
	share()
	if err := st.SetPrice(ctx, store.User{ID: &buyer}, node, 1); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("someone else set the price: %v", err)
	}
	must(t, st.SetPrice(ctx, store.User{ID: &seller}, node, 7_200_000))
	job.Public, job.TimeoutS, job.MaxPrice = false, 10, 3_600_000
	cheap, err := create()
	must(t, err)
	if _, err := off.Claim(ctx, node); !errors.Is(err, store.ErrNoJob) {
		t.Fatalf("a job ran above its highest price: %v", err)
	}
	must(t, st.Cancel(ctx, cheap))
	job.Target = node
	if _, err := create(); !errors.Is(err, store.ErrPrice) {
		t.Fatalf("too expensive: %v", err)
	}
	job.Target, job.MaxPrice = 0, 0
	_, err = create()
	must(t, err)
	l, err = off.Claim(ctx, node)
	must(t, err)
	// Raising the price afterwards does not change what this job pays.
	must(t, st.SetPrice(ctx, store.User{ID: &seller}, node, 36_000_000))
	must(t, off.Complete(ctx, l.ID, node, scheduler.Result{Success: true, Seconds: 1}, "out"))
	paid, err := st.Billing(ctx, store.User{ID: &buyer}, 100, 0)
	must(t, err)
	if b.Balance-paid.Balance != 120_000 {
		t.Fatalf("charged %d, want one minute at 7.20 an hour", b.Balance-paid.Balance)
	}
	b = paid
	must(t, st.SetPrice(ctx, store.User{ID: &seller}, node, 3_600_000))
	job.Public = true

	// A failed attempt is free.
	job.TimeoutS = 10
	_, err = create()
	must(t, err)
	l, err = sched.Claim(ctx, node)
	must(t, err)
	must(t, sched.Complete(ctx, l.ID, node, scheduler.Result{Seconds: 5}, "out"))
	after, err := st.Billing(ctx, store.User{ID: &buyer}, 100, 0)
	must(t, err)
	if after.Balance != b.Balance {
		t.Fatalf("failed attempt was charged: %d", b.Balance-after.Balance)
	}

	// One whose program ran and then failed is paid for, once: it is not tried again.
	l, err = sched.Claim(ctx, node)
	must(t, err)
	_, err = st.DB.Exec(ctx, `UPDATE leases SET started_at = now() - interval '8 seconds' WHERE id=$1`, l.ID)
	must(t, err)
	must(t, sched.Complete(ctx, l.ID, node, scheduler.Result{Ran: true, Seconds: 8}, "out"))
	paid, err = st.Billing(ctx, store.User{ID: &buyer}, 100, 0)
	must(t, err)
	if after.Balance-paid.Balance != 60_000 { // the shortest time billed is a minute
		t.Fatalf("a failed run cost %d", after.Balance-paid.Balance)
	}
	failedJob, err := st.Job(ctx, l.Job.ID)
	must(t, err)
	if failedJob.State != "failed" || failedJob.OutputKey != "" {
		t.Fatalf("after its program failed: %+v", failedJob)
	}
	forget(t, st, &buyer, l.Job.ID)
}

func TestMarketplace(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	pg := embedded.NewDatabase(embedded.DefaultConfig().Port(54392).RuntimePath(filepath.Join(dir, "pg")))
	must(t, pg.Start())
	defer func() { must(t, pg.Stop()) }()
	st, err := store.Open(ctx, "postgres://postgres:postgres@localhost:54392/postgres", time.Minute)
	must(t, err)
	defer st.DB.Close()
	sched := scheduler.Scheduler{Store: st, Share: true}

	a, err := st.SSOAccount(ctx, "company:a", "a")
	must(t, err)
	b, err := st.SSOAccount(ctx, "company:b", "b")
	must(t, err)
	must(t, st.CreateEnrollToken(ctx, store.User{ID: &b}, "enroll", 1, "", ""))
	node, err := st.Redeem(ctx, "enroll", store.Node{Owner: "b", Arch: "amd64", CPU: 4, MemMB: 2048, DiskMB: 1024, Isolated: true}, "node")
	must(t, err)
	must(t, st.Heartbeat(ctx, node, false, nil, 0))
	buyer := store.User{ID: &a, Account: "a", Company: true}
	// A company's new machine works as soon as it connects.
	must(t, st.SetListing(ctx, b, "new", true, nil))
	must(t, st.Approve(ctx, b, true))
	_, err = st.CreateJob(ctx, store.Job{Image: "x", CPU: 1, MemMB: 64, DiskMB: 1, TimeoutS: 30, Arch: "amd64", InputKey: "in", AccountID: &b})
	must(t, err)
	own, err := sched.Claim(ctx, node)
	must(t, err)
	must(t, sched.Complete(ctx, own.ID, node, scheduler.Result{Success: true}, "out"))
	seen := func() []store.Company {
		m, err := st.Market(ctx, buyer)
		must(t, err)
		return m.Companies
	}

	must(t, st.SetListing(ctx, b, "spare servers", true, nil))
	if err := st.RequestPartner(ctx, b, "a", "buyer", 0); !errors.Is(err, store.ErrNotFound) || len(seen()) != 0 {
		t.Fatalf("unapproved company was reachable: %v %v", err, seen())
	}
	must(t, st.Approve(ctx, b, true))
	// A new logo is seen by its company and the operator only, until it is approved.
	must(t, st.SetLogo(ctx, b, []byte("picture")))
	operator := store.User{Name: "admin"}
	mine, err := st.Market(ctx, store.User{ID: &b, Account: "b", Company: true})
	must(t, err)
	if _, err := st.Logo(ctx, buyer, mine.LogoNew); !errors.Is(err, store.ErrNotFound) || mine.LogoNew == "" || seen()[0].Logo != "" {
		t.Fatalf("an unapproved logo was shown: %v %+v", err, mine)
	}
	if m, err := st.Market(ctx, operator); err != nil || len(m.Logos) != 1 || m.Logos[0].Logo != mine.LogoNew {
		t.Fatalf("the operator does not see the new logo: %+v %v", m.Logos, err)
	}
	if err := st.ApproveLogo(ctx, b, strings.Repeat("0", 64), true); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("approved a picture nobody looked at", err)
	}
	must(t, st.ApproveLogo(ctx, b, mine.LogoNew, true))
	if data, err := st.Logo(ctx, buyer, seen()[0].Logo); err != nil || string(data) != "picture" {
		t.Fatal("approved logo", err)
	}
	must(t, st.SetLogo(ctx, b, nil))
	if seen()[0].Logo != "" {
		t.Fatal("the logo is still shown")
	}
	if c := seen(); len(c) != 1 || c[0].CPU != 4 || c[0].Online != 1 || c[0].Status != "" {
		t.Fatalf("listing: %+v", c)
	}
	_, err = st.CreateJob(ctx, store.Job{Image: "x", CPU: 1, MemMB: 64, DiskMB: 1, TimeoutS: 30, Arch: "amd64", InputKey: "in", AccountID: &a})
	must(t, err)
	must(t, st.RequestPartner(ctx, b, "a", "buyer", 0))
	if _, err := sched.Claim(ctx, node); !errors.Is(err, store.ErrNoJob) || seen()[0].Status != "requested" {
		t.Fatalf("a request alone shared the machine: %v", err)
	}
	must(t, st.AcceptPartner(ctx, b, "a", "owner"))
	_, err = sched.Claim(ctx, node)
	must(t, err)
	// Changing the description hides the company until it is approved again.
	must(t, st.SetListing(ctx, b, "something else", true, nil))
	must(t, st.EndPartner(ctx, b, "a", false))
	if len(seen()) != 0 {
		t.Fatalf("still listed: %+v", seen())
	}
	// A gVisor machine takes a partner's job only when that job allows Standard.
	must(t, st.Approve(ctx, b, true))
	must(t, st.RequestPartner(ctx, b, "a", "buyer", 0))
	must(t, st.AcceptPartner(ctx, b, "a", "owner"))
	must(t, st.CreateEnrollToken(ctx, store.User{ID: &b}, "enroll2", 1, "", ""))
	soft, err := st.Redeem(ctx, "enroll2", store.Node{Owner: "b2", Arch: "arm64", CPU: 2, MemMB: 1024, DiskMB: 1024, Sandboxed: true}, "node2")
	must(t, err)
	must(t, st.Heartbeat(ctx, soft, false, nil, 0))
	job := store.Job{Image: "x", CPU: 1, MemMB: 64, DiskMB: 1, TimeoutS: 30, Arch: "arm64", InputKey: "in", AccountID: &a}
	_, err = st.CreateJob(ctx, job)
	must(t, err)
	if _, err := sched.Claim(ctx, soft); !errors.Is(err, store.ErrNoJob) {
		t.Fatalf("a job that requires a VM ran under gVisor: %v", err)
	}
	job.AllowStandard = true
	allowed, err := st.CreateJob(ctx, job)
	must(t, err)
	if l, err := sched.Claim(ctx, soft); err != nil || l.Job.ID != allowed {
		t.Fatalf("Standard job: %v %d", err, l.Job.ID)
	}
	if o, err := st.Offers(ctx, buyer); err != nil || len(o) != 2 || o[0].Standard || !o[1].Standard || o[1].ID != soft || o[1].Company != "b" {
		t.Fatalf("offers: %v %+v", err, o)
	}
	// A microVM machine takes batch jobs only, even its owner's.
	must(t, st.CreateEnrollToken(ctx, store.User{ID: &b}, "enroll3", 1, "", ""))
	micro, err := st.Redeem(ctx, "enroll3", store.Node{Owner: "b3", Arch: "mips", CPU: 2, MemMB: 1024, DiskMB: 1024, Isolated: true, BatchOnly: true}, "node3")
	must(t, err)
	must(t, st.Heartbeat(ctx, micro, false, nil, 0))
	plain := store.Job{Image: "x", CPU: 1, MemMB: 64, DiskMB: 1, TimeoutS: 30, Arch: "mips", InputKey: "in", AccountID: &b}
	online := plain
	online.Network = true
	refused, err := st.CreateJob(ctx, online)
	must(t, err)
	if _, err := sched.Claim(ctx, micro); !errors.Is(err, store.ErrNoJob) {
		t.Fatalf("a microVM machine took a job that needs a network: %v", err)
	}
	batch, err := st.CreateJob(ctx, plain)
	must(t, err)
	if l, err := sched.Claim(ctx, micro); err != nil || l.Job.ID != batch || l.Job.ID == refused {
		t.Fatalf("microVM batch job: %v %d", err, l.Job.ID)
	}
	// A job with network access never runs on a partner's machine.
	net := job
	net.Network, net.AllowStandard = true, true
	builds, err := st.CreateJob(ctx, net)
	must(t, err)
	if _, err := sched.Claim(ctx, soft); !errors.Is(err, store.ErrNoJob) {
		t.Fatalf("network job ran on a partner: %v", err)
	}
	must(t, st.Cancel(ctx, builds))
	// A removed machine is cut off.
	admin := store.User{ID: &b, Company: true, CompanyAdmin: true}
	must(t, st.RemoveNode(ctx, admin, node, 0))
	must(t, sched.Expire(ctx))
	if _, err := st.NodeByToken(ctx, "node"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("removed machine can still sign in: %v", err)
	}
}

// endless is a job that runs until it is killed.
type endless struct{ started, stopped chan struct{} }

func (e endless) Run(ctx context.Context, _ runtime.Spec) (string, error) {
	close(e.started)
	<-ctx.Done()
	close(e.stopped)
	return "", ctx.Err()
}
func (endless) Stop(context.Context, string) error { return nil }
func (endless) Stats(context.Context, string) (runtime.Stats, error) {
	return runtime.Stats{}, nil
}

// Agreements limit when and where a partner's job may start.
func TestTerms(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	pg := embedded.NewDatabase(embedded.DefaultConfig().Port(54396).RuntimePath(filepath.Join(dir, "pg")))
	must(t, pg.Start())
	defer func() { must(t, pg.Stop()) }()
	st, err := store.Open(ctx, "postgres://postgres:postgres@localhost:54396/postgres", time.Minute)
	must(t, err)
	defer st.DB.Close()

	// The rules themselves, at Wednesday 2026-01-07 23:00 UTC.
	for terms, want := range map[string]bool{
		`{}`: true, `{"from":22,"to":6}`: true, `{"from":8,"to":18}`: false, `{"from":23,"to":24}`: true,
		`{"days":[3]}`: true, `{"days":[0,6]}`: false, `{"days":null,"countries":null}`: true,
		`{"max_minutes":1}`: true, `{"max_price":5}`: false, `{"max_price":10}`: true,
		`{"countries":["DE"]}`: true, `{"countries":["NL"]}`: false, `{"vm_only":true}`: false,
	} {
		var breach string
		must(t, st.DB.QueryRow(ctx, `SELECT terms_breach($1::jsonb, '2026-01-07T23:00:00Z', 60, 10, 'DE', false)`, terms).Scan(&breach))
		if (breach == "") != want {
			t.Errorf("%s: %q", terms, breach)
		}
	}

	// Every reason is named, not only the first.
	var all string
	must(t, st.DB.QueryRow(ctx, `SELECT terms_breach('{"vm_only":true,"countries":["DE","NL"],"days":[0,6],"max_price":5,"max_minutes":1,"from":8,"to":18}', '2026-01-07T23:00:00Z', 61, 10, 'IE', false)`).Scan(&all))
	for _, part := range []string{"virtual machine isolation", "only machines in DE, NL, and this one is in IE", "€0.00", "up to 1 min", "Sunday, Saturday", "from 8:00 to 18:00"} {
		if !strings.Contains(all, part) {
			t.Errorf("%q is missing in %q", part, all)
		}
	}

	sched := scheduler.Scheduler{Store: st, Share: true}
	a, err := st.SSOAccount(ctx, "company:a", "a")
	must(t, err)
	b, err := st.SSOAccount(ctx, "company:b", "b")
	must(t, err)
	must(t, st.CreateEnrollToken(ctx, store.User{ID: &b}, "enroll", 1, "", ""))
	node, err := st.Redeem(ctx, "enroll", store.Node{Owner: "b", Arch: "amd64", CPU: 4, MemMB: 2048, DiskMB: 1024, Isolated: true}, "node")
	must(t, err)
	must(t, st.Heartbeat(ctx, node, false, nil, 0))
	must(t, st.SetListing(ctx, b, "spare servers", true, nil))
	must(t, st.SetTerms(ctx, b, store.Terms{MaxMinutes: 1}))
	must(t, st.Approve(ctx, b, true))

	// A request must accept the terms as they are now.
	if err := st.RequestPartner(ctx, b, "a", "buyer", 0); !errors.Is(err, store.ErrTermsChanged) {
		t.Fatalf("old terms were accepted: %v", err)
	}
	must(t, st.RequestPartner(ctx, b, "a", "buyer", 1))
	must(t, st.AcceptPartner(ctx, b, "a", "owner"))
	// Later terms do not change the agreement already made.
	must(t, st.SetTerms(ctx, b, store.Terms{VMOnly: true, MaxMinutes: 60}))
	m, err := st.Market(ctx, store.User{ID: &a, Account: "a", Company: true})
	must(t, err)
	if c := m.Companies[0]; c.Version != 2 || c.Terms.MaxMinutes != 60 || c.Agreement == nil || c.Agreement.MaxMinutes != 1 || c.AcceptedAt == nil {
		t.Fatalf("agreement: %+v %+v", c, c.Agreement)
	}
	job := store.Job{Image: "x", CPU: 1, MemMB: 64, DiskMB: 1, TimeoutS: 61, Arch: "amd64", InputKey: "in", AccountID: &a}
	long, err := st.CreateJob(ctx, job)
	must(t, err)
	if _, err := sched.Claim(ctx, node); !errors.Is(err, store.ErrNoJob) {
		t.Fatalf("a job outside the agreement started: %v", err)
	}
	why, err := sched.Waiting(ctx, []int64{long})
	must(t, err)
	if !strings.Contains(why[long], "time limit of up to 1 min") {
		t.Fatalf("reason: %q", why[long])
	}
	job.TimeoutS = 60
	short, err := st.CreateJob(ctx, job)
	must(t, err)
	if l, err := sched.Claim(ctx, node); err != nil || l.Job.ID != short {
		t.Fatalf("a job within the agreement: %v %d", err, l.Job.ID)
	}

	// The partner moves to the later terms without ending the partnership. It
	// accepts exactly what it read, and the provider is told once.
	company := func() store.Company {
		m, err := st.Market(ctx, store.User{ID: &a, Account: "a", Company: true})
		must(t, err)
		return m.Companies[0]
	}
	if !company().NewTerms {
		t.Fatal("the new terms are not offered")
	}
	if err := st.RequestPartner(ctx, b, "a", "buyer", 1); !errors.Is(err, store.ErrTermsChanged) || company().Agreement.MaxMinutes != 1 {
		t.Fatalf("an old version changed the agreement: %v", err)
	}
	was := company()
	for range 2 {
		must(t, st.RequestPartner(ctx, b, "a", "buyer", 2))
	}
	if c := company(); c.Status != "partner" || c.NewTerms || c.Agreement.MaxMinutes != 60 || !c.Agreement.VMOnly || !c.AcceptedAt.Equal(*was.AcceptedAt) || !c.AgreedAt.After(*was.AgreedAt) {
		t.Fatalf("after the new terms: %+v %+v", c, c.Agreement)
	}
	told, _, err := st.Alerts(ctx, store.User{ID: &b})
	must(t, err)
	if len(told) != 1 || !strings.Contains(told[0].Title, "accepted your new conditions") {
		t.Fatalf("the provider was told: %+v", told)
	}
	// While the offer is hidden, nothing new can be accepted.
	must(t, st.SetTerms(ctx, b, store.Terms{MaxMinutes: 5}))
	must(t, st.SetListing(ctx, b, "spare servers", false, nil))
	if err := st.RequestPartner(ctx, b, "a", "buyer", 3); !errors.Is(err, store.ErrNotFound) || company().NewTerms || company().Agreement.MaxMinutes != 60 {
		t.Fatalf("terms of a hidden offer: %v %+v", err, company().Agreement)
	}

	// Graphics cards are counted by kind, and a machine that is not shared counts for nothing.
	_, err = st.DB.Exec(ctx, `UPDATE nodes SET gpus=2, gpu_model='Card', gpu_mem_mb=16384, country='DE' WHERE id=$1`, node)
	must(t, err)
	m, err = st.Market(ctx, store.User{ID: &a, Account: "a", Company: true})
	must(t, err)
	if c := m.Companies[0]; len(c.Cards) != 1 || c.Cards[0] != (store.Card{Model: "Card", MemMB: 16384, Count: 2}) || !slices.Equal(c.Countries, []string{"DE"}) {
		t.Fatalf("cards: %+v %v", c.Cards, c.Countries)
	}
	_, err = st.DB.Exec(ctx, `UPDATE nodes SET private=true WHERE id=$1`, node)
	must(t, err)
	m, err = st.Market(ctx, store.User{ID: &a, Account: "a", Company: true})
	must(t, err)
	if c := m.Companies[0]; len(c.Cards) != 0 || len(c.Countries) != 0 {
		t.Fatalf("a private machine shows: %+v %v", c.Cards, c.Countries)
	}
	_, err = st.DB.Exec(ctx, `UPDATE nodes SET private=false, gpus=0 WHERE id=$1`, node)
	must(t, err)

	// Each side sees what the other states about itself.
	_, err = st.DB.Exec(ctx, `UPDATE accounts SET profile=CASE id WHEN $1 THEN '{"legal_name":"A GmbH"}' ELSE '{"website":"https://b.example"}'::jsonb END WHERE id IN ($1,$2)`, a, b)
	must(t, err)
	m, err = st.Market(ctx, store.User{ID: &a, Account: "a", Company: true})
	must(t, err)
	if m.Profile.LegalName != "A GmbH" || m.Companies[0].Profile.Website != "https://b.example" {
		t.Fatalf("profiles as the customer: %+v", m)
	}
	m, err = st.Market(ctx, store.User{ID: &b, Account: "b", Company: true})
	must(t, err)
	if len(m.Incoming) != 1 || m.Incoming[0].Profile.LegalName != "A GmbH" {
		t.Fatalf("profiles as the provider: %+v", m.Incoming)
	}

	// Variables, links and logs are not readable in the database, and variables go with the job.
	secretJob := job
	secretJob.Env, secretJob.InputURL = []string{"TOKEN=hunter2"}, "https://files.example/in?sig=abc"
	stored := func(id int64) (row string) {
		must(t, st.DB.QueryRow(ctx, `SELECT array_to_string(env, ' ') || ' ' || input_url || ' ' || logs FROM jobs WHERE id=$1`, id).Scan(&row))
		return row
	}
	// One job stored before there was a key, one after.
	before, err := st.CreateJob(ctx, secretJob)
	must(t, err)
	st.Secret = []byte("0123456789abcdef0123456789abcdef")
	must(t, st.SealStored(ctx))
	must(t, st.SealStored(ctx))
	after, err := st.CreateJob(ctx, secretJob)
	must(t, err)
	for _, id := range []int64{before, after} {
		if row := stored(id); strings.Contains(row, "hunter2") || strings.Contains(row, "sig=abc") {
			t.Fatal("stored in clear text: ", row)
		}
		read, err := st.Job(ctx, id)
		must(t, err)
		if len(read.Env) != 1 || read.Env[0] != "TOKEN=hunter2" || read.InputURL != secretJob.InputURL {
			t.Fatalf("read back: %v %q", read.Env, read.InputURL)
		}
		must(t, st.Cancel(ctx, id))
		if read, err = st.Job(ctx, id); err != nil || read.Env[0] != store.Erased || read.InputURL != store.Erased {
			t.Fatalf("after it ended: %v %v %q", err, read.Env, read.InputURL)
		}
	}
}

// Old jobs lose their details, but not their charges. Access keys end.
func forget(t *testing.T, st *store.Store, account *int64, job int64) {
	ctx := context.Background()
	u := store.User{ID: account, Name: "a", Consumer: true}
	money := func() int64 {
		b, err := st.Billing(ctx, store.User{ID: account}, 10, 0)
		must(t, err)
		return b.Balance
	}
	before := money()
	_, err := st.DB.Exec(ctx, `UPDATE jobs SET name='secret plan', logs='secret', output_key='out-old', input_key='in-old' WHERE id=$1`, job)
	must(t, err)
	must(t, st.Audit(ctx, account, "a", "recent"))
	files, err := st.Forget(ctx, 30)
	must(t, err)
	if j, _ := st.Job(ctx, job); len(files) != 0 || j.Name != "secret plan" {
		t.Fatal("a recent job was forgotten: ", files)
	}
	_, err = st.DB.Exec(ctx, `UPDATE jobs SET created_at = now() - interval '40 days' WHERE id=$1`, job)
	must(t, err)
	if files, err = st.Forget(ctx, 30); err != nil || len(files) != 0 {
		t.Fatal("it ended today: ", files, err)
	}
	_, err = st.DB.Exec(ctx, `UPDATE leases SET ended_at = now() - interval '39 days' WHERE job_id=$1`, job)
	must(t, err)
	// Another job still needs the same input.
	_, err = st.DB.Exec(ctx, `UPDATE jobs SET input_key='in-old' WHERE id=(SELECT max(id) FROM jobs WHERE id<>$1)`, job)
	must(t, err)
	files, err = st.Forget(ctx, 30)
	must(t, err)
	j, err := st.Job(ctx, job)
	must(t, err)
	if len(files) != 1 || files[0] != "out-old" || j.Name != "" || j.Logs != "" || j.State != "failed" {
		t.Fatalf("not forgotten: %v %+v", files, j)
	}
	// A job without any input names no file.
	_, err = st.DB.Exec(ctx, `UPDATE jobs SET forgotten=false, input_key='' WHERE id=$1`, job)
	must(t, err)
	if files, err = st.Forget(ctx, 30); err != nil || len(files) != 0 {
		t.Fatalf("a file without a name: %q %v", files, err)
	}
	if list, err := st.Activity(ctx, account); err != nil || len(list) == 0 {
		t.Fatal("recent activity was deleted: ", err)
	}
	if money() != before {
		t.Fatal("forgetting a job changed the balance")
	}

	must(t, st.CreateAccessKey(ctx, u, "short", "viewer", "short-hash", 1))
	_, err = st.UserByAccessKey(ctx, "short-hash")
	must(t, err)
	_, err = st.DB.Exec(ctx, `UPDATE access_keys SET expires_at = now() - interval '1 second' WHERE key_hash='short-hash'`)
	must(t, err)
	if _, err := st.UserByAccessKey(ctx, "short-hash"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("an ended key works: ", err)
	}
}
