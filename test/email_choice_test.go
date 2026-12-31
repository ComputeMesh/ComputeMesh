package test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"computemesh/internal/api"
	"computemesh/internal/scheduler"
	"computemesh/internal/store"

	embedded "github.com/fergusstrange/embedded-postgres"
)

// Each person chooses the emails they get, one kind at a time.
func TestEmailChoices(t *testing.T) {
	ctx := context.Background()
	pg := embedded.NewDatabase(embedded.DefaultConfig().Port(54432).RuntimePath(filepath.Join(t.TempDir(), "pg")))
	must(t, pg.Start())
	defer func() { must(t, pg.Stop()) }()
	st, err := store.Open(ctx, "postgres://postgres:postgres@localhost:54432/postgres", time.Minute)
	must(t, err)
	defer st.DB.Close()
	st.Secret = make([]byte, 32)
	idp := newIssuer(t)
	person := func(name string, roles ...string) string {
		claims := idp.claims(name, "host", roles...)
		claims["email"], claims["email_verified"] = name+"@host.test", true
		return signed(idp.key, claims)
	}
	ann, bo := person("ann", "company-admin", "consumer"), person("bo", "consumer")
	srv := &api.Server{Sched: scheduler.Scheduler{Store: st, Share: true}, AdminKey: "operator-key", Secret: st.Secret, SSO: api.NewSSO(idp.web.URL, "web"),
		Mail: postbox{}, Directory: people{"host": {
			{ID: "1", Username: "ann", Email: "ann@host.test", Enabled: true, Admin: true},
			{ID: "2", Username: "cy", Email: "cy@host.test", Enabled: true, Admin: true},
			{ID: "3", Username: "bo", Email: "bo@host.test", Enabled: true}}}}
	web := httptest.NewServer(srv.Handler())
	defer web.Close()
	host, err := st.SSOAccount(ctx, "company:host", "host")
	must(t, err)

	type state struct {
		Available bool     `json:"available"`
		Choices   []string `json:"choices"`
		On        []string `json:"on"`
		Email     string   `json:"email"`
	}
	call := func(key, method string, in any) (int, state) {
		t.Helper()
		data, _ := json.Marshal(in)
		req, _ := http.NewRequest(method, web.URL+"/v1/email", bytes.NewReader(data))
		req.Header.Set("Authorization", "Bearer "+key)
		res, err := http.DefaultClient.Do(req)
		must(t, err)
		defer res.Body.Close()
		out, _ := io.ReadAll(res.Body)
		var s state
		if method == "GET" {
			must(t, json.Unmarshal(out, &s))
		}
		return res.StatusCode, s
	}
	choose := func(key string, code int, kinds ...string) {
		t.Helper()
		if got, _ := call(key, "POST", map[string]any{"on": append([]string{}, kinds...)}); got != code {
			t.Fatalf("choosing %v: %d, not %d", kinds, got, code)
		}
	}
	// sent does what the server does every few seconds, and says who is emailed.
	sent := func(what string, want ...string) {
		t.Helper()
		must(t, srv.Notify(ctx))
		var got []string
		must(t, st.DB.QueryRow(ctx, `SELECT COALESCE(array_agg(address ORDER BY address), '{}') FROM email_outbox`).Scan(&got))
		if !slices.Equal(got, want) {
			t.Fatalf("%s: emailed %v, want %v", what, got, want)
		}
		_, err := st.DB.Exec(ctx, `DELETE FROM email_outbox`)
		must(t, err)
	}
	job := func(state string) {
		t.Helper()
		_, err := st.DB.Exec(ctx, `INSERT INTO jobs (account_id, name, image, command, cpu, mem_mb, disk_mb, timeout_s, arch, input_key, state, logs)
			VALUES ($1, 'job', 'i', '{x}', 1, 1, 1, 1, 'amd64', '', $2, '')`, host, state)
		must(t, err)
	}
	notice := func(kind string) {
		t.Helper()
		_, err := st.DB.Exec(ctx, `INSERT INTO notices (account_id, node_id, kind, title, text, mailed) VALUES ($1, 0, $2, 'Title', 'Text.', false)`, host, kind)
		must(t, err)
	}

	// At first: nothing about jobs, everything for admins.
	_, a := call(ann, "GET", nil)
	_, b := call(bo, "GET", nil)
	if !a.Available || len(a.Choices) != 11 || !slices.Equal(a.On, a.Choices[4:]) || len(b.Choices) != 4 || len(b.On) != 0 {
		t.Fatalf("at first: %+v %+v", a, b)
	}
	job("failed")
	sent("a job nobody asked about")
	notice("booking")
	sent("a booking", "ann@host.test", "cy@host.test")

	// Only what somebody ticked arrives, and only for them.
	choose(bo, 200, "job_failed")
	job("succeeded")
	sent("a job that worked")
	job("failed")
	sent("a job that failed", b.Email)
	choose(ann, 200, "job_done", "partner")
	if _, now := call(ann, "GET", nil); !slices.Equal(now.On, []string{"job_done", "partner"}) {
		t.Fatalf("kept: %+v", now)
	}
	job("succeeded")
	sent("a job that worked, again", a.Email)
	notice("booking")
	sent("a booking ann switched off", "cy@host.test")
	notice("join") // a machine: it belongs to a choice of another name
	sent("a machine ann switched off", "cy@host.test")
	notice("invite")
	sent("an invitation", "ann@host.test", "cy@host.test")
	// It is still in the app.
	if list, _, err := st.Alerts(ctx, store.User{ID: &host}); err != nil || len(list) != 4 {
		t.Fatal("notices: ", len(list), err)
	}

	// Nobody chooses what is not theirs, and an unclear request changes nothing.
	choose(bo, 400, "booking")
	choose(ann, 400, "everything")
	if code, _ := call(ann, "POST", map[string]any{}); code != 400 {
		t.Fatal("no list: ", code)
	}
	if _, now := call(bo, "GET", nil); !slices.Equal(now.On, []string{"job_failed"}) {
		t.Fatalf("bo: %+v", now)
	}

	// Who asked before there were kinds still gets all four.
	_, err = st.DB.Exec(ctx, `DELETE FROM email_subs`)
	must(t, err)
	_, err = st.DB.Exec(ctx, `INSERT INTO email_subs (account_id, username, email) VALUES ($1, 'bo', 'bo@host.test')`, host)
	must(t, err)
	if _, now := call(bo, "GET", nil); len(now.On) != 4 {
		t.Fatalf("from before: %+v", now)
	}
	choose(bo, 200)
	job("failed")
	sent("a job after switching all off")
}
