package api

import (
	"context"
	"log"
	"net/http"
	"strings"

	"computemesh/internal/store"
)

// bookingAsk is an offer as it is sent.
type bookingAsk struct {
	Node    int64  `json:"node_id"`
	Start   string `json:"start"` // a time or a day (UTC); "" is as soon as it is accepted
	Days    int    `json:"days"`
	Price   int64  `json:"price"` // for the whole time and all machines, millionths of a euro
	Count   int    `json:"count"` // so many of the machine's kind, all or none; 0 is one
	Message string `json:"message"`
	// Together: only machines that one job can run on together.
	Together bool `json:"together"`
}

func (a bookingAsk) read(w http.ResponseWriter) (ask store.BookingAsk, ok bool) {
	start, err := store.ParseStart(a.Start)
	if err != nil {
		http.Error(w, "the start is a day, such as 2030-01-31, or a time, such as 2030-01-31T08:00:00Z", http.StatusBadRequest)
		return ask, false
	}
	ask = store.BookingAsk{Starts: start, Days: a.Days, Price: a.Price, Message: strings.TrimSpace(a.Message), Count: a.Count, Together: a.Together}
	if wrong := store.CheckAsk(ask); wrong != "" {
		http.Error(w, wrong, http.StatusBadRequest)
		return ask, false
	}
	return ask, true
}

func (s *Server) bookings(w http.ResponseWriter, r *http.Request, u store.User) {
	list, err := s.Sched.Bookings(r.Context(), u)
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, list)
}

// askBooking is a consumer's one offer for a machine. An offer binds: if the
// other side accepts it, the machine is booked.
func (s *Server) askBooking(w http.ResponseWriter, r *http.Request, u store.User) {
	var req bookingAsk
	if !decode(w, r, &req) {
		return
	}
	ask, ok := req.read(w)
	if !ok {
		return
	}
	asked, err := s.Sched.AskBooking(r.Context(), u, signer(u), req.Node, ask)
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, asked)
}

func (s *Server) acceptBooking(w http.ResponseWriter, r *http.Request, u store.User) {
	var req struct {
		Last int64 `json:"offer_id"`
	}
	if !decode(w, r, &req) {
		return
	}
	if err := s.Sched.AcceptBooking(r.Context(), u, signer(u), pathID(r), req.Last); err != nil {
		fail(w, err)
	}
}

func (s *Server) declineBooking(w http.ResponseWriter, r *http.Request, u store.User) {
	if err := s.Sched.DeclineBooking(r.Context(), u, pathID(r)); err != nil {
		fail(w, err)
	}
}

// endBooking ends an agreed booking early.
func (s *Server) endBooking(w http.ResponseWriter, r *http.Request, u store.User) {
	var req struct {
		Now bool `json:"now"` // without the notice: a provider only
		All bool `json:"all"` // and the machines booked with it
	}
	if !decode(w, r, &req) {
		return
	}
	if err := s.Sched.EndBooking(r.Context(), u, pathID(r), req.Now, req.All); err != nil {
		fail(w, err)
	}
}

// setBooking is a provider's choice for one machine.
func (s *Server) setBooking(w http.ResponseWriter, r *http.Request, u store.User) {
	var req struct {
		Bookable bool `json:"bookable"`
		store.BookTerms
		Same bool `json:"same_type"` // for all your machines of this kind
	}
	if !decode(w, r, &req) {
		return
	}
	if wrong := store.CheckTerms(req.BookTerms); wrong != "" {
		http.Error(w, wrong, http.StatusBadRequest)
		return
	}
	if err := s.Sched.SetBooking(r.Context(), u, pathID(r), req.Bookable, req.BookTerms, req.Same); err != nil {
		fail(w, err)
	}
}

// mayBreak stops an owner from ending a booking by accident when they take back
// or remove a machine. With yes, it ends the bookings that are in the way.
func (s *Server) mayBreak(w http.ResponseWriter, r *http.Request, u store.User, later, yes bool) bool {
	booked, err := s.Sched.Booked(r.Context(), pathID(r), later)
	if err == nil && booked {
		if !yes {
			err = store.ErrBreaks
		} else {
			err = s.Sched.BreakBookings(r.Context(), u, pathID(r), later)
		}
	}
	if err != nil {
		fail(w, err)
	}
	return err == nil
}

// noticePage is where a notice of this kind is dealt with.
var noticePage = map[string][2]string{
	"booking":     {"Open bookings", "market/bookings"},
	"maintenance": {"Open marketplace", "market"},
	"free":        {"Open marketplace", "market"},
	"credit":      {"Open billing", "billing"},
	"certificate": {"Open marketplace", "market/offer"},
	"invite":      {"See the invitation", "partners"},
	"partner":     {"Open partners", "partners"},
	"profile":     {"Open company profile", "market/offer"},
	"check":       {"Open hardware", "hardware"},
	"join":        {"Look at the machine", "hardware"},
}

// mailNotices emails what needs a company's attention to its admins, and posts it
// to their chat.
func (s *Server) mailNotices(ctx context.Context) error {
	list, err := s.Sched.NoticeMails(ctx)
	for _, m := range list {
		if m.Company == "" {
			continue
		}
		page := noticePage[m.Kind]
		kind := m.Kind
		if group := mailKind[kind]; group != "" {
			kind = group
		}
		s.tellAdmins(ctx, m.Company, message{kind: kind, subject: m.Title, text: m.Text, button: page[0], page: page[1]})
		sealed, werr := s.Sched.Webhook(ctx, &m.Account)
		if werr != nil {
			continue
		}
		address, werr := s.open(sealed)
		if werr == nil {
			werr = s.post(ctx, address, "ComputeMesh: "+m.Text)
		}
		if werr != nil {
			log.Print("notify: ", werr)
		}
	}
	return err
}
