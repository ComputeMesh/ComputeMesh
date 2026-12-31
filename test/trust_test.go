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

// What companies are told and shown about machines, credit and this server:
// checks, maintenance, machines they wait for, certificates and the status page.
func TestTrust(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	pg := embedded.NewDatabase(embedded.DefaultConfig().Port(54395).RuntimePath(filepath.Join(dir, "pg")))
	must(t, pg.Start())
	defer func() { must(t, pg.Stop()) }()
	st, err := store.Open(ctx, "postgres://postgres:postgres@localhost:54395/postgres", time.Minute)
	must(t, err)
	defer st.DB.Close()
	st.Pricing, st.Secret = &store.Pricing{FeePercent: 20}, make([]byte, 32)
	sched := scheduler.Scheduler{Store: st, Share: true}
	blobs, err := blob.New(filepath.Join(dir, "blobs"))
	must(t, err)
	web := httptest.NewServer((&api.Server{Sched: sched, Blobs: blobs, AdminKey: "operator", Secret: st.Secret}).Handler())
	defer web.Close()

	company := func(name string) store.User {
		id, err := st.SSOAccount(ctx, "company:"+name, name)
		must(t, err)
		return store.User{ID: &id, Name: name, Account: name, Company: true, CompanyAdmin: true, Consumer: true, Provider: true}
	}
	acme, peter, rival := company("acme"), company("peter"), company("rival")
	machine := func(u store.User, name string, gpus int) int64 {
		must(t, st.CreateEnrollToken(ctx, u, "enroll-"+name, 1, "", ""))
		id, err := st.Redeem(ctx, "enroll-"+name, store.Node{Owner: name, Arch: "amd64", CPU: 4, MemMB: 8192, DiskMB: 4096, GPUs: gpus, Isolated: true}, api.Hash("token-"+name))
		must(t, err)
		must(t, st.SetPrice(ctx, u, id, euro))
		must(t, st.SetPrivate(ctx, u, id, false))
		must(t, st.Heartbeat(ctx, id, false, nil, 1))
		return id
	}
	node := machine(peter, "one", 0)
	exec := func(sql string, args ...any) { t.Helper(); _, err := st.DB.Exec(ctx, sql, args...); must(t, err) }
	exec(`INSERT INTO partners (owner, company, accepted) VALUES ($1, 'acme', true)`, peter.ID)
	notices := func(u store.User, kind string) (out []string) {
		t.Helper()
		list, _, err := st.Alerts(ctx, u)
		must(t, err)
		for _, n := range list {
			if n.Kind == kind {
				out = append(out, n.Title+" | "+n.Text)
			}
		}
		return out
	}
	offer := func(u store.User, id int64) store.Offer {
		t.Helper()
		list, err := st.Offers(ctx, u)
		must(t, err)
		for _, o := range list {
			if o.ID == id {
				return o
			}
		}
		return store.Offer{}
	}
	want := func(err, target error, what string) {
		t.Helper()
		if !errors.Is(err, target) {
			t.Fatalf("%s: %v", what, err)
		}
	}
	call := func(key, method, path string, in any) (int, string) {
		t.Helper()
		data, err := json.Marshal(in)
		must(t, err)
		req, err := http.NewRequest(method, web.URL+path, bytes.NewReader(data))
		must(t, err)
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		res, err := http.DefaultClient.Do(req)
		must(t, err)
		defer res.Body.Close()
		out, err := io.ReadAll(res.Body)
		must(t, err)
		return res.StatusCode, string(out)
	}

	t.Run("a machine check", func(t *testing.T) {
		due := func(yes bool, what string) {
			t.Helper()
			if got, err := st.CheckDue(ctx, node); err != nil || got != yes {
				t.Fatal(what, ": ", got, err)
			}
		}
		due(true, "a new machine")
		if o := offer(acme, node); o.Check != nil || o.CheckedAt != nil {
			t.Fatal("checked before it was: ", o)
		}
		if code, out := call("token-one", "POST", "/v1/nodes/1/checked", map[string]any{"ok": true, "disk_mb_s": 512.34, "download_mbit": -5, "gpu": "a\nb", "error": "x"}); code != 200 {
			t.Fatal(code, out)
		}
		due(false, "just checked")
		if o := offer(acme, node); o.Check == nil || !o.Check.OK || o.Check.Disk != 512.3 || o.Check.Down != 0 || o.Check.GPU != "a b" || o.CheckedAt == nil {
			t.Fatalf("shown to a partner: %+v", o.Check)
		}
		if code, _ := call("token-one", "POST", "/v1/nodes/2/checked", map[string]any{"ok": true}); code != 403 {
			t.Fatal("reporting for another machine: ", code)
		}
		want(st.AskCheck(ctx, acme, node), store.ErrNotFound, "a stranger asking")
		must(t, st.AskCheck(ctx, peter, node))
		due(true, "asked for")
		// Twice, but the owner is told once.
		for range 2 {
			must(t, st.SetCheck(ctx, node, store.Check{Error: "no disk SECRET"}))
		}
		if n := notices(peter, "check"); len(n) != 1 || !strings.Contains(n[0], "no disk SECRET") {
			t.Fatal("told the owner: ", n)
		}
		if o := offer(acme, node); o.Check.OK || o.Check.Error != "" {
			t.Fatalf("a partner reads why: %+v", o.Check)
		}
		// It stays shared, but cannot be shared anew.
		must(t, st.SetPrivate(ctx, peter, node, false))
		must(t, st.SetPrivate(ctx, peter, node, true))
		want(st.SetPrivate(ctx, peter, node, false), store.ErrCheckFailed, "sharing a machine that failed")
		due(false, "failed today")
		exec(`UPDATE nodes SET checked_at=now()-interval '25 hours'`)
		due(true, "failed yesterday")
		must(t, st.SetCheck(ctx, node, store.Check{OK: true}))
		must(t, st.SetPrivate(ctx, peter, node, false))
		exec(`UPDATE nodes SET checked_at=now()-interval '31 days'`)
		due(true, "a month later")
	})

	must(t, st.Credit(ctx, *acme.ID, 100*euro))
	submit := func(timeout int, spot bool) int64 {
		t.Helper()
		id, err := st.CreateJob(ctx, store.Job{Image: "x", CPU: 1, MemMB: 64, DiskMB: 1, TimeoutS: timeout, Arch: "amd64", InputKey: "in", AccountID: acme.ID, Target: node, Interruptible: spot})
		must(t, err)
		return id
	}
	state := func(job int64) (s string) {
		t.Helper()
		must(t, st.DB.QueryRow(ctx, `SELECT state FROM jobs WHERE id=$1`, job).Scan(&s))
		return s
	}
	at := func(from, to time.Duration) *store.Maintenance {
		return &store.Maintenance{From: time.Now().Add(from), To: time.Now().Add(to), Note: "New disks"}
	}

	t.Run("planned maintenance", func(t *testing.T) {
		want(st.SetMaintenance(ctx, acme, node, at(25*time.Hour, 26*time.Hour)), store.ErrNotFound, "somebody else's machine")
		want(st.SetMaintenance(ctx, peter, node, nil), store.ErrNotFound, "cancelling nothing")
		for what, m := range map[string]*store.Maintenance{"too soon": at(time.Hour, 2*time.Hour), "too long": at(25*time.Hour, 25*time.Hour+73*time.Hour), "backwards": at(26*time.Hour, 25*time.Hour), "too far": at(91*24*time.Hour, 91*25*time.Hour)} {
			if code, out := call("operator", "POST", "/v1/nodes/1/maintenance", m); code != 400 {
				t.Error(what, code, out)
			}
		}
		must(t, st.SetMaintenance(ctx, peter, node, at(25*time.Hour, 26*time.Hour)))
		n := notices(acme, "maintenance")
		if len(n) != 1 || !strings.Contains(n[0], "Maintenance planned") || !strings.Contains(n[0], "New disks") || len(notices(rival, "maintenance")) != 0 {
			t.Fatal("told: ", n, notices(rival, "maintenance"))
		}
		mails, err := st.NoticeMails(ctx)
		must(t, err)
		if !strings.Contains(mails[len(mails)-1].Text, "New disks") {
			t.Fatalf("mails: %+v", mails)
		}
		if o := offer(acme, node); o.Maintenance == nil || o.Maintenance.Note != "New disks" {
			t.Fatalf("shown: %+v", o)
		}
		// A long job would not be done in time, a short one is.
		must(t, st.Heartbeat(ctx, node, false, nil, 1))
		long, short := submit(48*3600/2, false), int64(0)
		must(t, st.SetMaintenance(ctx, peter, node, at(5*time.Hour, 6*time.Hour)))
		if _, err := sched.Claim(ctx, node); !errors.Is(err, store.ErrNoJob) {
			t.Fatal("started a job that cannot finish: ", err)
		}
		why, err := sched.Waiting(ctx, []int64{long})
		must(t, err)
		if !strings.Contains(why[long], "maintenance") {
			t.Fatal("why it waits: ", why)
		}
		exec(`UPDATE jobs SET state='cancelled' WHERE id=$1`, long)
		short = submit(3600, false)
		l, err := sched.Claim(ctx, node)
		must(t, err)
		if l.Job.ID != short {
			t.Fatal("claimed ", l.Job.ID)
		}
		// Close to the start the job hears about it, and then it stops, free of charge.
		if end, err := sched.ReclaimAt(ctx, l.ID); err != nil || end != nil {
			t.Fatal("ends early: ", end, err)
		}
		exec(`UPDATE nodes SET maint_from=now()+interval '1 minute' WHERE id=$1`, node)
		if end, err := sched.ReclaimAt(ctx, l.ID); err != nil || end == nil {
			t.Fatal("not warned: ", end, err)
		}
		exec(`UPDATE nodes SET maint_from=now()-interval '1 second' WHERE id=$1`, node)
		must(t, sched.Expire(ctx))
		if s := state(short); s != "pending" {
			t.Fatal("the job is ", s)
		}
		if n := notices(acme, "stopped"); len(n) != 1 || !strings.Contains(n[0], "maintenance") {
			t.Fatal("told about the job: ", n)
		}
		if b, err := st.Billing(ctx, acme, 1, 0); err != nil || b.Balance != 100*euro {
			t.Fatal("charged: ", b.Balance, err)
		}
		// Neither used nor reported missing meanwhile.
		if _, err := sched.Claim(ctx, node); !errors.Is(err, store.ErrNoJob) {
			t.Fatal("a job during maintenance: ", err)
		}
		exec(`INSERT INTO listings (account_id, about, listed, approved) VALUES ($1, 'x', true, true)`, peter.ID)
		online := func() int {
			m, err := st.Market(ctx, acme)
			must(t, err)
			return m.Companies[0].Online
		}
		if online() != 0 {
			t.Fatal("offered during maintenance")
		}
		exec(`UPDATE nodes SET last_heartbeat=now()-interval '3 minutes', told_offline=false WHERE id=$1`, node)
		offline := func() (n int) {
			list, err := st.Notices(ctx)
			must(t, err)
			for _, x := range list {
				if x.Status == "Offline" {
					n++
				}
			}
			return n
		}
		if offline() != 0 {
			t.Fatal("reported offline during maintenance")
		}
		exec(`UPDATE nodes SET maint_to=now()-interval '1 second' WHERE id=$1`, node)
		if offline() != 1 {
			t.Fatal("not reported offline after it")
		}
		must(t, st.Heartbeat(ctx, node, false, nil, 1))
		if online() != 1 {
			t.Fatal("not offered after maintenance")
		}
		if l, err = sched.Claim(ctx, node); err != nil || l.Job.ID != short {
			t.Fatal("the job does not go on: ", err)
		}
		must(t, sched.Complete(ctx, l.ID, node, scheduler.Result{Success: true}, ""))
		// Cancelled in time.
		must(t, st.SetMaintenance(ctx, peter, node, at(25*time.Hour, 26*time.Hour)))
		must(t, st.SetMaintenance(ctx, peter, node, nil))
		if n := notices(acme, "maintenance"); !strings.Contains(n[0], "cancelled") || offer(acme, node).Maintenance != nil {
			t.Fatal("after cancelling: ", n)
		}
	})

	t.Run("a booking during maintenance", func(t *testing.T) {
		exec(`INSERT INTO bookings (node_id, provider, consumer, state, turn, answer_by, days, price, agreed_at, starts_at, ends_at, started, paid_days)
			VALUES ($1,$2,$3,'booked','provider',now(),5,5000000,now(),now()-interval '1 day',now()+interval '4 days',true,5)`, node, peter.ID, acme.ID)
		var booking int64
		must(t, st.DB.QueryRow(ctx, `SELECT max(id) FROM bookings`).Scan(&booking))
		id := submit(3600, false)
		exec(`UPDATE jobs SET booking_id=$2, rate=NULL WHERE id=$1`, id, booking)
		must(t, st.Heartbeat(ctx, node, false, nil, 1))
		_, err := sched.Claim(ctx, node)
		must(t, err)
		exec(`UPDATE nodes SET maint_from=now()-interval '1 second', maint_to=now()+interval '1 hour' WHERE id=$1`, node)
		must(t, sched.Expire(ctx))
		var down bool
		must(t, st.DB.QueryRow(ctx, `SELECT down_since IS NOT NULL FROM bookings WHERE id=$1`, booking).Scan(&down))
		if s := state(id); !down || s != "pending" {
			t.Fatal("not paid: ", down, ", its job: ", s)
		}
		exec(`UPDATE nodes SET maint_from=NULL, maint_to=NULL WHERE id=$1`, node)
		must(t, sched.Expire(ctx))
		if l, err := sched.Claim(ctx, node); err != nil || l.Job.ID != id {
			t.Fatal("the booking's job does not go on: ", err)
		}
		exec(`UPDATE leases SET active=false; UPDATE jobs SET state='cancelled'; UPDATE bookings SET state='ended', ends_at=now()`)
	})

	t.Run("low credit", func(t *testing.T) {
		exec(`DELETE FROM notices`)
		tick := func(n int, what string) {
			t.Helper()
			must(t, st.Tick(ctx))
			if got := notices(acme, "credit"); len(got) != n {
				t.Fatal(what, ": ", got)
			}
		}
		tick(0, "enough")
		b, err := st.Billing(ctx, acme, 1, 0)
		must(t, err)
		if b.LowCredit != 5*euro {
			t.Fatal("not on by itself: ", b.LowCredit)
		}
		must(t, st.Credit(ctx, *acme.ID, 4*euro-b.Balance))
		tick(1, "4 euros left")
		tick(1, "told already")
		must(t, st.Credit(ctx, *acme.ID, 10*euro))
		tick(1, "more credit")
		must(t, st.Credit(ctx, *acme.ID, -10*euro))
		tick(2, "low again")
		must(t, st.SetLowCredit(ctx, *acme.ID, 0))
		tick(2, "switched off")
		if len(notices(rival, "credit")) != 0 {
			t.Fatal("told a company that never had credit")
		}
	})

	t.Run("waiting for a machine", func(t *testing.T) {
		exec(`DELETE FROM notices`)
		must(t, st.AddWatch(ctx, acme, store.Watch{GPUModel: "h100", GPUs: 1, MaxPrice: euro / 2}))
		must(t, st.AddWatch(ctx, rival, store.Watch{GPUModel: "H100", GPUs: 1}))
		must(t, st.AddWatch(ctx, rival, store.Watch{GPUModel: "H100", GPUs: 2}))
		if list, err := st.Watches(ctx, acme); err != nil || len(list) != 1 {
			t.Fatal(list, err)
		}
		must(t, st.Tick(ctx))
		card := machine(peter, "card", 1)
		must(t, st.SetGPU(ctx, card, "NVIDIA H100 80GB", 81559))
		must(t, st.Tick(ctx))
		if len(notices(acme, "free")) != 0 || len(notices(rival, "free")) != 1 {
			t.Fatal("too expensive for one, fine for the other: ", notices(acme, "free"), notices(rival, "free"))
		}
		// Not a partner: the company, never the machine.
		if n := notices(rival, "free")[0]; !strings.Contains(n, "A machine of peter") || strings.Contains(n, "#") {
			t.Fatal(n)
		}
		must(t, st.SetPrice(ctx, peter, card, euro/2))
		exec(`UPDATE nodes SET paused=true WHERE id=$1`, card)
		must(t, st.Tick(ctx))
		if len(notices(acme, "free")) != 0 {
			t.Fatal("told about a paused machine")
		}
		must(t, st.Heartbeat(ctx, card, false, nil, 1))
		for range 2 {
			must(t, st.Tick(ctx))
		}
		if n := notices(acme, "free"); len(n) != 1 || !strings.Contains(n[0], "Machine #") || !strings.Contains(n[0], "H100") {
			t.Fatal("told: ", n)
		}
		if list, err := st.Watches(ctx, acme); err != nil || len(list) != 0 {
			t.Fatal("still waits: ", list, err)
		}
		list, err := st.Watches(ctx, rival)
		must(t, err)
		if len(list) != 1 {
			t.Fatal(list)
		}
		want(st.DeleteWatch(ctx, acme, list[0].ID), store.ErrNotFound, "deleting somebody else's")
		must(t, st.DeleteWatch(ctx, rival, list[0].ID))
		for range 10 {
			must(t, st.AddWatch(ctx, rival, store.Watch{CPU: 500}))
		}
		want(st.AddWatch(ctx, rival, store.Watch{CPU: 500}), store.ErrManyWatches, "the eleventh")
		exec(`UPDATE watches SET created_at=now()-interval '91 days'`)
		must(t, st.Tick(ctx))
		if list, err := st.Watches(ctx, rival); err != nil || len(list) != 0 {
			t.Fatal("kept for ever: ", list, err)
		}
	})

	t.Run("a free test of a machine", func(t *testing.T) {
		m := machine(peter, "tryme", 0)
		must(t, st.CreateAccessKey(ctx, acme, "try", "jobs", api.Hash("cm_try"), 0))
		must(t, st.CreateAccessKey(ctx, rival, "try", "jobs", api.Hash("cm_try2"), 0))
		try := func(key string, want int, what string) int64 {
			t.Helper()
			code, out := call(key, "POST", "/v1/trials", map[string]any{"node_id": m, "command": []string{"mine"}, "image": "own"})
			if code != want {
				t.Fatalf("%s: %d %s", what, code, out)
			}
			var made struct{ ID int64 }
			_ = json.Unmarshal([]byte(out), &made)
			return made.ID
		}
		money := func() (n int) {
			t.Helper()
			must(t, st.DB.QueryRow(ctx, `SELECT count(*) FROM ledger`).Scan(&n))
			return n
		}
		before := money()
		try("cm_try", 400, "not allowed by the owner")
		want(st.SetTrials(ctx, acme, m, true), store.ErrNotFound, "allowed by somebody else")
		must(t, st.SetTrials(ctx, peter, m, true))
		try("cm_try2", 400, "no partner")
		if o := offer(acme, m); !o.Trials {
			t.Fatal("not offered")
		}
		// An ordinary job cannot claim to be a test: it is paid for.
		code, out := call("cm_try", "POST", "/v1/jobs", map[string]any{"image": "x@sha256:" + strings.Repeat("a", 64), "command": []string{"x"}, "cpu": 1, "mem_mb": 64, "disk_mb": 64, "timeout_s": 60, "node_id": m, "Trial": true, "trial": true, "trial_node": m})
		var paid struct{ ID int64 }
		must(t, json.Unmarshal([]byte(out), &paid))
		var fair bool
		must(t, st.DB.QueryRow(ctx, `SELECT rate > 0 AND trial_node IS NULL FROM jobs WHERE id=$1`, paid.ID).Scan(&fair))
		if code != 200 || !fair {
			t.Fatal("a job said it was a test: ", code, out)
		}
		must(t, st.Cancel(ctx, paid.ID))

		// Conditions that no job can meet refuse the test at once, and say why.
		exec(`UPDATE partners SET agreement='{"countries":["XX"]}' WHERE owner=$1`, *peter.ID)
		if code, out := call("cm_try", "POST", "/v1/trials", map[string]any{"node_id": m}); code != 409 || !strings.Contains(out, "only machines in XX") {
			t.Fatal("against the conditions: ", code, out)
		}
		exec(`UPDATE partners SET agreement=NULL WHERE owner=$1`, *peter.ID)

		id := try("cm_try", 200, "the first")
		try("cm_try", 409, "a second while the first waits")
		j, err := st.Job(ctx, id)
		must(t, err)
		if strings.Contains(strings.Join(j.Command, " "), "mine") || j.Image == "own" || j.TimeoutS > 300 || j.MemMB > 1024 {
			t.Fatal("the caller chose what runs: ", j)
		}
		if l, err := sched.Claim(ctx, node); err == nil {
			t.Fatal("another machine took it: ", l)
		}
		// Not finishing is not the company's fault, up to three times a day.
		for i := range 2 {
			l, err := sched.Claim(ctx, m)
			must(t, err)
			must(t, sched.Release(ctx, l.ID, m))
			must(t, sched.Expire(ctx))
			if j, err = st.Job(ctx, id); err != nil || j.State != "cancelled" {
				t.Fatal("waits for another machine: ", j.State, err)
			}
			id = try("cm_try", 200, fmt.Sprint("after a stop ", i))
		}
		l, err := sched.Claim(ctx, m)
		must(t, err)
		if l.Job.ID != id {
			t.Fatal(l.Job.ID)
		}
		must(t, sched.Renew(ctx, l.ID, m))
		exec(`UPDATE leases SET started_at=now() - interval '20 seconds' WHERE id=$1`, l.ID)
		must(t, sched.Complete(ctx, l.ID, m, scheduler.Result{Success: true, Seconds: 20, Quiet: true,
			Logs: "core 400\nall 1500\ndisk NaN\ngpu Example \x1b[31mcard, 24 GB\ncore_mb_s 9\nall 1e99\ntook 1500\n"}, ""))
		if money() != before {
			t.Fatal("a free test cost something")
		}
		code, out = call("cm_try", "GET", "/v1/trials", nil)
		var list []struct {
			Node, Job int64
			State     string
			Core      float64 `json:"core_mb_s"`
			All       float64 `json:"all_mb_s"`
			Disk      float64 `json:"disk_mb_s"`
			Start     float64 `json:"start_s"`
			NodeID    int64   `json:"node_id"`
			GPU       []string
		}
		must(t, json.Unmarshal([]byte(out), &list))
		if code != 200 || len(list) != 3 || list[0].NodeID != m || list[0].Core != 400 || list[0].All != 0 || list[0].Disk != 0 || list[0].Start < 4.5 || list[0].Start > 9 || len(list[0].GPU) != 1 || strings.Contains(list[0].GPU[0], "\x1b") {
			t.Fatal(code, out)
		}
		if _, out := call("cm_try2", "GET", "/v1/trials", nil); strings.TrimSpace(out) != "[]" {
			t.Fatal("another company sees it: ", out)
		}
		try("cm_try", 409, "again in the same month")
		exec(`UPDATE jobs SET created_at=now() - interval '31 days' WHERE trial_node=$1`, m)
		id = try("cm_try", 200, "a month later")
		must(t, st.SetTrials(ctx, peter, m, false))
		if _, err := sched.Claim(ctx, m); !errors.Is(err, store.ErrNoJob) {
			t.Fatal("ran after the owner said no: ", err)
		}
		if j, err = st.Job(ctx, id); err != nil || j.State != "cancelled" {
			t.Fatal(j.State, err)
		}
		must(t, st.SetTrials(ctx, peter, m, true))
		must(t, st.SetMaintenance(ctx, peter, m, &store.Maintenance{From: time.Now().Add(5 * time.Minute), To: time.Now().Add(time.Hour)}))
		try("cm_try", 409, "just before maintenance")
		exec(`UPDATE nodes SET removed=true WHERE id=$1`, m)
	})

	t.Run("a company profile", func(t *testing.T) {
		exec(`DELETE FROM notices`)
		seen := func() (store.Company, store.CompanyProfile) { // by a partner, and by the operator
			t.Helper()
			m, err := st.Market(ctx, acme)
			must(t, err)
			all, err := st.Market(ctx, store.User{})
			must(t, err)
			for _, c := range all.Profiles {
				if c.ID == *peter.ID {
					return m.Companies[0], c
				}
			}
			t.Fatal("the operator does not see the company")
			return store.Company{}, store.CompanyProfile{}
		}
		okay := func(code int, out string) {
			t.Helper()
			if code != 200 {
				t.Fatal(code, out)
			}
		}
		must(t, st.CreateAccessKey(ctx, peter, "x", "admin", api.Hash("cm_peter"), 0))
		admin, change := fmt.Sprintf("/v1/admin/profiles/%d", *peter.ID), map[string]any{"name": "Peter Compute", "country": "de", "about": "New text"}
		// A description that only the listing holds is part of the profile too.
		if _, op := seen(); op.Profile.About == "" {
			t.Fatal("the operator does not see the description")
		}
		okay(call("cm_peter", "POST", "/v1/market/profile", change))
		card, op := seen()
		if card.Profile.Name != "" || op.Change == nil || op.Change.Operator || op.Change.Profile.Country != "DE" {
			t.Fatalf("a change must wait for the operator: %+v %+v", card.Profile, op)
		}
		// Neither side answers its own change, nor for another company.
		answer := map[string]any{"hash": op.Change.Hash, "accept": true}
		if code, _ := call("cm_peter", "POST", "/v1/market/profile/answer", answer); code != 409 {
			t.Fatal("accepted its own change: ", code)
		}
		if code, _ := call("cm_peter", "POST", admin+"/answer", answer); code != 403 {
			t.Fatal("answered as the operator: ", code)
		}
		if code, _ := call("cm_peter", "POST", admin, change); code != 403 {
			t.Fatal("suggested as the operator: ", code)
		}
		if code, _ := call("operator", "POST", admin+"/answer", map[string]any{"hash": "old", "accept": true}); code != 409 {
			t.Fatal("accepted what was not read: ", code)
		}
		okay(call("operator", "POST", admin+"/answer", answer))
		card, op = seen()
		if card.Profile.Name != "Peter Compute" || card.About != "New text" || op.Change != nil || store.CompanyLabel("peter") != "Peter Compute" || len(notices(peter, "profile")) != 1 {
			t.Fatalf("not published: %+v %+v", card, op)
		}
		if listed := card.Status; listed == "" {
			t.Fatal("left the marketplace")
		}

		// The other way round.
		okay(call("operator", "POST", admin, map[string]any{"name": "Peter Compute GmbH", "country": "DE", "about": "New text", "note": "The register says so"}))
		card, op = seen()
		if card.Profile.Name != "Peter Compute" || op.Change == nil || !op.Change.Operator || len(notices(peter, "profile")) != 2 {
			t.Fatalf("published without the company: %+v %+v", card.Profile, op)
		}
		okay(call("cm_peter", "POST", "/v1/market/profile", change)) // saving the form as it is
		if _, op = seen(); op.Change == nil {
			t.Fatal("saving without changes dropped the operator's")
		}
		if code, _ := call("operator", "POST", admin+"/answer", map[string]any{"hash": op.Change.Hash, "accept": true}); code != 409 {
			t.Fatal("the operator accepted its own change: ", code)
		}
		okay(call("cm_peter", "POST", "/v1/market/profile/answer", map[string]any{"hash": op.Change.Hash, "accept": false}))
		if card, op = seen(); card.Profile.Name != "Peter Compute" || op.Change != nil {
			t.Fatalf("declined, but: %+v %+v", card.Profile, op)
		}

		// Nobody can look like another company.
		for _, name := range []string{"Acme", "RIVAL", "ri-val"} {
			if code, _ := call("cm_peter", "POST", "/v1/market/profile", map[string]any{"name": name}); code != 409 {
				t.Fatal("took the name ", name, ": ", code)
			}
		}
		want(st.NameFree(ctx, "Peter compute"), store.ErrNameTaken, "a new company with a chosen name")
		for _, bad := range []map[string]any{{"country": "Germany"}, {"name": "123"}, {"name": strings.Repeat("x", 61)}, {"location": "a\nb"}} {
			if code, _ := call("cm_peter", "POST", "/v1/market/profile", bad); code != 400 {
				t.Fatal(bad, code)
			}
		}
		exec(`UPDATE accounts SET profile='{}' WHERE id=$1`, peter.ID)
	})

	t.Run("a data centre certificate", func(t *testing.T) {
		badge := func() *store.Certificate {
			m, err := st.Market(ctx, acme)
			must(t, err)
			return m.Companies[0].Certificate
		}
		c := store.Certificate{Kind: "ISO/IEC 27001", Issuer: "Example Cert", Number: "42", Site: "Hall 1", Until: time.Now().AddDate(1, 0, 0).Format(time.DateOnly)}
		must(t, st.SetCertificate(ctx, *peter.ID, &c))
		waiting := func() store.CertificateReview {
			m, err := st.Market(ctx, store.User{})
			must(t, err)
			if len(m.Certificates) != 1 {
				t.Fatalf("%+v", m.Certificates)
			}
			return m.Certificates[0]
		}
		seen := waiting()
		if badge() != nil {
			t.Fatal("shown before it was checked")
		}
		c.Number = "43"
		must(t, st.SetCertificate(ctx, *peter.ID, &c))
		want(st.ApproveCertificate(ctx, *peter.ID, seen.Hash, true), store.ErrNotFound, "approving what was changed meanwhile")
		must(t, st.ApproveCertificate(ctx, *peter.ID, waiting().Hash, true))
		if b := badge(); b == nil || b.Number != "43" {
			t.Fatalf("badge: %+v", b)
		}
		exec(`UPDATE accounts SET certificate=jsonb_set(certificate, '{until}', '"2020-01-01"') WHERE id=$1`, peter.ID)
		if badge() != nil {
			t.Fatal("shown after it ran out")
		}
		exec(`UPDATE accounts SET certificate=jsonb_set(certificate, '{until}', '"2090-01-01"') WHERE id=$1`, peter.ID)
		must(t, st.RevokeCertificate(ctx, *peter.ID))
		if badge() != nil {
			t.Fatal("shown after it was taken away")
		}
	})

	t.Run("the status page", func(t *testing.T) {
		must(t, st.Tick(ctx))
		exec(`INSERT INTO uptime SELECT day-2, 720, last_at-interval '2 days', (day-2)::timestamp AT TIME ZONE 'UTC' FROM uptime`)
		code, out := call("", "GET", "/v1/status", nil)
		var s store.Status
		must(t, json.Unmarshal([]byte(out), &s))
		if code != 200 || len(s.Days) != 3 || s.Days[0].Up != 50 || s.Days[1].Up != 0 || len(s.Incidents) != 0 {
			t.Fatal(code, out)
		}
		if code, _ := call("token-one", "POST", "/v1/admin/incidents", map[string]any{"title": "x", "text": "y"}); code != 401 && code != 403 {
			t.Fatal("a stranger writes: ", code)
		}
		if code, out := call("operator", "POST", "/v1/admin/incidents", map[string]any{"title": "Slow start", "text": "Jobs start late."}); code != 200 {
			t.Fatal(code, out)
		}
		s, err := st.Status(ctx)
		must(t, err)
		if len(s.Incidents) != 1 || s.Incidents[0].Resolved != nil {
			t.Fatalf("%+v", s)
		}
		must(t, st.SaveIncident(ctx, s.Incidents[0].ID, "Slow start", "Fixed.", true))
		if s, err = st.Status(ctx); err != nil || s.Incidents[0].Resolved == nil {
			t.Fatalf("%+v %v", s, err)
		}
		must(t, st.DeleteIncident(ctx, s.Incidents[0].ID))
		for _, secret := range []string{"acme", "peter", "node", "job"} {
			if _, out := call("", "GET", "/v1/status", nil); strings.Contains(out, secret) {
				t.Error("the public page says ", secret)
			}
		}
	})
}
