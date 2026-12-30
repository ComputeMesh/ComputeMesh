package api

import (
	"context"
	"log"
	"net/http"
	"strings"

	"computemesh/internal/mail"
	"computemesh/internal/store"
)

// email lets a person choose to be emailed about their account's jobs and
// machines. Only the address they signed in with is ever used, so nobody can
// point ComputeMesh's mail at someone else.
func (s *Server) email(w http.ResponseWriter, r *http.Request, u store.User) {
	can := s.Mail != nil && u.Email != "" && u.KeyRole == ""
	if r.Method == http.MethodGet {
		on, err := s.Sched.Subscribed(r.Context(), u.ID, u.Name)
		if err != nil {
			fail(w, err)
			return
		}
		reply(w, map[string]any{"available": can, "on": on, "email": u.Email})
		return
	}
	var req struct {
		On bool `json:"on"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.On && !can {
		http.Error(w, "email is not available for this sign-in", http.StatusBadRequest)
		return
	}
	if err := s.Sched.Subscribe(r.Context(), u.ID, u.Name, u.Email, req.On); err != nil {
		fail(w, err)
	}
}

// message is an email. A paragraph made of "Name: value" lines is shown as a
// table; the button opens a page of the web interface.
type message struct {
	subject, text string
	button, page  string // for example "View job", "jobs/12"
	why           string // completes "You receive this email because"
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
