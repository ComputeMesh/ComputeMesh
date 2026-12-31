package test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	embedded "github.com/fergusstrange/embedded-postgres"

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
	must(t, st.CreateEnrollToken(ctx, owner, "enroll", 1))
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

	// A partner stays one, and still sees the provider, when it leaves the list.
	must(t, st.RequestPartner(ctx, *owner.ID, "research", "x", 0))
	must(t, st.SetListing(ctx, *owner.ID, "servers", true, who()))
	if !sees(friend) {
		t.Fatal("a company that asked lost sight of the provider")
	}
	must(t, st.AcceptPartner(ctx, *owner.ID, "research", "x"))
	job.Public, job.AccountID = false, friend.ID
	_, err = st.CreateJob(ctx, job)
	must(t, err)
	lease, err := sched.Claim(ctx, node)
	must(t, err)
	must(t, sched.Complete(ctx, lease.ID, node, scheduler.Result{Success: true}, "out"))
	must(t, st.EndPartner(ctx, *owner.ID, "research"))
	if sees(friend) {
		t.Fatal("still visible after the partnership ended")
	}

	// Opening it to all shows it, and its machine takes public jobs again.
	must(t, st.SetListing(ctx, *owner.ID, "servers", true, &store.Audience{}))
	if !sees(other) {
		t.Fatal("not visible to all")
	}
	if lease, err = sched.Claim(ctx, node); err != nil || lease.Job.ID != hidden {
		t.Fatal("public job: ", err)
	}
}
