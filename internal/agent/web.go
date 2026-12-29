package agent

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"computemesh/internal/api"
	"computemesh/internal/pki"
)

// connecter is a runtime that can join stdin and stdout to a port inside a job's
// container, whatever the container's image holds.
type connecter interface {
	Connect(ctx context.Context, name string, port int) *exec.Cmd
}

// webApp serves the web app of one job to the people ComputeMesh lets in. They
// reach the app's port in that container, and nothing else.
type webApp struct {
	host  string // the only name it answers to
	dial  func(context.Context) (net.Conn, error)
	visit func(context.Context, api.Visit) (session string, status int, err error)
	cert  atomic.Pointer[tls.Certificate]

	mu     sync.Mutex
	known  map[string]time.Time // sessions, and when they were last confirmed
	failed map[string]int       // by address
}

const (
	webCookie   = "__Host-mesh"
	sniffTime   = 3 * time.Second
	maxSniffing = 64  // connections that said nothing yet; a new one replaces the oldest
	maxWeb      = 512 // browser connections
	maxWebPeer  = 64  // from one address
	confirmEach = 15 * time.Second
	// A session goes on this long while ComputeMesh cannot be asked.
	confirmLate = 2 * time.Minute
)

type queue struct {
	addr net.Addr
	come chan net.Conn
	done <-chan struct{}
}

func (q queue) Accept() (net.Conn, error) {
	select {
	case c := <-q.come:
		return c, nil
	case <-q.done:
		return nil, net.ErrClosed
	}
}
func (q queue) Close() error   { return nil }
func (q queue) Addr() net.Addr { return q.addr }

// begun is a connection whose first byte was already read.
type begun struct {
	net.Conn
	first []byte
	close func()
}

func (b *begun) Read(p []byte) (int, error) {
	if len(b.first) > 0 && len(p) > 0 {
		n := copy(p, b.first)
		b.first = b.first[n:]
		return n, nil
	}
	return b.Conn.Read(p)
}

func (b *begun) Close() error {
	if b.close != nil {
		b.close()
	}
	return b.Conn.Close()
}

// split lets SSH and browsers share one port: a browser speaks first, and starts
// with the byte of a TLS handshake.
func split(ctx context.Context, l net.Listener) (shells, browsers net.Listener) {
	s, b := queue{l.Addr(), make(chan net.Conn), ctx.Done()}, queue{l.Addr(), make(chan net.Conn), ctx.Done()}
	var mu sync.Mutex
	var silent []net.Conn // oldest first
	open, total := map[string]int{}, 0
	go func() {
		defer context.AfterFunc(ctx, func() { l.Close() })()
		for {
			c, err := l.Accept()
			if err != nil {
				if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
					return
				}
				time.Sleep(100 * time.Millisecond)
				continue
			}
			mu.Lock()
			if len(silent) >= maxSniffing {
				silent[0].Close()
				silent = silent[1:]
			}
			silent = append(silent, c)
			mu.Unlock()
			go func() {
				first := make([]byte, 1)
				_ = c.SetReadDeadline(time.Now().Add(sniffTime))
				n, err := c.Read(first)
				_ = c.SetReadDeadline(time.Time{})
				mu.Lock()
				if i := slices.Index(silent, c); i >= 0 {
					silent = slices.Delete(silent, i, i+1)
				}
				mu.Unlock()
				var late net.Error
				if err != nil && !(errors.As(err, &late) && late.Timeout()) {
					c.Close()
					return
				}
				got, to := &begun{Conn: c, first: first[:n]}, s.come // an SSH client may wait for our greeting
				if n == 1 && first[0] == 0x16 {
					peer, _, _ := net.SplitHostPort(c.RemoteAddr().String())
					mu.Lock()
					full := total >= maxWeb || open[peer] >= maxWebPeer
					if !full {
						total++
						open[peer]++
					}
					mu.Unlock()
					if full {
						c.Close()
						return
					}
					got.close, to = sync.OnceFunc(func() {
						mu.Lock()
						defer mu.Unlock()
						total--
						if open[peer]--; open[peer] == 0 {
							delete(open, peer)
						}
					}), b.come
				}
				select {
				case to <- got:
				case <-ctx.Done():
					got.Close()
				}
			}()
		}
	}()
	return s, b
}

// piped is a connection made of a command's stdin and stdout.
type piped struct {
	io.Reader
	io.WriteCloser
	stop func()
}

func (p piped) Close() error                     { p.stop(); return p.WriteCloser.Close() }
func (piped) LocalAddr() net.Addr                { return &net.TCPAddr{} }
func (piped) RemoteAddr() net.Addr               { return &net.TCPAddr{} }
func (piped) SetDeadline(time.Time) error        { return nil }
func (piped) SetReadDeadline(time.Time) error    { return nil }
func (piped) SetWriteDeadline(t time.Time) error { return nil }

// reach opens a connection to port inside a job's container. It lives as long as
// the pod, not as long as the request that needed it first.
func reach(pod context.Context, box connecter, name string, port int) func(context.Context) (net.Conn, error) {
	return func(context.Context) (net.Conn, error) {
		ctx, stop := context.WithCancel(pod)
		cmd := box.Connect(ctx, name, port)
		cmd.WaitDelay = 2 * time.Second
		in, err1 := cmd.StdinPipe()
		out, err2 := cmd.StdoutPipe()
		if err := errors.Join(err1, err2); err != nil {
			stop()
			return nil, err
		}
		if err := cmd.Start(); err != nil {
			stop()
			return nil, err
		}
		context.AfterFunc(ctx, func() { _ = cmd.Wait() })
		return piped{out, in, stop}, nil
	}
}

// serve answers browsers until ctx ends.
func (w *webApp) serve(ctx context.Context, l net.Listener) {
	proxy := &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.Out.URL.Scheme, r.Out.URL.Host = "http", "app"
			r.Out.Host = r.In.Host
			r.SetXForwarded()
			// The session is between the browser and this agent.
			r.Out.Header.Del("Cookie")
			for _, c := range r.In.Cookies() {
				if c.Name != webCookie {
					r.Out.AddCookie(c)
				}
			}
		},
		Transport: &http.Transport{
			DialContext:         func(ctx context.Context, _, _ string) (net.Conn, error) { return w.dial(ctx) },
			MaxIdleConnsPerHost: 8,
			MaxConnsPerHost:     64,
			IdleConnTimeout:     time.Minute,
			DisableCompression:  true,
		},
		FlushInterval: -1,
		ErrorHandler: func(out http.ResponseWriter, r *http.Request, _ error) {
			if r.Context().Err() != nil {
				return
			}
			out.Header().Set("Refresh", "3")
			say(out, http.StatusBadGateway, "The app is not answering yet. This page reloads by itself.")
		},
		ErrorLog: log.New(io.Discard, "", 0),
	}
	server := &http.Server{
		Handler: http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) { w.handle(out, r, proxy) }),
		TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: func(h *tls.ClientHelloInfo) (*tls.Certificate, error) {
			cert := w.cert.Load()
			if cert == nil || !strings.EqualFold(h.ServerName, w.host) {
				return nil, errors.New("no app of that name here")
			}
			return cert, nil
		}},
		ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 64 << 10,
		ErrorLog:    log.New(io.Discard, "", 0), // strangers could fill the log
		BaseContext: func(net.Listener) context.Context { return ctx },
	}
	defer context.AfterFunc(ctx, func() { server.Close() })()
	if err := server.ServeTLS(l, "", ""); err != nil && ctx.Err() == nil {
		log.Print("web app: ", err)
	}
}

func say(w http.ResponseWriter, status int, text string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, text+"\n")
}

func (w *webApp) handle(out http.ResponseWriter, r *http.Request, app http.Handler) {
	name, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		name = r.Host
	}
	if !strings.EqualFold(name, w.host) {
		say(out, http.StatusMisdirectedRequest, "No app of that name here.")
		return
	}
	// Only the app's own pages may call it.
	if o := r.Header.Get("Origin"); o != "" {
		if u, err := url.Parse(o); err != nil || u.Scheme != "https" || !strings.EqualFold(u.Host, r.Host) {
			say(out, http.StatusForbidden, "Forbidden.")
			return
		}
	}
	peer, _, _ := net.SplitHostPort(r.RemoteAddr)
	if r.URL.Path == api.OpenPath {
		if w.blocked(peer) {
			say(out, http.StatusTooManyRequests, "Too many wrong links.")
			return
		}
		session, status, err := w.visit(r.Context(), api.Visit{Link: r.URL.Query().Get("key")})
		if err != nil {
			if status == http.StatusForbidden {
				w.fail(peer)
				say(out, http.StatusForbidden, "This link was used or is too old. Choose Open app in ComputeMesh again.")
				return
			}
			say(out, http.StatusBadGateway, "ComputeMesh cannot be reached. Try again soon.")
			return
		}
		w.confirm(session)
		http.SetCookie(out, &http.Cookie{Name: webCookie, Value: session, Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
		out.Header().Set("Referrer-Policy", "no-referrer")
		out.Header().Set("Cache-Control", "no-store")
		http.Redirect(out, r, "/", http.StatusSeeOther)
		return
	}
	cookie, err := r.Cookie(webCookie)
	if err != nil || len(cookie.Value) != 64 || !w.allowed(r.Context(), cookie.Value, peer) {
		say(out, http.StatusUnauthorized, "Open this app from its job in ComputeMesh.")
		return
	}
	// A long answer or live connection is cut once the person may not use it.
	ctx, stop := context.WithCancel(r.Context())
	defer stop()
	go func() {
		tick := time.NewTicker(confirmEach)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if !w.allowed(ctx, cookie.Value, peer) {
					stop()
					return
				}
			}
		}
	}()
	app.ServeHTTP(out, r.WithContext(ctx))
}

func (w *webApp) blocked(peer string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.failed[peer] >= maxFailures
}

func (w *webApp) fail(peer string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.failed == nil || len(w.failed) >= maxKnown {
		w.failed = map[string]int{}
	}
	w.failed[peer]++
}

func (w *webApp) confirm(session string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.known == nil {
		w.known = map[string]time.Time{}
	}
	w.known[session] = time.Now()
}

// allowed asks ComputeMesh about a session, now and then. A session unknown here
// was not opened in this pod, so ComputeMesh is not even asked.
func (w *webApp) allowed(ctx context.Context, session, peer string) bool {
	w.mu.Lock()
	last, ok := w.known[session]
	w.mu.Unlock()
	if !ok || time.Since(last) < confirmEach {
		return ok
	}
	_, status, err := w.visit(ctx, api.Visit{Session: session})
	switch {
	case err == nil:
		w.confirm(session)
		return true
	case status >= 400 && status < 500:
		w.mu.Lock()
		delete(w.known, session)
		w.mu.Unlock()
		return false
	}
	return time.Since(last) < confirmLate
}

// webCertificate gets the certificate for this machine's apps. The key is made
// here and never leaves.
func (a *Agent) webCertificate(ctx context.Context, lease int64, name string) (*tls.Certificate, error) {
	keyFile, certFile := filepath.Join(a.Home, "web.key"), filepath.Join(a.Home, "web.crt")
	key, err := os.ReadFile(keyFile)
	if errors.Is(err, os.ErrNotExist) {
		if key, err = pki.NewKey(); err == nil {
			err = os.WriteFile(keyFile, key, 0o600)
		}
	}
	if err != nil {
		return nil, err
	}
	if chain, err := os.ReadFile(certFile); err == nil && api.GoodCertificate(string(chain), name) {
		if pair, err := tls.X509KeyPair(chain, key); err == nil {
			return &pair, nil
		}
	}
	csr, err := pki.RequestName(key, name)
	if err != nil {
		return nil, err
	}
	for wait := 3 * time.Second; ; wait = min(wait*3/2, time.Minute) {
		var got struct{ Cert string }
		status, err := a.post(ctx, "/v1/leases/"+strconv.FormatInt(lease, 10)+"/certificate", map[string]string{"csr": string(csr)}, &got)
		if err == nil && got.Cert != "" {
			pair, err := tls.X509KeyPair([]byte(got.Cert), key)
			if err != nil {
				return nil, err
			}
			return &pair, os.WriteFile(certFile, []byte(got.Cert), 0o600)
		}
		if status >= 400 && status < 500 {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(wait):
		}
	}
}

// openWeb serves a job's web app on l until ctx ends.
func (a *Agent) openWeb(ctx context.Context, box connecter, c api.ClaimResponse, name string, l net.Listener) {
	base := "/v1/leases/" + strconv.FormatInt(c.ID, 10)
	w := &webApp{host: c.WebHost, dial: reach(ctx, box, name, c.Job.WebPort),
		visit: func(ctx context.Context, v api.Visit) (string, int, error) {
			var got api.Visit
			status, err := a.post(ctx, base+"/visit", v, &got)
			return got.Session, status, err
		}}
	go w.serve(ctx, l)
	cert, err := a.webCertificate(ctx, c.ID, c.WebCert)
	if err == nil {
		if cert.Leaf == nil {
			cert.Leaf, err = x509.ParseCertificate(cert.Certificate[0])
		}
	}
	if err == nil {
		w.cert.Store(cert)
		err = retry(ctx, func() (int, error) { return a.post(ctx, base+"/web", struct{}{}, nil) })
	}
	if err != nil && ctx.Err() == nil {
		log.Print("web app: ", err)
	}
}
