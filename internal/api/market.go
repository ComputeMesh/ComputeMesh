package api

import (
	"context"
	"log"
	"net/http"
	"strings"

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
	if len(about) > 300 {
		http.Error(w, "description is longer than 300 characters", http.StatusBadRequest)
		return
	}
	if err := s.Sched.SetListing(r.Context(), *u.ID, about, req.Listed); err != nil {
		fail(w, err)
	}
}

const terms = "accept the terms: the company that owns a machine can read the data of jobs that run on it"

// request asks another company to share, or withdraws with "end".
func (s *Server) request(w http.ResponseWriter, r *http.Request, u store.User) {
	var req struct {
		Owner int64 `json:"owner"`
		Terms bool  `json:"terms"`
		End   bool  `json:"end"`
	}
	if !decode(w, r, &req) {
		return
	}
	var err error
	switch {
	case req.End:
		err = s.Sched.EndPartner(r.Context(), req.Owner, u.Account)
	case !req.Terms:
		http.Error(w, terms, http.StatusBadRequest)
		return
	case req.Owner == *u.ID:
		http.Error(w, "that is your own company", http.StatusBadRequest)
		return
	default:
		err = s.Sched.RequestPartner(r.Context(), req.Owner, u.Account)
	}
	if err != nil {
		fail(w, err)
		return
	}
	if !req.End {
		if owner, err := s.Sched.AccountName(r.Context(), req.Owner); err != nil {
			log.Print("email: ", err)
		} else {
			s.tellAdmins(r.Context(), owner, u.Account+" asks to use your machines",
				"The company "+u.Account+" sent a partnership request. Accept or decline it on the Hardware page.")
		}
	}
}

// answer accepts a request, or declines or ends it. The owner is always the caller.
func (s *Server) answer(w http.ResponseWriter, r *http.Request, u store.User) {
	var req struct {
		Company string `json:"company"`
		Accept  bool   `json:"accept"`
		Terms   bool   `json:"terms"`
	}
	if !decode(w, r, &req) {
		return
	}
	var err error
	switch {
	case !req.Accept:
		err = s.Sched.EndPartner(r.Context(), *u.ID, req.Company)
	case !req.Terms:
		http.Error(w, terms, http.StatusBadRequest)
		return
	default:
		err = s.Sched.AcceptPartner(r.Context(), *u.ID, req.Company)
	}
	if err != nil {
		fail(w, err)
		return
	}
	if req.Accept {
		s.tellAdmins(r.Context(), req.Company, u.Account+" accepted your request",
			"You can now run jobs on the machines of "+u.Account+".")
	} else {
		s.tellAdmins(r.Context(), req.Company, "No partnership with "+u.Account,
			u.Account+" declined your request or ended the partnership.")
	}
}

// tellAdmins emails the admins of a company, if email is set up.
func (s *Server) tellAdmins(ctx context.Context, company, subject, text string) {
	if s.Mail == nil || s.Directory == nil {
		return
	}
	members, err := s.Directory.Members(ctx, company)
	if err != nil {
		log.Print("email: ", err)
		return
	}
	for _, m := range members {
		if m.Admin && m.Enabled {
			s.tell(ctx, m.Email, subject, text)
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
