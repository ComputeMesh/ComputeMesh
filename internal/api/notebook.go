package api

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"computemesh/internal/store"
)

// Notebooks are web apps running in a job's container. They are served on their
// own port, each under its own host name, so a page from a job can never act on
// the dashboard or on another job. The machine opens no port: for each browser
// connection its agent dials the server and the two are joined.
const (
	sessionCookie = "mesh_session"
	sessionLife   = 8 * time.Hour
	dialWait      = 30 * time.Second
)

var appHost = regexp.MustCompile(`^nb([0-9]{1,18})\.`)

type session struct {
	job     int64
	account int64 // 0 is the operator
	user    string
	until   time.Time
	web     int // see webLink
}

type apps struct {
	mu       sync.Mutex
	sessions map[string]session // by hash of the secret in the cookie
	proxies  map[int64]*httputil.ReverseProxy
	dials    map[int64]dial        // connections a machine has been asked for
	open     map[io.Closer]session // cluster connections in use
}

type dial struct {
	job  int64
	conn chan net.Conn
}

func account(id *int64) int64 {
	if id == nil {
		return 0
	}
	return *id
}

func (a *apps) add(s session) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.sessions == nil {
		a.sessions = map[string]session{}
	}
	for k, old := range a.sessions {
		if time.Now().After(old.until) {
			delete(a.sessions, k)
		}
	}
	secret := Token()
	a.sessions[Hash(secret)] = s
	return secret
}

func (a *apps) find(secret string) (session, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	s, ok := a.sessions[Hash(secret)]
	return s, ok && time.Now().Before(s.until)
}

// end removes a session, and says whether this call did.
func (a *apps) end(secret string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	_, ok := a.sessions[Hash(secret)]
	delete(a.sessions, Hash(secret))
	return ok
}

// hold remembers an open connection until the returned function is called.
func (a *apps) hold(account int64, user string, c io.Closer) func() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.open == nil {
		a.open = map[io.Closer]session{}
	}
	a.open[c] = session{account: account, user: user}
	return func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		delete(a.open, c)
	}
}

// drop closes the door for someone whose rights were reduced or removed.
func (a *apps) drop(account int64, user string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for k, s := range a.sessions {
		if s.account == account && s.user == user {
			delete(a.sessions, k)
		}
	}
	for c, s := range a.open {
		if s.account == account && s.user == user {
			c.Close()
		}
	}
}

// openNotebook gives the job's owner a private address for it.
func (s *Server) openNotebook(w http.ResponseWriter, r *http.Request, u store.User) {
	if s.AppsDomain == "" {
		http.Error(w, "notebooks are not set up on this server", http.StatusNotImplemented)
		return
	}
	if err := s.Sched.Owns(r.Context(), u, pathID(r)); err != nil {
		fail(w, err)
		return
	}
	j, err := s.Sched.Job(r.Context(), pathID(r))
	if err != nil {
		fail(w, err)
		return
	}
	if j.State != "running" || j.Endpoint == 0 {
		http.Error(w, "the notebook is not running", http.StatusConflict)
		return
	}
	secret := s.apps.add(session{job: j.ID, account: account(u.ID), user: u.Name, until: time.Now().Add(sessionLife)})
	address := url.URL{Scheme: s.AppsScheme, Host: "nb" + strconv.FormatInt(j.ID, 10) + "." + s.AppsDomain,
		Path: "/_open", RawQuery: "key=" + secret}
	reply(w, map[string]string{"url": address.String()})
}

// Apps serves the notebooks' own port.
func (s *Server) Apps() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m := appHost.FindStringSubmatch(r.Host)
		if m == nil {
			http.NotFound(w, r)
			return
		}
		job, _ := strconv.ParseInt(m[1], 10, 64)
		// Only the notebook's own pages may call it.
		if o := r.Header.Get("Origin"); o != "" && o != s.AppsScheme+"://"+r.Host {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if r.URL.Path == "/_open" {
			key := r.URL.Query().Get("key")
			if got, ok := s.apps.find(key); !ok || got.job != job || got.web != 0 {
				http.Error(w, "this link has expired: open the notebook from ComputeMesh again", http.StatusUnauthorized)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: key, Path: "/", HttpOnly: true,
				Secure: s.AppsScheme == "https", SameSite: http.SameSiteLaxMode, MaxAge: int(sessionLife.Seconds())})
			w.Header().Set("Referrer-Policy", "no-referrer")
			http.Redirect(w, r, "/lab", http.StatusSeeOther)
			return
		}
		cookie, err := r.Cookie(sessionCookie)
		if err != nil {
			http.Error(w, "open the notebook from ComputeMesh", http.StatusUnauthorized)
			return
		}
		if got, ok := s.apps.find(cookie.Value); !ok || got.job != job || got.web != 0 || !s.allowed(r.Context(), cookie.Value) {
			http.Error(w, "open the notebook from ComputeMesh again", http.StatusUnauthorized)
			return
		}
		j, err := s.Sched.Job(r.Context(), job)
		if err != nil || j.State != "running" {
			http.Error(w, "this notebook has stopped", http.StatusGone)
			return
		}
		// A live connection is cut as soon as the person may no longer use it.
		ctx, stop := context.WithCancel(r.Context())
		defer stop()
		go s.watch(ctx, stop, cookie.Value)
		s.proxy(job).ServeHTTP(w, r.WithContext(ctx))
	})
}

// allowed reports whether a session may still reach its notebook.
func (s *Server) allowed(ctx context.Context, secret string) bool {
	got, ok := s.apps.find(secret)
	if !ok {
		return false
	}
	if got.account != 0 {
		if off, err := s.Sched.Suspended(ctx, got.account); err != nil || off {
			return false
		}
	}
	return true
}

func (s *Server) watch(ctx context.Context, stop context.CancelFunc, secret string) {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if !s.allowed(ctx, secret) {
				stop()
				return
			}
		}
	}
}

func (s *Server) proxy(job int64) *httputil.ReverseProxy {
	s.apps.mu.Lock()
	defer s.apps.mu.Unlock()
	if s.apps.proxies == nil {
		s.apps.proxies = map[int64]*httputil.ReverseProxy{}
	}
	if p := s.apps.proxies[job]; p != nil {
		return p
	}
	p := &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.Out.URL.Scheme, r.Out.URL.Host = "http", "job"
			r.Out.Host = r.In.Host
			// The secret is for this server; the machine never needs it.
			r.Out.Header.Del("Cookie")
			for _, c := range r.In.Cookies() {
				if c.Name != sessionCookie {
					r.Out.AddCookie(c)
				}
			}
		},
		Transport: &http.Transport{
			DialContext:         func(ctx context.Context, _, _ string) (net.Conn, error) { return s.dialJob(ctx, job) },
			MaxIdleConnsPerHost: 6,
			MaxConnsPerHost:     40,
			IdleConnTimeout:     time.Minute,
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.Header().Set("Refresh", "3") // it takes a little while to start
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("The notebook is starting. This page reloads by itself."))
		},
	}
	s.apps.proxies[job] = p
	return p
}

// dialJob asks the machine running job for one connection into its container.
func (s *Server) dialJob(ctx context.Context, job int64) (net.Conn, error) {
	id := s.relay.last.Add(1)
	d := dial{job, make(chan net.Conn)}
	s.apps.mu.Lock()
	if s.apps.dials == nil {
		s.apps.dials = map[int64]dial{}
	}
	s.apps.dials[id] = d
	s.apps.mu.Unlock()
	defer func() {
		s.apps.mu.Lock()
		delete(s.apps.dials, id)
		s.apps.mu.Unlock()
	}()
	ctx, stop := context.WithTimeout(ctx, dialWait)
	defer stop()
	select {
	case s.relay.queue(job) <- Ask{ID: id, Method: TunnelMethod}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	select {
	case c := <-d.conn:
		return c, nil
	case <-ctx.Done():
		return nil, errors.New("the machine did not connect")
	}
}

// TunnelMethod marks an Ask that wants a connection, not an answer.
const TunnelMethod = "TUNNEL"

type buffered struct {
	net.Conn
	r *bufio.Reader
}

func (b buffered) Read(p []byte) (int, error) { return b.r.Read(p) }

// tunnel is the machine's side of a connection asked for by dialJob. It is taken
// only from the machine that holds the job's lease.
func (s *Server) tunnel(w http.ResponseWriter, r *http.Request, node int64) {
	job, err := s.Sched.LeaseJob(r.Context(), pathID(r), node)
	if err != nil {
		fail(w, err)
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("conn"), 10, 64)
	s.apps.mu.Lock()
	d, ok := s.apps.dials[id]
	if ok && d.job == job {
		delete(s.apps.dials, id)
	}
	s.apps.mu.Unlock()
	if !ok || d.job != job || !strings.EqualFold(r.Header.Get("Upgrade"), "mesh-tunnel") {
		http.Error(w, "no such connection", http.StatusNotFound)
		return
	}
	conn, buf, err := http.NewResponseController(w).Hijack()
	if err != nil {
		http.Error(w, "cannot tunnel", http.StatusInternalServerError)
		return
	}
	_ = conn.SetDeadline(time.Time{})
	if _, err := conn.Write([]byte("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: mesh-tunnel\r\n\r\n")); err != nil {
		conn.Close()
		return
	}
	select {
	case d.conn <- buffered{conn, buf.Reader}:
	case <-time.After(5 * time.Second):
		conn.Close()
	}
}
