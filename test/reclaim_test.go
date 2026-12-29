package test

import (
	"context"
	"errors"
	"path/filepath"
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
		must(t, st.CreateEnrollToken(ctx, owner, "enroll-"+name))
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
	alerts(t, st, sched, owner, store.User{ID: &buyer}, first)
}
