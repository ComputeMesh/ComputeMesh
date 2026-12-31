package test

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"computemesh/internal/agent"
	"computemesh/internal/api"
	"computemesh/internal/blob"
	"computemesh/internal/pki"
	"computemesh/internal/scheduler"
	"computemesh/internal/store"
)

func agentTLS(t *testing.T, st *store.Store, blobs *blob.Store, sched scheduler.Scheduler,
	job func() int64, state func(int64) store.Job) {
	ctx := context.Background()
	ca, err := pki.Load(t.TempDir())
	must(t, err)
	conf, err := ca.Server([]string{"127.0.0.1"})
	must(t, err)
	web := httptest.NewUnstartedServer((&api.Server{Sched: sched, Blobs: blobs, AdminKey: "k", CA: ca}).AgentHandler())
	web.TLS = conf
	web.StartTLS()
	defer web.Close()
	// httptest adds its own certificate; use only ours.
	web.TLS.Certificates = conf.Certificates
	web.TLS.GetCertificate = func(*tls.ClientHelloInfo) (*tls.Certificate, error) { return &conf.Certificates[0], nil }

	plain := agent.HTTP.Transport
	defer func() { agent.HTTP.Transport = plain }()

	post := func(path, token string, body any) (int, map[string]any) {
		data, _ := json.Marshal(body)
		req, _ := http.NewRequest("POST", web.URL+path, bytes.NewReader(data))
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := agent.HTTP.Do(req)
		if err != nil {
			return 0, nil
		}
		defer res.Body.Close()
		out := map[string]any{}
		_ = json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out
	}

	// A wrong fingerprint must stop the connection before anything is sent.
	agent.Secure(pki.Pinned("00"))
	if code, _ := post("/v1/nodes/enroll", "", nil); code != 0 {
		t.Fatal("connected to a server with the wrong fingerprint")
	}

	enroll := func() (int64, string, *tls.Config) {
		const once = "enroll-once"
		_, err := st.DB.Exec(ctx, `DELETE FROM enroll_tokens WHERE token_hash=$1`, api.Hash(once))
		must(t, err)
		must(t, st.CreateEnrollToken(ctx, store.User{Name: "Operator"}, api.Hash(once), 1, "", ""))
		csr, key, err := pki.Request()
		must(t, err)
		agent.Secure(pki.Pinned(ca.Hash()))
		code, out := post("/v1/nodes/enroll", "", api.EnrollRequest{Token: once, CSR: string(csr),
			Node: store.Node{Owner: "tls", Arch: "amd64", CPU: 2, MemMB: 1024, DiskMB: 1024}})
		if code != 200 {
			t.Fatal("enroll: ", code)
		}
		must(t, st.ApproveNode(ctx, store.User{Name: "Operator"}, int64(out["id"].(float64))))
		client, err := pki.Client([]byte(out["ca"].(string)), []byte(out["cert"].(string)), key)
		must(t, err)
		return int64(out["id"].(float64)), out["token"].(string), client
	}
	id, token, mine := enroll()
	_, _, other := enroll()
	beat := "/v1/nodes/" + itoa(id) + "/heartbeat"
	body := map[string]bool{"paused": false}

	// The token alone, or with another machine's certificate, is not enough.
	agent.Secure(pki.Pinned(ca.Hash()))
	if code, _ := post(beat, token, body); code != http.StatusForbidden {
		t.Fatal("without a certificate: ", code)
	}
	// Every address a machine calls is here, and guarded the same way.
	for _, name := range []string{"renew", "release", "complete", "kubeconfig", "ssh", "evidence", "key", "certificate", "web", "visit", "next", "tunnel/c", "reply", "stream/a"} {
		if code, _ := post("/v1/leases/1/"+name, token, body); code != http.StatusForbidden {
			t.Fatalf("%s without a certificate: %d", name, code)
		}
	}
	agent.Secure(other)
	if code, _ := post(beat, token, body); code != http.StatusForbidden {
		t.Fatal("with another machine's certificate: ", code)
	}
	// The web app is not on this port.
	agent.Secure(mine)
	if code, _ := post("/v1/jobs", "k", body); code != http.StatusNotFound {
		t.Fatal("job API on the agent port: ", code)
	}

	// The owner learns what the hardware could do; made-up kinds are ignored.
	for _, c := range [][2]string{{"sev-snp", "sev-snp"}, {"magic", "sev-snp"}, {"", ""}} {
		if code, _ := post(beat, token, map[string]string{"confidential_hw": c[0]}); code != http.StatusOK {
			t.Fatal("heartbeat: ", code)
		}
		nodes, err := st.Nodes(ctx, store.User{})
		must(t, err)
		for _, n := range nodes {
			if n.ID == id && n.ConfidentialHW != c[1] {
				t.Fatalf("sent %q, kept %q", c[0], n.ConfidentialHW)
			}
		}
	}

	// A machine can replace its certificate before it runs out.
	csr, _, err := pki.Request()
	must(t, err)
	if code, out := post("/v1/nodes/"+itoa(id)+"/certificate", token, map[string]string{"csr": string(csr)}); code != 200 || out["cert"] == nil {
		t.Fatal("renew: ", code, out)
	}

	j := job()
	a := &agent.Agent{Server: web.URL, ID: id, Token: token, Home: t.TempDir(), Runtime: fake{}, Interval: time.Second}
	must(t, a.Once(ctx))
	if s := state(j); s.State != "succeeded" {
		t.Fatalf("state=%s logs=%s", s.State, s.Logs)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
