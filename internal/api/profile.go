package api

import (
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"unicode/utf8"

	"computemesh/internal/store"
)

// profile saves what a company tells others about itself.
func (s *Server) profile(w http.ResponseWriter, r *http.Request, u store.User) {
	var p store.Profile
	if !decode(w, r, &p) {
		return
	}
	if msg := checkProfile(&p); msg != "" {
		http.Error(w, msg, http.StatusBadRequest)
		return
	}
	if err := s.Sched.SetProfile(r.Context(), *u.ID, p); err != nil {
		fail(w, err)
	}
}

// checkProfile tidies a profile and says what is wrong with it. Others click the
// website, so only a plain https address is taken.
func checkProfile(p *store.Profile) string {
	for _, f := range []*string{&p.LegalName, &p.Website, &p.Location, &p.Contact, &p.About} {
		*f = strings.TrimSpace(*f)
	}
	if utf8.RuneCountInString(p.LegalName) > 120 || utf8.RuneCountInString(p.Location) > 120 || utf8.RuneCountInString(p.About) > 300 {
		return "the name and location are at most 120 characters, the description 300"
	}
	if p.Website != "" {
		if !strings.Contains(p.Website, "://") {
			p.Website = "https://" + p.Website
		}
		u, err := url.Parse(p.Website)
		if err != nil || u.Scheme != "https" || u.User != nil || !strings.Contains(u.Hostname(), ".") || len(p.Website) > 200 {
			return "the website is an https address, such as https://example.com"
		}
		p.Website = u.String()
	}
	if p.Contact != "" {
		a, err := mail.ParseAddress(p.Contact)
		if err != nil || a.Address != p.Contact || len(p.Contact) > 120 || strings.ContainsAny(p.Contact, "?&#%") {
			return "the contact is one email address, such as contact@example.com"
		}
	}
	return ""
}
