package api

import (
	"crypto/rand"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"computemesh/internal/store"
)

// A company can have this many invitations sent in a day, and one address gets
// at most this many in a day, whoever sends them.
const (
	invitesPerCompany = 20
	invitesPerAddress = 3
)

func (s *Server) inviteFail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrInvited), errors.Is(err, store.ErrNoOffer), errors.Is(err, store.ErrInvitesFull), errors.Is(err, store.ErrListFull):
		http.Error(w, err.Error(), http.StatusConflict)
	default:
		fail(w, err)
	}
}

func (s *Server) companyInvites(w http.ResponseWriter, r *http.Request, u store.User) {
	list, err := s.Sched.CompanyInvites(r.Context(), *u.ID)
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, map[string]any{"mail": s.canMail(), "invitations": list})
}

func (s *Server) canMail() bool { return s.Mail != nil && s.PublicURL != "" }

// inviteCompany invites a company by its short name, or a contact at a company
// that is not here yet. "end" takes a short name back.
func (s *Server) inviteCompany(w http.ResponseWriter, r *http.Request, u store.User) {
	var req struct {
		store.CompanyInvite
		Expected bool `json:"expected"` // the contact knows about it
		End      bool `json:"end"`
	}
	if !decode(w, r, &req) {
		return
	}
	i := req.CompanyInvite
	i.Company = strings.TrimSpace(i.Company)
	if req.Email == "" {
		name := strings.ToLower(i.Company)
		if !companyName.MatchString(name) {
			http.Error(w, "give the company's short name", http.StatusBadRequest)
			return
		}
		var err error
		if req.End {
			err = s.Sched.Uninvite(r.Context(), *u.ID, name)
		} else if name == strings.ToLower(u.Account) {
			http.Error(w, "that is your own company", http.StatusBadRequest)
			return
		} else {
			err = s.Sched.InviteKnown(r.Context(), *u.ID, name)
		}
		if err != nil {
			s.inviteFail(w, err)
		}
		return
	}
	i.First, i.Last, i.Email, i.By = strings.TrimSpace(i.First), strings.TrimSpace(i.Last), strings.ToLower(strings.TrimSpace(i.Email)), u.Name
	if !person(i.First, i.Last, i.Email) || i.Company == "" || len(i.Company) > 100 || strings.ContainsAny(i.Company, "<>\r\n") {
		http.Error(w, "give the company's name, and your contact's first name, last name and email address", http.StatusBadRequest)
		return
	}
	if !req.Expected {
		http.Error(w, "confirm that this person expects your invitation", http.StatusBadRequest)
		return
	}
	if !s.mayInvite(w, u, i.Email) {
		return
	}
	token := rand.Text()
	until, err := s.Sched.InviteNew(r.Context(), *u.ID, i, Hash(token))
	if err != nil {
		s.invites.giveBack(inviter(u))
		s.invites.giveBack("to " + i.Email)
		s.inviteFail(w, err)
		return
	}
	i.Expires = until
	s.sendInvite(w, r, u, i, token)
}

func inviter(u store.User) string { return "by " + strconv.FormatInt(*u.ID, 10) }

// mayInvite keeps a leaked key, or an assistant that was misled, from having
// strangers emailed, and one company from sending without end.
func (s *Server) mayInvite(w http.ResponseWriter, u store.User, email string) bool {
	if u.KeyRole != "" {
		http.Error(w, "sign in to invite a new company: an access key cannot", http.StatusForbidden)
		return false
	}
	now := time.Now()
	if !s.invites.within(inviter(u), now, invitesPerCompany, 24*time.Hour) ||
		!s.invites.within("to "+email, now, invitesPerAddress, 24*time.Hour) {
		http.Error(w, "too many invitations: try again tomorrow", http.StatusTooManyRequests)
		return false
	}
	return true
}

// sendInvite emails the link and also gives it to the provider, who can pass it
// on. What the provider typed is not in the email, so it cannot carry a message.
func (s *Server) sendInvite(w http.ResponseWriter, r *http.Request, u store.User, i store.CompanyInvite, token string) {
	from := store.CompanyLabel(u.Account)
	if s.canMail() {
		s.tell(r.Context(), i.Email, message{subject: from + " invites your company to ComputeMesh",
			text: "On ComputeMesh, companies run jobs on each other's machines. " + from + " invites your company to use theirs. Nothing starts and nothing is paid until you decide.\n" +
				fact("Invited by", from) + fact("Valid until", i.Expires.UTC().Format("2 January 2006")) +
				"\n\nIf you do not want this, choose Decline on the page, or ignore this email. Your name and address are then deleted.",
			button: "See the invitation", page: "join/" + token, why: from + " entered this address to invite you."})
	}
	reply(w, map[string]any{"email": i.Email, "sent": s.canMail(), "token": token, "expires_at": i.Expires})
}

func (s *Server) resendCompanyInvite(w http.ResponseWriter, r *http.Request, u store.User) {
	list, err := s.Sched.CompanyInvites(r.Context(), *u.ID)
	if err != nil {
		fail(w, err)
		return
	}
	for _, i := range list {
		if i.ID != pathID(r) || i.Registered {
			continue
		}
		if !s.mayInvite(w, u, i.Email) {
			return
		}
		token := rand.Text()
		if i, err = s.Sched.RenewInvite(r.Context(), *u.ID, i.ID, Hash(token)); err != nil {
			s.inviteFail(w, err)
			return
		}
		s.sendInvite(w, r, u, i, token)
		return
	}
	fail(w, store.ErrNotFound)
}

func (s *Server) withdrawInvite(w http.ResponseWriter, r *http.Request, u store.User) {
	if err := s.Sched.WithdrawInvite(r.Context(), *u.ID, pathID(r)); err != nil {
		fail(w, err)
	}
}

const inviteOver = "this invitation is over or was taken back: ask the company that invited you for a new one"

// invitation needs no sign-in: whoever has the link may read what it says and
// decline. The secret comes in the body, so it is in no address and no log.
func (s *Server) invitation(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token   string `json:"token"`
		Decline bool   `json:"decline"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.Decline {
		if err := s.Sched.DeclineCompanyInvite(r.Context(), Hash(req.Token)); errors.Is(err, store.ErrNotFound) {
			http.Error(w, inviteOver, http.StatusNotFound)
		} else if err != nil {
			fail(w, err)
		}
		return
	}
	i, provider, err := s.Sched.InviteByToken(r.Context(), Hash(req.Token))
	if errors.Is(err, store.ErrNotFound) {
		http.Error(w, inviteOver, http.StatusNotFound)
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, map[string]any{"from": store.CompanyLabel(provider), "company": i.Company, "first_name": i.First, "last_name": i.Last,
		"email": i.Email, "expires_at": i.Expires, "registered": i.Registered})
}
