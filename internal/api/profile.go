package api

import (
	"errors"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"computemesh/internal/store"
)

// profile is a company suggesting a change to what others see about it. The
// operator accepts it first.
func (s *Server) profile(w http.ResponseWriter, r *http.Request, u store.User) {
	var p store.Profile
	if !decode(w, r, &p) {
		return
	}
	if msg := checkProfile(&p); msg != "" {
		http.Error(w, msg, http.StatusBadRequest)
		return
	}
	profileFail(w, s.Sched.SuggestProfile(r.Context(), *u.ID, store.ProfileChange{Profile: p}))
}

func profileFail(w http.ResponseWriter, err error) {
	if errors.Is(err, store.ErrNameTaken) || errors.Is(err, store.ErrStale) {
		http.Error(w, err.Error(), http.StatusConflict)
	} else if err != nil {
		fail(w, err)
	}
}

type profileAnswer struct {
	Hash   string `json:"hash"` // of the change that was read
	Accept bool   `json:"accept"`
	Note   string `json:"note"`
}

// answerProfile is the company's answer to a change the operator suggested.
func (s *Server) answerProfile(w http.ResponseWriter, r *http.Request, u store.User) {
	var req profileAnswer
	if decode(w, r, &req) {
		profileFail(w, s.Sched.AnswerProfile(r.Context(), *u.ID, false, req.Hash, req.Accept, ""))
	}
}

// suggestProfile is the operator correcting a company's profile. The company
// accepts it first.
func (s *Server) suggestProfile(w http.ResponseWriter, r *http.Request, u store.User) {
	var req struct {
		store.Profile
		Note string `json:"note"`
	}
	if !u.Admin() {
		http.Error(w, "operator only", http.StatusForbidden)
		return
	}
	if !decode(w, r, &req) {
		return
	}
	note, ok := line(req.Note, 300)
	msg := checkProfile(&req.Profile)
	if !ok {
		msg = "the note is one line of at most 300 characters"
	}
	if msg != "" {
		http.Error(w, msg, http.StatusBadRequest)
		return
	}
	profileFail(w, s.Sched.SuggestProfile(r.Context(), pathID(r), store.ProfileChange{Profile: req.Profile, Operator: true, Note: note}))
}

// answerCompany is the operator's answer to a change a company suggested.
func (s *Server) answerCompany(w http.ResponseWriter, r *http.Request, u store.User) {
	if !u.Admin() {
		http.Error(w, "operator only", http.StatusForbidden)
		return
	}
	var req profileAnswer
	if !decode(w, r, &req) {
		return
	}
	note, ok := line(req.Note, 300)
	if !ok {
		http.Error(w, "the note is one line of at most 300 characters", http.StatusBadRequest)
		return
	}
	profileFail(w, s.Sched.AnswerProfile(r.Context(), pathID(r), true, req.Hash, req.Accept, note))
}

// checkProfile tidies a profile and says what is wrong with it. Others click the
// website, so only a plain https address is taken.
func checkProfile(p *store.Profile) string {
	for _, f := range []*string{&p.Name, &p.LegalName, &p.Website, &p.Location, &p.Contact} {
		v, ok := line(*f, 200)
		if !ok {
			return "each field is one line"
		}
		*f = v
	}
	p.About, p.Country = strings.TrimSpace(p.About), strings.ToUpper(strings.TrimSpace(p.Country))
	if utf8.RuneCountInString(p.Name) > 60 || p.Name != "" && !strings.ContainsFunc(p.Name, unicode.IsLetter) {
		return "the company name has letters and at most 60 characters"
	}
	if p.Country != "" && !countryCode.MatchString(p.Country) {
		return "the country is a two-letter code, such as DE"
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
