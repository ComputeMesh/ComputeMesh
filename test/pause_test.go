package test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	embedded "github.com/fergusstrange/embedded-postgres"

	"computemesh/internal/scheduler"
	"computemesh/internal/store"
)

// A provider pauses a partner, lets it go on, and stops sharing. Each time its
// running jobs finish, unless the provider stops them after the notice.
func TestPausePartner(t *testing.T) {
	ctx := context.Background()
	pg := embedded.NewDatabase(embedded.DefaultConfig().Port(54382).RuntimePath(filepath.Join(t.TempDir(), "pg")))
	must(t, pg.Start())
	defer func() { must(t, pg.Stop()) }()
	st, err := store.Open(ctx, "postgres://postgres:postgres@localhost:54382/postgres", time.Minute)
	must(t, err)
	defer st.DB.Close()
	sched := scheduler.Scheduler{Store: st, Share: true, Community: true}

	company := func(name string) store.User {
		id, err := st.SSOAccount(ctx, "company:"+name, name)
		must(t, err)
		return store.User{ID: &id, Account: name, Company: true, CompanyAdmin: true}
	}
	owner, buyer, other := company("peter"), company("acme"), company("beta")
	must(t, st.CreateEnrollToken(ctx, owner, "enroll", 1, "", ""))
	node, err := st.Redeem(ctx, "enroll", store.Node{Owner: "it", Arch: "amd64", CPU: 4, MemMB: 2048, DiskMB: 1024, Isolated: true}, "node")
	must(t, err)
	must(t, st.SetPrivate(ctx, owner, node, false))
	must(t, st.Heartbeat(ctx, node, false, nil, 0))
	_, err = st.DB.Exec(ctx, `INSERT INTO listings (account_id, about) VALUES ($1, 'x') ON CONFLICT DO NOTHING`, owner.ID)
	must(t, err)
	for _, c := range []string{"acme", "beta"} {
		_, err = st.DB.Exec(ctx, `INSERT INTO partners (owner, company, accepted) VALUES ($1, $2, true)`, owner.ID, c)
		must(t, err)
	}
	create := func(u store.User, public bool) int64 {
		t.Helper()
		id, err := st.CreateJob(ctx, store.Job{Image: "x", CPU: 1, MemMB: 64, DiskMB: 1, TimeoutS: 100, Arch: "amd64", InputKey: "in", AccountID: u.ID, Public: public})
		must(t, err)
		return id
	}
	claim := func(want int64) store.Lease {
		t.Helper()
		l, err := sched.Claim(ctx, node)
		if want == 0 {
			if !errors.Is(err, store.ErrNoJob) {
				t.Fatalf("took a job: %+v %v", l, err)
			}
			return l
		}
		must(t, err)
		if l.Job.ID != want {
			t.Fatalf("took job %d, not %d", l.Job.ID, want)
		}
		return l
	}
	seen := func() store.Request {
		t.Helper()
		m, err := st.Market(ctx, owner)
		must(t, err)
		for _, r := range m.Incoming {
			if r.Company == "acme" {
				return r
			}
		}
		return store.Request{}
	}
	notices := func(kind, text string) (n int) {
		t.Helper()
		must(t, st.DB.QueryRow(ctx, `SELECT count(*) FROM notices WHERE account_id=$1 AND kind=$2 AND title || text LIKE '%' || $3 || '%'`, buyer.ID, kind, text).Scan(&n))
		return n
	}

	// Paused: what runs goes on, nothing new starts, not even a public job.
	first := create(buyer, false)
	l := claim(first)
	must(t, st.PausePartner(ctx, *owner.ID, "acme", true, false))
	must(t, st.PausePartner(ctx, *owner.ID, "acme", true, false)) // told once
	if r := seen(); !r.Paused || !r.Accepted || r.Running != 1 {
		t.Fatalf("paused: %+v", r)
	}
	if at, err := sched.ReclaimAt(ctx, l.ID); err != nil || at != nil {
		t.Fatalf("a running job was stopped: %v %v", at, err)
	}
	if n := notices("partner", "paused sharing with you"); n != 1 {
		t.Fatalf("told %d times", n)
	}
	must(t, sched.Complete(ctx, l.ID, node, scheduler.Result{Success: true, Seconds: 1}, "out"))
	waits := create(buyer, false)
	create(buyer, true)
	theirs := create(other, false) // another partner is not affected
	must(t, sched.Complete(ctx, claim(theirs).ID, node, scheduler.Result{Success: true, Seconds: 1}, "out"))
	claim(0)
	why, err := sched.Waiting(ctx, []int64{waits})
	must(t, err)
	if !strings.Contains(why[waits], "paused sharing") {
		t.Fatalf("reason: %q", why[waits])
	}
	if offers, err := st.Offers(ctx, buyer); err != nil || len(offers) != 0 {
		t.Fatalf("a paused partner is offered %d machines: %v", len(offers), err)
	}
	if m, err := st.Market(ctx, buyer); err != nil || len(m.Companies) != 1 || !m.Companies[0].Paused || m.Companies[0].Status != "partner" {
		t.Fatalf("the consumer sees %+v %v", m.Companies, err)
	}

	// On again, and then paused with its running job: that gets the notice, and
	// going on in time keeps it.
	must(t, st.PausePartner(ctx, *owner.ID, "acme", false, false))
	l = claim(waits)
	must(t, st.PausePartner(ctx, *owner.ID, "acme", true, true))
	at, err := sched.ReclaimAt(ctx, l.ID)
	must(t, err)
	if at == nil || time.Until(*at) > 121*time.Second || time.Until(*at) < 110*time.Second {
		t.Fatalf("notice: %v", at)
	}
	if n := notices("ending", "stops sharing with you"); n != 1 {
		t.Fatalf("warned %d times", n)
	}
	must(t, st.PausePartner(ctx, *owner.ID, "acme", false, false))
	if at, err := sched.ReclaimAt(ctx, l.ID); err != nil || at != nil {
		t.Fatalf("still stops: %v %v", at, err)
	}

	// Ended with its running job: after the notice the run is over, free of
	// charge, and the job waits for another machine.
	must(t, st.EndPartner(ctx, *owner.ID, "acme", true))
	must(t, sched.Renew(ctx, l.ID, node))
	_, err = st.DB.Exec(ctx, `UPDATE leases SET stop_at=now() WHERE id=$1`, l.ID)
	must(t, err)
	if err := sched.Renew(ctx, l.ID, node); !errors.Is(err, store.ErrLeaseGone) {
		t.Fatalf("still running: %v", err)
	}
	j, err := st.Job(ctx, waits)
	must(t, err)
	if j.State != "pending" || j.Attempts != 0 {
		t.Fatalf("after the end: %+v", j)
	}
	if r := seen(); r.Company != "" {
		t.Fatalf("still a partner: %+v", r)
	}

	// Only partners can be paused.
	for _, c := range []string{"acme", "nobody"} {
		if err := st.PausePartner(ctx, *owner.ID, c, true, true); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("paused %s: %v", c, err)
		}
	}
}
