package test

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"computemesh/internal/agent"
	"computemesh/internal/api"
	"computemesh/internal/blob"
	"computemesh/internal/scheduler"
	"computemesh/internal/store"

	embedded "github.com/fergusstrange/embedded-postgres"
)

// Real agents on this computer check that they reach each other at its private
// address. The owner sees who did not answer; partners see only that all did.
func TestPrivateNetwork(t *testing.T) {
	list, _ := net.InterfaceAddrs()
	private := ""
	for _, a := range list {
		if p, err := netip.ParsePrefix(a.String()); err == nil && api.PrivateAddress(p.Addr()) {
			private = p.Addr().String()
		}
	}
	if private == "" {
		t.Skip("this computer has no private address")
	}
	ctx, stop := context.WithCancel(context.Background())
	dir := t.TempDir()
	pg := embedded.NewDatabase(embedded.DefaultConfig().Port(54373).RuntimePath(filepath.Join(dir, "pg")))
	must(t, pg.Start())
	defer func() { must(t, pg.Stop()) }()
	st, err := store.Open(ctx, "postgres://postgres:postgres@localhost:54373/postgres", time.Minute)
	must(t, err)
	defer st.DB.Close()
	st.Pricing = &store.Pricing{FeePercent: 20}
	sched := scheduler.Scheduler{Store: st, Share: true}
	blobs, err := blob.New(filepath.Join(dir, "blobs"))
	must(t, err)
	web := httptest.NewServer((&api.Server{Sched: sched, Blobs: blobs, AdminKey: "op", Secret: make([]byte, 32)}).Handler())
	defer web.Close()
	defer stop()
	company := func(name string) store.User {
		id, err := st.SSOAccount(ctx, "company:"+name, name)
		must(t, err)
		return store.User{ID: &id, Name: name, Account: name, Company: true, CompanyAdmin: true, Consumer: true, Provider: true}
	}
	peter, acme := company("peter"), company("acme")
	_, err = st.DB.Exec(ctx, `INSERT INTO partners (owner, company, accepted) VALUES ($1, 'acme', true)`, peter.ID)
	must(t, err)
	var ids []int64
	start := func(i int) {
		a := &agent.Agent{Server: web.URL, ID: ids[i], Token: "token-" + string(rune('a'+i)), Home: t.TempDir(), Runtime: endless{make(chan struct{}), make(chan struct{})}, Interval: 100 * time.Millisecond}
		go func() { _ = a.Run(ctx) }()
	}
	for i := range 3 {
		name := string(rune('a' + i))
		must(t, st.CreateEnrollToken(ctx, peter, "enroll-"+name, 1, "", ""))
		id, err := st.Redeem(ctx, "enroll-"+name, store.Node{Owner: name, Arch: "amd64", CPU: 2, MemMB: 1024, DiskMB: 1024, Isolated: true}, api.Hash("token-"+name))
		must(t, err)
		must(t, st.SetPrice(ctx, peter, id, euro/10))
		must(t, st.SetPrivate(ctx, peter, id, false))
		must(t, st.Heartbeat(ctx, id, false, nil, 1))
		ids = append(ids, id)
	}
	wait := func(what string, ok func([]store.NodeSummary) bool) []store.NodeSummary {
		t.Helper()
		var list []store.NodeSummary
		for range 150 {
			list, err = st.Nodes(ctx, peter)
			must(t, err)
			if ok(list) {
				return list
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatalf("%s: %+v", what, list)
		return nil
	}

	// Only one's own machines, by somebody who manages them.
	if err := st.SetGroup(ctx, acme, "Rack A", ids); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("a stranger grouped machines: ", err)
	}
	member := peter
	member.CompanyAdmin = false
	if err := st.SetGroup(ctx, member, "Rack A", ids); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("somebody who may not: ", err)
	}
	must(t, st.SetGroup(ctx, peter, "Rack A", ids[:1]))
	if err := st.CheckGroup(ctx, peter, "Rack A"); !errors.Is(err, store.ErrGroupSmall) {
		t.Fatal("a group of one: ", err)
	}
	must(t, st.SetGroup(ctx, peter, "Rack A", ids))
	if err := st.CheckGroup(ctx, acme, "Rack A"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("a stranger's check: ", err)
	}

	// The third has not started: the others say so, and nobody is told that all is well.
	start(0)
	start(1)
	must(t, st.CheckGroup(ctx, peter, "Rack A"))
	if err := st.CheckGroup(ctx, peter, "Rack A"); !errors.Is(err, store.ErrGroupBusy) {
		t.Fatal("two checks at once: ", err)
	}
	found := wait("two of three", func(l []store.NodeSummary) bool { return len(l[0].Links) == 1 && len(l[1].Links) == 1 })
	if x := found[0].Links[0]; !x.OK || x.ID != ids[1] || x.MS <= 0 || x.Mbps <= 0 || found[0].Connected != nil || found[0].Group != "Rack A" {
		t.Fatalf("what the first found: %+v", found[0])
	}
	start(2)
	found = wait("all three", func(l []store.NodeSummary) bool { return l[0].Connected != nil })
	if c := found[2].Connected; c == nil || c.Size != 3 || c.Group < 10000 || c.Mbps <= 0 || c.MS <= 0 {
		t.Fatalf("connected: %+v", c)
	}
	seen, err := st.Offers(ctx, acme)
	must(t, err)
	text, _ := json.Marshal(seen)
	if len(seen) != 3 || seen[0].Connected == nil || seen[0].Connected.Size != 0 || strings.Contains(string(text), `"size"`) || strings.Contains(string(text), "Rack A") || strings.Contains(string(text), private) {
		t.Fatalf("partners see: %s", text)
	}

	// Nobody can add results to a check they were not asked for, and addresses do not stay.
	if err := st.AddLinks(ctx, ids[0], "", []store.Link{{ID: ids[1], OK: true}}); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("results without a check: ", err)
	}
	_, err = st.DB.Exec(ctx, `UPDATE nodes SET link_asked=now() - interval '3 minutes'`)
	must(t, err)
	if word, _, err := st.GroupOrder(ctx, ids[0]); err != nil || word != "" {
		t.Fatal("an old check goes on: ", err)
	}
	must(t, st.ForgetLinks(ctx))
	var left int
	must(t, st.DB.QueryRow(ctx, `SELECT count(*) FROM nodes WHERE link_word<>'' OR link_addresses IS NOT NULL`).Scan(&left))
	if left != 0 {
		t.Fatal("private addresses stay")
	}
	// One that is removed does not part the others, and the number stays.
	before := found[0].Connected.Group
	_, err = st.DB.Exec(ctx, `UPDATE nodes SET removed=true WHERE id=$1`, ids[1])
	must(t, err)
	rest, err := st.Nodes(ctx, peter)
	must(t, err)
	if len(rest) != 2 || rest[0].Connected == nil || rest[0].Connected.Size != 2 || rest[0].Connected.Group != before {
		t.Fatalf("after one was removed: %+v", rest)
	}
	_, err = st.DB.Exec(ctx, `UPDATE nodes SET removed=false WHERE id=$1`, ids[1])
	must(t, err)

	// Another group is another network: what was found no longer holds.
	must(t, st.SetGroup(ctx, peter, "Rack B", ids[2:]))
	list2, err := st.Nodes(ctx, peter)
	must(t, err)
	if list2[0].Connected != nil || len(list2[0].Links) != 0 || list2[0].Group != "Rack A" || list2[2].Group != "Rack B" {
		t.Fatalf("after a machine left: %+v", list2)
	}
}
