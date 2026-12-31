package test

import (
	"context"
	"testing"

	"computemesh/internal/scheduler"
	"computemesh/internal/store"
)

// A raised price waits for the customer, who is also told when a job loses its
// machine. It runs inside TestReclaim's database.
func alerts(t *testing.T, st *store.Store, sched scheduler.Scheduler, owner, buyer store.User, node int64) {
	ctx := context.Background()
	_, err := st.DB.Exec(ctx, `UPDATE jobs SET state='cancelled'; UPDATE leases SET active=false; DELETE FROM notices; DELETE FROM agreed_prices`)
	must(t, err)
	must(t, st.SetSpotPrice(ctx, owner, node, 0))
	must(t, st.SetPrice(ctx, owner, node, 3_600_000))
	price := func() (p int64) {
		must(t, st.DB.QueryRow(ctx, `SELECT price_for($1, $2, false)`, node, buyer.ID).Scan(&p))
		return p
	}
	must(t, st.SetPrice(ctx, owner, node, 7_200_000))
	list, changes, err := st.Alerts(ctx, buyer)
	must(t, err)
	if price() != 3_600_000 || len(changes) != 1 || changes[0].NewPrice != 7_200_000 || len(list) == 0 || list[0].Kind != "price" {
		t.Fatalf("raised: pays %d, %+v %+v", price(), changes, list)
	}
	if err := st.AcceptPrice(ctx, buyer, node, 5_000_000, 5_000_000); err == nil {
		t.Fatal("accepted a price that was not offered")
	}
	must(t, st.AcceptPrice(ctx, buyer, node, 7_200_000, 7_200_000))
	if price() != 7_200_000 {
		t.Fatal("after accepting: ", price())
	}
	// A lower price needs nobody's yes.
	must(t, st.SetPrice(ctx, owner, node, 1_800_000))
	if _, changes, err = st.Alerts(ctx, buyer); err != nil || len(changes) != 0 || price() != 1_800_000 {
		t.Fatal("lowered: ", price(), changes, err)
	}

	job, err := st.CreateJob(ctx, store.Job{Image: "x", CPU: 1, MemMB: 64, DiskMB: 1, TimeoutS: 100, Arch: "amd64", InputKey: "in", AccountID: buyer.ID, Target: node})
	must(t, err)
	l, err := sched.Claim(ctx, node)
	must(t, err)
	must(t, sched.Release(ctx, l.ID, node))
	list, _, err = st.Alerts(ctx, buyer)
	must(t, err)
	if list[0].Kind != "stopped" {
		t.Fatalf("job %d lost its machine unannounced: %+v", job, list)
	}
	// One is read alone, and nobody reads another company's.
	unread := func() (n int) {
		list, _, err := st.Alerts(ctx, buyer)
		must(t, err)
		for _, a := range list {
			if !a.Read {
				n++
			}
		}
		return n
	}
	before := unread()
	must(t, st.ReadAlerts(ctx, owner, list[0].ID))
	if unread() != before {
		t.Fatal("the owner read the customer's notice")
	}
	must(t, st.ReadAlerts(ctx, buyer, list[0].ID))
	if now, _, err := st.Alerts(ctx, buyer); err != nil || !now[0].Read || unread() != before-1 {
		t.Fatalf("one notice read: %d of %d left, %v", unread(), before, err)
	}
	must(t, st.ReadAlerts(ctx, buyer, 0))
	if unread() != 0 {
		t.Fatal("some are still unread")
	}
	// Others see none of it.
	if other, _, err := st.Alerts(ctx, owner); err != nil || len(other) != 0 {
		t.Fatal("the owner read the customer's notices: ", other, err)
	}
}
