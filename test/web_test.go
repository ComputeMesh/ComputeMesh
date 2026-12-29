package test

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"computemesh/internal/agent"
	"computemesh/internal/api"
	"computemesh/internal/blob"
	"computemesh/internal/names"
	"computemesh/internal/pki"
	"computemesh/internal/scheduler"
	"computemesh/internal/store"
)

// webbed stands in for a container: its ports are this computer's.
type webbed struct{ shelled }

func (webbed) Connect(ctx context.Context, _ string, port int) *exec.Cmd {
	return exec.CommandContext(ctx, "nc", "127.0.0.1", strconv.Itoa(port))
}

// People the job's owner lets in open its web app straight on the machine;
// nobody else can. With MESH_TEST_ACME set to a test authority's directory, the
// certificate comes from there, which asks MESH_TEST_DNS for the proof.
func webApps(t *testing.T, st *store.Store, blobs *blob.Store, sched scheduler.Scheduler) {
	ctx := context.Background()
	zone := &names.Zone{Domain: "apps.example", NS: "mesh.example", Address: st.WebAddress}
	srv := &api.Server{Sched: sched, Blobs: blobs, AdminKey: "k", Web: zone}
	web := httptest.NewServer(srv.Handler())
	defer web.Close()
	_, err := st.DB.Exec(ctx, `UPDATE jobs SET state='cancelled' WHERE state IN ('pending','assigned','running')`)
	must(t, err)

	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Upgrade") == "echo" {
			c, buf, err := http.NewResponseController(w).Hijack()
			if err != nil {
				return
			}
			defer c.Close()
			_, _ = io.WriteString(c, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: echo\r\n\r\n")
			line, _ := buf.ReadString('\n')
			_, _ = io.WriteString(c, "you said "+line)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "own", Value: "1"})
		fmt.Fprintf(w, "app %s cookies=%q", r.URL.Path, r.Header.Get("Cookie"))
	}))
	defer app.Close()
	appPort := app.Listener.Addr().(*net.TCPAddr).Port

	call := func(key, path string, in any) (int, map[string]any) {
		data, _ := json.Marshal(in)
		req, _ := http.NewRequest("POST", web.URL+path, strings.NewReader(string(data)))
		req.Header.Set("Authorization", "Bearer "+key)
		res, err := http.DefaultClient.Do(req)
		must(t, err)
		defer res.Body.Close()
		out := map[string]any{}
		_ = json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out
	}
	want := map[string]any{"image": "a@sha256:" + strings.Repeat("a", 64), "cpu": 1, "mem_mb": 64, "disk_mb": 1, "timeout_s": 60, "arch": "amd64", "web_port": appPort}
	srv.Web = nil
	if code, _ := call("k", "/v1/jobs", want); code != 400 {
		t.Fatal("while off: ", code)
	}
	srv.Web = zone
	for name, more := range map[string]any{"web_port": 80, "endpoint": 8080, "split": 2, "verify": true, "confidential": true} {
		bad := map[string]any{}
		for k, v := range want {
			bad[k] = v
		}
		bad[name] = more
		if code, _ := call("k", "/v1/jobs", bad); code != 400 {
			t.Errorf("%s: %d", name, code)
		}
	}
	code, made := call("k", "/v1/jobs", want)
	if code != 200 {
		t.Fatal(code)
	}
	job := int64(made["id"].(float64))
	id, err := st.Enroll(ctx, store.Node{Owner: "webhost", Arch: "amd64", CPU: 2, MemMB: 1024, DiskMB: 1024}, api.Hash("webhost"))
	must(t, err)
	free, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	port := free.Addr().(*net.TCPAddr).Port
	free.Close()
	_, err = st.DB.Exec(ctx, `UPDATE nodes SET ssh_host='127.0.0.1', ssh_port=$2 WHERE id=$1`, id, port)
	must(t, err)
	must(t, st.SetPods(ctx, id, true, false))
	if _, err := sched.Claim(ctx, id); err == nil {
		t.Fatal("claimed by an agent that cannot serve web apps")
	}

	home := t.TempDir()
	trust := &tls.Config{}
	if directory := os.Getenv("MESH_TEST_ACME"); directory != "" {
		skip := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
		must(t, zone.Authority(directory, filepath.Join(home, "acme.key"), skip))
		udp, err := net.ListenPacket("udp", os.Getenv("MESH_TEST_DNS"))
		must(t, err)
		tcp, err := net.Listen("tcp", os.Getenv("MESH_TEST_DNS"))
		must(t, err)
		defer udp.Close()
		defer tcp.Close()
		go func() { _ = zone.Serve(udp, tcp) }()
		trust.InsecureSkipVerify = true
	} else {
		key, err := pki.NewKey()
		must(t, err)
		roots, chain := testCertificate(t, key, zone.Wildcard(id))
		must(t, os.WriteFile(filepath.Join(home, "web.key"), key, 0o600))
		must(t, os.WriteFile(filepath.Join(home, "web.crt"), chain, 0o600))
		trust.RootCAs = roots
	}
	a := &agent.Agent{Server: web.URL, ID: id, Token: "webhost", Home: home, Runtime: webbed{}, Interval: time.Second}
	must(t, st.SetPods(ctx, id, true, true))
	running, stop := context.WithCancel(ctx)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- a.Once(running) }()
	open := fmt.Sprintf("/v1/jobs/%d/web", job)
	var link string
	for i := 0; link == ""; i++ {
		if i > 300 {
			t.Fatal("the app never became ready")
		}
		if code, out := call("k", open, nil); code == 200 {
			link = out["url"].(string)
		}
		time.Sleep(200 * time.Millisecond)
	}
	if !strings.HasPrefix(link, fmt.Sprintf("https://p%d.m%d.apps.example:%d/_mesh/open?key=", job, id, port)) {
		t.Fatal(link)
	}
	must(t, st.CreateAccount(ctx, "webnosy", api.Hash("webnosy-key")))
	if code, _ := call("webnosy-key", open, nil); code != 404 {
		t.Error("another account got a link: ", code)
	}

	// The names lead to this computer here; a browser would ask DNS.
	browser := func() *http.Client {
		jar, _ := cookiejar.New(nil)
		return &http.Client{Jar: jar, Timeout: 10 * time.Second, Transport: &http.Transport{TLSClientConfig: trust.Clone(), ForceAttemptHTTP2: true,
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "tcp", "127.0.0.1:"+strconv.Itoa(port))
			}}}
	}
	get := func(c *http.Client, url string, headers ...string) (int, string) {
		req, _ := http.NewRequest("GET", url, nil)
		for i := 0; i < len(headers); i += 2 {
			req.Header.Set(headers[i], headers[i+1])
		}
		if h := req.Header.Get("Host"); h != "" {
			req.Host = h
		}
		res, err := c.Do(req)
		must(t, err)
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(body)
	}
	root := link[:strings.Index(link, "/_mesh")]
	if code, body := get(browser(), root+"/"); code != 401 || strings.Contains(body, "app /") {
		t.Fatal("without a link: ", code, body)
	}
	mine := browser()
	if code, body := get(mine, link); code != 200 || body != `app / cookies=""` {
		t.Fatal("with the link: ", code, body)
	}
	if code, body := get(mine, root+"/again"); code != 200 || body != `app /again cookies="own=1"` {
		t.Fatal("the session cookie reached the app, or its own did not: ", code, body)
	}
	if code, _ := get(browser(), link); code != 403 {
		t.Error("the link worked twice: ", code)
	}
	if code, _ := get(mine, root+"/", "Origin", "https://p1.m1.apps.example"); code != 403 {
		t.Error("another site's page called the app: ", code)
	}
	if code, _ := get(mine, root+"/", "Host", "p999.m1.apps.example"); code != 421 {
		t.Error("another name: ", code)
	}
	if code, _ := get(browser(), root+"/", "Cookie", "__Host-mesh="+strings.Repeat("a", 64)); code != 401 {
		t.Error("a made-up session: ", code)
	}
	// Live connections, as WebSockets are.
	sent, err := http.NewRequest("GET", root+"/", nil)
	must(t, err)
	for _, c := range mine.Jar.Cookies(sent.URL) {
		sent.AddCookie(c)
	}
	sent.Header.Set("Connection", "Upgrade")
	sent.Header.Set("Upgrade", "echo")
	conf := trust.Clone()
	conf.ServerName = sent.URL.Hostname()
	live, err := tls.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port), conf)
	must(t, err)
	defer live.Close()
	must(t, sent.Write(live))
	r := bufio.NewReader(live)
	res, err := http.ReadResponse(r, sent)
	must(t, err)
	if res.StatusCode != 101 {
		t.Fatal("upgrade: ", res.Status)
	}
	_, _ = io.WriteString(live, "hello\n")
	if line, _ := r.ReadString('\n'); line != "you said hello\n" {
		t.Errorf("live connection: %q", line)
	}
	// This pod has no SSH key, so SSH is not answered.
	if c, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port)); err == nil {
		_, _ = io.WriteString(c, "SSH-2.0-x\r\n")
		_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
		if n, err := c.Read(make([]byte, 1)); n != 0 || err == nil || os.IsTimeout(err) {
			t.Error("SSH was answered: ", n, err)
		}
		c.Close()
	}
	// Another machine cannot use a link meant for this one, nor spoil it.
	_, err = st.Enroll(ctx, store.Node{Owner: "webspy", Arch: "amd64", CPU: 2, MemMB: 1024, DiskMB: 1024}, api.Hash("webspy"))
	must(t, err)
	var lease int64
	must(t, st.DB.QueryRow(ctx, `SELECT id FROM leases WHERE job_id=$1 AND active`, job).Scan(&lease))
	if code, _ := call("webspy", fmt.Sprintf("/v1/leases/%d/visit", lease), map[string]string{"link": "x"}); code != 409 {
		t.Error("another machine asked about a visitor: ", code)
	}

	stop()
	<-done
	if c, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(port), time.Second); err == nil {
		c.Close()
		t.Error("the port stayed open after the pod")
	}
	if code, _ := call("k", open, nil); code != 409 {
		t.Error("a link to an app that stopped: ", code)
	}
}

// testCertificate stands in for the certificate authority.
func testCertificate(t *testing.T, keyPEM []byte, name string) (*x509.CertPool, []byte) {
	csr, err := pki.RequestName(keyPEM, name)
	must(t, err)
	req, err := pki.Check(csr)
	must(t, err)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	must(t, err)
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test"}, IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageCertSign, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(90 * 24 * time.Hour)}
	root, err := x509.CreateCertificate(rand.Reader, ca, ca, key.Public(), key)
	must(t, err)
	leaf := &x509.Certificate{SerialNumber: big.NewInt(2), DNSNames: req.DNSNames, NotBefore: ca.NotBefore, NotAfter: ca.NotAfter,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, leaf, ca, req.PublicKey, key)
	must(t, err)
	parsed, err := x509.ParseCertificate(root)
	must(t, err)
	roots := x509.NewCertPool()
	roots.AddCert(parsed)
	return roots, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}
