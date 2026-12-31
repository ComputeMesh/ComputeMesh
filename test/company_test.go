package test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	"computemesh/internal/api"
	"computemesh/internal/blob"
	"computemesh/internal/keycloak"
	"computemesh/internal/scheduler"
	"computemesh/internal/store"
)

// people stands in for the sign-in service.
type people map[string][]keycloak.Member

func (p people) Companies(context.Context) ([]string, error) {
	var names []string
	for n := range p {
		names = append(names, n)
	}
	slices.Sort(names)
	return names, nil
}
func (p people) CreateCompany(_ context.Context, n string) error { p[n] = nil; return nil }
func (p people) Members(_ context.Context, c string) ([]keycloak.Member, error) {
	return slices.Clone(p[c]), nil
}
func (p people) Add(_ context.Context, c string, m keycloak.Member) (string, error) {
	m.ID, m.Username, m.Enabled = "id-"+m.Email, m.Email, true
	p[c] = append(p[c], m)
	return "once-only", nil
}
func (p people) Invite(_ context.Context, email, _ string) error {
	if strings.HasPrefix(email, "bounce") {
		return errors.New("mail refused")
	}
	return nil
}
func (p people) Update(_ context.Context, m keycloak.Member) error {
	for _, list := range p {
		for i := range list {
			if list[i].ID == m.ID {
				list[i] = m
			}
		}
	}
	return nil
}

// noMail leaves messages in the queue, where the test reads them.
type noMail struct{}

func (noMail) Send(context.Context, string, string, string) error { return errors.New("no mail") }

func companies(t *testing.T, st *store.Store, blobs *blob.Store, sched scheduler.Scheduler) {
	ctx := context.Background()
	dir := people{"taken": {{ID: "x", Enabled: true, Admin: true}}}
	web := httptest.NewServer((&api.Server{Sched: sched, Blobs: blobs, AdminKey: "k", Directory: dir, Mail: noMail{}}).Handler())
	defer web.Close()
	call := func(key, method, path string, in any) (int, string) {
		data, _ := json.Marshal(in)
		req, _ := http.NewRequest(method, web.URL+path, bytes.NewReader(data))
		req.Header.Set("Authorization", "Bearer "+key)
		res, err := http.DefaultClient.Do(req)
		must(t, err)
		defer res.Body.Close()
		out, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(out)
	}
	// Signal only: job data may not come to the server.
	signal := httptest.NewServer((&api.Server{Sched: sched, Blobs: blobs, AdminKey: "k", SignalOnly: true}).Handler())
	defer signal.Close()
	for _, c := range []struct {
		path, extra, want string
	}{
		{"/v1/jobs", `,"input":"aGk=","output_url":"https://files.example/out"`, "does not pass through"},
		{"/v1/jobs", ``, `"id"`},
		{"/v1/jobs", `,"endpoint":8000,"output_url":"https://files.example/out"`, "model endpoints are off"},
		{"/v1/clusters", ``, "clusters are off"},
		{"/v1/jobs", `,"input_url":"https://files.example/in","output_url":"https://files.example/out"`, `"id"`},
	} {
		body := `{"image":"sha256:` + strings.Repeat("0", 64) + `","command":["true"],"cpu":1,"mem_mb":4096,"disk_mb":10,"timeout_s":60,"arch":"amd64"` + c.extra + `}`
		if c.path == "/v1/clusters" {
			body = `{"node_id":1,"cpu":1,"mem_mb":4096,"hours":1}`
		}
		req, _ := http.NewRequest("POST", signal.URL+c.path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer k")
		res, err := http.DefaultClient.Do(req)
		must(t, err)
		out, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if !strings.Contains(string(out), c.want) {
			t.Fatal("signal only ", c.path, c.extra, ": ", res.StatusCode, string(out))
		}
		var made struct{ ID int64 }
		if json.Unmarshal(out, &made) == nil && made.ID != 0 {
			must(t, sched.Cancel(ctx, made.ID))
		}
	}
	// With email set up, the new person gets a link and nobody sees a password.
	// If the invitation cannot be sent, the password is handed over instead.
	mailed := httptest.NewServer((&api.Server{Sched: sched, Blobs: blobs, AdminKey: "k", Directory: people{}, Mail: noMail{}, PublicURL: "https://mesh.test"}).Handler())
	defer mailed.Close()
	for _, c := range []struct{ company, email, want string }{
		{"linked", "new@linked.test", `"invited":true`},
		{"bounced", "bounce@bounced.test", `"password":"once-only"`},
	} {
		req, _ := http.NewRequest("POST", mailed.URL+"/v1/admin/companies", strings.NewReader(
			`{"company":"`+c.company+`","first_name":"A","last_name":"B","email":"`+c.email+`","consumer":true}`))
		req.Header.Set("Authorization", "Bearer k")
		res, err := http.DefaultClient.Do(req)
		must(t, err)
		out, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if !strings.Contains(string(out), c.want) || c.company == "linked" && strings.Contains(string(out), "password") {
			t.Fatal("invite ", c.company, ": ", res.StatusCode, string(out))
		}
	}
	exports(t, st, call)
	// With registration off, the form is refused and nothing is kept.
	closed := httptest.NewServer((&api.Server{Sched: sched, Blobs: blobs, AdminKey: "k", Directory: dir, NoSignup: true}).Handler())
	defer closed.Close()
	res, err := http.Post(closed.URL+"/v1/signup", "application/json", strings.NewReader(`{"company":"shut-co","first_name":"A","last_name":"B","email":"a@shut.test","consumer":true}`))
	must(t, err)
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Fatal("registration is off: ", res.StatusCode)
	}
	// The operator can add a company directly; nobody else can.
	invite := map[string]any{"company": "invited-co", "first_name": "In", "last_name": "Vited", "email": "in@invited.test", "consumer": true}
	if code, out := call("k", "POST", "/v1/admin/companies", invite); code != 200 || !strings.Contains(out, "once-only") || len(dir["invited-co"]) != 1 {
		t.Fatal("add company: ", code, out)
	}
	if code, _ := call("k", "POST", "/v1/admin/companies", invite); code != http.StatusConflict {
		t.Fatal("added twice: ", code)
	}
	if code, _ := call("", "POST", "/v1/admin/companies", invite); code != http.StatusUnauthorized {
		t.Fatal("anyone can add a company: ", code)
	}
	ask := func(company, email string) int {
		code, _ := call("", "POST", "/v1/signup", map[string]any{"company": company, "first_name": "Ann", "last_name": "Lee", "email": email, "consumer": true})
		return code
	}
	if ask("new-co", "ann@new.test") != 200 || ask("new-co", "other@new.test") != http.StatusConflict || ask("../x", "a@b.test") != 400 {
		t.Fatal("signup rules")
	}
	must(t, errOnly(ask("taken", "thief@evil.test")))
	// A bot fills the hidden field: it is answered as usual and nothing is kept.
	before, err := st.Signups(ctx)
	must(t, err)
	code, _ := call("", "POST", "/v1/signup", map[string]any{"company": "bot-co", "first_name": "B", "last_name": "Ot", "email": "b@bot.test", "consumer": true, "website": "http://spam"})
	after, err := st.Signups(ctx)
	must(t, err)
	if code != 200 || len(after) != len(before) {
		t.Fatal("bot request was kept: ", code)
	}
	// One address may only ask so often.
	limited := false
	for i := range 6 {
		name := "flood-" + strconv.Itoa(i)
		limited = limited || ask(name, name+"@flood.test") == http.StatusTooManyRequests
	}
	if !limited {
		t.Fatal("no limit on registrations")
	}
	list, err := st.Signups(ctx)
	must(t, err)
	decide := func(i int, approve bool) (int, string) {
		return call("k", "POST", "/v1/admin/signups/"+strconv.FormatInt(list[i].ID, 10), map[string]bool{"approve": approve})
	}
	if code, _ := call("", "GET", "/v1/admin/signups", nil); code != http.StatusUnauthorized {
		t.Fatal("anyone can read requests: ", code)
	}
	if code, out := decide(0, true); code != 200 || !strings.Contains(out, "once-only") {
		t.Fatal("approve: ", code, out)
	}
	if m := dir["new-co"]; len(m) != 1 || !m[0].Admin || !m[0].Consumer || m[0].Provider {
		t.Fatalf("first admin: %+v", m)
	}
	// Asking for a company that exists must not let a stranger in.
	if code, _ := decide(1, true); code != http.StatusConflict || len(dir["taken"]) != 1 {
		t.Fatal("joined an existing company: ", code)
	}

	// A removed right narrows an older token at once, and takes the person's keys.
	acct, err := st.SSOAccount(ctx, "company:rights-co", "rights-co")
	must(t, err)
	must(t, st.CreateAccessKey(ctx, store.User{ID: &acct, Name: "cy", Consumer: true}, "cy key", "jobs", api.Hash("cy-key"), 0))
	must(t, st.SetRights(ctx, acct, "id-cy", "cy", false, false, true, true))
	a, c, pr, err := st.Rights(ctx, "id-cy", true, true, true)
	must(t, err)
	if a || c || !pr {
		t.Fatal("rights not narrowed: ", a, c, pr)
	}
	if _, err := st.UserByAccessKey(ctx, api.Hash("cy-key")); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("key survived: ", err)
	}
	if _, c, _, err := st.Rights(ctx, "id-cy", false, false, false); err != nil || c {
		t.Fatal("rights added a right: ", err)
	}

	// The operator manages a company's people; the last admin rule is for companies themselves.
	if code, out := call("k", "POST", "/v1/team?company=new-co", map[string]any{"first_name": "Bo", "last_name": "Ek", "email": "bo@new.test", "consumer": true}); code != 200 {
		t.Fatal(code, out)
	}
	if code, _ := call("k", "POST", "/v1/team/id-bo@new.test?company=taken", map[string]any{"enabled": false}); code != http.StatusNotFound {
		t.Fatal("changed someone through another company: ", code)
	}
	if code, out := call("k", "POST", "/v1/team/id-bo@new.test?company=new-co", map[string]any{"enabled": false}); code != 200 {
		t.Fatal(code, out)
	}
	blocked, err := st.Blocked(ctx, "id-bo@new.test")
	must(t, err)
	if !blocked {
		t.Fatal("a removed person is not blocked")
	}

	// Suspending stops the company at once and cancels its work.
	id, err := st.SSOAccount(ctx, "company:new-co", "new-co")
	must(t, err)
	_, err = st.DB.Exec(ctx, `UPDATE accounts SET key_hash=$2 WHERE id=$1`, id, api.Hash("new-co-key"))
	must(t, err)
	job := map[string]any{"image": "a@sha256:" + strings.Repeat("a", 64), "command": []string{"x"}, "cpu": 1, "mem_mb": 64, "disk_mb": 1, "timeout_s": 30, "arch": "amd64"}
	code, out := call("new-co-key", "POST", "/v1/jobs", job)
	if code != 200 {
		t.Fatal(code, out)
	}
	var sent struct{ ID int64 }
	must(t, json.Unmarshal([]byte(out), &sent))
	// Another tenant, with a key of its own, finds none of this.
	code, out = call("k", "POST", "/v1/accounts", map[string]string{"name": "neighbour"})
	var neighbour struct{ Key string }
	if code != 200 || json.Unmarshal([]byte(out), &neighbour) != nil {
		t.Fatal(code, out)
	}
	code, out = call("new-co-key", "POST", "/v1/keys", map[string]string{"name": "new-co secret key", "role": "viewer"})
	if code != 200 {
		t.Fatal(code, out)
	}
	mine := "/v1/jobs/" + strconv.FormatInt(sent.ID, 10)
	for _, path := range []string{mine, mine + "/logs", "/v1/batches/" + strconv.FormatInt(sent.ID, 10) + "/result", "/v1/jobs/" + strconv.FormatInt(sent.ID, 10) + "/kubeconfig"} {
		if code, out := call(neighbour.Key, "GET", path, nil); code != http.StatusNotFound {
			t.Fatal("another tenant reached ", path, code, out)
		}
	}
	for path, secret := range map[string]string{"/v1/jobs": `"id":` + strconv.FormatInt(sent.ID, 10) + ",", "/v1/keys": "new-co secret key", "/v1/activity": "new-co", "/v1/billing": "new-co", "/v1/nodes": "new-co", "/v1/storage": "bucket", "/v1/ci": "repo"} {
		code, out := call(neighbour.Key, "GET", path, nil)
		if code >= 500 || (code == 200 && strings.Contains(out, secret)) {
			t.Fatal("another tenant sees ", path, code, out)
		}
	}
	for _, path := range []string{"/v1/team", "/v1/team?company=new-co", "/v1/admin/companies", "/v1/admin/signups", "/metrics"} {
		if code, _ := call(neighbour.Key, "GET", path, nil); code != http.StatusForbidden {
			t.Fatal("another tenant may read ", path, code)
		}
	}
	// Tenants are separate: not even the operator can see or touch a company's job.
	theirs := "/v1/jobs/" + strconv.FormatInt(sent.ID, 10)
	for _, request := range [][2]string{{"GET", theirs}, {"GET", theirs + "/logs"}, {"GET", theirs + "/result"}, {"POST", theirs + "/cancel"}, {"POST", theirs + "/rerun"}} {
		if code, out := call("k", request[0], request[1], nil); code != http.StatusNotFound {
			t.Fatal("the operator reached a company's job: ", request, code, out)
		}
	}
	if _, out := call("k", "GET", "/v1/jobs", nil); strings.Contains(out, `"id":`+strconv.FormatInt(sent.ID, 10)+",") {
		t.Fatal("the operator lists a company's job")
	}
	if _, out := call("k", "GET", "/v1/activity", nil); strings.Contains(out, "new-co-key") || strings.Contains(out, `"actor":"new-co"`) {
		t.Fatal("the operator reads a company's activity: ", out)
	}
	if code, out := call("k", "POST", "/v1/admin/companies/new-co", map[string]bool{"suspended": true}); code != 200 {
		t.Fatal(code, out)
	}
	if code, _ := call("new-co-key", "GET", "/v1/jobs", nil); code != http.StatusForbidden {
		t.Fatal("suspended but still in: ", code)
	}
	if n, err := st.Unfinished(ctx, &id); err != nil || n != 0 {
		t.Fatal("jobs left: ", n, err)
	}
	if code, out := call("k", "POST", "/v1/admin/companies/new-co", map[string]bool{"suspended": false}); code != 200 {
		t.Fatal(code, out)
	}

	// Each step of on- and offboarding queued an email, none with a password.
	queued := func(address, subject string) {
		var n int
		must(t, st.DB.QueryRow(ctx, `SELECT count(*) FROM email_outbox WHERE address=$1 AND subject LIKE $2 AND body NOT LIKE '%once-only%'`,
			address, "%"+subject+"%").Scan(&n))
		if n == 0 {
			t.Fatal("no email to ", address, " about ", subject)
		}
	}
	queued("ann@new.test", "approved")
	queued("bo@new.test", "added")
	queued("bo@new.test", "removed")
	queued("ann@new.test", "suspended")
	queued("ann@new.test", "active again")
	// Subscribers hear only about their own account, and nothing while suspended.
	must(t, st.Subscribe(ctx, &id, "ann", "ann@new.test", []string{"job_failed"}, nil))
	other, err := st.SSOAccount(ctx, "company:rights-co", "rights-co")
	must(t, err)
	for account, want := range map[int64]int{id: 1, other: 0} {
		if to, err := st.Subscribers(ctx, &account, "job_failed"); err != nil || len(to) != want {
			t.Fatal("subscribers: ", to, err)
		}
	}
	if to, err := st.Subscribers(ctx, &id, "job_done"); err != nil || len(to) != 0 {
		t.Fatal("emailed about what she did not choose: ", to, err)
	}
	must(t, st.Suspend(ctx, id, true))
	if to, err := st.Subscribers(ctx, &id, "job_failed"); err != nil || len(to) != 0 {
		t.Fatal("a suspended company is emailed: ", to, err)
	}
	must(t, st.Suspend(ctx, id, false))
	// A message that could not be sent waits and is tried again.
	due, err := st.DueEmails(ctx)
	must(t, err)
	if again, err := st.DueEmails(ctx); err != nil || len(due) == 0 || len(again) != 0 {
		t.Fatal("queue: ", len(due), len(again), err)
	}
	_, err = st.DB.Exec(ctx, `DELETE FROM email_outbox; DELETE FROM email_subs`)
	must(t, err)
	if code, _ := call("new-co-key", "GET", "/v1/jobs", nil); code != 200 {
		t.Fatal("not let back: ", code)
	}
}

// An account can take its data along: all of it, nobody else's and no secrets.
func exports(t *testing.T, st *store.Store, call func(key, method, path string, in any) (int, string)) {
	ctx := context.Background()
	for _, name := range []string{"mover", "neighbour"} {
		must(t, st.CreateAccount(ctx, name, api.Hash(name+"-key")))
		u, err := st.UserByKey(ctx, api.Hash(name+"-key"))
		must(t, err)
		for _, sql := range []string{
			`INSERT INTO jobs (account_id, name, image, cpu, mem_mb, disk_mb, timeout_s, arch, input_key, state, env, logs)
				VALUES ($1, $2||'-job', 'i', 1, 1, 1, 1, 'amd64', '', 'succeeded', ARRAY['A=secret-env'], 'secret-log')`,
			`INSERT INTO audit (account_id, actor, action) VALUES ($1, $2||'-person', 'x')`,
			`INSERT INTO ledger (account_id, kind, amount) SELECT $1, 'credit', length($2)`,
			`INSERT INTO storage (account_id, endpoint, region, bucket, access_key, secret) VALUES ($1, '', '', $2||'-bucket', 'secret-id', 'secret-key')`,
		} {
			_, err := st.DB.Exec(ctx, sql, u.ID, name)
			must(t, err)
		}
		must(t, st.CreateAccessKey(ctx, u, name+"-tool", "viewer", api.Hash(name+"-viewer"), 0))
	}
	code, out := call("mover-key", "POST", "/v1/export", nil)
	var file map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &file); code != 200 || err != nil {
		t.Fatal("export: ", code, err, out)
	}
	for part, want := range map[string]string{"account": "mover", "jobs": "mover-job", "activity": "mover-person", "billing": `"amount": 5`,
		"storage": "mover-bucket", "access_keys": "mover-tool", "machines": "[]", "format": "computemesh-export/1"} {
		if !strings.Contains(string(file[part]), want) {
			t.Errorf("export: %s is %s", part, file[part])
		}
	}
	if strings.Contains(out, "neighbour") || strings.Contains(out, "secret-") || strings.Contains(out, api.Hash("mover-key")) {
		t.Error("the export holds a secret or another account's data: ", out)
	}
	if code, _ := call("mover-viewer", "POST", "/v1/export", nil); code != 403 {
		t.Error("a viewer key may export: ", code)
	}
	if code, _ := call("k", "POST", "/v1/export", nil); code != 403 {
		t.Error("the operator may export without a company: ", code)
	}
	if _, log := call("mover-key", "GET", "/v1/activity", nil); !strings.Contains(log, "/v1/export") {
		t.Error("the export is not in the activity log: ", log)
	}
}

func errOnly(code int) error {
	if code != 200 {
		return io.ErrUnexpectedEOF
	}
	return nil
}
