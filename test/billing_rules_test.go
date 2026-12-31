package test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"computemesh/internal/api"
	"computemesh/internal/scheduler"
	"computemesh/internal/store"

	embedded "github.com/fergusstrange/embedded-postgres"
)

// The operator chooses the fee and how time is billed. A job keeps the rules
// it was deployed with, and never costs more than was held for it.
func TestBillingRules(t *testing.T) {
	ctx := context.Background()
	pg := embedded.NewDatabase(embedded.DefaultConfig().Port(54431).RuntimePath(filepath.Join(t.TempDir(), "pg")))
	must(t, pg.Start())
	defer func() { must(t, pg.Stop()) }()
	st, err := store.Open(ctx, "postgres://postgres:postgres@localhost:54431/postgres", time.Minute)
	must(t, err)
	defer st.DB.Close()
	st.Pricing = &store.Pricing{FeePercent: 15}
	sched := scheduler.Scheduler{Store: st, Share: true}
	web := httptest.NewServer((&api.Server{Sched: sched, AdminKey: "operator-key"}).Handler())
	defer web.Close()
	call := func(method, path, body string) (int, string) {
		req, err := http.NewRequest(method, web.URL+path, strings.NewReader(body))
		must(t, err)
		req.Header.Set("Authorization", "Bearer operator-key")
		res, err := http.DefaultClient.Do(req)
		must(t, err)
		defer res.Body.Close()
		out, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(out)
	}
	rules := func(want store.Pricing) {
		t.Helper()
		_, out := call("GET", "/v1/me", "")
		var me struct{ Pricing store.Pricing }
		must(t, json.Unmarshal([]byte(out), &me))
		if me.Pricing != want {
			t.Fatalf("rules %+v, want %+v", me.Pricing, want)
		}
	}
	set := func(fee, unit, least int) int {
		code, _ := call("POST", "/v1/billing/rules", fmt.Sprintf(`{"fee_percent":%d,"unit":%d,"least":%d}`, fee, unit, least))
		return code
	}

	buyer, err := st.SSOAccount(ctx, "company:acme", "acme")
	must(t, err)
	seller, err := st.SSOAccount(ctx, "company:peter", "peter")
	must(t, err)
	owner := store.User{ID: &seller}
	must(t, st.CreateEnrollToken(ctx, owner, "enroll", 1, "", ""))
	node, err := st.Redeem(ctx, "enroll", store.Node{Owner: "p", Arch: "amd64", CPU: 2, MemMB: 1024, DiskMB: 1024, Isolated: true}, "node")
	must(t, err)
	must(t, st.SetPrice(ctx, owner, node, 3_600_000)) // 1000 a second
	must(t, st.SetPrivate(ctx, owner, node, false))
	_, err = st.DB.Exec(ctx, `INSERT INTO partners (owner, company, accepted) VALUES ($1, 'acme', true)`, seller)
	must(t, err)
	must(t, st.Credit(ctx, buyer, 100_000_000))

	deploy := func(limit int) int64 {
		t.Helper()
		id, err := st.CreateJob(ctx, store.Job{Image: "x", CPU: 1, MemMB: 64, DiskMB: 1, TimeoutS: limit, Arch: "amd64", InputKey: "in", AccountID: &buyer, Target: node})
		must(t, err)
		return id
	}
	// finish runs the waiting job for so long, and checks what was held, paid and earned.
	finish := func(name string, seconds, held, cost, earned int64) {
		t.Helper()
		before, err := st.Billing(ctx, store.User{ID: &buyer}, 1, 0)
		must(t, err)
		was, err := st.Billing(ctx, owner, 1, 0)
		must(t, err)
		l, err := sched.Claim(ctx, node)
		must(t, err)
		_, err = st.DB.Exec(ctx, `UPDATE leases SET started_at = now() - $2 * interval '1 second' WHERE id=$1`, l.ID, seconds+5)
		must(t, err)
		must(t, sched.Complete(ctx, l.ID, node, scheduler.Result{Success: true, Seconds: float64(seconds)}, "out"))
		after, err := st.Billing(ctx, store.User{ID: &buyer}, 1, 0)
		must(t, err)
		now, err := st.Billing(ctx, owner, 1, 0)
		must(t, err)
		if before.Reserved != held || before.Balance-after.Balance != cost || now.Balance-was.Balance != earned || cost > held {
			t.Fatalf("%s: held %d, paid %d, earned %d; want %d, %d, %d", name, before.Reserved, before.Balance-after.Balance, now.Balance-was.Balance, held, cost, earned)
		}
	}

	// Each started minute counts, until the operator says otherwise.
	rules(store.Pricing{FeePercent: 15, Unit: 60, Least: 60})
	deploy(3600)
	finish("a second", 1, 3_600_000, 60_000, 51_000)
	deploy(3600)
	finish("one minute", 60, 3_600_000, 60_000, 51_000)
	deploy(3600)
	finish("one minute and a second", 61, 3_600_000, 120_000, 102_000)
	deploy(3600)
	finish("two minutes", 120, 3_600_000, 120_000, 102_000)
	deploy(3600)
	finish("a second more", 121, 3_600_000, 180_000, 153_000)
	deploy(90)
	finish("to its limit", 90, 120_000, 120_000, 102_000)

	for _, bad := range [][3]int{{-1, 60, 60}, {51, 60, 60}, {15, 0, 60}, {15, 7, 60}, {15, 60, -60}, {15, 60, 90}, {15, 60, 7200}} {
		if code := set(bad[0], bad[1], bad[2]); code != 400 {
			t.Fatalf("rules %v: %d", bad, code)
		}
	}
	// A job from before a change keeps its rules and its fee.
	deploy(3600)
	if code := set(10, 1, 0); code != 200 {
		t.Fatal("not set: ", code)
	}
	rules(store.Pricing{FeePercent: 10, Unit: 1})
	finish("deployed before", 61, 3_600_000, 120_000, 102_000)
	deploy(3600)
	finish("per second", 7, 3_600_000, 7_000, 6_300)
	set(20, 60, 300)
	deploy(120)
	finish("five minutes at least", 10, 300_000, 300_000, 240_000)
	set(0, 3600, 60)
	deploy(3601)
	finish("per hour, no fee", 3601, 7_200_000, 7_200_000, 7_200_000)

	// Each company is told of each change once; the same rules again are none.
	set(0, 3600, 60)
	var told, companies int
	must(t, st.DB.QueryRow(ctx, `SELECT count(*), count(DISTINCT account_id) FROM notices WHERE title='The billing rules have changed'`).Scan(&told, &companies))
	if told != 6 || companies != 2 {
		t.Fatalf("%d notices to %d companies", told, companies)
	}
}
