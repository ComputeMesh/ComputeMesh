package main

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"computemesh/internal/api"
	"computemesh/internal/blob"
	"computemesh/internal/gaiax"
	"computemesh/internal/keycloak"
	"computemesh/internal/mail"
	"computemesh/internal/mcp"
	"computemesh/internal/names"
	"computemesh/internal/pki"
	"computemesh/internal/scheduler"
	"computemesh/internal/store"
)

func main() {
	ctx := context.Background()
	url := os.Getenv("DATABASE_URL")
	key := os.Getenv("MESH_API_KEY")
	if url == "" || len(key) < 16 {
		log.Fatal("set DATABASE_URL and MESH_API_KEY (16+ characters)")
	}
	s, err := store.Open(ctx, url, time.Minute)
	if err != nil {
		log.Fatal(err)
	}
	if os.Getenv("MESH_BILLING") == "1" {
		// EUR 0.02 per CPU hour, 0.005 per GB hour, 0.40 per GPU hour.
		s.Pricing = &store.Pricing{FeePercent: 15}
	}
	blobs, err := blob.New("data/blobs")
	if err != nil {
		log.Fatal(err)
	}
	srv := &api.Server{Sched: scheduler.Scheduler{Store: s, Share: os.Getenv("MESH_SHARE") == "1",
		Community: os.Getenv("MESH_COMMUNITY") == "1"}, Blobs: blobs, AdminKey: key}
	if issuer := os.Getenv("MESH_OIDC_ISSUER"); issuer != "" {
		srv.SSO = api.NewSSO(issuer, "computemesh-web")
		if secret := os.Getenv("MESH_KC_CLIENT_SECRET"); secret != "" {
			srv.Directory = keycloak.New(issuer, "computemesh-admin", secret)
		}
	}
	if srv.Secret, err = secretKey(); err != nil {
		log.Fatal(err)
	}
	s.Secret = srv.Secret
	if err := s.SealStored(ctx); err != nil {
		log.Fatal("encrypting stored values: ", err)
	}
	// Self-hosted GitLab hosts on private networks, comma separated.
	for _, h := range strings.Split(os.Getenv("MESH_CI_ALLOW_HOSTS"), ",") {
		if h = strings.ToLower(strings.TrimSpace(h)); h != "" {
			srv.CIHosts = append(srv.CIHosts, h)
		}
	}
	if addr := os.Getenv("MESH_AGENT_LISTEN"); addr != "" {
		if err := serveAgents(srv, addr, os.Getenv("MESH_AGENT_HOSTS")); err != nil {
			log.Fatal(err)
		}
	}
	srv.GitLab = strings.TrimRight(os.Getenv("MESH_GITLAB_URL"), "/")
	srv.NoSignup = os.Getenv("MESH_SIGNUP") == "0"
	srv.SignalOnly = os.Getenv("MESH_SIGNAL_ONLY") == "1"
	srv.Sched.SpotOnly = os.Getenv("MESH_ON_DEMAND") != "1"
	srv.Confidential = os.Getenv("MESH_CONFIDENTIAL") == "1"
	srv.MaxJobs, _ = strconv.Atoi(os.Getenv("MESH_MAX_JOBS"))
	srv.ClientIPHeader = os.Getenv("MESH_CLIENT_IP_HEADER")
	for _, v := range strings.FieldsFunc(os.Getenv("MESH_ADMIN_IPS"), func(r rune) bool { return r == ',' || r == ' ' }) {
		p, err := netip.ParsePrefix(v)
		if err != nil {
			var ip netip.Addr
			if ip, err = netip.ParseAddr(v); err != nil {
				log.Fatal("MESH_ADMIN_IPS holds a bad address: ", v)
			}
			p = netip.PrefixFrom(ip, ip.BitLen())
		}
		srv.AdminIPs = append(srv.AdminIPs, p)
	}
	if address := os.Getenv("MESH_SMTP_URL"); address != "" {
		sender, err := mail.New(address, os.Getenv("MESH_SMTP_FROM"))
		if err != nil {
			log.Fatal(err)
		}
		srv.Mail, srv.PublicURL = sender, os.Getenv("MESH_PUBLIC_URL")
		// Apart from Notify, so a slow mail server holds up nothing else.
		go func() {
			for range time.Tick(10 * time.Second) {
				if err := srv.SendEmails(ctx); err != nil {
					log.Print("email: ", err)
				}
			}
		}()
	}
	go func() {
		for range time.Tick(10 * time.Second) {
			if err := srv.Notify(ctx); err != nil {
				log.Print(err)
			}
		}
	}()
	go srv.RunCI(ctx)
	if v := os.Getenv("MESH_RETENTION_DAYS"); v != "" && v != "0" {
		days, err := strconv.Atoi(v)
		if err != nil || days < 1 || days > 36500 {
			log.Fatal("MESH_RETENTION_DAYS is a number of days, or 0 to keep everything")
		}
		go func() {
			for {
				if err := srv.Forget(ctx, days); err != nil {
					log.Print("deleting old data: ", err)
				}
				time.Sleep(time.Hour)
			}
		}()
	}
	go func() {
		for range time.Tick(10 * time.Second) {
			if err := srv.Sched.Expire(ctx); err != nil {
				log.Print(err)
			}
		}
	}()
	if domain := os.Getenv("MESH_WEB_DOMAIN"); domain != "" {
		if srv.Web, err = nameWebApps(s, domain); err != nil {
			log.Fatal("web apps: ", err)
		}
	}
	if err := serveApps(srv); err != nil {
		log.Print("notebooks are off: ", err)
	}
	fmt.Println("listening on 127.0.0.1:" + port())
	// The web app and API stay on localhost; put them behind a TLS proxy.
	server := &http.Server{Addr: "127.0.0.1:" + port(), Handler: withMCP(srv), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	log.Fatal(server.ListenAndServe())
}

// withMCP adds the hosted connector for AI assistants at /mcp.
func withMCP(srv *api.Server) http.Handler {
	app := srv.Handler()
	m := http.NewServeMux()
	m.Handle("/mcp", mcp.HTTP(app, srv.SignalOnly))
	m.Handle("/", app)
	// The signed Gaia-X files, if the operator has any: public and read only.
	if dir := os.Getenv("MESH_GAIAX_DIR"); dir != "" {
		files := gaiax.Publish(dir)
		for path := range gaiax.Published() {
			m.Handle(path, files)
		}
	}
	return m
}

// nameWebApps answers DNS for the web apps in pods, under a domain whose NS record
// names this server, and gets their certificates from an ACME authority.
func nameWebApps(s *store.Store, domain string) (*names.Zone, error) {
	host := regexp.MustCompile(`^([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+[a-z0-9-]+$`)
	z := &names.Zone{Domain: strings.ToLower(domain), NS: strings.ToLower(os.Getenv("MESH_WEB_NS")), Address: s.WebAddress}
	switch {
	case !host.MatchString(z.Domain) || !host.MatchString(z.NS) || len(z.Domain) > 200:
		return nil, errors.New("MESH_WEB_DOMAIN and MESH_WEB_NS must be host names")
	case strings.HasSuffix("."+z.NS, "."+z.Domain):
		return nil, errors.New("MESH_WEB_NS, this server's name, must be outside MESH_WEB_DOMAIN")
	}
	client := &http.Client{Timeout: time.Minute}
	if file := os.Getenv("MESH_ACME_CA"); file != "" {
		pem, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		roots := x509.NewCertPool()
		if !roots.AppendCertsFromPEM(pem) {
			return nil, errors.New("MESH_ACME_CA holds no certificate")
		}
		client.Transport = &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots}, Proxy: http.ProxyFromEnvironment}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	if err := z.Authority(os.Getenv("MESH_ACME_DIRECTORY"), filepath.Join(home, ".computemesh", "acme.key"), client); err != nil {
		return nil, err
	}
	addr := os.Getenv("MESH_WEB_DNS")
	if addr == "" {
		addr = ":53"
	}
	udp, err := net.ListenPacket("udp", addr)
	if err != nil {
		return nil, err
	}
	tcp, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	fmt.Println("web apps are named under " + z.Domain)
	go func() { log.Fatal("web apps' DNS: ", z.Serve(udp, tcp)) }()
	return z, nil
}

// serveApps opens the port notebooks are served on. It is a separate origin from
// the web app on purpose. MESH_APPS_DOMAIN is a domain whose subdomains all reach
// this port over HTTPS; without it notebooks work on this computer only.
func serveApps(srv *api.Server) error {
	addr := os.Getenv("MESH_APPS_LISTEN")
	if addr == "" {
		addr = "127.0.0.1:8082"
	}
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	srv.AppsDomain, srv.AppsScheme = os.Getenv("MESH_APPS_DOMAIN"), "https"
	if srv.AppsDomain == "" {
		_, p, err := net.SplitHostPort(l.Addr().String())
		if err != nil {
			return err
		}
		srv.AppsDomain, srv.AppsScheme = "localhost:"+p, "http"
	}
	server := &http.Server{Handler: srv.Apps(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	go func() { log.Fatal(server.Serve(l)) }()
	return nil
}

// serveAgents opens the encrypted port that machines connect to. hosts are the
// names or addresses they will use, comma separated.
func serveAgents(srv *api.Server, addr, hosts string) error {
	var names []string
	for _, h := range strings.Split(hosts, ",") {
		if h = strings.TrimSpace(h); h != "" {
			names = append(names, h)
		}
	}
	_, p, err := net.SplitHostPort(addr)
	if err != nil || len(names) == 0 {
		return errors.New("MESH_AGENT_LISTEN needs an address such as :8443, and MESH_AGENT_HOSTS the server's name or IP")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	if srv.CA, err = pki.Load(filepath.Join(home, ".computemesh", "pki")); err != nil {
		return err
	}
	conf, err := srv.CA.Server(names)
	if err != nil {
		return err
	}
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	srv.AgentURL = "https://" + net.JoinHostPort(names[0], p)
	server := &http.Server{Handler: srv.AgentHandler(), TLSConfig: conf, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	fmt.Println("agents connect to " + srv.AgentURL)
	go func() { log.Fatal(server.ServeTLS(l, "", "")) }()
	return nil
}

// secretKey loads the key that encrypts stored tokens, creating it once.
func secretKey() ([]byte, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	path := filepath.Join(home, ".computemesh", "secret.key")
	key, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		key = make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return nil, err
		}
		return key, os.WriteFile(path, key, 0o600)
	}
	return key, err
}

// port is MESH_PORT, or 8080. The host stays fixed to localhost.
func port() string {
	if p := os.Getenv("MESH_PORT"); p != "" {
		return p
	}
	return "8080"
}
