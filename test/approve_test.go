package test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	embedded "github.com/fergusstrange/embedded-postgres"

	"computemesh/internal/scheduler"
	"computemesh/internal/store"
)

// A command that adds machines may get into the wrong hands. A new machine gets
// nothing until its company approves it.
func TestApproveMachine(t *testing.T) {
	ctx := context.Background()
	pg := embedded.NewDatabase(embedded.DefaultConfig().Port(54383).RuntimePath(filepath.Join(t.TempDir(), "pg")))
	must(t, pg.Start())
	defer func() { must(t, pg.Stop()) }()
	st, err := store.Open(ctx, "postgres://postgres:postgres@localhost:54383/postgres", time.Minute)
	must(t, err)
	defer st.DB.Close()
	sched := scheduler.Scheduler{Store: st, Share: true}
	company := func(name string) store.User {
		id, err := st.SSOAccount(ctx, "company:"+name, name)
		must(t, err)
		return store.User{ID: &id, Name: "Kim", Account: name, Company: true, CompanyAdmin: true}
	}
	owner, other := company("peter"), company("acme")
	joined := 0
	join := func(token string) (int64, error) {
		joined++
		return st.Redeem(ctx, token, store.Node{Owner: "rack\n-1", Arch: "amd64", CPU: 4, MemMB: 2048, DiskMB: 1024, Isolated: true, JoinCode: "482 913", JoinFrom: "192.0.2.7"}, fmt.Sprintf("node-%s-%d", token, joined))
	}
	must(t, st.CreateEnrollToken(ctx, owner, "two", 2, "", ""))
	node, err := join("two")
	must(t, err)
	must(t, st.SetPrivate(ctx, owner, node, false))
	must(t, st.Heartbeat(ctx, node, false, nil, 0))
	job, err := st.CreateJob(ctx, store.Job{Image: "x", CPU: 1, MemMB: 64, DiskMB: 1, TimeoutS: 100, Arch: "amd64", InputKey: "in", AccountID: owner.ID})
	must(t, err)

	waits := func() {
		t.Helper()
		if l, err := sched.Claim(ctx, node); !errors.Is(err, store.ErrNoJob) {
			t.Fatalf("got a job: %+v %v", l, err)
		}
		list, err := st.Nodes(ctx, owner)
		must(t, err)
		if n := list[0]; n.JoinCode != "482 913" || n.JoinFrom != "192.0.2.7" || n.Blocked == "" {
			t.Fatalf("shown as %q %q %q", n.JoinCode, n.JoinFrom, n.Blocked)
		}
	}
	waits()
	var title, text string
	must(t, st.DB.QueryRow(ctx, `SELECT title, text FROM notices WHERE account_id=$1 AND kind='join' AND NOT mailed`, owner.ID).Scan(&title, &text))
	if title != "Machine rack-1 wants to join" || !strings.Contains(text, "482 913") || !strings.Contains(text, "192.0.2.7") || !strings.Contains(text, "Kim") {
		t.Fatal(title, text)
	}

	// Neither another company, nor a colleague who is no admin, nor the operator can
	// let it in, also not by unblocking it.
	colleague := owner
	colleague.CompanyAdmin = false
	for _, u := range []store.User{other, colleague, {}} {
		if err := st.ApproveNode(ctx, u, node); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("approved by %+v: %v", u, err)
		}
	}
	must(t, st.BlockNode(ctx, node, ""))
	waits()

	// What the operator blocked meanwhile stays blocked.
	must(t, st.BlockNode(ctx, node, "looks odd"))
	must(t, st.ApproveNode(ctx, owner, node))
	if l, err := sched.Claim(ctx, node); !errors.Is(err, store.ErrNoJob) {
		t.Fatalf("a blocked machine got a job: %+v %v", l, err)
	}
	must(t, st.BlockNode(ctx, node, ""))
	l, err := sched.Claim(ctx, node)
	must(t, err)
	if l.Job.ID != job {
		t.Fatal("wrong job", l.Job.ID)
	}
	if err := st.ApproveNode(ctx, owner, node); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("approved twice:", err)
	}

	// An unknown machine is out at once, without the notice for running jobs.
	stranger, err := join("two")
	must(t, err)
	must(t, st.RemoveNode(ctx, owner, stranger, store.TakeBackNotice))
	must(t, st.FinishRemovals(ctx))
	if _, err := st.NodeByToken(ctx, "node-two-2"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("the stranger is still in:", err)
	}

	// The group is joined with the approval, not before: its machines tell each
	// other their private addresses.
	must(t, st.CreateEnrollToken(ctx, owner, "rack", 2, "rack-1", "gpu-large"))
	for range 2 {
		id, err := join("rack")
		must(t, err)
		for _, group := range []string{"", "rack-1"} {
			list, err := st.Nodes(ctx, owner)
			must(t, err)
			if n := list[len(list)-1]; n.ID != id || n.Group != group || n.NodeType != "gpu-large" {
				t.Fatalf("machine %d in group %q of type %q, want group %q", n.ID, n.Group, n.NodeType, group)
			}
			if group == "" {
				must(t, st.ApproveNode(ctx, owner, id))
			}
		}
	}
	must(t, st.CheckGroup(ctx, owner, "rack-1"))

	// A cancelled command adds nothing, and only its own company can cancel it.
	must(t, st.CreateEnrollToken(ctx, owner, "again", 5, "", ""))
	if err := st.CancelEnrollToken(ctx, other, "again"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("cancelled by another company:", err)
	}
	must(t, st.CancelEnrollToken(ctx, owner, "again"))
	if _, err := join("again"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("a cancelled command still works:", err)
	}
}
