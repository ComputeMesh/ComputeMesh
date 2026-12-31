package api

import (
	"context"
	"errors"
	"log"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"computemesh/internal/store"
)

func (s *Server) companyAdmin(h userHandler) http.HandlerFunc {
	return s.user(func(w http.ResponseWriter, r *http.Request, u store.User) {
		if !u.CompanyAdmin {
			http.Error(w, "only a company admin can do this", http.StatusForbidden)
			return
		}
		h(w, r, u)
	})
}

// signer is who an agreement says accepted it.
func signer(u store.User) string {
	if u.KeyRole != "" {
		return u.Name + " (access key)"
	}
	return u.Name
}

// market is for companies and the operator.
func (s *Server) market(w http.ResponseWriter, r *http.Request, u store.User) {
	if !u.Company && !u.Admin() {
		http.Error(w, "the marketplace is for companies", http.StatusForbidden)
		return
	}
	m, err := s.Sched.Market(r.Context(), u)
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, m)
}

func (s *Server) listing(w http.ResponseWriter, r *http.Request, u store.User) {
	var req store.Listing
	if !decode(w, r, &req) {
		return
	}
	about := strings.TrimSpace(req.About)
	if utf8.RuneCountInString(about) > 300 {
		http.Error(w, "description is longer than 300 characters", http.StatusBadRequest)
		return
	}
	if t := req.Terms; t != nil {
		if err := checkTerms(t); err != "" {
			http.Error(w, err, http.StatusBadRequest)
			return
		}
	}
	if a := req.Audience; a != nil {
		if err := checkAudience(a); err != "" {
			http.Error(w, err, http.StatusBadRequest)
			return
		}
	}
	if err := s.Sched.SetListing(r.Context(), *u.ID, about, req.Listed, req.Audience); err != nil {
		fail(w, err)
		return
	}
	if req.Terms != nil {
		if err := s.Sched.SetTerms(r.Context(), *u.ID, *req.Terms); err != nil {
			fail(w, err)
		}
	}
}

// checkAudience tidies the names of the companies a provider invites. It
// does not say whether they are here: that would tell who else is.
func checkAudience(a *store.Audience) string {
	for i, name := range a.Companies {
		a.Companies[i] = strings.ToLower(strings.TrimSpace(name))
		if !companyName.MatchString(a.Companies[i]) {
			return "a company name is empty or not valid"
		}
	}
	slices.Sort(a.Companies)
	if a.Companies = slices.Compact(a.Companies); len(a.Companies) > 200 {
		return "choose up to 200 companies"
	}
	return ""
}

// checkTerms tidies the terms and says what is wrong with them.
func checkTerms(t *store.Terms) string {
	t.Notes = strings.TrimSpace(t.Notes)
	slices.Sort(t.Days)
	t.Days = slices.Compact(t.Days)
	for i := range t.Countries {
		t.Countries[i] = strings.ToUpper(strings.TrimSpace(t.Countries[i]))
	}
	slices.Sort(t.Countries)
	t.Countries = slices.Compact(t.Countries)
	switch {
	case t.From < 0 || t.From > 23 || t.To < 0 || t.To > 24:
		return "hours are from 0 to 24"
	case len(t.Days) > 0 && (t.Days[0] < 0 || t.Days[len(t.Days)-1] > 6):
		return "days are from 0 (Sunday) to 6"
	case t.MaxMinutes < 0 || t.MaxPrice < 0:
		return "limits cannot be negative"
	case len(t.Countries) > 50 || slices.ContainsFunc(t.Countries, func(c string) bool { return !countryCode.MatchString(c) }):
		return "countries are two-letter codes, such as DE"
	case len(t.Notes) > 500:
		return "notes are longer than 500 characters"
	}
	return ""
}

const terms = "accept the terms: the company that owns a machine can read the data of jobs that run on it"

// request asks another company to share or accepts its invitation. With "end" it
// withdraws or declines.
func (s *Server) request(w http.ResponseWriter, r *http.Request, u store.User) {
	var req struct {
		Owner   int64 `json:"owner"`
		Terms   bool  `json:"terms"`
		Version int   `json:"terms_version"` // of the owner's terms, as read
		End     bool  `json:"end"`
	}
	if !decode(w, r, &req) {
		return
	}
	var err error
	switch {
	case req.End:
		err = s.Sched.EndPartner(r.Context(), req.Owner, u.Account, false)
		if errors.Is(err, store.ErrNotFound) {
			err = s.Sched.DeclineInvite(r.Context(), req.Owner, u.Account)
		}
	case !req.Terms:
		http.Error(w, terms, http.StatusBadRequest)
		return
	case req.Owner == *u.ID:
		http.Error(w, "that is your own company", http.StatusBadRequest)
		return
	default:
		err = s.Sched.RequestPartner(r.Context(), req.Owner, u.Account, signer(u), req.Version)
	}
	if errors.Is(err, store.ErrTermsChanged) {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	if !req.End {
		// Someone invited has nothing to wait for: a notice tells the provider.
		if joined, err := s.Sched.Partnered(r.Context(), req.Owner, u.Account); err != nil {
			log.Print("email: ", err)
		} else if joined {
			return
		} else if owner, err := s.Sched.AccountName(r.Context(), req.Owner); err != nil {
			log.Print("email: ", err)
		} else {
			s.tellAdmins(r.Context(), owner, message{kind: "partner", subject: store.CompanyLabel(u.Account) + " asks to use your machines",
				text:   "They would like to run their jobs on the machines you offer. Nothing runs until you accept.\n" + fact("Company", store.CompanyLabel(u.Account)) + fact("Status", "Waiting for your answer"),
				button: "Review request", page: "partners"})
		}
	}
}

// answer accepts a request, declines or ends it, or pauses a partner. The owner is always the caller.
func (s *Server) answer(w http.ResponseWriter, r *http.Request, u store.User) {
	var req struct {
		Company string `json:"company"`
		Accept  bool   `json:"accept"`
		Terms   bool   `json:"terms"`
		Paused  *bool  `json:"paused"`    // sent alone: pause a partner, or go on
		Stop    bool   `json:"stop_jobs"` // when pausing or ending: also its running jobs, after the notice
	}
	if !decode(w, r, &req) {
		return
	}
	if req.Paused != nil {
		if req.Accept {
			http.Error(w, "accept a company first, then pause it", http.StatusBadRequest)
		} else if err := s.Sched.PausePartner(r.Context(), *u.ID, req.Company, *req.Paused, req.Stop); err != nil {
			fail(w, err)
		}
		return
	}
	var err error
	switch {
	case !req.Accept:
		err = s.Sched.EndPartner(r.Context(), *u.ID, req.Company, req.Stop)
	case !req.Terms:
		http.Error(w, terms, http.StatusBadRequest)
		return
	default:
		err = s.Sched.AcceptPartner(r.Context(), *u.ID, req.Company, signer(u))
	}
	if err != nil {
		fail(w, err)
		return
	}
	if req.Accept {
		s.tellAdmins(r.Context(), req.Company, message{kind: "partner", subject: store.CompanyLabel(u.Account) + " accepted your request",
			text:   "You can now run jobs on their machines.\n" + fact("Company", store.CompanyLabel(u.Account)) + fact("Status", "Accepted"),
			button: "See their machines", page: "market/machines"})
	} else {
		s.tellAdmins(r.Context(), req.Company, message{kind: "partner", subject: "No partnership with " + store.CompanyLabel(u.Account),
			text:   "They declined your request or ended the partnership. New jobs no longer run on their machines.\n" + fact("Company", store.CompanyLabel(u.Account)) + fact("Status", "Declined"),
			button: "Find other companies", page: "market"})
	}
}

// tellAdmins emails the admins of a company who want this kind, if email is set up.
func (s *Server) tellAdmins(ctx context.Context, company string, m message) {
	if s.Mail == nil || s.Directory == nil {
		return
	}
	members, err := s.Directory.Members(ctx, company)
	if err != nil {
		log.Print("email: ", err)
		return
	}
	muted, err := s.Sched.Muted(ctx, company, m.kind)
	if err != nil {
		log.Print("email: ", err) // better one email too many
	}
	m.why = "you are an admin of " + store.CompanyLabel(company) + "."
	if m.kind != "" {
		m.why += " Choose which emails you get under Settings, Notifications."
	}
	for _, person := range members {
		if person.Admin && person.Enabled && !slices.Contains(muted, person.Username) {
			s.tell(ctx, person.Email, m)
		}
	}
}

func (s *Server) approve(w http.ResponseWriter, r *http.Request, u store.User) {
	if !u.Admin() {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	var req struct {
		ID       int64 `json:"id"`
		Approved bool  `json:"approved"`
	}
	if !decode(w, r, &req) {
		return
	}
	if err := s.Sched.Approve(r.Context(), req.ID, req.Approved); err != nil {
		fail(w, err)
	}
}
