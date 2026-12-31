package test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"computemesh/internal/api"
	"computemesh/internal/blob"
	"computemesh/internal/scheduler"
	"computemesh/internal/store"

	embedded "github.com/fergusstrange/embedded-postgres"
)

const euro = store.Euro

// Two companies agree on a price for a machine, and the rules hold until the
// booking is over: who may use it, what is paid, and what ending it early means.
func TestBookings(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	pg := embedded.NewDatabase(embedded.DefaultConfig().Port(54398).RuntimePath(filepath.Join(dir, "pg")))
	must(t, pg.Start())
	defer func() { must(t, pg.Stop()) }()
	st, err := store.Open(ctx, "postgres://postgres:postgres@localhost:54398/postgres", time.Minute)
	must(t, err)
	defer st.DB.Close()
	st.Pricing, st.SpotOnly, st.Secret = &store.Pricing{FeePercent: 20}, true, make([]byte, 32)
	sched := scheduler.Scheduler{Store: st, Share: true}

	company := func(name string) store.User {
		id, err := st.SSOAccount(ctx, "company:"+name, name)
		must(t, err)
		return store.User{ID: &id, Name: name, Account: name, Company: true, CompanyAdmin: true, Consumer: true, Provider: true}
	}
	acme, peter, rival := company("acme"), company("peter"), company("rival")
	machine := func(name string) int64 {
		must(t, st.CreateEnrollToken(ctx, peter, "enroll-"+name, 1, "", ""))
		id, err := st.Redeem(ctx, "enroll-"+name, store.Node{Owner: name, Arch: "amd64", CPU: 2, MemMB: 1024, DiskMB: 1024, Isolated: true}, "token-"+name)
		must(t, err)
		must(t, st.SetPrice(ctx, peter, id, euro/10))
		must(t, st.SetPrivate(ctx, peter, id, false))
		must(t, st.Heartbeat(ctx, id, false, nil, 1))
		return id
	}
	node := machine("one")
	_, err = st.DB.Exec(ctx, `INSERT INTO partners (owner, company, accepted) VALUES ($1, 'acme', true), ($1, 'rival', true)`, peter.ID)
	must(t, err)
	must(t, st.Credit(ctx, *acme.ID, 100*euro))
	must(t, st.Credit(ctx, *rival.ID, 100*euro))

	exec := func(sql string, args ...any) { t.Helper(); _, err := st.DB.Exec(ctx, sql, args...); must(t, err) }
	// pass lets time go by for every booking.
	pass := func(d time.Duration) {
		exec(`UPDATE bookings SET starts_at=starts_at-$1::interval, ends_at=ends_at-$1::interval, answer_by=answer_by-$1::interval, down_since=down_since-$1::interval, created_at=created_at-$1::interval`, d.String())
	}
	const day = 24 * time.Hour
	run := func() { t.Helper(); must(t, st.Heartbeat(ctx, node, false, nil, 1)); must(t, sched.Expire(ctx)) }
	get := func(u store.User, id int64) store.Booking {
		t.Helper()
		list, err := st.Bookings(ctx, u)
		must(t, err)
		for _, b := range list {
			if b.ID == id {
				return b
			}
		}
		return store.Booking{}
	}
	last := func(id int64) int64 { b := get(acme, id); return b.Offers[len(b.Offers)-1].ID }
	want := func(err, target error, what string) {
		t.Helper()
		if !errors.Is(err, target) {
			t.Fatalf("%s: %v", what, err)
		}
	}
	balance := func(u store.User) int64 { b, err := st.Billing(ctx, u, 1, 0); must(t, err); return b.Balance }
	near := func(got, wanted int64, what string) {
		t.Helper()
		if d := got - wanted; d < -euro/1000 || d > euro/1000 {
			t.Fatalf("%s: %d, not %d", what, got, wanted)
		}
	}
	askFor := func(u store.User, by string, node int64, a store.BookingAsk) (int64, bool, error) {
		out, err := st.AskBooking(ctx, u, by, node, a)
		return out.ID, out.Booked, err
	}
	prices := func(auto bool, list ...store.BookPrice) {
		t.Helper()
		if wrong := store.CheckBookPrices(list, auto); wrong != "" {
			t.Fatal(wrong)
		}
		must(t, st.SetBooking(ctx, peter, node, true, store.BookTerms{Auto: auto, Prices: list}, false))
	}
	ask := func(days int, euros int64) store.BookingAsk { return store.BookingAsk{Days: days, Price: euros * euro} }

	// One offer, and the provider says yes.
	id, booked, err := askFor(acme, "ann", node, ask(30, 60))
	must(t, err)
	if b := get(peter, id); booked || !b.MyTurn || b.Company != "acme" || b.Offers[0].Price != 60*euro || b.Offers[0].Actor != "" || get(acme, id).MyTurn {
		t.Fatalf("a request: %+v", b)
	}
	if get(rival, id).ID != 0 {
		t.Fatal("a stranger sees a booking")
	}
	_, _, err = askFor(acme, "ann", node, ask(30, 51))
	want(err, store.ErrOneRequest, "a second request")
	want(st.AcceptBooking(ctx, acme, "ann", id, last(id)), store.ErrOfferOld, "accepting one's own offer")
	want(st.AcceptBooking(ctx, rival, "eve", id, last(id)), store.ErrNotFound, "a stranger accepting")
	want(st.DeclineBooking(ctx, rival, id), store.ErrNotFound, "a stranger declining")
	member := peter
	member.CompanyAdmin = false
	want(st.AcceptBooking(ctx, member, "max", id, last(id)), store.ErrNotFound, "somebody who may not commit the company")
	// Meanwhile a rival asks for the same days.
	other, _, err := askFor(rival, "eve", node, ask(3, 9))
	must(t, err)
	must(t, st.AcceptBooking(ctx, peter, "pat", id, last(id)))
	b := get(acme, id)
	if b.State != "booked" || b.Price != 60*euro || b.Days != 30 || !b.Active || b.Ends.Sub(*b.Starts) != 30*day || get(rival, other).State != "taken" {
		t.Fatalf("agreed: %+v, the rival's: %+v", b, get(rival, other))
	}
	_, _, err = askFor(rival, "eve", node, ask(3, 9))
	want(err, store.ErrBookedThen, "asking for taken days")

	// The first week is paid at the start; the provider gets it when it is over.
	run()
	near(balance(acme), 86*euro, "after the first week's payment")
	near(balance(peter), 0, "the provider before the week is over")
	if bill, err := st.Billing(ctx, acme, 5, 0); err != nil || bill.Reserved != 14*euro || bill.Entries[0].Booking == nil || len(bill.ByJob) != 1 || bill.ByJob[0].Booking != id {
		t.Fatalf("billing: %+v %v", bill, err)
	}

	// Only the consumer's jobs run on it, free and longer than a day.
	job := func(u store.User, target int64, seconds int) (int64, error) {
		return st.CreateJob(ctx, store.Job{Image: "x", CPU: 1, MemMB: 64, DiskMB: 1, TimeoutS: seconds, Arch: "amd64", InputKey: "in", AccountID: u.ID, Target: target})
	}
	_, err = job(rival, node, 60)
	want(err, store.ErrBookedOut, "another company's job")
	_, err = job(peter, node, 60)
	want(err, store.ErrBookedOut, "the owner's job")
	anywhere, err := job(rival, 0, 60)
	must(t, err)
	if _, err := sched.Claim(ctx, node); !errors.Is(err, store.ErrNoJob) {
		t.Fatal("a booked machine took somebody else's job: ", err)
	}
	if why, err := sched.Waiting(ctx, []int64{anywhere}); err != nil || !strings.Contains(why[anywhere], "booked") {
		t.Fatalf("why it waits: %v %v", why, err)
	}
	must(t, st.Cancel(ctx, anywhere))
	long, err := job(acme, node, 366*86400)
	must(t, err)
	if j, err := st.Job(ctx, long); err != nil || j.Booking != id || j.Interruptible || j.TimeoutS > 30*86400 || j.TimeoutS < 29*86400 {
		t.Fatalf("a job for the whole booking: %+v %v", j, err)
	}
	must(t, st.SetPrivate(ctx, peter, node, true)) // changes nothing for the booking
	l, err := sched.Claim(ctx, node)
	must(t, err)
	must(t, sched.Renew(ctx, l.ID, node))
	if at, err := sched.ReclaimAt(ctx, l.ID); err != nil || at != nil {
		t.Fatalf("a job is told to leave weeks before the end: %v %v", at, err)
	}
	must(t, sched.Complete(ctx, l.ID, node, scheduler.Result{Success: true, Seconds: 9}, "out"))
	near(balance(acme), 86*euro, "a job in a booking is free")
	must(t, st.SetPrivate(ctx, peter, node, false))
	want(st.EndPartner(ctx, *peter.ID, "acme", false), store.ErrHasBooking, "ending the partnership under a booking")

	// A day offline in the first week is paid back when it is over.
	exec(`UPDATE nodes SET last_heartbeat=now() - interval '1 hour' WHERE id=$1`, node)
	must(t, sched.Expire(ctx))
	if get(acme, id).Down == nil {
		t.Fatal("offline, but not noticed")
	}
	exec(`UPDATE bookings SET down_since=now() - interval '1 day', starts_at=starts_at - interval '2 days', ends_at=ends_at - interval '2 days' WHERE id=$1`, id)
	run()
	if get(acme, id).Down != nil {
		t.Fatal("still counted as offline")
	}
	pass(5 * day)
	run()
	near(balance(acme), (86+2-14)*euro, "the second week, less a day offline")
	near(balance(peter), 12*euro*8/10, "six days, less the fee")

	// The consumer leaves with 7 days' notice, and pays for those days only.
	pass(2 * day)
	must(t, st.EndBooking(ctx, acme, id, false, false))
	want(st.EndBooking(ctx, acme, id, false, false), store.ErrNoticeGiven, "leaving twice")
	pass(5 * day)
	run()
	last2, err := job(acme, node, 366*86400)
	must(t, err)
	l, err = sched.Claim(ctx, node)
	must(t, err)
	must(t, sched.Renew(ctx, l.ID, node))
	waiting, err := job(acme, node, 60)
	must(t, err)
	pass(2*day + time.Second)
	run()
	near(balance(acme), (88-14-4)*euro, "sixteen days in all, one of them offline")
	near(balance(peter), 30*euro*8/10, "fifteen days, less the fee")
	if b := get(peter, id); b.State != "ended" || b.EndedBy != "consumer" || b.Broken || b.Paid/1000 != 30*euro/1000 {
		t.Fatalf("over: %+v", b)
	}
	for _, id := range []int64{last2, waiting} {
		if j, err := st.Job(ctx, id); err != nil || j.State != "cancelled" {
			t.Fatalf("a job outlives its booking: %+v %v", j, err)
		}
	}
	if _, err := st.CreateJob(ctx, store.Job{Image: "x", CPU: 1, MemMB: 64, DiskMB: 1, TimeoutS: 60, Arch: "amd64", InputKey: "in", AccountID: acme.ID, Target: node, Booking: id}); !errors.Is(err, store.ErrBookingOver) {
		t.Fatal("run again for money without asking: ", err)
	}

	// Answered at once: too low is refused without a word to the provider, then
	// only the start price counts for a day. A running Spot job gets its two minutes.
	want(st.SetBooking(ctx, rival, node, true, store.BookTerms{}, false), store.ErrNotFound, "a stranger setting the price")
	prices(true, store.BookPrice{Days: 1, Start: 3 * euro, Least: 2 * euro}, store.BookPrice{Days: 3, Start: 2 * euro, Least: euro}, store.BookPrice{Days: 7, Start: euro})
	spot, err := job(rival, node, 3600)
	must(t, err)
	l, err = sched.Claim(ctx, node)
	must(t, err)
	must(t, sched.Renew(ctx, l.ID, node))
	low, err := st.AskBooking(ctx, acme, "ann", node, ask(4, 3))
	must(t, err)
	if b := get(acme, low.ID); low.Booked || !low.Refused || b.State != "declined" || b.MyTurn || !b.Offers[0].Refused || get(peter, low.ID).ID != 0 {
		t.Fatalf("a price that is too low: %+v", b)
	}
	if o, err := st.Offers(ctx, acme); err != nil || len(o) != 1 || !o[0].Bookable || !o[0].BookAuto || len(o[0].BookPrices) != 3 || o[0].BookPrices[1].Start != 2*euro {
		t.Fatalf("the offer: %+v %v", o, err)
	} else if text, _ := json.Marshal(o); strings.Contains(string(text), "least") {
		t.Fatalf("partners see the lowest price: %s", text)
	}
	_, _, err = askFor(acme, "ann", node, ask(4, 7))
	want(err, store.ErrOneTry, "a second own price on the same day")
	_, _, err = askFor(acme, "ann", node, ask(2, 5))
	want(err, store.ErrOneTry, "a second own price for other days")
	id, booked, err = askFor(acme, "ann", node, ask(4, 20))
	must(t, err)
	if b := get(acme, id); !booked || b.Price != 8*euro || b.Active {
		t.Fatalf("the start price: %+v", b)
	}
	if at, err := sched.ReclaimAt(ctx, l.ID); err != nil || at == nil {
		t.Fatalf("the running job is not told: %v %v", at, err)
	}
	pass(2 * time.Minute)
	run()
	if err := sched.Renew(ctx, l.ID, node); !errors.Is(err, store.ErrLeaseGone) {
		t.Fatal("a job goes on in somebody else's booking: ", err)
	}
	if j, err := st.Job(ctx, spot); err != nil || j.State != "pending" || j.Target != 0 {
		t.Fatalf("the interrupted job: %+v %v", j, err)
	}
	must(t, st.Cancel(ctx, spot))
	if o, err := st.Offers(ctx, acme); err != nil || o[0].Mine != id || len(o[0].Booked) != 1 {
		t.Fatalf("one's own booking: %+v %v", o, err)
	}
	// Short bookings are paid in full, unless the provider breaks them.
	want(st.EndBooking(ctx, acme, id, true, false), store.ErrPaidInFull, "leaving a short booking")
	before, earned := balance(acme), balance(peter)
	pass(day - 2*time.Minute)
	must(t, st.EndBooking(ctx, peter, id, true, false))
	run()
	if b := get(acme, id); b.State != "booked" || !b.Broken || time.Until(*b.Ends) > 2*time.Minute {
		t.Fatalf("broken: %+v", b)
	}
	pass(2 * time.Minute)
	run()
	near(balance(acme), before+6*euro, "one day of four")
	near(balance(peter), earned+2*euro*8/10, "one day, less the fee")
	if m, err := st.Market(ctx, store.User{ID: rival.ID, Account: "rival"}); err != nil || len(m.Companies) != 0 && m.Companies[0].Broken != 1 {
		t.Fatalf("the profile: %+v %v", m.Companies, err)
	}

	// The days that follow can be booked too, and jobs go on across the seam.
	prices(true, store.BookPrice{Days: 1, Start: euro})
	id, _, err = askFor(acme, "ann", node, ask(1, 1))
	must(t, err)
	follow := store.BookingAsk{Starts: get(acme, id).Ends, Days: 2, Price: 2 * euro}
	next, booked, err := askFor(acme, "ann", node, follow)
	must(t, err)
	run()
	across, err := job(acme, node, 366*86400)
	must(t, err)
	l, err = sched.Claim(ctx, node)
	must(t, err)
	must(t, sched.Renew(ctx, l.ID, node))
	exec(`UPDATE jobs SET timeout_s=200000 WHERE id=$1`, across)
	pass(day)
	run()
	must(t, sched.Renew(ctx, l.ID, node))
	if j, err := st.Job(ctx, across); err != nil || !booked || j.State != "running" || j.Booking != next {
		t.Fatalf("across two bookings: %+v %v", j, err)
	}
	// Removing the machine breaks what is left.
	must(t, st.RemoveNode(ctx, peter, node, 0))
	run()
	if b := get(acme, next); !b.Broken || b.EndedBy != "provider" {
		t.Fatalf("a removed machine: %+v", b)
	}
	run()
	if j, err := st.Job(ctx, across); err != nil || j.State != "cancelled" {
		t.Fatalf("its job: %+v %v", j, err)
	}

	node = machine("two")
	// Without credit for the next week the booking ends. One warning comes first.
	id, _, err = askFor(rival, "eve", node, ask(14, 100))
	must(t, err)
	must(t, st.AcceptBooking(ctx, peter, "pat", id, get(rival, id).Offers[0].ID))
	run()
	must(t, st.Credit(ctx, *rival.ID, -20*euro))
	pass(5 * day)
	run()
	run()
	var warned int
	must(t, st.DB.QueryRow(ctx, `SELECT count(*) FROM notices WHERE account_id=$1 AND title LIKE 'Add credit%'`, rival.ID).Scan(&warned))
	pass(2 * day)
	run()
	run()
	if b := get(rival, id); warned != 1 || b.State != "ended" || b.EndedBy != "unpaid" || balance(rival) < 0 {
		t.Fatalf("unpaid, %d warnings: %+v", warned, b)
	}
	// Offline for a day: the consumer may leave at once.
	id, _, err = askFor(acme, "ann", node, ask(10, 10))
	must(t, err)
	must(t, st.AcceptBooking(ctx, peter, "pat", id, last(id)))
	run()
	exec(`UPDATE bookings SET starts_at=starts_at - interval '2 days', ends_at=ends_at - interval '2 days', down_since=now() - interval '25 hours' WHERE id=$1`, id)
	must(t, st.EndBooking(ctx, acme, id, false, false))
	exec(`UPDATE nodes SET last_heartbeat=now() - interval '25 hours' WHERE id=$1`, node)
	must(t, sched.Expire(ctx))
	if b := get(acme, id); b.State != "ended" || b.EndedBy != "offline" || b.Paid > euro {
		t.Fatalf("left an offline machine: %+v", b)
	}
	must(t, st.Heartbeat(ctx, node, false, nil, 1))
	// More than a week before the start, cancelling is free.
	later := time.Now().Add(30 * day)
	id, _, err = askFor(acme, "ann", node, store.BookingAsk{Starts: &later, Days: 10, Price: 10 * euro})
	must(t, err)
	must(t, st.AcceptBooking(ctx, peter, "pat", id, last(id)))
	must(t, st.EndBooking(ctx, acme, id, false, false))
	if b := get(acme, id); b.State != "cancelled" || b.Paid != 0 || b.Broken {
		t.Fatalf("cancelled in time: %+v", b)
	}
	// Nobody answers for two days.
	id, _, err = askFor(acme, "ann", node, ask(10, 10))
	must(t, err)
	pass(49 * time.Hour)
	run()
	if b := get(peter, id); b.State != "expired" {
		t.Fatalf("not answered: %+v", b)
	}
	// The provider says no: the next own price has to wait a day.
	id, _, err = askFor(acme, "ann", node, ask(10, 10))
	must(t, err)
	must(t, st.DeclineBooking(ctx, peter, id))
	_, _, err = askFor(acme, "ann", node, ask(10, 11))
	want(err, store.ErrOneTry, "another price after a no")
	pass(25 * time.Hour)
	// An own price from the lowest one up is accepted as it is.
	prices(true, store.BookPrice{Days: 1, Start: 3 * euro, Least: 2 * euro}, store.BookPrice{Days: 7, Start: 2 * euro, Least: euro})
	id, booked, err = askFor(acme, "ann", node, ask(10, 10))
	must(t, err)
	if b := get(peter, id); !booked || b.Price != 10*euro || b.State != "booked" {
		t.Fatalf("the lowest price: %+v", b)
	}
	must(t, st.EndBooking(ctx, peter, id, true, false))
	pass(3 * time.Minute)
	run()
	// One list for all machines of a kind, and only for one's own.
	twin := machine("twin")
	exec(`UPDATE nodes SET mem_mb=mem_mb+20 WHERE id=$1`, twin)
	odd := machine("odd")
	exec(`UPDATE nodes SET cpu=4 WHERE id=$1`, odd)
	must(t, st.SetBooking(ctx, peter, node, true, store.BookTerms{Prices: []store.BookPrice{{Days: 1, Least: euro}}}, true))
	var same []int64
	must(t, st.DB.QueryRow(ctx, `SELECT array_agg(id ORDER BY id) FROM nodes WHERE book_prices @> '[{"days":1}]' AND NOT removed AND cpu=2 OR id=$1 AND book_prices<>'[]'`, odd).Scan(&same))
	if len(same) != 2 || same[0] != node || same[1] != twin {
		t.Fatalf("a list for one kind reached %v, not %d and %d", same, node, twin)
	}
	must(t, st.RemoveNode(ctx, peter, twin, 0))
	must(t, st.RemoveNode(ctx, peter, odd, 0))
	for what, bad := range map[string][]store.BookPrice{"no first step": {{Days: 3, Start: euro}}, "order": {{Days: 1, Start: euro}, {Days: 1, Start: euro}},
		"lowest above start": {{Days: 1, Start: euro, Least: 2 * euro}}, "negative": {{Days: 1, Start: -euro}}, "no start": {{Days: 1, Least: euro}}, "nothing": nil} {
		if store.CheckBookPrices(bad, true) == "" {
			t.Fatal("accepted a price list: ", what)
		}
	}
	must(t, st.SetBooking(ctx, peter, node, true, store.BookTerms{}, false))
	id, _, err = askFor(acme, "ann", node, ask(10, 10))
	must(t, err)
	must(t, st.EndPartner(ctx, *peter.ID, "acme", false)) // ends the talks as well
	if b := get(acme, id); b.State != "declined" {
		t.Fatalf("talks after the partnership: %+v", b)
	}
	_, _, err = askFor(acme, "ann", node, ask(10, 10))
	want(err, store.ErrNotBookable, "a machine of no partner")

	// A job for a company's own machine never runs free on a partner's.
	mine := acme
	must(t, st.CreateEnrollToken(ctx, mine, "enroll-own", 1, "", ""))
	own, err := st.Redeem(ctx, "enroll-own", store.Node{Owner: "own", Arch: "amd64", CPU: 2, MemMB: 1024, DiskMB: 1024, Isolated: true}, "token-own")
	must(t, err)
	free, err := job(mine, own, 60)
	must(t, err)
	exec(`INSERT INTO partners (owner, company, accepted) VALUES ($1, 'acme', true)`, peter.ID)
	must(t, st.RemoveNode(ctx, mine, own, 0))
	must(t, sched.Expire(ctx))
	if _, err := sched.Claim(ctx, node); !errors.Is(err, store.ErrNoJob) {
		t.Fatal("a free ride: ", err)
	}
	must(t, st.Cancel(ctx, free))

	pass(25 * time.Hour)
	bookingKeys(t, st, sched, acme, peter, node)
}

// Access keys, which assistants use, negotiate only with a role for it.
func bookingKeys(t *testing.T, st *store.Store, sched scheduler.Scheduler, acme, peter store.User, node int64) {
	ctx := context.Background()
	blobs, err := blob.New(filepath.Join(t.TempDir(), "blobs"))
	must(t, err)
	srv := &api.Server{Sched: sched, Blobs: blobs, AdminKey: "op", Secret: st.Secret}
	web := httptest.NewServer(srv.Handler())
	defer web.Close()
	call := func(key, method, path string, in any) (int, string) {
		data, _ := json.Marshal(in)
		req, err := http.NewRequest(method, web.URL+path, bytes.NewReader(data))
		must(t, err)
		req.Header.Set("Authorization", "Bearer "+key)
		res, err := http.DefaultClient.Do(req)
		must(t, err)
		defer res.Body.Close()
		out, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(out)
	}
	for role, u := range map[string]store.User{"viewer": acme, "jobs": acme, "manager": acme, "admin": peter} {
		must(t, st.CreateAccessKey(ctx, u, role, role, api.Hash("cm_"+role), 0))
	}
	offer := map[string]any{"node_id": node, "days": 7, "price": 7 * euro, "start": time.Now().Add(48 * time.Hour).Format(time.DateOnly), "message": "for training"}
	for _, role := range []string{"viewer", "jobs"} {
		if code, out := call("cm_"+role, "POST", "/v1/bookings", offer); code != 403 {
			t.Fatal(role, " may book: ", code, out)
		}
		if code, _ := call("cm_"+role, "GET", "/v1/bookings", nil); code != 200 {
			t.Fatal(role, " may not look: ", code)
		}
	}
	for what, change := range map[string]map[string]any{"days": {"days": 0}, "price": {"price": 1}, "too many": {"count": 51}, "less than none": {"count": -1}, "start": {"start": "tomorrow"}, "past": {"start": "2020-01-01"}, "huge": {"price": int64(1) << 62}} {
		bad := map[string]any{}
		for k, v := range offer {
			bad[k] = v
		}
		for k, v := range change {
			bad[k] = v
		}
		if code, out := call("cm_manager", "POST", "/v1/bookings", bad); code != 400 {
			t.Fatal(what, ": ", code, out)
		}
	}
	code, out := call("cm_manager", "POST", "/v1/bookings", offer)
	var made struct{ ID int64 }
	if code != 200 || json.Unmarshal([]byte(out), &made) != nil {
		t.Fatal(code, out)
	}
	list, err := st.Bookings(ctx, acme)
	must(t, err)
	i := 0
	for list[i].ID != made.ID {
		i++
	}
	if o := list[i].Offers[0]; !strings.Contains(o.Actor, "access key") || o.Message != "for training" {
		t.Fatalf("who offered: %+v", o)
	}
	path := fmt.Sprintf("/v1/bookings/%d/", made.ID)
	if code, out := call("cm_admin", "POST", path+"accept", map[string]any{"offer_id": list[i].Offers[0].ID}); code != 200 {
		t.Fatal(code, out)
	}
	// Taking the machine for good needs a clear yes, and then breaks the booking.
	if code, out := call("cm_admin", "POST", fmt.Sprintf("/v1/nodes/%d/remove", node), map[string]any{}); code != 409 || !strings.Contains(out, "booked") {
		t.Fatal("removed a booked machine by accident: ", code, out)
	}
	if code, out := call("cm_admin", "POST", fmt.Sprintf("/v1/nodes/%d/remove", node), map[string]any{"break_booking": true}); code != 200 {
		t.Fatal(code, out)
	}
	if list, err = st.Bookings(ctx, peter); err != nil {
		t.Fatal(err)
	}
	for _, b := range list {
		if b.ID == made.ID && (b.State != "cancelled" || !b.Broken) {
			t.Fatalf("broken before it began: %+v", b)
		}
	}
	mails, err := st.NoticeMails(ctx)
	must(t, err)
	if len(mails) == 0 || mails[0].Company == "" || mails[0].Title == "" {
		t.Fatalf("emails: %+v", mails)
	}
	if mails, err = st.NoticeMails(ctx); err != nil || len(mails) != 0 {
		t.Fatalf("emailed twice: %+v %v", mails, err)
	}
}
