package api

import (
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"computemesh/internal/store"
)

// line tidies a text of one line. ok is false if it is longer than most, or holds
// characters that cannot be seen.
func line(s string, most int) (string, bool) {
	s = strings.TrimSpace(s)
	return s, utf8.RuneCountInString(s) <= most && !strings.ContainsFunc(s, unicode.IsControl)
}

// checked is a machine saying what it measured on itself.
func (s *Server) checked(w http.ResponseWriter, r *http.Request, node int64) {
	var c store.Check
	if pathID(r) != node {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if !decode(w, r, &c) {
		return
	}
	// The agent runs on somebody else's machine: take nothing it says for granted.
	fit := func(v, most float64) float64 { return math.Round(min(max(v, 0), most)*10) / 10 }
	c.Disk, c.Down, c.Took = fit(c.Disk, 1e5), fit(c.Down, 1e6), fit(c.Took, 3600)
	c.GPU, c.Error = clip(c.GPU, 200), clip(c.Error, 300)
	if c.OK {
		c.Error = ""
	}
	if err := s.Sched.SetCheck(r.Context(), node, c); err != nil {
		fail(w, err)
	}
}

// clip makes one line of at most so many characters.
func clip(s string, most int) string {
	s = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(s, ""))), " ")
	if r := []rune(s); len(r) > most {
		s = string(r[:most])
	}
	return s
}

func (s *Server) askCheck(w http.ResponseWriter, r *http.Request, u store.User) {
	if err := s.Sched.AskCheck(r.Context(), u, pathID(r)); err != nil {
		fail(w, err)
	}
}

// maintenance plans work on a machine, or cancels it.
func (s *Server) maintenance(w http.ResponseWriter, r *http.Request, u store.User) {
	var req struct {
		store.Maintenance
		Cancel bool `json:"cancel"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.Cancel {
		if err := s.Sched.SetMaintenance(r.Context(), u, pathID(r), nil); err != nil {
			fail(w, err)
		}
		return
	}
	m, ok := req.Maintenance, false
	m.Note, ok = line(m.Note, 200)
	wrong := ""
	switch ahead, length := time.Until(m.From), m.To.Sub(m.From); {
	case !ok:
		wrong = "the note is one line of at most 200 characters"
	case ahead < store.MaintenanceNotice-time.Minute: // a minute to fill in the form
		wrong = "maintenance starts 24 hours from now at the earliest, so partners can plan. To have the machine sooner, take it back"
	case ahead > store.MaintenanceAhead:
		wrong = "maintenance can be planned 90 days ahead"
	case length < 10*time.Minute || length > store.MaintenanceMost:
		wrong = "maintenance takes from 10 minutes to 72 hours"
	}
	if wrong != "" {
		http.Error(w, wrong, http.StatusBadRequest)
		return
	}
	if err := s.Sched.SetMaintenance(r.Context(), u, pathID(r), &m); err != nil {
		fail(w, err)
	}
}

// watches are for companies: they are about partners' machines.
func (s *Server) watches(w http.ResponseWriter, r *http.Request, u store.User) {
	list, err := s.Sched.Watches(r.Context(), u)
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, list)
}

func (s *Server) addWatch(w http.ResponseWriter, r *http.Request, u store.User) {
	var req store.Watch
	if !decode(w, r, &req) {
		return
	}
	var ok bool
	req.GPUModel, ok = line(req.GPUModel, 60)
	if !u.Company {
		http.Error(w, "the marketplace is for companies", http.StatusForbidden)
		return
	}
	if !ok || req.GPUMemMB < 0 || req.GPUMemMB > 4<<20 || req.GPUs < 0 || req.GPUs > 64 || req.CPU < 0 || req.CPU > 4096 || req.MemMB < 0 || req.MemMB > 64<<20 || req.MaxPrice < 0 || req.MaxPrice > store.MaxPrice {
		http.Error(w, "a value is out of range", http.StatusBadRequest)
		return
	}
	if (req.GPUModel != "" || req.GPUMemMB > 0) && req.GPUs == 0 {
		req.GPUs = 1
	}
	if req.GPUs == 0 && req.CPU == 0 && req.MemMB == 0 {
		http.Error(w, "say what the machine needs: a GPU, CPUs or memory", http.StatusBadRequest)
		return
	}
	if err := s.Sched.AddWatch(r.Context(), u, req); err != nil {
		fail(w, err)
	}
}

func (s *Server) deleteWatch(w http.ResponseWriter, r *http.Request, u store.User) {
	if err := s.Sched.DeleteWatch(r.Context(), u, pathID(r)); err != nil {
		fail(w, err)
	}
}

// lowCredit chooses below which balance the company is told.
func (s *Server) lowCredit(w http.ResponseWriter, r *http.Request, u store.User) {
	if u.ID == nil || (u.Company && !u.CompanyAdmin) {
		http.Error(w, "only a company admin can do this", http.StatusForbidden)
		return
	}
	var req struct {
		Amount int64 `json:"amount"` // millionths of a euro; 0: never
	}
	if !decode(w, r, &req) {
		return
	}
	if req.Amount < 0 || req.Amount > 1e12 {
		http.Error(w, "amount is out of range", http.StatusBadRequest)
		return
	}
	if err := s.Sched.SetLowCredit(r.Context(), *u.ID, req.Amount); err != nil {
		fail(w, err)
	}
}

// setCertificate takes what a company says about its data centre certificate.
// Others see it only after the operator has checked it.
func (s *Server) setCertificate(w http.ResponseWriter, r *http.Request, u store.User) {
	var req struct {
		store.Certificate
		Remove bool `json:"remove"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.Remove {
		if err := s.Sched.SetCertificate(r.Context(), *u.ID, nil); err != nil {
			fail(w, err)
		}
		return
	}
	c := req.Certificate
	for _, f := range []*string{&c.Kind, &c.Issuer, &c.Number, &c.Site} {
		v, ok := line(*f, 100)
		if !ok || v == "" {
			http.Error(w, "fill in the certificate, its issuer, its number and the data centre, up to 100 characters each", http.StatusBadRequest)
			return
		}
		*f = v
	}
	until, err := time.Parse(time.DateOnly, c.Until)
	if err != nil || until.Before(time.Now().UTC().Truncate(24*time.Hour)) || until.After(time.Now().AddDate(10, 0, 0)) {
		http.Error(w, "the certificate must still be valid: give its last day, such as 2027-06-30", http.StatusBadRequest)
		return
	}
	if c.Link = strings.TrimSpace(c.Link); c.Link != "" {
		if l, err := url.Parse(c.Link); err != nil || l.Scheme != "https" || l.Host == "" || l.User != nil || len(c.Link) > 300 {
			http.Error(w, "the link must start with https://", http.StatusBadRequest)
			return
		}
	}
	if err := s.Sched.SetCertificate(r.Context(), *u.ID, &c); err != nil {
		fail(w, err)
	}
}

// approveCertificate is the operator's answer, after looking the certificate up.
func (s *Server) approveCertificate(w http.ResponseWriter, r *http.Request, u store.User) {
	if !u.Admin() {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	var req struct {
		ID       int64  `json:"id"`
		Hash     string `json:"hash"` // the one that was looked at
		Approved bool   `json:"approved"`
		Revoke   bool   `json:"revoke"` // take the badge away
	}
	if !decode(w, r, &req) {
		return
	}
	var err error
	if req.Revoke {
		err = s.Sched.RevokeCertificate(r.Context(), req.ID)
	} else {
		err = s.Sched.ApproveCertificate(r.Context(), req.ID, req.Hash, req.Approved)
	}
	if err != nil {
		fail(w, err)
	}
}

// status is public: whether this server works, and what the operator says about
// problems. Nothing about customers or machines.
func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	st, err := s.Sched.Status(r.Context())
	if err != nil {
		http.Error(w, "the database does not answer", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=30")
	reply(w, st)
}

// statusPage keeps the address short.
func statusPage(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/status.html", http.StatusFound)
}

func (s *Server) saveIncident(w http.ResponseWriter, r *http.Request, u store.User) {
	if !u.Admin() {
		http.Error(w, "operator only", http.StatusForbidden)
		return
	}
	var req struct {
		ID       int64  `json:"id"` // 0: a new one
		Title    string `json:"title"`
		Text     string `json:"text"`
		Resolved bool   `json:"resolved"`
	}
	if !decode(w, r, &req) {
		return
	}
	title, ok := line(req.Title, 100)
	text := strings.TrimSpace(req.Text)
	if !ok || title == "" || text == "" || utf8.RuneCountInString(text) > 1000 {
		http.Error(w, "give a title of up to 100 characters and a text of up to 1000", http.StatusBadRequest)
		return
	}
	if err := s.Sched.SaveIncident(r.Context(), req.ID, title, text, req.Resolved); err != nil {
		fail(w, err)
	}
}

func (s *Server) deleteIncident(w http.ResponseWriter, r *http.Request, u store.User) {
	if !u.Admin() {
		http.Error(w, "operator only", http.StatusForbidden)
		return
	}
	if err := s.Sched.DeleteIncident(r.Context(), pathID(r)); err != nil {
		fail(w, err)
	}
}
