package api

import (
	"context"
	"log"
	"net/http"
	"slices"
	"strings"

	"computemesh/internal/mail"
	"computemesh/internal/store"
)

// The kinds of email a person can choose. The first are about the account's jobs
// and machines, and off at first. The others go to a company's admins, and are on.
var (
	mailKinds  = []string{"job_done", "job_failed", "offline", "online"}
	adminKinds = []string{"partner", "booking", "credit", "maintenance", "machine", "free", "profile"}
)

// mailKind is the choice that a kind of notice belongs to.
var mailKind = map[string]string{"invite": "partner", "check": "machine", "join": "machine", "certificate": "profile"}

// email lets a person choose which emails they get. Only the address they
// signed in with is ever used, so nobody can point ComputeMesh's mail at someone else.
func (s *Server) email(w http.ResponseWriter, r *http.Request, u store.User) {
	can := s.Mail != nil && u.Email != "" && u.KeyRole == ""
	admin := can && u.Company && u.CompanyAdmin && s.Directory != nil
	choices := slices.Clone(mailKinds)
	if admin {
		choices = append(choices, adminKinds...)
	}
	kinds, muted, err := s.Sched.Subscribed(r.Context(), u.ID, u.Name)
	if err != nil {
		fail(w, err)
		return
	}
	if r.Method == http.MethodGet {
		on := slices.Clone(kinds)
		for _, k := range choices[len(mailKinds):] {
			if !slices.Contains(muted, k) {
				on = append(on, k)
			}
		}
		reply(w, map[string]any{"available": can, "choices": choices, "on": append([]string{}, on...), "email": u.Email})
		return
	}
	var req struct {
		On *[]string `json:"on"` // everything that is switched on
	}
	if !decode(w, r, &req) {
		return
	}
	if req.On == nil || len(*req.On) > len(choices) || slices.ContainsFunc(*req.On, func(k string) bool { return !slices.Contains(choices, k) }) {
		http.Error(w, "choose from the kinds of email listed for you", http.StatusBadRequest)
		return
	}
	if len(*req.On) > 0 && !can {
		http.Error(w, "email is not available for this sign-in", http.StatusBadRequest)
		return
	}
	kinds = nil
	for _, k := range mailKinds {
		if slices.Contains(*req.On, k) {
			kinds = append(kinds, k)
		}
	}
	// Who is no admin keeps what they chose as one.
	if admin {
		muted = nil
		for _, k := range adminKinds {
			if !slices.Contains(*req.On, k) {
				muted = append(muted, k)
			}
		}
	}
	if err := s.Sched.Subscribe(r.Context(), u.ID, u.Name, u.Email, kinds, muted); err != nil {
		fail(w, err)
	}
}

// message is an email. A paragraph made of "Name: value" lines is shown as a
// table; the button opens a page of the web interface.
type message struct {
	subject, text string
	button, page  string // for example "View job", "jobs/12"
	why           string // completes "You receive this email because"
	kind          string // what an admin can switch off; "": always sent
}

// fact is one line of a table. What users wrote stays on its line, so it can
// never become a button.
func fact(name, value string) string {
	if value = strings.Join(strings.Fields(value), " "); value == "" {
		return ""
	}
	return "\n" + name + ": " + value
}

// tell queues one message. It never fails the request that caused it.
func (s *Server) tell(ctx context.Context, address string, m message) {
	if s.Mail == nil || address == "" {
		return
	}
	text := m.text
	if s.PublicURL != "" && m.button != "" {
		text += "\n\n" + m.button + ": " + s.PublicURL + "/#/" + m.page
	}
	text += "\n\n" + mail.Footer + " " + m.why
	if err := s.Sched.QueueEmail(context.WithoutCancel(ctx), address, m.subject, text); err != nil {
		log.Print("email: ", err)
	}
}

// SendEmails delivers what is queued. A failed message is tried again later.
func (s *Server) SendEmails(ctx context.Context) error {
	if s.Mail == nil {
		return nil
	}
	list, err := s.Sched.DueEmails(ctx)
	for _, m := range list {
		if serr := s.Mail.Send(ctx, m.Address, m.Subject, m.Body); serr != nil {
			log.Print("email: ", serr)
		} else if serr = s.Sched.EmailSent(ctx, m.ID); serr != nil {
			log.Print("email: ", serr)
		}
	}
	return err
}
