package api

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"computemesh/internal/ci"
	"computemesh/internal/pki"
	"computemesh/internal/store"
)

// defaultMaxJobs is how many jobs one account may have waiting or running.
const defaultMaxJobs = 100

func (s *Server) maxJobs() int { return cmp.Or(s.MaxJobs, defaultMaxJobs) }

// room reports whether an account may queue more jobs.
func (s *Server) room(ctx context.Context, account *int64, more int) error {
	if account == nil {
		return nil // the operator
	}
	limit := s.maxJobs()
	n, err := s.Sched.Unfinished(ctx, account)
	if err == nil && n+more > limit {
		err = fmt.Errorf("you may have %d jobs waiting or running; you have %d: wait for some to finish", limit, n)
	}
	return err
}

// statusWriter remembers whether the request succeeded.
type statusWriter struct {
	http.ResponseWriter
	code int
}

func (w *statusWriter) WriteHeader(code int) {
	w.code = code
	w.ResponseWriter.WriteHeader(code)
}

// audited records every successful change a user makes.
func (s *Server) audited(w http.ResponseWriter, r *http.Request, u store.User, h userHandler) {
	// Calls to a model and seen notifications are use, not changes, and would drown the log.
	if r.Method == http.MethodGet || r.URL.Path == "/v1/notices/read" || strings.HasPrefix(r.URL.Path, "/v1/endpoints/") {
		h(w, r, u)
		return
	}
	sw := &statusWriter{ResponseWriter: w, code: http.StatusOK}
	h(sw, r, u)
	if sw.code < 300 {
		actor := u.Name
		if u.KeyRole != "" {
			actor += " (access key)"
		}
		// Only the method and path: bodies can hold passwords and keys.
		if err := s.Sched.Audit(context.WithoutCancel(r.Context()), u.ID, actor, r.Method+" "+r.URL.Path); err != nil {
			log.Print("audit: ", err)
		}
	}
}

func (s *Server) activity(w http.ResponseWriter, r *http.Request, u store.User) {
	if u.Company && !u.CompanyAdmin {
		http.Error(w, "only a company admin can see the activity log", http.StatusForbidden)
		return
	}
	list, err := s.Sched.Activity(r.Context(), u.ID)
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, list)
}

func (s *Server) webhook(w http.ResponseWriter, r *http.Request, u store.User) {
	if u.Company && !u.CompanyAdmin {
		http.Error(w, "only a company admin can manage notifications", http.StatusForbidden)
		return
	}
	if r.Method == http.MethodGet {
		_, err := s.Sched.Webhook(r.Context(), u.ID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			fail(w, err)
			return
		}
		// The address is a password of its own, so it is not sent back.
		reply(w, map[string]bool{"connected": err == nil})
		return
	}
	var req struct {
		URL string `json:"url"`
	}
	if !decode(w, r, &req) {
		return
	}
	var sealed []byte
	if req.URL = strings.TrimSpace(req.URL); req.URL != "" {
		if !storageLink(req.URL) {
			http.Error(w, "give an https webhook address", http.StatusBadRequest)
			return
		}
		if err := s.post(r.Context(), req.URL, "ComputeMesh notifications are connected."); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		var err error
		if sealed, err = s.seal(req.URL); err != nil {
			fail(w, err)
			return
		}
	}
	if err := s.Sched.SetWebhook(r.Context(), u.ID, sealed); err != nil {
		fail(w, err)
	}
}

// post sends one message in the form Slack, Teams and Mattermost accept.
func (s *Server) post(ctx context.Context, address, text string) error {
	client := s.StorageClient
	if client == nil {
		client = ci.Client(address, s.CIHosts)
	}
	body, err := json.Marshal(map[string]string{"text": text})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", address, bytes.NewReader(body))
	if err != nil {
		return errors.New("bad webhook address")
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := client.Do(req)
	if err != nil {
		var e *url.Error
		if errors.As(err, &e) {
			err = e.Err
		}
		return fmt.Errorf("cannot reach the webhook: %w", err)
	}
	res.Body.Close()
	if res.StatusCode >= 300 {
		return fmt.Errorf("the webhook answered %s", res.Status)
	}
	return nil
}

// Notify sends what has happened to the accounts that asked to be told.
func (s *Server) Notify(ctx context.Context) error {
	if err := s.Sched.Tick(ctx); err != nil {
		log.Print("notify: ", err)
	}
	if err := s.mailNotices(ctx); err != nil {
		log.Print("notify: ", err)
	}
	notices, err := s.Sched.Notices(ctx)
	for _, n := range notices {
		to, serr := s.Sched.Subscribers(ctx, n.Account, map[string]string{"Succeeded": "job_done", "Failed": "job_failed", "Offline": "offline", "Online": "online"}[n.Status])
		if serr != nil {
			log.Print("notify: ", serr)
		}
		for _, address := range to {
			s.tell(ctx, address, noticeEmail(n))
		}
		sealed, werr := s.Sched.Webhook(ctx, n.Account)
		if werr != nil {
			continue
		}
		address, werr := s.open(sealed)
		if werr == nil {
			werr = s.post(ctx, address, n.Text)
		}
		if werr != nil {
			log.Print("notify: ", werr)
		}
	}
	return err
}

func noticeEmail(n store.Notice) message {
	m := message{subject: n.Title, why: "you switched on emails of this kind. Choose which ones you get under Settings, Notifications."}
	if n.Job {
		m.text, m.button, m.page = "Its log and results are on the job's page.\n", "View job", fmt.Sprintf("jobs/%d", n.ID)
		if n.Status == "Failed" {
			m.text = "The job's page shows the log and what went wrong.\n"
		}
		m.text += fact("Job", fmt.Sprintf("#%d", n.ID)) + fact("Name", n.Name) + fact("Status", n.Status) + fact("Machine", n.Machine)
		if n.Seconds > 0 {
			m.text += fact("Running time", (time.Duration(n.Seconds) * time.Second).String())
		}
		return m
	}
	m.text, m.button, m.page = "It takes jobs again.\n", "View machine", "hardware"
	if n.Status == "Offline" {
		m.text = "We have not heard from it for two minutes. Check that it is switched on and has a network connection.\n"
	}
	m.text += fact("Machine", fmt.Sprintf("%s #%d", n.Name, n.ID)) + fact("Status", n.Status)
	return m
}

// Forget deletes what is older than the given number of days.
func (s *Server) Forget(ctx context.Context, days int) error {
	files, err := s.Sched.Forget(ctx, days)
	for _, f := range files {
		err = errors.Join(err, s.Blobs.Delete(f))
	}
	return err
}

// metrics is for the operator's monitoring, in the Prometheus text format.
func (s *Server) metrics(w http.ResponseWriter, r *http.Request, u store.User) {
	if !u.Admin() {
		http.Error(w, "operator only", http.StatusForbidden)
		return
	}
	totals, err := s.Sched.Totals(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	names := make([]string, 0, len(totals))
	for name := range totals {
		names = append(names, name)
	}
	slices.Sort(names)
	w.Header().Set("Content-Type", "text/plain; version=0.0.4")
	for _, name := range names {
		fmt.Fprintf(w, "%s %d\n", name, totals[name])
	}
}

// health answers whether the server can do its work.
func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	ctx, stop := context.WithTimeout(r.Context(), 2*time.Second)
	defer stop()
	if err := s.Sched.DB.Ping(ctx); err != nil {
		http.Error(w, "database unreachable", http.StatusServiceUnavailable)
		return
	}
	fmt.Fprintln(w, "ok")
}

// renewCert gives a machine a new certificate before its old one runs out. It
// is reachable only on the agent port, by a machine already holding one.
func (s *Server) renewCert(w http.ResponseWriter, r *http.Request, node int64) {
	var req struct {
		CSR string `json:"csr"`
	}
	if pathID(r) != node || !decode(w, r, &req) {
		return
	}
	csr, err := pki.Check([]byte(req.CSR))
	if err != nil {
		http.Error(w, "bad certificate request", http.StatusBadRequest)
		return
	}
	cert, err := s.CA.Sign(csr, certName(node))
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, map[string]string{"cert": string(cert)})
}
