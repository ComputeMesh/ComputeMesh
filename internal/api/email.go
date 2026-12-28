package api

import (
	"context"
	"log"
	"net/http"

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

// tell queues one message. It never fails the request that caused it.
func (s *Server) tell(ctx context.Context, address, subject, text string) {
	if s.Mail == nil || address == "" {
		return
	}
	if s.PublicURL != "" {
		text += "\n\nSign in: " + s.PublicURL
	}
	if err := s.Sched.QueueEmail(context.WithoutCancel(ctx), address, subject, text); err != nil {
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
