package test

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"computemesh/internal/scheduler"
	"computemesh/internal/store"

	embedded "github.com/fergusstrange/embedded-postgres"
)

// An interruptible job gives way when its machine is reclaimed, moves to
// another one and is not charged for the interrupted run.
func TestReclaim(t *testing.T) {
	ctx := context.Background()
	pg := embedded.NewDatabase(embedded.DefaultConfig().Port(54396).RuntimePath(filepath.Join(t.TempDir(), "pg")))
	must(t, pg.Start())
	defer func() { must(t, pg.Stop()) }()
	st, err := store.Open(ctx, "postgres://postgres:postgres@localhost:54396/postgres", time.Minute)
	must(t, err)
	defer st.DB.Close()
	st.Pricing = &store.Pricing{FeePercent: 20}
	sched := scheduler.Scheduler{Store: st, Share: true}

	buyer, err := st.SSOAccount(ctx, "company:acme", "acme")
	must(t, err)
	seller, err := st.SSOAccount(ctx, "company:peter", "peter")
	must(t, err)
	owner := store.User{ID: &seller}
	machine := func(name string) int64 {
		must(t, st.CreateEnrollToken(ctx, owner, "enroll-"+name, 1, "", ""))
		id, err := st.Redeem(ctx, "enroll-"+name, store.Node{Owner: name, Arch: "amd64", CPU: 2, MemMB: 1024, DiskMB: 1024, Isolated: true}, "token-"+name)
		must(t, err)
		// A new machine is not shared, and cannot be until it has a price.
		if err := st.SetPrivate(ctx, owner, id, false); !errors.Is(err, store.ErrSetPrice) {
			t.Fatal("shared without a price: ", err)
		}
		must(t, st.SetPrice(ctx, owner, id, 3_600_000))
		must(t, st.SetPrivate(ctx, owner, id, false))
		must(t, st.SetSpotPrice(ctx, owner, id, 1_800_000))
		return id
	}
	first, second := machine("first"), machine("second")
	_, err = st.DB.Exec(ctx, `INSERT INTO partners (owner, company, accepted) VALUES ($1, 'acme', true)`, seller)
	must(t, err)
	must(t, st.Credit(ctx, buyer, 10_000_000))

	create := func(interruptible bool) int64 {
		id, err := st.CreateJob(ctx, store.Job{Image: "x", CPU: 1, MemMB: 64, DiskMB: 1, TimeoutS: 100, Arch: "amd64",
			InputKey: "in", AccountID: &buyer, Target: first, Interruptible: interruptible})
		must(t, err)
		return id
	}
	id := create(true)
	l, err := sched.Claim(ctx, first)
	must(t, err)
	must(t, sched.Renew(ctx, l.ID, first))

	// During the notice the job runs on and its agent is told when it ends.
	must(t, st.Reclaim(ctx, owner, first, 5*time.Minute))
	must(t, sched.Renew(ctx, l.ID, first))
	if at, err := sched.ReclaimAt(ctx, l.ID); err != nil || at == nil {
		t.Fatalf("no notice: %v %v", at, err)
	}
	// After it the job is taken off, and goes to the other machine.
	must(t, st.Reclaim(ctx, owner, first, 0))
	if err := sched.Renew(ctx, l.ID, first); !errors.Is(err, store.ErrLeaseGone) {
		t.Fatalf("still running: %v", err)
	}
	j, err := st.Job(ctx, id)
	must(t, err)
	if j.State != "pending" || j.Attempts != 0 || j.Target != 0 {
		t.Fatalf("after reclaim: %+v", j)
	}
	if _, err := sched.Claim(ctx, first); !errors.Is(err, store.ErrNoJob) {
		t.Fatalf("a reclaimed machine took a job: %v", err)
	}
	l, err = sched.Claim(ctx, second)
	must(t, err)
	must(t, sched.Complete(ctx, l.ID, second, scheduler.Result{Success: true, Seconds: 1}, "out"))
	b, err := st.Billing(ctx, store.User{ID: &buyer}, 10, 0)
	must(t, err)
	if b.Spent != 30_000 || b.Total != 2 { // one minute at the interruptible price, and the credit
		t.Fatalf("billing: %+v", b)
	}

	// A guaranteed job is not interrupted.
	must(t, st.Reclaim(ctx, owner, first, -1))
	create(false)
	l, err = sched.Claim(ctx, first)
	must(t, err)
	must(t, st.Reclaim(ctx, owner, first, 0))
	must(t, sched.Renew(ctx, l.ID, first))
	must(t, sched.Complete(ctx, l.ID, first, scheduler.Result{Success: true, Seconds: 1}, "out"))

	// A warned job that stops with an error is interrupted, not failed.
	must(t, st.Reclaim(ctx, owner, first, -1))
	id = create(true)
	l, err = sched.Claim(ctx, first)
	must(t, err)
	must(t, st.Reclaim(ctx, owner, first, 5*time.Minute))
	must(t, sched.Complete(ctx, l.ID, first, scheduler.Result{Success: false, Seconds: 1}, ""))
	j, err = st.Job(ctx, id)
	must(t, err)
	if j.State != "pending" || j.Attempts != 0 || j.Target != 0 {
		t.Fatalf("after a warned exit: %+v", j)
	}
	must(t, st.Reclaim(ctx, owner, first, -1))
	must(t, st.Cancel(ctx, id))

	// The customer keeps seeing the machine, with its deadline, until it is over.
	customer := store.User{ID: &buyer}
	offered := func(node int64) *store.Offer {
		list, err := st.Offers(ctx, customer)
		must(t, err)
		for _, o := range list {
			if o.ID == node {
				return &o
			}
		}
		return nil
	}
	must(t, st.Heartbeat(ctx, first, false, nil, 1))
	if o := offered(first); o == nil || o.EndsAt != nil {
		t.Fatalf("before: %+v", o)
	}
	must(t, st.Reclaim(ctx, owner, first, store.TakeBackNotice))
	if o := offered(first); o == nil || o.EndsAt == nil || time.Until(*o.EndsAt) > 121*time.Second || time.Until(*o.EndsAt) < 110*time.Second {
		t.Fatalf("during the notice: %+v", o)
	}
	must(t, st.Reclaim(ctx, owner, first, 0))
	if o := offered(first); o != nil {
		t.Fatalf("after the notice: %+v", o)
	}
	must(t, st.Reclaim(ctx, owner, first, -1))

	// Removing a machine gives every job the notice, an On demand one too.
	id = create(false)
	l, err = sched.Claim(ctx, first)
	must(t, err)
	must(t, sched.Renew(ctx, l.ID, first))
	// Meanwhile the owner sees that it is used, by whom and until when. The
	// operator, who sees every machine, does not learn who.
	for who, u := range map[string]store.User{"acme": owner, "": {}} {
		list, err := st.Nodes(ctx, u)
		must(t, err)
		i := slices.IndexFunc(list, func(n store.NodeSummary) bool { return n.ID == first })
		if r := list[i].Run; r == nil || r.Company != who || r.Own || r.Spot || r.CPU != 1 || r.EndsBy.Sub(r.Started) != 100*time.Second {
			t.Fatalf("the job on it, for %q: %+v", who, r)
		}
		if i := slices.IndexFunc(list, func(n store.NodeSummary) bool { return n.ID == second }); list[i].Run != nil || list[i].EarnedDay != 24_000 {
			t.Fatalf("an idle machine that earned: %+v %d", list[i].Run, list[i].EarnedDay)
		}
	}
	must(t, st.RemoveNode(ctx, owner, first, store.TakeBackNotice))
	must(t, sched.Expire(ctx))
	must(t, sched.Renew(ctx, l.ID, first))
	if at, err := sched.ReclaimAt(ctx, l.ID); err != nil || at == nil {
		t.Fatalf("the agent is not told: %v %v", at, err)
	}
	if at, err := st.JobEnds(ctx, id); err != nil || at == nil {
		t.Fatalf("the customer is not told: %v %v", at, err)
	}
	if list, _, err := st.Jobs(ctx, customer, store.JobFilter{Limit: 1}); err != nil || list[0].EndsAt == nil {
		t.Fatalf("job list: %+v %v", list, err)
	}
	if o := offered(first); o == nil || o.EndsAt == nil {
		t.Fatalf("gone from the customer's list at once: %+v", o)
	}
	var told string
	must(t, st.DB.QueryRow(ctx, `SELECT text FROM notices WHERE account_id=$1 AND kind='ending' ORDER BY id DESC LIMIT 1`, buyer).Scan(&told))
	if !strings.Contains(told, "being removed") {
		t.Fatal(told)
	}
	if _, err := st.CreateJob(ctx, store.Job{Image: "x", CPU: 1, MemMB: 64, DiskMB: 1, TimeoutS: 100, Arch: "amd64", InputKey: "in", AccountID: &buyer, Target: first}); !errors.Is(err, store.ErrGone) {
		t.Fatalf("a new job for a leaving machine: %v", err)
	}
	// It can be kept. Asking twice does not put the deadline off.
	must(t, st.RemoveNode(ctx, owner, first, -1))
	if at, err := st.JobEnds(ctx, id); err != nil || at != nil {
		t.Fatalf("kept, but the job still ends: %v %v", at, err)
	}
	must(t, st.RemoveNode(ctx, owner, first, 0))
	must(t, st.RemoveNode(ctx, owner, first, store.TakeBackNotice))
	if err := st.RemoveNode(ctx, owner, first, -1); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("kept after the notice: %v", err)
	}
	must(t, sched.Expire(ctx))
	if err := sched.Renew(ctx, l.ID, first); !errors.Is(err, store.ErrLeaseGone) {
		t.Fatalf("still running: %v", err)
	}
	if _, err := st.NodeByToken(ctx, "token-first"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("a removed machine can sign in: %v", err)
	}
	if j, err = st.Job(ctx, id); err != nil || j.State != "pending" || j.Attempts != 0 || j.Target != 0 {
		t.Fatalf("after removal: %+v %v", j, err)
	}

	// A machine lent for Spot only takes no On demand job from others.
	must(t, st.SetSpotOnly(ctx, owner, second, true))
	if _, err := sched.Claim(ctx, second); !errors.Is(err, store.ErrNoJob) {
		t.Fatalf("Spot only took an On demand job: %v", err)
	}
	if why, err := sched.Waiting(ctx, []int64{id}); err != nil || !strings.Contains(why[id], "Spot jobs only") {
		t.Fatalf("why it waits: %v %v", why, err)
	}
	must(t, st.SetSpotOnly(ctx, owner, second, false))
	l, err = sched.Claim(ctx, second)
	must(t, err)
	must(t, sched.Complete(ctx, l.ID, second, scheduler.Result{Success: true, Seconds: 1}, "out"))
	first = machine("third")
	must(t, st.Heartbeat(ctx, first, false, nil, 1))
	alerts(t, st, sched, owner, store.User{ID: &buyer}, first)

	// A server without On demand makes every job give way, whatever was asked.
	st.SpotOnly = true
	id = create(false)
	if j, err := st.Job(ctx, id); err != nil || !j.Interruptible {
		t.Fatalf("On demand on a Spot-only server: %+v %v", j, err)
	}
}
