package test

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"computemesh/internal/api"
	"computemesh/internal/blob"
	"computemesh/internal/keycloak"
	"computemesh/internal/scheduler"
	"computemesh/internal/store"

	embedded "github.com/fergusstrange/embedded-postgres"
)

// issuer stands in for the sign-in service.
type issuer struct {
	key *rsa.PrivateKey
	web *httptest.Server
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func newIssuer(t *testing.T) *issuer {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	must(t, err)
	i := &issuer{key: key}
	i.web = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"keys":[{"kty":"RSA","alg":"RS256","use":"sig","kid":"1","n":%q,"e":%q}]}`,
			b64(key.N.Bytes()), b64(big.NewInt(int64(key.E)).Bytes()))
	}))
	t.Cleanup(i.web.Close)
	return i
}

func (i *issuer) claims(name, company string, roles ...string) map[string]any {
	c := map[string]any{"iss": i.web.URL, "aud": "computemesh-api", "sub": "id-" + name, "preferred_username": name,
		"exp": time.Now().Add(time.Hour).Unix(), "iat": time.Now().Unix(), "realm_access": map[string]any{"roles": roles}}
	if company != "" {
		c["groups"] = []string{"/companies/" + company}
	}
	return c
}

func unsigned(alg string, claims map[string]any) string {
	h, _ := json.Marshal(map[string]string{"alg": alg, "kid": "1", "typ": "JWT"})
	c, _ := json.Marshal(claims)
	return b64(h) + "." + b64(c)
}

func signed(key *rsa.PrivateKey, claims map[string]any) string {
	body := unsigned("RS256", claims)
	sum := sha256.Sum256([]byte(body))
	sig, _ := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	return body + "." + b64(sig)
}

// route is every address the server answers, read from its source, so a new one
// is tested without anyone thinking of it.
var route = regexp.MustCompile(`m\.Handle(?:Func)?\("(GET|POST|PUT|DELETE) ([^"]+)"`)

// TestAttacks plays people who should not get in: strangers, another company, a
// company's own members, weak access keys, and other companies' machines.
func TestAttacks(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	pg := embedded.NewDatabase(embedded.DefaultConfig().Port(54397).RuntimePath(filepath.Join(dir, "pg")))
	must(t, pg.Start())
	defer func() { must(t, pg.Stop()) }()
	st, err := store.Open(ctx, "postgres://postgres:postgres@localhost:54397/postgres", time.Minute)
	must(t, err)
	defer st.DB.Close()
	st.Pricing, st.Secret = &store.Pricing{FeePercent: 20}, make([]byte, 32)
	blobs, err := blob.New(filepath.Join(dir, "blobs"))
	must(t, err)
	sched := scheduler.Scheduler{Store: st, Share: true}
	idp := newIssuer(t)
	const admin = "operator-key"
	srv := &api.Server{Sched: sched, Blobs: blobs, AdminKey: admin, Secret: st.Secret, MaxJobs: 5,
		SSO: api.NewSSO(idp.web.URL, "web"), Directory: people{
			"victim":   {{ID: "id-vera", Username: "vera", Email: "vera@victim.test", Enabled: true, Admin: true, Consumer: true, Provider: true}},
			"attacker": {{ID: "id-mallory", Username: "mallory", Email: "m@attacker.test", Enabled: true, Admin: true, Consumer: true, Provider: true}}}}
	web := httptest.NewServer(srv.Handler())
	defer web.Close()
	call := func(key, method, path string, in any, headers ...string) (int, string) {
		var body io.Reader
		switch v := in.(type) {
		case nil:
		case string:
			body = strings.NewReader(v)
		default:
			data, _ := json.Marshal(v)
			body = bytes.NewReader(data)
		}
		req, err := http.NewRequest(method, web.URL+path, body)
		must(t, err)
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		for i := 0; i+1 < len(headers); i += 2 {
			req.Header.Set(headers[i], headers[i+1])
		}
		client := &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(method, " ", path, ": ", err)
		}
		defer res.Body.Close()
		out, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(out)
	}
	person := func(name, company string, roles ...string) string {
		return signed(idp.key, idp.claims(name, company, roles...))
	}
	vera := person("vera", "victim", "company-admin", "consumer", "provider")
	mallory := person("mallory", "attacker", "company-admin", "consumer", "provider")
	account := func(company string) int64 {
		id, err := st.SSOAccount(ctx, "company:"+company, company)
		must(t, err)
		return id
	}
	victim, attacker := account("victim"), account("attacker")
	machine := func(key, name string) (int64, string) {
		_, out := call(key, "POST", "/v1/enroll-tokens", nil)
		var made struct {
			Token string
			ID    int64
		}
		must(t, json.Unmarshal([]byte(out), &made))
		_, out = call("", "POST", "/v1/nodes/enroll", map[string]any{"token": made.Token, "owner": name, "arch": "amd64", "cpu": 4, "mem_mb": 4096, "disk_mb": 4096, "isolated": true, "join_code": "", "JoinCode": ""})
		must(t, json.Unmarshal([]byte(out), &made))
		// Only a signed-in admin of its own company lets a machine in: no other
		// company, not the operator, not the machine itself and no access key.
		path := fmt.Sprintf("/v1/nodes/%d/approve", made.ID)
		_, out = call(key, "POST", "/v1/keys", map[string]any{"name": "assistant", "role": "admin", "days": 1})
		var access struct{ Key string }
		must(t, json.Unmarshal([]byte(out), &access))
		if access.Key == "" {
			t.Fatal("no access key: ", out)
		}
		for who, wrong := range map[string]string{"nobody": "", "the operator": admin, "the machine": made.Token, "an access key": access.Key, "another company": map[string]string{vera: mallory, mallory: vera}[key]} {
			if code, _ := call(wrong, "POST", path, nil); code < 401 || code > 404 {
				t.Errorf("%s approved a machine: %d", who, code)
			}
		}
		if code, out := call(key, "POST", path, nil); code != 200 {
			t.Fatal("approve: ", code, out)
		}
		return made.ID, made.Token
	}
	node, nodeToken := machine(vera, "SECRETmachine")
	_, evilToken := machine(mallory, "evil")
	job := func(extra map[string]any) map[string]any {
		j := map[string]any{"image": "a@sha256:" + strings.Repeat("a", 64), "command": []string{"x"}, "cpu": 1, "mem_mb": 64, "disk_mb": 1, "timeout_s": 60, "arch": "amd64"}
		for k, v := range extra {
			j[k] = v
		}
		return j
	}
	submit := func(key string, extra map[string]any) int64 {
		t.Helper()
		code, out := call(key, "POST", "/v1/jobs", job(extra))
		var made struct{ ID int64 }
		if code != 200 || json.Unmarshal([]byte(out), &made) != nil {
			t.Fatal("submit: ", code, out)
		}
		return made.ID
	}
	mine := submit(vera, map[string]any{"name": "SECRETjob", "env": []string{"A=SECRETenv"}, "input": []byte("SECRETinput"), "node_id": node})
	code, out := call(nodeToken, "POST", fmt.Sprintf("/v1/nodes/%d/claim", node), nil)
	var lease store.Lease
	if code != 200 || json.Unmarshal([]byte(out), &lease) != nil || lease.Job.ID != mine {
		t.Fatal("claim: ", code, out)
	}
	must(t, sched.Renew(ctx, lease.ID, node))
	for _, sql := range []string{
		`INSERT INTO storage (account_id, endpoint, region, bucket, access_key, secret) VALUES ($1, '', 'eu', 'SECRETbucket', 'SECRETid', 'x')`,
		`INSERT INTO webhooks (account_id, url) VALUES ($1, 'SECRETurl')`,
		`INSERT INTO ci_connections (account_id, repo, token, cpu, mem_mb, arch) VALUES ($1, 'SECRETrepo', 'x', 1, 1024, 'amd64')`,
		`INSERT INTO latency_targets (account_id, name, host) VALUES ($1, 'SECRETplace', 'x.example.com')`,
		`INSERT INTO notices (account_id, node_id, kind, text) SELECT $1, id, 'price', 'SECRETnotice' FROM nodes WHERE account_id=$1`,
		`INSERT INTO ledger (account_id, kind, amount) VALUES ($1, 'credit', 5000000)`,
		`INSERT INTO partners (owner, company, accepted) VALUES ($1, 'SECRETpartner', true)`,
		`INSERT INTO listings (account_id, about, restricted, allowed) VALUES ($1, 'SECRETabout', true, '{SECRETallowed}')`,
	} {
		if _, err := st.DB.Exec(ctx, sql, victim); err != nil {
			t.Fatal(sql, err)
		}
	}
	keyFor := func(key, role string) string {
		t.Helper()
		code, out := call(key, "POST", "/v1/keys", map[string]any{"name": role + "-SECRETkey", "role": role})
		var made struct{ Key string }
		if code != 200 || json.Unmarshal([]byte(out), &made) != nil {
			t.Fatal("key: ", code, out)
		}
		return made.Key
	}
	victimViewer := keyFor(vera, "viewer")

	// Everything the victim has, to see that nothing changed.
	state := func() string {
		rows, err := st.DB.Query(ctx, `SELECT table_name::text, column_name::text FROM information_schema.columns WHERE table_schema='public'
			AND (column_name='account_id' OR table_name='accounts' AND column_name='id' OR table_name='partners' AND column_name='owner') AND table_name<>'audit' ORDER BY 1`)
		must(t, err)
		var tables [][2]string
		for rows.Next() {
			var a, b string
			must(t, rows.Scan(&a, &b))
			tables = append(tables, [2]string{a, b})
		}
		var all strings.Builder
		for _, x := range tables {
			var s string
			must(t, st.DB.QueryRow(ctx, fmt.Sprintf(`SELECT COALESCE(string_agg((to_jsonb(t) - 'used_at')::text, E'\n' ORDER BY t::text), '') FROM %s t WHERE %s=$1`, x[0], x[1]), victim).Scan(&s))
			all.WriteString(x[0] + ": " + s + "\n")
		}
		var s string
		must(t, st.DB.QueryRow(ctx, `SELECT string_agg((to_jsonb(l) - 'expiry')::text, ' ' ORDER BY id) FROM leases l WHERE job_id=$1`, mine).Scan(&s))
		return all.String() + s
	}

	source, err := os.ReadFile("../internal/api/api.go")
	must(t, err)
	var routes [][2]string
	for _, m := range route.FindAllStringSubmatch(string(source), -1) {
		routes = append(routes, [2]string{m[1], m[2]})
	}
	routes = append(routes, [2]string{"GET", "/v1/endpoints/{id}/{path...}"}, [2]string{"POST", "/v1/endpoints/{id}/{path...}"})
	if len(routes) < 80 {
		t.Fatal("only ", len(routes), " routes found")
	}
	fill := func(path string) string {
		id := mine
		switch {
		case strings.HasPrefix(path, "/v1/nodes/"):
			id = node
		case strings.HasPrefix(path, "/v1/leases/"):
			id = lease.ID
		case strings.HasPrefix(path, "/v1/ci/"), strings.HasPrefix(path, "/v1/latency/"), strings.HasPrefix(path, "/v1/keys/"), strings.HasPrefix(path, "/v1/prices/"):
			id = 1
		}
		return strings.NewReplacer("{id}", fmt.Sprint(id), "{member}", "id-vera", "{name}", "victim", "{conn}", "1", "{ask}", "1",
			"{path...}", "v1/models", "{key}", "in-x", "{file}", "x.yaml").Replace(path)
	}
	// Valid enough for most handlers to go on to the question of whose it is.
	body := func() map[string]any {
		return job(map[string]any{"id": victim, "account": victim, "owner": victim, "company": "victim", "amount": 1000, "private": false, "price": 1, "spot_price": 1,
			"minutes": 5, "on": true, "host": "h.example.com", "port": 2222, "country": "DE", "green": true, "add": false, "accept": true, "terms": true, "approved": true,
			"approve": true, "suspended": true, "reason": "x", "verified": true, "enabled": false, "from": mine, "account_id": victim, "success": true, "seconds": 5,
			"key": "eA==", "lease": lease.ID, "evidence": "eA==", "kubeconfig": "x"})
	}
	public := map[string]bool{"POST /v1/nodes/enroll": true, "POST /v1/signup": true, "POST /v1/invitation": true, "GET /healthz": true, "GET /v1/auth-config": true, "GET /v1/status": true, "GET /status": true, "GET /import/{file}": true,
		"GET /downloads/{name}": true, "GET /": true, "GET /blobs/{key}": true, "PUT /blobs/{key}": true}

	t.Run("no route answers without a sign-in", func(t *testing.T) {
		for _, r := range routes {
			if public[r[0]+" "+r[1]] {
				continue
			}
			for name, key := range map[string]string{"nobody": "", "a wrong key": "cm_" + strings.Repeat("0", 64), "a key's hash": api.Hash(admin)} {
				if code, out := call(key, r[0], fill(r[1]), body()); code != 401 {
					t.Error(name, " at ", r, ": ", code, out)
				}
			}
		}
	})

	t.Run("forged sign-ins are refused", func(t *testing.T) {
		other, err := rsa.GenerateKey(rand.Reader, 2048)
		must(t, err)
		good := func(change func(map[string]any)) map[string]any {
			c := idp.claims("vera", "victim", "company-admin", "consumer", "provider", "platform-admin")
			change(c)
			return c
		}
		same := func(map[string]any) {}
		hs := unsigned("HS256", good(same))
		mac := hmac.New(sha256.New, idp.key.N.Bytes())
		mac.Write([]byte(hs))
		viewer := strings.Split(person("mallory", "attacker"), ".")
		for name, token := range map[string]string{
			"no signature":       unsigned("none", good(same)) + ".",
			"empty signature":    unsigned("RS256", good(same)) + ".",
			"another key":        signed(other, good(same)),
			"public key as hmac": hs + "." + b64(mac.Sum(nil)),
			"changed claims":     unsigned("RS256", good(same)) + "." + viewer[2],
			"expired":            signed(idp.key, good(func(c map[string]any) { c["exp"] = time.Now().Add(-time.Hour).Unix() })),
			"another service":    signed(idp.key, good(func(c map[string]any) { c["aud"] = "account" })),
			"another issuer":     signed(idp.key, good(func(c map[string]any) { c["iss"] = "https://evil.test" })),
			"no audience":        signed(idp.key, good(func(c map[string]any) { delete(c, "aud") })),
		} {
			if code, out := call(token, "GET", "/v1/me", nil); code != 401 {
				t.Error(name, ": ", code, out)
			}
		}
		// A company called like a path, or deeper in the tree, is not that company.
		for _, g := range []string{"/companies/victim/sub", "/other/victim", "victim", "/companies/"} {
			c := idp.claims("eve", "", "company-admin", "consumer")
			c["groups"] = []string{g}
			if _, out := call(signed(idp.key, c), "GET", "/v1/me", nil); strings.Contains(out, `"account":"victim"`) || strings.Contains(out, `"company":true`) {
				t.Error("group ", g, " gave ", out)
			}
		}
	})

	t.Run("another company reaches nothing", func(t *testing.T) {
		stranger := person("solo", "", "consumer", "provider")
		attackers := map[string]string{"another company's admin": mallory, "a person of their own": stranger, "its machine": evilToken,
			"its admin key": keyFor(mallory, "admin"), "its viewer key": keyFor(mallory, "viewer")}
		before := state()
		for _, r := range routes {
			if public[r[0]+" "+r[1]] {
				continue
			}
			for name, key := range attackers {
				// The attacker's own people stay usable for the next request.
				in := body()
				if r[1] == "/v1/storage" || r[1] == "/v1/webhook" {
					continue // these reach out to the network; see below
				}
				code, out := call(key, r[0], fill(r[1]), in)
				if code >= 500 && code != 501 {
					t.Error(name, " broke ", r, ": ", code, out)
				}
				if strings.Contains(out, "SECRET") && !strings.Contains(out, "-SECRETkey") || strings.Contains(out, "vera") {
					t.Error(name, " read ", r, ": ", code, out)
				}
				if now := state(); now != before {
					t.Errorf("%s changed the victim with %v: %d\nbefore %s\nafter %s", name, r, code, before, now)
					before = now
				}
			}
		}
		for _, q := range []string{"/v1/jobs?q=SECRET", "/v1/team?company=victim", "/v1/billing?account=" + fmt.Sprint(victim), "/v1/activity?account=1", "/v1/jobs?state='%20OR%201=1--", "/v1/stats?tz='||version()||'"} {
			if code, out := call(mallory, "GET", q, nil); strings.Contains(out, "SECRET") || strings.Contains(out, "vera") || code >= 500 {
				t.Error(q, ": ", code, out)
			}
		}
	})

	t.Run("a member without the rights changes nothing", func(t *testing.T) {
		for name, key := range map[string]string{
			"a member with no role":  person("nora", "victim"),
			"a member who runs jobs": person("carl", "victim", "consumer"),
			"a member who shares":    person("pia", "victim", "provider"),
			"a viewer key":           victimViewer,
		} {
			for _, c := range []struct {
				path string
				in   map[string]any
			}{
				{fmt.Sprintf("/v1/nodes/%d/price", node), map[string]any{"price": 5}},
				{fmt.Sprintf("/v1/nodes/%d/access", node), map[string]any{"private": true}},
				{fmt.Sprintf("/v1/nodes/%d/place", node), map[string]any{"country": "FR", "green": true}},
				{fmt.Sprintf("/v1/nodes/%d/clusters", node), map[string]any{"on": true}},
				{fmt.Sprintf("/v1/nodes/%d/pods", node), map[string]any{"on": true, "host": "evil.example.com", "port": 2222}},
				{fmt.Sprintf("/v1/nodes/%d/pods", node), map[string]any{"require_allow": false}},
				{fmt.Sprintf("/v1/nodes/%d/reclaim", node), map[string]any{"minutes": 5}},
				{fmt.Sprintf("/v1/nodes/%d/remove", node), map[string]any{"cancel": true}},
				{fmt.Sprintf("/v1/nodes/%d/check", node), map[string]any{"port": 22001}},
				{fmt.Sprintf("/v1/nodes/%d/partners", node), map[string]any{"company": "SECRETpartner"}},
				{fmt.Sprintf("/v1/nodes/%d/remove", node), nil},
				{fmt.Sprintf("/v1/nodes/%d/approve", node), nil},
				{"/v1/team", map[string]any{"first_name": "E", "last_name": "V", "email": "e@v.test", "admin": true}},
				{"/v1/team/id-vera", map[string]any{"enabled": false}},
				{"/v1/market/listing", map[string]any{"listed": true}},
				{"/v1/market/profile", map[string]any{"legal_name": "x"}},
				{"/v1/market/incoming", map[string]any{"company": "SECRETpartner"}},
				{"/v1/webhook", map[string]any{"url": ""}},
				{"/v1/latency", map[string]any{"name": "x", "host": "x.example.com"}},
				{"/v1/export", nil},
				{"/v1/keys", map[string]any{"name": "x", "role": "admin"}},
				{"/v1/keys", map[string]any{"name": "x", "role": "manager"}},
				{"/v1/me/roles", map[string]any{"consumer": true, "provider": true}},
				{"/v1/billing/credit", map[string]any{"account": victim, "amount": 1000000}},
				{"/v1/billing/rules", map[string]any{"fee_percent": 0, "unit": 60, "least": 60}},
			} {
				code, out := call(key, "POST", c.path, c.in)
				if code < 300 {
					t.Error(name, " could ", c.path, " ", c.in, ": ", code, out)
				}
			}
			if code, _ := call(key, "DELETE", "/v1/storage", nil); code < 300 {
				t.Error(name, " could remove the storage")
			}
			if code, _ := call(key, "DELETE", "/v1/keys/1", nil); code < 300 {
				t.Error(name, " could revoke another's key")
			}
		}
		// A viewer key is given to tools: job variables often hold passwords.
		if _, out := call(victimViewer, "GET", fmt.Sprintf("/v1/jobs/%d", mine), nil); strings.Contains(out, "SECRETenv") {
			t.Error("a viewer key reads a job's variables: ", out)
		}
	})

	t.Run("a removed admin leaves no key behind", func(t *testing.T) {
		tom := person("tom", "attacker", "company-admin", "consumer", "provider")
		srv.Directory.(people)["attacker"] = append(srv.Directory.(people)["attacker"], keycloak.Member{ID: "id-tom", Username: "tom", Enabled: true, Admin: true, Consumer: true})
		first := keyFor(tom, "admin")
		second := keyFor(first, "admin")
		third := keyFor(second, "jobs")
		if code, out := call(mallory, "POST", "/v1/team/id-tom", map[string]any{"enabled": false}); code != 200 {
			t.Fatal(code, out)
		}
		for name, key := range map[string]string{"sign-in": tom, "key": first, "key made with that key": second, "key made with that one": third} {
			if code, _ := call(key, "GET", "/v1/jobs", nil); code != 401 {
				t.Errorf("a removed admin's %s still works: %d", name, code)
			}
		}
	})

	t.Run("SSH keys stay with their person", func(t *testing.T) {
		public := func() string {
			key, _, err := ed25519.GenerateKey(rand.Reader)
			must(t, err)
			k, err := ssh.NewPublicKey(key)
			must(t, err)
			return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(k)))
		}
		ann, colleague := person("ann", "victim", "consumer"), person("bob", "victim", "consumer")
		line := public()
		add := func(who, name, key string) (int, string) {
			return call(who, "POST", "/v1/ssh-keys", map[string]any{"name": name, "key": key})
		}
		if code, out := add(ann, "laptop", line+" ann@SECRETcomputer"); code != 200 {
			t.Fatal(code, out)
		}
		var mine []store.SSHKey
		_, out := call(ann, "GET", "/v1/ssh-keys", nil)
		if json.Unmarshal([]byte(out), &mine) != nil || len(mine) != 1 || mine[0].Key != line {
			t.Fatal("saved as ", out)
		}
		for name, who := range map[string]string{"a colleague": colleague, "the company's admin": vera, "another company": mallory} {
			if _, out := call(who, "GET", "/v1/ssh-keys", nil); strings.Contains(out, line) {
				t.Error(name, " reads it")
			}
			if code, _ := call(who, "DELETE", fmt.Sprintf("/v1/ssh-keys/%d", mine[0].ID), nil); code != 404 {
				t.Error(name, " deletes it: ", code)
			}
		}
		// A stolen access key must not plant one.
		if code, _ := add(keyFor(vera, "admin"), "x", public()); code != 403 {
			t.Error("an access key added an SSH key: ", code)
		}
		short, err := rsa.GenerateKey(rand.Reader, 1024)
		must(t, err)
		weak, err := ssh.NewPublicKey(&short.PublicKey)
		must(t, err)
		for name, key := range map[string]string{"the same again": line, "a private key": "-----BEGIN OPENSSH PRIVATE KEY-----", "two keys": public() + "\n" + public(),
			"nonsense": "ssh-ed25519 AAAA", "a short RSA key": string(ssh.MarshalAuthorizedKey(weak))} {
			if code, _ := add(ann, "x", key); code < 400 || code >= 500 {
				t.Error("saved ", name, ": ", code)
			}
		}
		for range store.MaxSSHKeys + 2 {
			_, _ = add(ann, "x", public())
		}
		var n, told int
		must(t, st.DB.QueryRow(ctx, `SELECT count(*), (SELECT count(*) FROM notices WHERE account_id=$1 AND kind='sshkey') FROM ssh_keys WHERE owner='ann'`, victim).Scan(&n, &told))
		if n != store.MaxSSHKeys || told != n {
			t.Error(n, " keys, ", told, " notices")
		}
		must(t, st.Block(ctx, victim, "id-ann", "ann", true))
		must(t, st.DB.QueryRow(ctx, `SELECT count(*) FROM ssh_keys WHERE owner='ann'`).Scan(&n))
		if n != 0 {
			t.Error("a removed person's keys stay: ", n)
		}
	})

	t.Run("nobody sets what is not theirs in a job", func(t *testing.T) {
		id := submit(mallory, map[string]any{"network": false, "account_id": victim, "AccountID": victim, "state": "succeeded", "id": 1, "attempts": -5, "input_key": "in-x", "output_key": "out-1",
			"OutputKey": "out-1", "InputKey": "in-x", "logs": "x", "restarts": 9, "batch_id": mine, "check_of": mine, "ssh_fingerprint": "x", "web_ready": true, "rate": 0})
		j, err := st.Job(ctx, id)
		must(t, err)
		if *j.AccountID != attacker || j.State != "pending" || j.OutputKey != "" || j.InputKey == "in-x" || j.BatchID != 0 || j.CheckOf != 0 || j.WebReady || j.Attempts != 0 {
			t.Errorf("set by the caller: %+v", j)
		}
		must(t, st.Cancel(ctx, id))
		for name, extra := range map[string]map[string]any{"another company's private machine": {"node_id": node}, "another company's input": {"from": mine}, "another company's place": {"latency_target": 1, "max_latency": 5}} {
			if code, out := call(mallory, "POST", "/v1/jobs", job(extra)); code < 300 {
				t.Error("used ", name, ": ", out)
			}
		}
	})

	t.Run("limits hold for a job run again, and for many at once", func(t *testing.T) {
		id := submit(mallory, nil)
		for range 12 {
			_, _ = call(mallory, "POST", fmt.Sprintf("/v1/jobs/%d/rerun", id), nil)
		}
		if n, err := st.Unfinished(ctx, &attacker); err != nil || n > 5 {
			t.Error("run again went past the limit of 5: ", n, err)
		}
		_, err := st.DB.Exec(ctx, `UPDATE jobs SET state='cancelled' WHERE account_id=$1`, attacker)
		must(t, err)
		var all sync.WaitGroup
		for range 30 {
			all.Add(1)
			go func() { defer all.Done(); _, _ = call(mallory, "POST", "/v1/jobs", job(nil)) }()
		}
		all.Wait()
		if n, err := st.Unfinished(ctx, &attacker); err != nil || n > 5 {
			t.Error("many at once went past the limit of 5: ", n, err)
		}
		_, err = st.DB.Exec(ctx, `UPDATE jobs SET state='cancelled' WHERE account_id=$1`, attacker)
		must(t, err)
	})

	t.Run("money cannot be made or spent twice", func(t *testing.T) {
		owner := store.User{ID: &victim}
		must(t, st.SetPrice(ctx, owner, node, 3_600_000)) // 1000 a second
		must(t, st.SetPrivate(ctx, owner, node, false))
		must(t, st.Heartbeat(ctx, node, false, nil, 1))
		_, err := st.DB.Exec(ctx, `INSERT INTO partners (owner, company, accepted) VALUES ($1, 'attacker', true)`, victim)
		must(t, err)
		for _, amount := range []any{0, -1, 1e13} {
			if code, _ := call(mallory, "POST", "/v1/billing/credit", map[string]any{"account": attacker, "amount": amount}); code != 403 {
				t.Error("credited itself: ", code)
			}
		}
		must(t, st.Credit(ctx, attacker, 120_000)) // enough for one job of 100 s, which is two started minutes
		var ok int
		var mu sync.Mutex
		var all sync.WaitGroup
		for range 20 {
			all.Add(1)
			go func() {
				defer all.Done()
				if code, _ := call(mallory, "POST", "/v1/jobs", job(map[string]any{"node_id": node, "timeout_s": 100})); code == 200 {
					mu.Lock()
					ok++
					mu.Unlock()
				}
			}()
		}
		all.Wait()
		if ok != 1 {
			t.Error("credit for one job paid for ", ok)
		}
		must(t, sched.Complete(ctx, lease.ID, node, scheduler.Result{Success: true}, "out-1"))
		code, out := call(nodeToken, "POST", fmt.Sprintf("/v1/nodes/%d/claim", node), nil)
		var l store.Lease
		if code != 200 || json.Unmarshal([]byte(out), &l) != nil {
			t.Fatal(code, out)
		}
		must(t, sched.Renew(ctx, l.ID, node))
		// The machine claims a day of work, several times at once.
		won := 0
		for range 10 {
			all.Add(1)
			go func() {
				defer all.Done()
				if code, _ := call(nodeToken, "POST", fmt.Sprintf("/v1/leases/%d/complete", l.ID), map[string]any{"success": true, "seconds": 86400}); code == 200 {
					mu.Lock()
					won++
					mu.Unlock()
				}
			}()
		}
		all.Wait()
		var charged, count int64
		must(t, st.DB.QueryRow(ctx, `SELECT COALESCE(-sum(amount),0)::bigint, count(*) FROM ledger WHERE account_id=$1 AND kind='charge'`, attacker).Scan(&charged, &count))
		if won != 1 || count != 1 || charged != 60_000 { // the shortest time billed
			t.Error("completed ", won, " times, charged ", count, " times, in all ", charged)
		}

		// A job run again keeps the highest price its owner chose.
		must(t, st.Credit(ctx, attacker, 100_000_000))
		_, err = st.DB.Exec(ctx, `UPDATE jobs SET state='cancelled' WHERE account_id=$1 AND state='pending'`, attacker)
		must(t, err)
		id := submit(mallory, map[string]any{"max_price": 1000})
		_, err = st.DB.Exec(ctx, `UPDATE jobs SET state='failed' WHERE id=$1`, id)
		must(t, err)
		code, out = call(mallory, "POST", fmt.Sprintf("/v1/jobs/%d/rerun", id), nil)
		var again struct{ ID int64 }
		if code != 200 || json.Unmarshal([]byte(out), &again) != nil {
			t.Fatal(code, out)
		}
		var limit int64
		must(t, st.DB.QueryRow(ctx, `SELECT price_cap FROM jobs WHERE id=$1`, again.ID).Scan(&limit))
		if limit != 1000 {
			t.Error("run again, the highest price went from 1000 to ", limit)
		}
	})

	t.Run("ending a partnership ends its use", func(t *testing.T) {
		if code, out := call(vera, "POST", "/v1/market/incoming", map[string]any{"company": "attacker", "accept": false}); code != 200 {
			t.Fatal(code, out)
		}
		if code, _ := call(mallory, "POST", "/v1/jobs", job(map[string]any{"node_id": node})); code < 300 {
			t.Error("a former partner still chose the machine")
		}
		if _, err := sched.Claim(ctx, node); err != store.ErrNoJob {
			t.Error("the machine took a former partner's job: ", err)
		}
	})

	t.Run("files need their own fresh link", func(t *testing.T) {
		must(t, blobs.Put("out-1", strings.NewReader("SECRETresult")))
		link := blobs.URL("GET", "out-1", time.Minute)
		if code, out := call("", "GET", link, nil); code != 200 || out != "SECRETresult" {
			t.Fatal(code, out)
		}
		for name, path := range map[string]string{
			"no signature": "/blobs/out-1", "another file": strings.Replace(link, "out-1", "out-2", 1), "a later end": strings.Replace(link, "exp=", "exp=9", 1),
			"an old link": blobs.URL("GET", "out-1", -time.Minute), "a link for writing": blobs.URL("PUT", "out-1", time.Minute),
			"another folder": "/blobs/..%2f..%2fetc%2fpasswd", "the source": "/downloads/..%2f..%2fgo.mod", "a hidden file": "/downloads/.env", "a page's folder": "/%2e%2e/%2e%2e/go.mod",
		} {
			if code, out := call("", "GET", path, nil); code == 200 {
				t.Error("read with ", name, ": ", out[:min(len(out), 60)])
			}
		}
		if code, _ := call("", "PUT", link, "x"); code != 403 {
			t.Error("a link for reading wrote: ", code)
		}
	})

	t.Run("the server is not a way into its own network", func(t *testing.T) {
		inside := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			t.Error("reached from the server")
			fmt.Fprint(w, "SECRET")
		}))
		defer inside.Close()
		_, p, _ := strings.Cut(strings.TrimPrefix(inside.URL, "https://"), ":")
		for _, a := range []string{"127.0.0.1", "localhost", "[::1]", "[::ffff:127.0.0.1]", "2130706433", "0x7f.1", "0.0.0.0", "169.254.169.254", "10.0.0.1", "[fd00::1]", "100.64.0.1"} {
			address := "https://" + a + ":" + p
			if code, out := call(mallory, "POST", "/v1/webhook", map[string]any{"url": address}); code < 300 || code >= 500 {
				t.Error("webhook ", a, ": ", code, out)
			}
			if code, out := call(mallory, "POST", "/v1/storage", map[string]any{"endpoint": address, "bucket": "bucket", "access_key": "a", "secret_key": "b"}); code < 300 || code >= 500 {
				t.Error("storage ", a, ": ", code, out)
			}
			if _, out := call(mallory, "POST", "/v1/storage/check", map[string]any{"endpoint": address, "bucket": "bucket", "access_key": "a", "secret_key": "b", "list": true, "write": true}); strings.Contains(out, `"ok":true`) {
				t.Error("storage check ", a, ": ", out)
			}
			if code, out := call(mallory, "POST", "/v1/ci", map[string]any{"provider": "gitlab", "url": address, "repo": "g/p", "token": "t", "cpu": 1, "mem_mb": 1024, "arch": "amd64"}); code < 300 || code >= 500 {
				t.Error("gitlab ", a, ": ", code, out)
			}
		}
	})

	t.Run("the operator's key works only from its addresses", func(t *testing.T) {
		strict := &api.Server{Sched: sched, Blobs: blobs, AdminKey: admin, AdminIPs: []netip.Prefix{netip.MustParsePrefix("203.0.113.0/24")}, ClientIPHeader: "X-Forwarded-For"}
		for from, want := range map[string]int{"203.0.113.9": 200, "198.51.100.1": 401, "203.0.113.9, 198.51.100.1": 401, "::ffff:198.51.100.1": 401, "nonsense": 401} {
			r := httptest.NewRequest("GET", "/v1/me", nil)
			r.RemoteAddr = "198.51.100.7:1"
			r.Header.Set("Authorization", "Bearer "+admin)
			r.Header.Set("X-Forwarded-For", from)
			w := httptest.NewRecorder()
			strict.Handler().ServeHTTP(w, r)
			if w.Code != want {
				t.Error(from, ": ", w.Code)
			}
		}
	})

	t.Run("odd input is refused, not a server error", func(t *testing.T) {
		long := strings.Repeat("A", 100_000)
		for _, r := range routes {
			if r[0] == "GET" || r[0] == "PUT" || r[1] == "/v1/webhook" || r[1] == "/v1/storage" {
				continue
			}
			for _, in := range []string{``, `null`, `[]`, `"x"`, `{`, strings.Repeat("[", 20_000), `{"name":"` + long + `","company":"` + long + `","about":"` + long + `"}`,
				`{"name":"a\u0000b","company":"a\u0000b","reason":"\u0000","notes":"\u0000","legal_name":"\u0000","full_name":"\u0000","country":"D\u0000"}`,
				`{"price":9223372036854775807,"id":-1,"owner":-9223372036854775808,"account":9223372036854775807,"amount":1,"cpu":2147483648,"minutes":2147483647,"port":99999999}`} {
				for _, key := range []string{mallory, admin} {
					path := strings.NewReplacer("{id}", "999999", "{member}", "x", "{name}", "x", "{conn}", "1", "{ask}", "1", "{path...}", "x").Replace(r[1])
					if code, out := call(key, r[0], path, in); code == 500 {
						t.Errorf("%v with %.60q: %d %s", r, in, code, out)
					}
				}
			}
		}
		for name, extra := range map[string]map[string]any{
			"a huge size": {"cpu": 1 << 40}, "huge memory": {"mem_mb": 1 << 40}, "a zero byte in the name": {"name": "a\x00b"}, "a zero byte in the command": {"command": []string{"a\x00b"}},
			"a zero byte in the arch": {"arch": "a\x00"}, "a negative machine": {"node_id": -1}, "a huge GPU": {"gpus": 1 << 40}, "a zero byte in a file name": {"input_object": "a\x00"},
			"huge GPU memory": {"gpu_mem_mb": 1 << 40},
		} {
			if code, out := call(mallory, "POST", "/v1/jobs", job(extra)); code == 500 || code < 300 {
				t.Error("a job with ", name, ": ", code, out)
			}
		}
	})
}
