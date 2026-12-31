package test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"computemesh/internal/scheduler"
	"computemesh/internal/store"

	embedded "github.com/fergusstrange/embedded-postgres"
)

// Several machines of one kind are booked together: all or none, in one round.
// Then each is paid for, fails and ends on its own, and jobs use whichever is free.
func TestBookingGroup(t *testing.T) {
	ctx := context.Background()
	pg := embedded.NewDatabase(embedded.DefaultConfig().Port(54370).RuntimePath(filepath.Join(t.TempDir(), "pg")))
	must(t, pg.Start())
	defer func() { must(t, pg.Stop()) }()
	st, err := store.Open(ctx, "postgres://postgres:postgres@localhost:54370/postgres", time.Minute)
	must(t, err)
	defer st.DB.Close()
	st.Pricing, st.SpotOnly, st.Secret = &store.Pricing{FeePercent: 20}, true, make([]byte, 32)
	sched := scheduler.Scheduler{Store: st, Share: true}
	exec := func(sql string, args ...any) { t.Helper(); _, err := st.DB.Exec(ctx, sql, args...); must(t, err) }
	number := func(sql string, args ...any) (n int64) {
		t.Helper()
		must(t, st.DB.QueryRow(ctx, sql, args...).Scan(&n))
		return n
	}
	want := func(err, target error, what string) {
		t.Helper()
		if !errors.Is(err, target) {
			t.Fatalf("%s: %v", what, err)
		}
	}

	company := func(name string) store.User {
		id, err := st.SSOAccount(ctx, "company:"+name, name)
		must(t, err)
		must(t, st.Credit(ctx, id, 200*euro))
		return store.User{ID: &id, Name: name, Account: name, Company: true, CompanyAdmin: true, Consumer: true, Provider: true}
	}
	acme, peter, rival := company("acme"), company("peter"), company("rival")
	exec(`INSERT INTO partners (owner, company, accepted) VALUES ($1, 'acme', true), ($1, 'rival', true)`, peter.ID)
	var nodes []int64
	for _, name := range []string{"a", "b", "c", "d", "big"} {
		n := store.Node{Owner: name, Arch: "amd64", CPU: 2, MemMB: 1024 + len(nodes), DiskMB: 1024, Isolated: true}
		if name == "big" {
			n.CPU = 8
		}
		must(t, st.CreateEnrollToken(ctx, peter, "enroll-"+name, 1, "", ""))
		id, err := st.Redeem(ctx, "enroll-"+name, n, "token-"+name)
		must(t, err)
		must(t, st.SetPrice(ctx, peter, id, euro/10))
		must(t, st.SetPrivate(ctx, peter, id, false))
		nodes = append(nodes, id)
	}
	a, b, c, d, big := nodes[0], nodes[1], nodes[2], nodes[3], nodes[4]
	run := func(offline ...int64) {
		t.Helper()
		for _, n := range nodes {
			if len(offline) == 0 || offline[0] != n {
				must(t, st.Heartbeat(ctx, n, false, nil, 1))
			}
		}
		must(t, sched.Expire(ctx))
	}
	pass := func(d time.Duration) {
		exec(`UPDATE bookings SET starts_at=starts_at-$1::interval, ends_at=ends_at-$1::interval, answer_by=answer_by-$1::interval, down_since=down_since-$1::interval, created_at=created_at-$1::interval`, d.String())
	}
	balance := func(u store.User) int64 { b, err := st.Billing(ctx, u, 1, 0); must(t, err); return b.Balance }
	list := func(u store.User, group int64) (out []store.Booking) {
		all, err := st.Bookings(ctx, u)
		must(t, err)
		for _, b := range all {
			if b.Group == group {
				out = append(out, b)
			}
		}
		return out
	}
	terms := func(auto bool, node int64, same bool) {
		t.Helper()
		x := store.BookTerms{Auto: auto, Prices: []store.BookPrice{{Days: 1, Start: 2 * euro, Least: euro}}, GroupFrom: 3, GroupOff: 10}
		if wrong := store.CheckTerms(x); wrong != "" {
			t.Fatal(wrong)
		}
		must(t, st.SetBooking(ctx, peter, node, true, x, same))
	}
	ask := func(u store.User, node int64, count, days int, price int64) (store.Asked, error) {
		return st.AskBooking(ctx, u, "x", node, store.BookingAsk{Count: count, Days: days, Price: price})
	}
	run()
	terms(true, a, true)

	// All or none, and only of one kind.
	_, err = ask(acme, a, 5, 10, 90*euro)
	want(err, store.ErrFewFree, "five of four machines")
	_, err = ask(acme, big, 2, 10, 90*euro)
	want(err, store.ErrFewFree, "two of a kind there is one of")
	must(t, st.Credit(ctx, *acme.ID, -160*euro)) // enough for three of the four
	_, err = ask(acme, a, 4, 10, 72*euro)
	want(err, store.ErrBookFunds, "more than the credit")
	must(t, st.Credit(ctx, *acme.ID, 160*euro))
	if n := number(`SELECT count(*) FROM bookings`); n != 0 {
		t.Fatal("half a group stayed: ", n)
	}
	// Together: only those of the connected group whose agents can connect jobs.
	link := func(ids ...int64) {
		for _, x := range ids {
			exec(`UPDATE nodes SET pool='rack', link_group=12345, link_asked=now(), wires=true, links=(SELECT jsonb_agg(jsonb_build_object('id', i, 'ok', true, 'ms', 1, 'mbps', 900)) FROM unnest($2::bigint[]) i WHERE i<>$1) WHERE id=$1`, x, ids)
		}
	}
	together := func(node int64, count int) error {
		_, err := st.AskBooking(ctx, acme, "x", node, store.BookingAsk{Count: count, Days: 1, Price: euro, Together: true})
		return err
	}
	want(together(a, 2), store.ErrNotTogether, "together without a group")
	link(a, b, c)
	want(together(a, 4), store.ErrNotTogether, "four of a group of three, with a free twin outside")
	want(together(d, 2), store.ErrNotTogether, "one outside the group")
	exec(`UPDATE nodes SET wires=false WHERE id=$1`, c)
	want(together(a, 3), store.ErrNotTogether, "one that cannot connect jobs")
	if n := number(`SELECT count(*) FROM bookings`); n != 0 {
		t.Fatal("a refused group stayed: ", n)
	}
	exec(`UPDATE nodes SET pool='', links=NULL, link_asked=NULL, link_group=0, wires=false`)

	// Ten percent less for three: from 27 euros, not 30. One try for the whole kind.
	low, err := ask(acme, a, 3, 10, 27*euro-euro/100)
	must(t, err)
	if !low.Refused || len(list(peter, low.ID)) != 0 || len(list(acme, low.ID)) != 3 {
		t.Fatalf("a price that is too low: %+v", low)
	}
	_, err = ask(acme, d, 1, 10, 11*euro)
	want(err, store.ErrOneTry, "another price for its twin")

	// The start price, with the group's discount: 54 euros in parts that add up.
	got, err := ask(acme, b, 3, 10, 100*euro)
	must(t, err)
	mine := list(acme, got.ID)
	if !got.Booked || len(mine) != 3 || mine[0].Price+mine[1].Price+mine[2].Price != 54*euro || got.Nodes[0] != b || got.Nodes[1] != a || got.Nodes[2] != c {
		t.Fatalf("a group: %+v %+v", got, mine)
	}
	if n := number(`SELECT count(*) FROM notices WHERE title LIKE '3 machines (%are booked'`); n != 2 {
		t.Fatal("notices about one agreement: ", n)
	}
	if share := number(`SELECT count(*) FROM booking_offers WHERE price % 10000 <> 0`); share != 0 {
		t.Fatal("parts of a cent")
	}
	run()
	if left := balance(acme); left < 200*euro-378*euro/10-10 || left > 200*euro-378*euro/10+10 {
		t.Fatal("after the first week of all three: ", left)
	}
	if n := number(`SELECT count(*) FROM notices WHERE title LIKE 'Your booking of 3 machines%has started'`); n != 1 {
		t.Fatal("told of the start: ", n)
	}

	// Jobs for any of them go to whichever is free, and to no machine outside.
	job := func(node int64, spread bool) int64 {
		t.Helper()
		id, err := st.CreateJob(ctx, store.Job{Image: "x", CPU: 1, MemMB: 64, DiskMB: 1, TimeoutS: 3600, Arch: "amd64", InputKey: "in", AccountID: acme.ID, Target: node, Spread: spread})
		must(t, err)
		return id
	}
	claim := func(node int64) store.Lease {
		t.Helper()
		l, err := sched.Claim(ctx, node)
		must(t, err)
		must(t, sched.Renew(ctx, l.ID, node))
		return l
	}
	fixed := job(b, false)
	first, second, third := job(b, true), job(b, true), job(b, true)
	_, err = sched.Claim(ctx, d)
	want(err, store.ErrNoJob, "a machine that is not booked")
	onA, onB, onC := claim(a), claim(b), claim(c)
	if onA.Job.ID != first || onB.Job.ID != fixed || onC.Job.ID != second {
		t.Fatalf("jobs %d, %d and %d", onA.Job.ID, onB.Job.ID, onC.Job.ID)
	}
	if why, err := sched.Waiting(ctx, []int64{third}); err != nil || !strings.Contains(why[third], "next free machine of your booking") {
		t.Fatalf("why it waits: %v %v", why, err)
	}

	// One machine is taken back: its job goes on with the others, which stay booked.
	var ofA int64
	for _, x := range mine {
		if x.Node == a {
			ofA = x.ID
		}
	}
	must(t, st.EndBooking(ctx, peter, ofA, true, false))
	pass(2*time.Minute + time.Second)
	run()
	if j, err := st.Job(ctx, first); err != nil || j.State != "pending" || balance(acme) < 200*euro-378*euro/10+12*euro {
		t.Fatalf("its job: %+v, credit %d, %v", j, balance(acme), err)
	}
	must(t, sched.Complete(ctx, onC.ID, c, scheduler.Result{Success: true, Seconds: 9}, "out"))
	if l := claim(c); l.Job.ID != first {
		t.Fatal("not picked up by the machine that is free: ", l.Job.ID)
	}
	if n := number(`SELECT count(*) FROM bookings WHERE state='booked'`); n != 2 {
		t.Fatal("still booked: ", n)
	}

	// The rest ends together, with one notice, and so do the jobs left over.
	must(t, st.EndBooking(ctx, acme, got.ID, false, true))
	want(st.EndBooking(ctx, acme, got.ID, false, true), store.ErrNoticeGiven, "ending all twice")
	if n := number(`SELECT count(*) FROM notices WHERE title LIKE 'The booking of 2 machines%ends early'`); n != 2 {
		t.Fatal("told of the end: ", n)
	}
	pass(7*24*time.Hour + time.Minute)
	run()
	for _, id := range []int64{first, third, fixed} {
		if j, err := st.Job(ctx, id); err != nil || j.State != "cancelled" {
			t.Fatalf("a job outlives its bookings: %+v %v", j, err)
		}
	}

	// By hand: the owner accepts all of a request at once. A request that loses
	// one machine to somebody else ends as a whole.
	terms(false, a, true)
	pass(24 * time.Hour)
	run()
	wish, err := ask(acme, a, 2, 5, 15*euro)
	must(t, err)
	other, err := ask(rival, b, 3, 5, 20*euro)
	must(t, err)
	if wish.Booked || wish.Refused || other.Booked || len(list(peter, wish.ID)) != 2 || len(list(rival, wish.ID)) != 0 {
		t.Fatalf("requests: %+v %+v", wish, other)
	}
	seen := list(peter, wish.ID)[0]
	want(st.AcceptBooking(ctx, rival, "r", seen.ID, seen.Offers[0].ID), store.ErrNotFound, "a stranger accepting")
	must(t, st.AcceptBooking(ctx, peter, "p", seen.ID, seen.Offers[0].ID))
	for _, x := range list(acme, wish.ID) {
		if x.State != "booked" {
			t.Fatalf("accepted: %+v", x)
		}
	}
	for _, x := range list(rival, other.ID) {
		if x.State != "taken" {
			t.Fatalf("the rival's: %+v", x)
		}
	}
	if n := number(`SELECT count(*) FROM notices WHERE account_id=$1 AND title LIKE '%no longer free'`, rival.ID); n != 1 {
		t.Fatal("the rival is told ", n, " times")
	}
	// An offline machine is not picked for a group, and taking an offer back ends all of it.
	exec(`UPDATE nodes SET last_heartbeat=now() - interval '1 hour' WHERE id=$1`, d)
	_, err = ask(rival, c, 2, 1, 3*euro)
	want(err, store.ErrFewFree, "with one of two offline")
	run()
	back, err := ask(rival, c, 2, 1, 3*euro)
	must(t, err)
	must(t, st.DeclineBooking(ctx, rival, back.ID))
	if x := list(peter, back.ID); len(x) != 2 || x[0].State != "withdrawn" || x[1].State != "withdrawn" {
		t.Fatalf("taken back: %+v", x)
	}
	for what, bad := range map[string]store.BookTerms{"one machine": {GroupFrom: 1, GroupOff: 5}, "for free": {GroupFrom: 2, GroupOff: 100}, "nothing off": {GroupFrom: 2}} {
		if store.CheckTerms(bad) == "" {
			t.Fatal("accepted a group price: ", what)
		}
	}
}
