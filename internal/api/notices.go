package api

import (
	"net/http"

	"computemesh/internal/store"
)

func (s *Server) notices(w http.ResponseWriter, r *http.Request, u store.User) {
	notices, changes, err := s.Sched.Alerts(r.Context(), u)
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, map[string]any{"notices": notices, "prices": changes})
}

func (s *Server) readNotices(w http.ResponseWriter, r *http.Request, u store.User) {
	var req struct {
		ID int64 `json:"id"` // 0: all of them
	}
	if r.ContentLength != 0 && !decode(w, r, &req) {
		return
	}
	if err := s.Sched.ReadAlerts(r.Context(), u, req.ID); err != nil {
		fail(w, err)
	}
}

// acceptPrice is the customer's yes to a raised price.
func (s *Server) acceptPrice(w http.ResponseWriter, r *http.Request, u store.User) {
	var req struct {
		Price int64 `json:"new_price"`
		Spot  int64 `json:"new_spot_price"`
	}
	if !decode(w, r, &req) {
		return
	}
	if err := s.Sched.AcceptPrice(r.Context(), u, pathID(r), req.Price, req.Spot); err != nil {
		fail(w, err)
	}
}
