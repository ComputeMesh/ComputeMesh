package mcp

import (
	"crypto/sha256"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"time"
)

// direct answers the connector's API calls with the server's own handler, so
// keys, roles, suspension and the audit log apply exactly as to any request.
type direct struct {
	api  http.Handler
	from *http.Request
}

func (d direct) RoundTrip(r *http.Request) (*http.Response, error) {
	in := r.Clone(d.from.Context())
	in.RemoteAddr, in.Host, in.RequestURI = d.from.RemoteAddr, d.from.Host, r.URL.RequestURI()
	if ip := d.from.Header.Get("X-Real-IP"); ip != "" {
		in.Header.Set("X-Real-IP", ip)
	}
	if in.Body == nil {
		in.Body = http.NoBody
	}
	w := httptest.NewRecorder()
	d.api.ServeHTTP(w, in)
	return w.Result(), nil
}

// quota limits how many jobs one key submits per hour. Each HTTP message stands
// alone, so the count cannot be kept per session.
type quota struct {
	sync.Mutex
	since time.Time
	used  map[[32]byte]int
}

// HTTP is the hosted connector (MCP "Streamable HTTP", without sessions or
// server-sent streams). api is the server's own handler.
func HTTP(api http.Handler, signalOnly bool) http.Handler {
	q := &quota{}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Browsers name their origin; another site must not drive this one.
		if o := r.Header.Get("Origin"); o != "" {
			if u, err := url.Parse(o); err != nil || u.Host != r.Host {
				http.Error(w, "forbidden origin", http.StatusForbidden)
				return
			}
		}
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		key, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || key == "" {
			http.Error(w, "send your access key as: Authorization: Bearer <key>", http.StatusUnauthorized)
			return
		}
		origin := "https://" + r.Host
		if h, _, err := net.SplitHostPort(r.Host); err == nil && (h == "127.0.0.1" || h == "localhost") {
			origin = "http://" + r.Host
		}
		c := &client{origin: origin, server: "http://mesh.internal", key: key, hosted: true, signalOnly: signalOnly,
			web: &http.Client{Transport: direct{api, r}, CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			}}}
		// Refuse a wrong key up front, so the assistant reports it on connecting.
		if res, err := c.web.Do(c.request("/v1/me")); err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		} else if res.StatusCode != http.StatusOK {
			msg, _ := io.ReadAll(io.LimitReader(res.Body, 500))
			http.Error(w, strings.TrimSpace(string(msg)), res.StatusCode)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil {
			http.Error(w, "message too large", http.StatusRequestEntityTooLarge)
			return
		}
		id := sha256.Sum256([]byte(key))
		q.Lock()
		if time.Since(q.since) > time.Hour {
			q.since, q.used = time.Now(), map[[32]byte]int{}
		}
		before := q.used[id]
		q.Unlock()
		c.submitted = before
		res := c.handle(body)
		if c.submitted > before {
			q.Lock()
			q.used[id] += c.submitted - before
			q.Unlock()
		}
		if res == nil {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(res)
	})
}

func (c *client) request(path string) *http.Request {
	r, _ := http.NewRequest(http.MethodGet, c.server+path, nil) // a fixed, valid address
	r.Header.Set("Authorization", "Bearer "+c.key)
	return r
}
