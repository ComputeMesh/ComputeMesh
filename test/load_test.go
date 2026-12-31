package test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"computemesh/internal/api"
	"computemesh/internal/scheduler"
	"computemesh/internal/store"

	embedded "github.com/fergusstrange/embedded-postgres"
)

// Everybody who sees a machine sees how much it was online. Its load is for its
// owner only.
func TestUptimeAndLoad(t *testing.T) {
	ctx := context.Background()
	pg := embedded.NewDatabase(embedded.DefaultConfig().Port(54433).RuntimePath(filepath.Join(t.TempDir(), "pg")))
	must(t, pg.Start())
	defer func() { must(t, pg.Stop()) }()
	st, err := store.Open(ctx, "postgres://postgres:postgres@localhost:54433/postgres", time.Minute)
	must(t, err)
	defer st.DB.Close()
	sched := scheduler.Scheduler{Store: st, Share: true}
	company := func(name string) store.User {
		id, err := st.SSOAccount(ctx, "company:"+name, name)
		must(t, err)
		return store.User{ID: &id, Account: name, Company: true, Provider: true}
	}
	owner, other := company("it"), company("sales")
	must(t, st.CreateEnrollToken(ctx, owner, "enroll", 1, "", ""))
	node, err := st.Redeem(ctx, "enroll", store.Node{Owner: "it", Arch: "amd64", CPU: 4, MemMB: 2048, DiskMB: 1024, Isolated: true}, api.Hash("secret"))
	must(t, err)
	must(t, st.SetListing(ctx, *owner.ID, "servers", true, nil))
	must(t, st.Approve(ctx, *owner.ID, true))

	run := func(sql string, args ...any) {
		t.Helper()
		_, err := st.DB.Exec(ctx, sql, args...)
		must(t, err)
	}
	up := func() *store.Up {
		t.Helper()
		run(`UPDATE nodes SET up_at=NULL`)
		run(`UPDATE uptime SET last_at=last_at - interval '1 minute'`) // the next tick is a new minute
		must(t, st.Tick(ctx))
		list, err := st.Nodes(ctx, owner)
		must(t, err)
		offers, err := sched.Offers(ctx, other)
		must(t, err)
		if len(offers) != 1 || (offers[0].Up == nil) != (list[0].Up == nil) {
			t.Fatalf("others do not see the same: %+v", offers)
		}
		return list[0].Up
	}
	// Two heartbeats in one minute count once.
	must(t, st.Heartbeat(ctx, node, false, nil, 0))
	run(`UPDATE node_days SET last_at=date_trunc('minute', now())`)
	must(t, st.Heartbeat(ctx, node, false, nil, 0))
	var minutes int
	must(t, st.DB.QueryRow(ctx, `SELECT sum(minutes) FROM node_days`).Scan(&minutes))
	if minutes > 2 { // 2 if a minute began in between
		t.Fatal("minutes counted: ", minutes)
	}
	if u := up(); u == nil || u.Percent != nil || len(u.Days) != 1 {
		t.Fatalf("a new machine already has a percentage: %+v", u)
	}

	// Ten days ago: one day half offline, one day in which the server itself
	// worked half the time, one day of announced maintenance.
	run(`DELETE FROM node_days`)
	run(`UPDATE nodes SET up_since=((now() AT TIME ZONE 'UTC')::date - 10)::timestamp AT TIME ZONE 'UTC'`)
	run(`INSERT INTO uptime (day, minutes, last_at, since) SELECT (now() AT TIME ZONE 'UTC')::date - g, CASE WHEN g=4 THEN 720 ELSE 1440 END, now() - interval '1 day', now() FROM generate_series(1, 10) g`)
	run(`INSERT INTO node_days (node_id, day, minutes, excused) SELECT $1, (now() AT TIME ZONE 'UTC')::date - g, CASE WHEN g IN (3, 4) THEN 720 WHEN g=2 THEN 0 ELSE 1440 END, CASE WHEN g=2 THEN 1440 ELSE 0 END FROM generate_series(1, 10) g`, node)
	u := up()
	if u == nil || u.Percent == nil || len(u.Days) != 11 {
		t.Fatalf("no percentage after ten days: %+v", u)
	}
	if d := u.Days; *d[0] != 100 || *d[6] != 100 || *d[7] != 50 || d[8] != nil || *d[9] != 100 {
		out, _ := json.Marshal(u)
		t.Fatalf("the days are wrong: %s", out)
	}
	if *u.Percent < 80 || *u.Percent > 95 {
		t.Fatal("the percentage is wrong: ", *u.Percent)
	}
	// Offline in announced maintenance is excused, offline without it is not.
	excused := func() (n int) {
		up()
		must(t, st.DB.QueryRow(ctx, `SELECT COALESCE(sum(excused), 0) FROM node_days WHERE day=(now() AT TIME ZONE 'UTC')::date`).Scan(&n))
		return n
	}
	run(`UPDATE nodes SET maint_from=now() - interval '1 hour', maint_to=now() + interval '1 hour'`)
	if n := excused(); n != 0 {
		t.Fatal("excused although online: ", n)
	}
	run(`UPDATE uptime SET last_at=last_at - interval '1 minute'`)
	run(`UPDATE nodes SET last_heartbeat=now() - interval '2 minutes'`)
	must(t, st.Tick(ctx))
	must(t, st.DB.QueryRow(ctx, `SELECT COALESCE(sum(excused), 0) FROM node_days WHERE day=(now() AT TIME ZONE 'UTC')::date`).Scan(&minutes))
	if minutes != 1 {
		t.Fatal("maintenance was not excused: ", minutes)
	}

	// The agent's figures, over HTTP: wrong ones are cut to what is possible.
	web := httptest.NewServer((&api.Server{Sched: sched, AdminKey: "op", Secret: make([]byte, 32)}).Handler())
	defer web.Close()
	beat := func(body string) int {
		t.Helper()
		req, _ := http.NewRequest("POST", fmt.Sprintf("%s/v1/nodes/%d/heartbeat", web.URL, node), bytes.NewReader([]byte(body)))
		req.Header.Set("Authorization", "Bearer secret")
		res, err := http.DefaultClient.Do(req)
		must(t, err)
		res.Body.Close()
		return res.StatusCode
	}
	if code := beat(`{"load":null}`); code != 200 {
		t.Fatal("without figures: ", code)
	}
	if code := beat(`{"load":{"cpu":250,"mem":-3,"disk":40.5,"io":12}}`); code != 200 {
		t.Fatal("with figures: ", code)
	}
	list, err := st.Loads(ctx, owner, node)
	must(t, err)
	if len(list) != 1 || list[0].CPU == nil || *list[0].CPU != 100 || *list[0].Mem != 0 || *list[0].Disk != 40.5 || *list[0].IO != 12 || list[0].GPU != nil {
		t.Fatalf("the figures are wrong: %+v", list)
	}
	for name, who := range map[string]store.User{"another company": other, "the operator": {Provider: true}} {
		if _, err := st.Loads(ctx, who, node); !errors.Is(err, store.ErrNotFound) {
			t.Fatal(name, " sees the load: ", err)
		}
	}
	// A day later they are gone.
	run(`UPDATE node_load SET at=now() - interval '25 hours'`)
	up()
	must(t, st.DB.QueryRow(ctx, `SELECT count(*) FROM node_load`).Scan(&minutes))
	if minutes != 0 {
		t.Fatal("old figures are kept")
	}
}
