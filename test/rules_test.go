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
	"path/filepath"
	"strings"
	"testing"
	"time"

	embedded "github.com/fergusstrange/embedded-postgres"

	"computemesh/internal/api"
	"computemesh/internal/blob"
	"computemesh/internal/scheduler"
	"computemesh/internal/store"
)

// postbox takes messages, except to one address.
type postbox map[string]int

func (p postbox) Send(_ context.Context, to, _, _ string) error {
	if to == "full@box.test" {
		return errors.New("mailbox full")
	}
	p[to]++
	return nil
}

// Rules that no other test reaches: a provider's conditions, logs, places to
// measure, storage in use, the operator's lists, email and deleting old data.
func TestRules(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	pg := embedded.NewDatabase(embedded.DefaultConfig().Port(54395).RuntimePath(filepath.Join(dir, "pg")))
	must(t, pg.Start())
	defer func() { must(t, pg.Stop()) }()
	st, err := store.Open(ctx, "postgres://postgres:postgres@localhost:54395/postgres", time.Minute)
	must(t, err)
	defer st.DB.Close()
	st.Secret = make([]byte, 32)
	blobs, err := blob.New(filepath.Join(dir, "blobs"))
	must(t, err)
	idp := newIssuer(t)
	box := postbox{}
	const operator = "operator-key"
	srv := &api.Server{Sched: scheduler.Scheduler{Store: st, Share: true}, Blobs: blobs, AdminKey: operator, Secret: st.Secret,
		SSO: api.NewSSO(idp.web.URL, "web"), Directory: people{"host": nil, "labs": nil}, Mail: box}
	web := httptest.NewServer(srv.Handler())
	defer web.Close()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	want := func(what string, code int, key, method, path string, in any) string {
		t.Helper()
		data, _ := json.Marshal(in)
		req, _ := http.NewRequest(method, web.URL+path, bytes.NewReader(data))
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		res, err := client.Do(req)
		must(t, err)
		defer res.Body.Close()
		out, _ := io.ReadAll(res.Body)
		if res.StatusCode != code {
			t.Fatalf("%s: %d, not %d: %s", what, res.StatusCode, code, out)
		}
		return string(out)
	}
	has := func(what, out, part string) {
		t.Helper()
		if !strings.Contains(out, part) {
			t.Fatalf("%s: no %q in %s", what, part, out)
		}
	}
	exec := func(sql string, args ...any) { t.Helper(); _, err := st.DB.Exec(ctx, sql, args...); must(t, err) }
	person := func(name, company string, roles ...string) string {
		return signed(idp.key, idp.claims(name, company, roles...))
	}
	boss, member := person("boss", "host", "company-admin", "provider", "consumer"), person("member", "host", "consumer")
	other := person("other", "labs", "company-admin", "consumer", "provider")
	host, err := st.SSOAccount(ctx, "company:host", "host")
	must(t, err)
	labs, err := st.SSOAccount(ctx, "company:labs", "labs")
	must(t, err)

	// Conditions are checked and tidied.
	type m = map[string]any
	for what, terms := range map[string]m{"an hour": {"from": 24}, "an end": {"to": 25}, "a day": {"days": []int{7}}, "a time limit": {"max_minutes": -1},
		"a price": {"max_price": -1}, "a country": {"countries": []string{"Germany"}}, "long notes": {"notes": strings.Repeat("x", 501)}} {
		want("conditions with a wrong "+what, 400, boss, "POST", "/v1/market/listing", m{"about": "servers", "listed": true, "terms": terms})
	}
	want("a long description", 400, boss, "POST", "/v1/market/listing", m{"about": strings.Repeat("x", 301)})
	want("a member changes the offer", 403, member, "POST", "/v1/market/listing", m{"about": "x"})
	want("conditions", 200, boss, "POST", "/v1/market/listing", m{"about": "servers", "listed": true, "terms": m{"from": 8, "to": 18, "days": []int{5, 1, 1}, "countries": []string{" nl", "de"}, "notes": " Ask first "}})
	has("tidied conditions", want("offer", 200, boss, "GET", "/v1/market", nil), `"countries":["DE","NL"]`)

	// A log is only for the company that ran the job.
	job := func(account int64, state string) (id int64) {
		t.Helper()
		must(t, st.DB.QueryRow(ctx, `INSERT INTO jobs (account_id, name, image, command, cpu, mem_mb, disk_mb, timeout_s, arch, input_key, state, logs)
			VALUES ($1, 'job', 'i', '{x}', 1, 1, 1, 1, 'amd64', '', $2, 'hello log') RETURNING id`, account, state).Scan(&id))
		return id
	}
	done := job(host, "succeeded")
	log := fmt.Sprintf("/v1/jobs/%d/logs", done)
	has("own log", want("log", 200, boss, "GET", log, nil), "hello log")
	want("another company's log", 404, other, "GET", log, nil)
	has("an image by its name", want("an image without a digest", 400, boss, "POST", "/v1/jobs", m{"image": "alpine:3.22", "command": []string{"x"}, "cpu": 1, "mem_mb": 64, "disk_mb": 1, "timeout_s": 9, "arch": "amd64"}), "imagetools inspect")
	want("the operator reads a log", 404, operator, "GET", log, nil)
	want("a cluster's key of a plain job", 404, boss, "GET", fmt.Sprintf("/v1/jobs/%d/kubeconfig", done), nil)

	// Places to measure are public names only, and each company's own.
	for _, bad := range []string{"localhost", "127.0.0.1", "db.internal", "nas.local", "https://a.example.com", "a.example.com:22", "169.254.169.254", ""} {
		want("a place "+bad, 400, boss, "POST", "/v1/latency", m{"name": "place", "host": bad})
	}
	want("a member adds a place", 403, member, "POST", "/v1/latency", m{"name": "place", "host": "a.example.com"})
	want("a place", 200, boss, "POST", "/v1/latency", m{"name": "place", "host": "A.example.com"})
	has("own places", want("places", 200, boss, "GET", "/v1/latency", nil), "a.example.com")
	if out := want("places", 200, other, "GET", "/v1/latency", nil); strings.Contains(out, "a.example.com") {
		t.Fatal("another company sees the place: ", out)
	}
	must(t, st.CreateEnrollToken(ctx, store.User{ID: &host, Name: "boss", Account: "host", Company: true, Provider: true}, "e", 1, "", ""))
	node, err := st.Redeem(ctx, "e", store.Node{Owner: "n", Arch: "amd64", CPU: 2, MemMB: 1024, DiskMB: 1024, Isolated: true}, "n")
	must(t, err)
	exec(`UPDATE nodes SET probes=true`)
	places, err := st.Targets(ctx, &host)
	must(t, err)
	must(t, st.Measured(ctx, node, places[0].ID, 12))
	if got, err := st.Latencies(ctx, &host); err != nil || len(got) != 1 {
		t.Fatal("no figure: ", got, err)
	}
	want("figures of another company's job", 404, other, "GET", fmt.Sprintf("/v1/jobs/%d/latency?target=%d", done, places[0].ID), nil)
	want("figures", 200, boss, "GET", fmt.Sprintf("/v1/jobs/%d/latency?target=%d", done, places[0].ID), nil)

	// Storage stays connected while a job needs it.
	must(t, st.SaveStorage(ctx, &host, store.Storage{Region: "eu", Bucket: "b", AccessKey: "k", Secret: []byte("s")}))
	busy := job(host, "running")
	exec(`UPDATE jobs SET input_object='in' WHERE id=$1`, busy)
	if err := st.RemoveStorage(ctx, &host); !errors.Is(err, store.ErrStorageInUse) {
		t.Fatal("storage was taken from a running job: ", err)
	}
	exec(`UPDATE jobs SET state='cancelled' WHERE id=$1`, busy)
	want("a member disconnects storage", 403, member, "DELETE", "/v1/storage", nil)
	want("disconnect storage", 200, boss, "DELETE", "/v1/storage", nil)

	// Roles follow the work, and a company's are set by its admin.
	want("a company changes its roles", 403, boss, "POST", "/v1/me/roles", m{"consumer": true})
	job(labs, "running")
	if err := st.ChooseRoles(ctx, labs, false, true); !errors.Is(err, store.ErrInUse) {
		t.Fatal("a role was hidden while a job runs: ", err)
	}
	must(t, st.ChooseRoles(ctx, labs, true, false))

	// The operator's lists, for the operator only.
	has("companies", want("companies", 200, operator, "GET", "/v1/admin/companies", nil), `"name":"labs"`)
	want("requests", 200, operator, "GET", "/v1/admin/signups", nil)
	want("companies for a company", 403, boss, "GET", "/v1/admin/companies", nil)
	want("status page", 302, "", "GET", "/status", nil)

	// The cloud's word about a country replaces the owner's, and an old check.
	exec(`UPDATE nodes SET country='DE', verified=true`)
	must(t, st.SetCloud(ctx, node, "eu-west-3", "FR"))
	var country string
	var verified bool
	must(t, st.DB.QueryRow(ctx, `SELECT country, verified FROM nodes WHERE id=$1`, node).Scan(&country, &verified))
	if country != "FR" || verified {
		t.Fatal("country: ", country, verified)
	}

	// Certificates for web apps are not asked for again and again.
	if yes, err := st.MayIssue(ctx, node); err != nil || !yes {
		t.Fatal("first certificate: ", err)
	}
	if yes, err := st.MayIssue(ctx, node); err != nil || yes {
		t.Fatal("asked twice: ", err)
	}
	must(t, st.SetWebCertificate(ctx, node, "hash", "cert"))
	if key, cert, err := st.WebCertificate(ctx, node); err != nil || key != "hash" || cert != "cert" {
		t.Fatal("certificate: ", key, cert, err)
	}

	// Email that was sent leaves the queue. What failed stays for another try.
	exec(`DELETE FROM email_outbox`)
	must(t, st.QueueEmail(ctx, "good@box.test", "s", "b"))
	must(t, st.QueueEmail(ctx, "full@box.test", "s", "b"))
	must(t, srv.SendEmails(ctx))
	must(t, srv.SendEmails(ctx))
	var left string
	must(t, st.DB.QueryRow(ctx, `SELECT string_agg(address, ',') FROM email_outbox`).Scan(&left))
	if box["good@box.test"] != 1 || left != "full@box.test" {
		t.Fatal("email: ", box, left)
	}

	// Old jobs lose their details; new ones keep them.
	fresh := job(host, "succeeded")
	exec(`UPDATE jobs SET created_at=now() - interval '40 days' WHERE id=$1`, done)
	must(t, srv.Forget(ctx, 30))
	if out := want("old log", 200, boss, "GET", log, nil); out != "" {
		t.Fatal("an old log is still there: ", out)
	}
	has("new log", want("log", 200, boss, "GET", fmt.Sprintf("/v1/jobs/%d/logs", fresh), nil), "hello log")
}
