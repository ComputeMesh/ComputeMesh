package test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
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

// One provider has four machines in one private network. Acme has booked two of
// them, Bolt the other two, and both run a job on their machines together.
//
// This checks what the server allows. With MESH_TEST_SERVERS set to four
// containers, real agents run the jobs too: see test/mesh/run.sh.
func TestTeam(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	dir := t.TempDir()
	pg := embedded.NewDatabase(embedded.DefaultConfig().Port(54377).RuntimePath(filepath.Join(dir, "pg")))
	must(t, pg.Start())
	defer func() { must(t, pg.Stop()) }()
	st, err := store.Open(ctx, "postgres://postgres:postgres@localhost:54377/postgres", 30*time.Second)
	must(t, err)
	defer st.DB.Close()
	st.Pricing = &store.Pricing{FeePercent: 20}
	sched := scheduler.Scheduler{Store: st, Share: true}
	blobs, err := blob.New(filepath.Join(dir, "blobs"))
	must(t, err)
	real := strings.Fields(os.Getenv("MESH_TEST_SERVERS"))
	web := httptest.NewUnstartedServer((&api.Server{Sched: sched, Blobs: blobs, AdminKey: "op", Secret: make([]byte, 32)}).Handler())
	if len(real) == 4 {
		web.Listener.Close()
		web.Listener, err = net.Listen("tcp", ":18099") // the containers have to reach it
		must(t, err)
	}
	web.Start()
	defer web.Close()
	keys := map[string]string{}
	company := func(name string) store.User {
		id, err := st.SSOAccount(ctx, "company:"+name, name)
		must(t, err)
		u := store.User{ID: &id, Name: name, Account: name, Company: true, CompanyAdmin: true, Consumer: true, Provider: true}
		keys[name] = "key-" + name
		must(t, st.CreateAccessKey(ctx, u, "test", "admin", api.Hash(keys[name]), 1))
		return u
	}
	peter, acme, bolt := company("peter"), company("acme"), company("bolt")
	_, err = st.DB.Exec(ctx, `INSERT INTO partners (owner, company, accepted) VALUES ($1, 'acme', true), ($1, 'bolt', true)`, peter.ID)
	must(t, err)
	call := func(key, method, path string, in any) (int, map[string]any) {
		t.Helper()
		body, _ := json.Marshal(in)
		req, _ := http.NewRequest(method, web.URL+path, bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+key)
		res, err := http.DefaultClient.Do(req)
		must(t, err)
		defer res.Body.Close()
		text, _ := io.ReadAll(res.Body)
		out := map[string]any{"text": string(text)}
		_ = json.Unmarshal(text, &out)
		return res.StatusCode, out
	}

	var ids []int64
	for i := range 4 {
		name := fmt.Sprintf("server-%d", i+1)
		must(t, st.CreateEnrollToken(ctx, peter, api.Hash("enroll-"+name), 1, "", ""))
		if len(real) == 4 {
			agent := func(args ...string) *exec.Cmd {
				return exec.CommandContext(ctx, "docker", append([]string{"exec", "-i", real[i], "/agent", "-home", "/root/mesh"}, args...)...)
			}
			out, err := agent("-server", "http://host.docker.internal:18099", "-enroll", "enroll-"+name, "-runtime", "gvisor", "-cpu", "1", "-mem", "256", "-disk", "2000", "-connect-only").CombinedOutput()
			if err != nil {
				t.Fatalf("%v: %s", err, out)
			}
			var id int64
			must(t, st.DB.QueryRow(ctx, `SELECT max(id) FROM nodes`).Scan(&id))
			ids = append(ids, id)
			run := agent()
			_, err = run.StdinPipe()
			must(t, err)
			if testing.Verbose() {
				run.Stdout, run.Stderr = os.Stdout, os.Stdout
			}
			must(t, run.Start())
			defer func() { stop(); _ = run.Wait() }()
		} else {
			id, err := st.Redeem(ctx, api.Hash("enroll-"+name), store.Node{Owner: name, Arch: "amd64", CPU: 1, MemMB: 256, DiskMB: 2000, Sandboxed: true}, api.Hash("token-"+name))
			must(t, err)
			ids = append(ids, id)
			must(t, st.Heartbeat(ctx, id, false, nil, 1))
			must(t, st.SetFirewall(ctx, id, true, true, i != 3)) // the last one's agent cannot connect jobs yet
		}
		must(t, st.SetPrice(ctx, peter, ids[i], euro/10))
		must(t, st.SetPrivate(ctx, peter, ids[i], false))
	}
	must(t, st.SetGroup(ctx, peter, "Rack A", ids))
	booked := func(u store.User, node int64) (id int64) {
		must(t, st.DB.QueryRow(ctx, `INSERT INTO bookings (node_id, provider, consumer, state, turn, answer_by, days, price, agreed_at, starts_at, ends_at, started, paid_days)
			VALUES ($1,$2,$3,'booked','',now(),1,1000000,now(),now()-interval '1 minute',now()+interval '1 day',true,1) RETURNING id`, node, peter.ID, u.ID).Scan(&id))
		return id
	}
	firstOfAcme := booked(acme, ids[0])
	booked(acme, ids[1])
	booked(bolt, ids[2])
	booked(bolt, ids[3])

	const image = "busybox:1.37@sha256:5b0da975d434fb4475a57a353c505122dffbe8b066b7414a3a4391e20bc41028"
	job := func(node int64, command string) map[string]any {
		return map[string]any{"image": image, "command": []string{"sh", "-c", command}, "cpu": 1, "mem_mb": 64, "disk_mb": 1500, "timeout_s": 90, "node_id": node, "nodes": 2, "allow_standard": true, "name": "train"}
	}
	refused := func(why string, key string, j map[string]any) {
		t.Helper()
		if code, out := call(key, "POST", "/v1/jobs", j); code != http.StatusBadRequest {
			t.Fatalf("%s: %d %v", why, code, out["text"])
		}
	}
	if len(real) == 4 {
		realTeams(t, st, real, ids, func(who string, node int64, command string) (int, map[string]any) {
			return call(keys[who], "POST", "/v1/jobs", job(node, command))
		}, func() error { return st.CheckGroup(ctx, peter, "Rack A") })
		return
	}

	// Before the provider's machines have found each other, and with a machine
	// whose agent is too old, there is nothing to work together on.
	refused("never checked", keys["acme"], job(ids[0], "true"))
	must(t, st.CheckGroup(ctx, peter, "Rack A"))
	word, _, err := st.GroupOrder(ctx, ids[0])
	must(t, err)
	for _, n := range ids {
		var found []store.Link
		for _, o := range ids {
			if o != n {
				found = append(found, store.Link{ID: o, OK: true, MS: 1, Mbps: 1000})
			}
		}
		must(t, st.AddLinks(ctx, n, word, found))
	}
	refused("an old agent", keys["bolt"], job(ids[2], "true"))
	must(t, st.SetFirewall(ctx, ids[3], true, true, true))
	three := job(ids[0], "true")
	three["nodes"] = 3 // Acme has two
	refused("a machine somebody else has booked", keys["acme"], three)
	refused("another company's machine", keys["acme"], job(ids[2], "true"))
	for k, v := range map[string]any{"volume": "data", "always": true, "output_url": "https://storage.example.com/x", "split": 2, "nodes": -1, "node_id": 0} {
		j := job(ids[0], "true")
		j[k] = v
		refused(k, keys["acme"], j)
	}

	submit := func(who string, node int64) int64 {
		t.Helper()
		code, out := call(keys[who], "POST", "/v1/jobs", job(node, "true"))
		if code != 200 || out["parts"] != 2.0 {
			t.Fatalf("submit: %d %v", code, out["text"])
		}
		return int64(out["id"].(float64))
	}
	first := submit("acme", ids[0])
	other := submit("bolt", ids[2])
	type run struct {
		token string
		lease string
		job   int64
	}
	claim := func(i int) run {
		t.Helper()
		token := fmt.Sprintf("token-server-%d", i+1)
		code, out := call(token, "POST", fmt.Sprintf("/v1/nodes/%d/claim", ids[i]), nil)
		if code != 200 {
			t.Fatalf("claim: %d %v", code, out["text"])
		}
		j := out["job"].(map[string]any)
		if j["nodes"] != 2.0 || j["team_node"] != float64(i%2+1) {
			t.Fatalf("place: %v", j)
		}
		return run{token, fmt.Sprintf("/v1/leases/%.0f", out["id"]), int64(j["id"].(float64))}
	}
	runs := []run{claim(0), claim(1), claim(2), claim(3)}
	print := func(i int) string { return strings.Repeat(string(rune('a'+i)), 64) }
	join := func(as, lease int) (int, string) {
		t.Helper()
		code, out := call(runs[as].token, "POST", runs[lease].lease+"/mesh", map[string]any{"cert": print(as), "addresses": []string{fmt.Sprintf("10.0.0.%d:26170", as+1)}})
		return code, out["text"].(string)
	}
	// Each learns about the other machine of its own customer, and nothing about the rest.
	for i := range 4 {
		if code, text := join(i, i); code != 200 {
			t.Fatalf("join: %d %s", code, text)
		}
	}
	for i := range 4 {
		_, text := join(i, i)
		for o := range 4 {
			mate := o != i && o/2 == i/2
			if strings.Contains(text, print(o)) != mate || strings.Contains(text, fmt.Sprintf("10.0.0.%d:", o+1)) != mate {
				t.Fatalf("machine %d learns about %d: %s", i+1, o+1, text)
			}
		}
	}
	// Bolt's machine cannot ask in the name of Acme's, and addresses are private ones.
	if code, text := join(2, 0); code != http.StatusConflict {
		t.Fatalf("a machine joined another customer's job: %d %s", code, text)
	}
	if _, text := join(1, 1); strings.Contains(text, print(2)) {
		t.Fatal("the stranger's fingerprint stayed")
	}
	for _, bad := range []map[string]any{{"cert": "x", "addresses": []string{"10.0.0.1:26170"}}, {"cert": print(0), "addresses": []string{"8.8.8.8:26170"}}, {"cert": print(0), "addresses": []string{}}, {"cert": print(0), "addresses": []string{"127.0.0.1:26170"}}} {
		if code, _ := call(runs[0].token, "POST", runs[0].lease+"/mesh", bad); code != http.StatusBadRequest {
			t.Fatalf("accepted %v: %d", bad, code)
		}
	}
	// Customers do not see how the machines reach each other.
	_, out := call(keys["acme"], "GET", fmt.Sprintf("/v1/jobs/%d", first), nil)
	if text := out["text"].(string); strings.Contains(text, "10.0.0.") || strings.Contains(text, print(0)) {
		t.Fatal("the customer sees the owner's addresses: ", text)
	}

	// Node 1 is done: the other no longer waits for it, and its key counts no more.
	if code, out := call(runs[0].token, "POST", runs[0].lease+"/complete", scheduler.Result{Success: true, Seconds: 1}); code != 200 {
		t.Fatalf("complete: %d %v", code, out["text"])
	}
	if _, text := join(1, 1); !strings.Contains(text, `"done":[1]`) || strings.Contains(text, print(0)) {
		t.Fatal("after node 1: ", text)
	}
	if code, _ := join(0, 0); code != http.StatusConflict {
		t.Fatal("a job that is over can still ask: ", code)
	}
	// One of Bolt's fails: the rest of its team ends, and Acme's goes on.
	if code, out := call(runs[2].token, "POST", runs[2].lease+"/complete", scheduler.Result{Ran: true, Seconds: 1}); code != 200 {
		t.Fatalf("complete: %d %v", code, out["text"])
	}
	must(t, sched.Expire(ctx))
	state := func(id int64) string {
		j, err := st.Job(ctx, id)
		must(t, err)
		return j.State
	}
	if state(runs[2].job) != "failed" || state(runs[3].job) != "cancelled" || state(runs[1].job) == "cancelled" {
		t.Fatal("states: ", state(runs[2].job), state(runs[3].job), state(runs[1].job))
	}
	if code, _ := join(3, 3); code != http.StatusConflict {
		t.Fatal("a cancelled job can still ask: ", code)
	}
	must(t, st.EndTeams(ctx))
	var left int
	must(t, st.DB.QueryRow(ctx, `SELECT count(*) FROM leases WHERE NOT active AND (mesh_cert<>'' OR mesh_addresses IS NOT NULL)`).Scan(&left))
	if left != 0 {
		t.Fatal("addresses of finished jobs stay")
	}
	if code, _ := call(keys["bolt"], "POST", fmt.Sprintf("/v1/jobs/%d/retry", other), nil); code == 200 {
		t.Fatal("one of a team ran again alone")
	}
	// The booking of one machine ends: no part goes on alone.
	again := submit("bolt", ids[2])
	must(t, st.Cancel(ctx, again))
	must(t, sched.Expire(ctx))
	if s := state(again + 1); s != "cancelled" {
		t.Fatal("the other part: ", s)
	}
	_, err = st.DB.Exec(ctx, `UPDATE bookings SET ends_at=now()+interval '1 minute' WHERE id=$1`, firstOfAcme)
	must(t, err)
	refused("a booking that ends", keys["acme"], job(ids[0], "true"))
	if err := st.Cancel(ctx, first); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
}

// realTeams runs both customers' jobs at once on four containers that stand in
// for servers. Each job looks for everything it must not reach.
func realTeams(t *testing.T, st *store.Store, servers []string, ids []int64, submit func(who string, node int64, command string) (int, map[string]any), check func() error) {
	ctx := context.Background()
	wait := func(what string, most time.Duration, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(most); !ok(); time.Sleep(time.Second) {
			if time.Now().After(end) {
				t.Fatal("not in time: ", what)
			}
		}
	}
	count := func(sql string) (n int) { must(t, st.DB.QueryRow(ctx, sql).Scan(&n)); return n }
	wait("agents that can connect jobs", time.Minute, func() bool { return count(`SELECT count(*) FROM nodes WHERE wires`) == 4 })
	must(t, check())
	wait("the check of the private network", time.Minute, func() bool {
		return count(`SELECT count(*) FROM nodes n WHERE (SELECT count(*) FROM jsonb_array_elements(n.links) l WHERE (l->>'ok')::boolean)=3`) == 4
	})
	real := ""
	for _, s := range servers {
		out, err := exec.Command("docker", "inspect", "-f", "{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}", s).Output()
		must(t, err)
		real += " " + strings.TrimSpace(string(out))
	}
	script := func(secret string) string {
		return `cat /etc/hostname; ip -o addr | grep -v " lo "
try() { if nc -w 2 "$1" "$2" </dev/null >/dev/null 2>&1; then echo "REACHED $1 $2"; else echo "closed $1 $2"; fi; }
for ip in` + real + `; do try $ip 26170; try $ip 2375; done
try 172.17.0.1 26170; try 1.1.1.1 443; try 169.254.169.254 80; try node-3 29500; try 10.213.0.3 29500; try 10.213.0.254 26170
if [ $NODE_RANK = 0 ]; then
  (while true; do echo ` + secret + `-1 | nc -l -p 29500; done) &
  nc -l -p 29501 | wc -c
else
  until nc -w 3 $MASTER_ADDR $MASTER_PORT </dev/null | grep .; do sleep 1; done
  a=$(cut -d. -f1 /proc/uptime)
  until dd if=/dev/zero bs=1M count=500 2>/dev/null | nc node-1 29501; do sleep 1; done
  echo "500 MB in $(($(cut -d. -f1 /proc/uptime) - a)) seconds"
fi`
	}
	for _, c := range []struct {
		who, secret string
		node        int64
	}{{"acme", "acme-secret", ids[0]}, {"bolt", "bolt-secret", ids[2]}} {
		if code, out := submit(c.who, c.node, script(c.secret)); code != 200 {
			t.Fatalf("submit: %d %v", code, out["text"])
		}
	}
	// The agents' port does answer on the servers' own network, so the jobs' "closed" means something.
	open := false
	wait("both jobs", 3*time.Minute, func() bool {
		open = open || exec.Command("docker", "exec", servers[2], "nc", "-z", "-w", "1", strings.Fields(real)[0], "26170").Run() == nil
		return count(`SELECT count(*) FROM jobs WHERE state IN ('pending','assigned','running')`) == 0
	})
	if !open {
		t.Error("the agent's port was never seen open")
	}
	rows, err := st.DB.Query(ctx, `SELECT id FROM jobs ORDER BY id`)
	must(t, err)
	var jobs []int64
	for rows.Next() {
		var id int64
		must(t, rows.Scan(&id))
		jobs = append(jobs, id)
	}
	if len(jobs) != 4 {
		t.Fatal("jobs: ", jobs)
	}
	for i, id := range jobs {
		j, err := st.Job(ctx, id)
		must(t, err)
		t.Logf("%s: %s\n%s", j.Name, j.State, j.Logs)
		own, strange := "acme-secret", "bolt-secret"
		if i > 1 {
			own, strange = strange, own
		}
		if j.State != "succeeded" || strings.Contains(j.Logs, "REACHED") || strings.Count(j.Logs, "closed") != 14 || strings.Contains(j.Logs, strange) || (i%2 == 1 && !strings.Contains(j.Logs, own+"-1")) {
			t.Errorf("job %d of the four is wrong", i+1)
		}
		if i%2 == 0 && !strings.Contains(j.Logs, "524288000") {
			t.Error("not all the data arrived")
		}
	}
	// Nothing of the networks stays on the servers.
	for _, s := range servers {
		out, err := exec.Command("docker", "exec", s, "sh", "-c", "docker ps -aq; ls /root/mesh/scratch").CombinedOutput()
		if err != nil || strings.TrimSpace(string(out)) != "" {
			t.Errorf("left on %s: %v %s", s, err, out)
		}
	}
}
