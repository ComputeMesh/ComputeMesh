package test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	embedded "github.com/fergusstrange/embedded-postgres"

	"computemesh/internal/api"
	"computemesh/internal/blob"
	"computemesh/internal/scheduler"
	"computemesh/internal/store"
)

// A provider invites a company that is not here yet. Its contact registers with
// the link though registration is closed, the operator approves, and the company
// is on the provider's list.
func TestInviteCompany(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	pg := embedded.NewDatabase(embedded.DefaultConfig().Port(54396).RuntimePath(filepath.Join(dir, "pg")))
	must(t, pg.Start())
	defer func() { must(t, pg.Stop()) }()
	st, err := store.Open(ctx, "postgres://postgres:postgres@localhost:54396/postgres", time.Minute)
	must(t, err)
	defer st.DB.Close()
	st.Secret = make([]byte, 32)
	blobs, err := blob.New(filepath.Join(dir, "blobs"))
	must(t, err)
	idp := newIssuer(t)
	const operator = "operator-key"
	web := httptest.NewServer((&api.Server{Sched: scheduler.Scheduler{Store: st, Share: true}, Blobs: blobs, AdminKey: operator, Secret: st.Secret,
		SSO: api.NewSSO(idp.web.URL, "web"), Directory: people{}, NoSignup: true, Mail: noMail{}, PublicURL: "https://mesh.test"}).Handler())
	defer web.Close()
	call := func(key, method, path string, in any) (int, string) {
		t.Helper()
		data, _ := json.Marshal(in)
		req, _ := http.NewRequest(method, web.URL+path, bytes.NewReader(data))
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		res, err := http.DefaultClient.Do(req)
		must(t, err)
		defer res.Body.Close()
		out, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(out)
	}
	want := func(what string, code int, key, method, path string, in any) string {
		t.Helper()
		got, out := call(key, method, path, in)
		if got != code {
			t.Fatalf("%s: %d %s", what, got, out)
		}
		return out
	}
	number := func(sql string, args ...any) (n int) {
		t.Helper()
		must(t, st.DB.QueryRow(ctx, sql, args...).Scan(&n))
		return n
	}
	person := func(name, company string, roles ...string) string {
		return signed(idp.key, idp.claims(name, company, roles...))
	}
	boss, worker := person("boss", "host", "company-admin", "provider"), person("worker", "host", "provider", "consumer")
	rival := person("rival", "other", "company-admin", "provider")
	host, err := st.SSOAccount(ctx, "company:host", "host")
	must(t, err)
	const path = "/v1/market/invitations"
	ask := func(email string) map[string]any {
		return map[string]any{"company": "New Labs GmbH", "first_name": "Ann", "last_name": "Lee", "email": email, "expected": true}
	}
	token := func(out string) string {
		t.Helper()
		var made struct{ Token string }
		if json.Unmarshal([]byte(out), &made) != nil || made.Token == "" {
			t.Fatal("no link: ", out)
		}
		return made.Token
	}

	want("without an approved offer", 409, boss, "POST", path, ask("ann@new.test"))
	must(t, st.SetListing(ctx, host, "servers", true, nil))
	want("before the approval", 409, boss, "POST", path, ask("ann@new.test"))
	must(t, st.Approve(ctx, host, true))
	want("a member who is no admin", 403, worker, "POST", path, ask("ann@new.test"))
	want("a member reads the contacts", 403, worker, "GET", path, nil)
	var key struct{ Key string }
	must(t, json.Unmarshal([]byte(want("key", 200, boss, "POST", "/v1/keys", map[string]any{"name": "tool", "role": "admin"})), &key))
	want("an access key has strangers emailed", 403, key.Key, "POST", path, ask("ann@new.test"))
	surprise := ask("ann@new.test")
	surprise["expected"] = false
	want("somebody who does not expect it", 400, boss, "POST", path, surprise)
	want("no address", 400, boss, "POST", path, ask("ann"))

	first := token(want("invite", 200, boss, "POST", path, ask("Ann@New.test")))
	want("twice", 409, boss, "POST", path, ask("ann@new.test"))
	if number(`SELECT count(*) FROM email_outbox WHERE address='ann@new.test' AND subject LIKE 'Host invites%' AND body LIKE '%https://mesh.test/#/join/'||$1||'%' AND body NOT LIKE '%New Labs%'`, first) != 1 {
		t.Fatal("no email with the link, or it holds what the provider typed")
	}
	if number(`SELECT count(*) FROM company_invites WHERE token=$1`, first) != 0 {
		t.Fatal("the link's secret is kept readable")
	}
	var list struct {
		Invitations []store.CompanyInvite `json:"invitations"`
	}
	read := func() []store.CompanyInvite {
		t.Helper()
		list.Invitations = nil
		must(t, json.Unmarshal([]byte(want("list", 200, boss, "GET", path, nil)), &list))
		return list.Invitations
	}
	id := strconv.FormatInt(read()[0].ID, 10)
	if out := want("another company's list", 200, rival, "GET", path, nil); strings.Contains(out, "ann@") {
		t.Fatal("another company sees the contact: ", out)
	}
	want("another company sends it again", 404, rival, "POST", path+"/"+id, nil)
	want("another company takes it back", 404, rival, "DELETE", path+"/"+id, nil)

	link := token(want("again", 200, boss, "POST", path+"/"+id, nil))
	want("the old link", 404, "", "POST", "/v1/invitation", map[string]any{"token": first})
	want("a guess", 404, "", "POST", "/v1/invitation", map[string]any{"token": ""})
	if out := want("the link", 200, "", "POST", "/v1/invitation", map[string]any{"token": link}); !strings.Contains(out, `"from":"Host"`) || !strings.Contains(out, "ann@new.test") {
		t.Fatal("the page: ", out)
	}
	form := map[string]any{"company": "new-labs", "first_name": "Ann", "last_name": "Lee", "email": "thief@evil.test", "consumer": true}
	want("registration is closed", 403, "", "POST", "/v1/signup", form)
	form["invitation"] = first
	want("with an old link", 404, "", "POST", "/v1/signup", form)
	form["invitation"] = link
	want("with the link", 200, "", "POST", "/v1/signup", form)
	form["company"] = "second"
	want("the link again", 409, "", "POST", "/v1/signup", form)
	want("a new link after registering", 404, boss, "POST", path+"/"+id, nil)
	want("declining after registering", 404, "", "POST", "/v1/invitation", map[string]any{"token": link, "decline": true})
	if !read()[0].Registered {
		t.Fatal("the provider does not see that the company registered")
	}
	asked, err := st.Signups(ctx)
	must(t, err)
	if len(asked) != 1 || asked[0].Email != "ann@new.test" || asked[0].From != "host" {
		t.Fatalf("the request: %+v", asked)
	}
	allowed := func(name string) bool {
		return number(`SELECT count(*) FROM listings WHERE account_id=$1 AND $2 = ANY(allowed)`, host, name) == 1
	}
	if allowed("new-labs") {
		t.Fatal("on the list before the operator approved")
	}
	want("approve", 200, operator, "POST", "/v1/admin/signups/"+strconv.FormatInt(asked[0].ID, 10), map[string]any{"approve": true})
	if !allowed("new-labs") || len(read()) != 0 || number(`SELECT count(*) FROM company_invites`) != 0 {
		t.Fatal("not on the list, or the contact is still kept")
	}
	must(t, st.RequestPartner(ctx, host, "new-labs", "ann", 0))
	if in, err := st.Partnered(ctx, host, "new-labs"); err != nil || !in {
		t.Fatal("accepting did not make them partners: ", err)
	}

	// Refused by the operator, declined, taken back and never used.
	link = token(want("invite", 200, boss, "POST", path, ask("bo@refused.test")))
	form["company"], form["invitation"] = "refused", link
	want("register", 200, "", "POST", "/v1/signup", form)
	asked, err = st.Signups(ctx)
	must(t, err)
	want("refuse", 200, operator, "POST", "/v1/admin/signups/"+strconv.FormatInt(asked[0].ID, 10), map[string]any{"approve": false})
	link = token(want("invite", 200, boss, "POST", path, ask("cy@declined.test")))
	want("decline", 200, "", "POST", "/v1/invitation", map[string]any{"token": link, "decline": true})
	want("invite", 200, boss, "POST", path, ask("di@back.test"))
	want("take back", 200, boss, "DELETE", path+"/"+strconv.FormatInt(read()[0].ID, 10), nil)
	link = token(want("invite", 200, boss, "POST", path, ask("ed@late.test")))
	_, err = st.DB.Exec(ctx, `UPDATE company_invites SET expires_at=now() - interval '1 minute'`)
	must(t, err)
	want("too late", 404, "", "POST", "/v1/invitation", map[string]any{"token": link})
	must(t, st.Tick(ctx))
	if allowed("refused") || number(`SELECT count(*) FROM company_invites`) != 0 {
		t.Fatal("something is left of an invitation that is over")
	}
	if n := number(`SELECT count(*) FROM notices WHERE account_id=$1 AND (title LIKE '%declined%' OR title LIKE '%could not join%' OR title LIKE '%joined ComputeMesh')`, host); n != 3 {
		t.Fatal("the provider was told ", n, " times")
	}

	// A company that is here is invited by its short name, whether it exists or not.
	for _, name := range []string{"Other", "nobody"} {
		want("short name", 200, boss, "POST", path, map[string]any{"company": name})
	}
	if !allowed("other") || !allowed("nobody") {
		t.Fatal("not on the list")
	}
	want("take it back", 200, boss, "POST", path, map[string]any{"company": "nobody", "end": true})
	if allowed("nobody") {
		t.Fatal("still on the list")
	}
	want("itself", 400, boss, "POST", path, map[string]any{"company": "host"})

	// One address is not flooded, also not by taking back and inviting again.
	for i := range 4 {
		code := 200
		if i == 3 {
			code = 429
		}
		want("flood", code, boss, "POST", path, ask("fay@flood.test"))
		if i < 3 {
			want("take back", 200, boss, "DELETE", path+"/"+strconv.FormatInt(read()[0].ID, 10), nil)
		}
	}
}
