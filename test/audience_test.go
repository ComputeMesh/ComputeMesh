package test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	embedded "github.com/fergusstrange/embedded-postgres"

	"computemesh/internal/api"
	"computemesh/internal/scheduler"
	"computemesh/internal/store"
)

// A provider that chose its companies must look to all others as if it were not
// there, and nobody but its admins may learn whom it chose. No prices are set, as
// on a server that one company runs for its own departments.
func TestAudience(t *testing.T) {
	ctx := context.Background()
	pg := embedded.NewDatabase(embedded.DefaultConfig().Port(54397).RuntimePath(filepath.Join(t.TempDir(), "pg")))
	must(t, pg.Start())
	defer func() { must(t, pg.Stop()) }()
	st, err := store.Open(ctx, "postgres://postgres:postgres@localhost:54397/postgres", time.Minute)
	must(t, err)
	defer st.DB.Close()
	sched := scheduler.Scheduler{Store: st, Share: true, Community: true}

	company := func(name string) store.User {
		id, err := st.SSOAccount(ctx, "company:"+name, name)
		must(t, err)
		return store.User{ID: &id, Account: name, Company: true}
	}
	owner, friend, other := company("it"), company("research"), company("sales")
	person, err := st.SSOAccount(ctx, "someone", "research") // not the company of that name
	must(t, err)
	must(t, st.CreateEnrollToken(ctx, owner, "enroll", 1, "", ""))
	node, err := st.Redeem(ctx, "enroll", store.Node{Owner: "it", Arch: "amd64", CPU: 4, MemMB: 2048, DiskMB: 1024, Isolated: true}, "node")
	must(t, err)
	must(t, st.Heartbeat(ctx, node, false, nil, 0))

	sees := func(u store.User) bool {
		t.Helper()
		m, err := st.Market(ctx, u)
		must(t, err)
		offers, err := sched.Offers(ctx, u)
		must(t, err)
		if m.Mine.Audience != nil {
			t.Fatal("somebody who is not an admin got the list")
		}
		if len(m.Companies) != len(offers) {
			t.Fatalf("%s sees %d companies but %d machines", u.Account, len(m.Companies), len(offers))
		}
		for _, o := range offers {
			if o.Owner != *owner.ID {
				t.Fatalf("%s sees a machine without its listed company: %+v", u.Account, o)
			}
			if !o.Partner && (o.ID != 0 || o.Company != "" || o.NodeType != "" || o.Connected != nil) {
				t.Fatalf("%s is no partner but sees private details: %+v", u.Account, o)
			}
		}
		return len(offers) > 0
	}
	who := func(names ...string) *store.Audience { return &store.Audience{Restricted: true, Companies: names} }

	must(t, st.SetListing(ctx, *owner.ID, "servers", true, who("research")))
	must(t, st.Approve(ctx, *owner.ID, true))
	if !sees(friend) || sees(other) || sees(store.User{ID: &person, Account: "research"}) {
		t.Fatal("the wrong companies see the provider")
	}
	sees(owner) // a member who is not an admin
	admin := owner
	admin.CompanyAdmin = true
	m, err := st.Market(ctx, admin)
	must(t, err)
	if a := m.Mine.Audience; a == nil || !a.Restricted || len(a.Companies) != 1 || a.Companies[0] != "research" {
		t.Fatalf("the admin does not see the list: %+v", a)
	}

	// Asking anyway gets the same answer as for a company that does not exist,
	// also with a wrong version of the terms.
	for _, version := range []int{0, 7} {
		if err := st.RequestPartner(ctx, *owner.ID, "sales", "x", version); !errors.Is(err, store.ErrNotFound) {
			t.Fatal("a hidden provider answered: ", err)
		}
	}
	// Nor does it take their public jobs, or tell them when a machine is free.
	job := store.Job{Image: "x", CPU: 1, MemMB: 64, DiskMB: 1, TimeoutS: 30, Arch: "amd64", InputKey: "in", Public: true, AccountID: other.ID}
	hidden, err := st.CreateJob(ctx, job)
	must(t, err)
	if _, err := sched.Claim(ctx, node); !errors.Is(err, store.ErrNoJob) {
		t.Fatal("took the job of a company it hides from: ", err)
	}
	for _, u := range []store.User{friend, other} {
		must(t, st.AddWatch(ctx, u, store.Watch{CPU: 1, MemMB: 1}))
	}
	must(t, st.Tick(ctx))
	var told []int64
	must(t, st.DB.QueryRow(ctx, `SELECT array_agg(account_id) FROM notices WHERE kind='free'`).Scan(&told))
	if len(told) != 1 || told[0] != *friend.ID {
		t.Fatal("told the wrong companies: ", told)
	}

	// Saving without a list keeps it.
	must(t, st.SetListing(ctx, *owner.ID, "servers", true, nil))
	if sees(other) {
		t.Fatal("an older program opened the offer to everyone")
	}

	// Each of them hears of an invitation once, and only from an approved offer.
	invited := func() (n int) {
		must(t, st.Tick(ctx))
		must(t, st.DB.QueryRow(ctx, `SELECT count(*) FROM notices WHERE kind='invite' AND account_id=$1`, friend.ID).Scan(&n))
		return n
	}
	if n := invited(); n != 1 {
		t.Fatal("invitations: ", n)
	}

	// Declining takes it off the list. A second invitation is not announced.
	must(t, st.DeclineInvite(ctx, *owner.ID, "research"))
	if err := st.DeclineInvite(ctx, *owner.ID, "research"); !errors.Is(err, store.ErrNotFound) || sees(friend) {
		t.Fatal("declined, but still invited: ", err)
	}
	must(t, st.SetListing(ctx, *owner.ID, "servers", true, who("research")))
	if n := invited(); n != 1 {
		t.Fatal("told again: ", n)
	}

	// Accepting the terms is enough, but it must be the terms of today.
	if err := st.RequestPartner(ctx, *owner.ID, "research", "x", 7); !errors.Is(err, store.ErrTermsChanged) {
		t.Fatal("joined with other terms: ", err)
	}
	must(t, st.RequestPartner(ctx, *owner.ID, "research", "x", 0))
	m, err = st.Market(ctx, friend)
	must(t, err)
	if c := m.Companies[0]; c.Status != "partner" || c.Invited || c.AcceptedAt == nil || c.Agreement == nil {
		t.Fatalf("not a partner after accepting the invitation: %+v", c)
	}
	job.Public, job.AccountID = false, friend.ID
	_, err = st.CreateJob(ctx, job)
	must(t, err)
	lease, err := sched.Claim(ctx, node)
	must(t, err)
	must(t, sched.Complete(ctx, lease.ID, node, scheduler.Result{Success: true}, "out"))

	// A partner stays one when it leaves the list.
	must(t, st.SetListing(ctx, *owner.ID, "servers", true, who()))
	if !sees(friend) {
		t.Fatal("a partner lost sight of the provider")
	}
	// Ending it ends the invitation too, or the company could come back by itself.
	must(t, st.SetListing(ctx, *owner.ID, "servers", true, who("research")))
	must(t, st.EndPartner(ctx, *owner.ID, "research", false))
	if err := st.RequestPartner(ctx, *owner.ID, "research", "x", 0); !errors.Is(err, store.ErrNotFound) || sees(friend) {
		t.Fatal("came back after the partnership ended: ", err)
	}

	// Inviting works for an offer that everyone sees, too. Others still have to ask.
	must(t, st.SetListing(ctx, *owner.ID, "servers", true, &store.Audience{Companies: []string{"research"}}))
	for company, want := range map[string]bool{"research": true, "sales": false} {
		must(t, st.RequestPartner(ctx, *owner.ID, company, "x", 0))
		if joined, err := st.Partnered(ctx, *owner.ID, company); err != nil || joined != want {
			t.Fatal(company, joined, err)
		}
	}
	must(t, st.EndPartner(ctx, *owner.ID, "sales", false))

	// Opening it to all shows it, and its machine takes public jobs again.
	must(t, st.SetListing(ctx, *owner.ID, "servers", true, &store.Audience{}))

	// Its machines are sent only to who opens the company's page.
	idp := newIssuer(t)
	web := httptest.NewServer((&api.Server{Sched: scheduler.Scheduler{Store: st, Share: true}, AdminKey: "op", Secret: make([]byte, 32), SSO: api.NewSSO(idp.web.URL, "web")}).Handler())
	defer web.Close()
	token := signed(idp.key, idp.claims("sam", "sales", "consumer"))
	for query, want := range map[string]int{"": 0, "?company=x": 0, "?company=0": 0, fmt.Sprint("?company=", *other.ID): 0, fmt.Sprint("?company=", *owner.ID): 1} {
		req, _ := http.NewRequest("GET", web.URL+"/v1/capacity"+query, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := http.DefaultClient.Do(req)
		must(t, err)
		var got []store.Offer
		must(t, json.NewDecoder(res.Body).Decode(&got))
		res.Body.Close()
		if len(got) != want {
			t.Fatalf("%q: %d machines, not %d", query, len(got), want)
		}
	}
	if !sees(other) {
		t.Fatal("not visible to all")
	}
	if lease, err = sched.Claim(ctx, node); err != nil || lease.Job.ID != hidden {
		t.Fatal("public job: ", err)
	}
}
