package api

import (
	"net/http"
	"net/netip"
	"slices"
	"sync"
	"time"

	"computemesh/internal/firewall"
	"computemesh/internal/store"
)

// turnedAway is an address a job's machine did not let in.
type turnedAway struct {
	IP string    `json:"ip"`
	At time.Time `json:"at"`
}

// doorbell remembers the addresses turned away lately, so a job's owner can allow
// their own with one click. They are kept in memory only, and not for long.
type doorbell struct {
	mu   sync.Mutex
	jobs map[int64][]turnedAway // newest last
}

const (
	rungFor  = 15 * time.Minute
	rungEach = 10    // addresses for each job
	rungJobs = 1_000 // jobs
)

func (d *doorbell) ring(job int64, ips []string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.jobs == nil {
		d.jobs = map[int64][]turnedAway{}
	}
	now := time.Now()
	for id, list := range d.jobs {
		if now.Sub(list[len(list)-1].At) > rungFor {
			delete(d.jobs, id)
		}
	}
	if _, known := d.jobs[job]; !known && len(d.jobs) >= rungJobs {
		return
	}
	for _, text := range ips[:min(len(ips), 20)] {
		ip, err := netip.ParseAddr(text)
		if err != nil {
			continue
		}
		s := ip.Unmap().WithZone("").String()
		list := slices.DeleteFunc(d.jobs[job], func(t turnedAway) bool { return t.IP == s })
		list = append(list, turnedAway{s, now})
		d.jobs[job] = list[max(0, len(list)-rungEach):]
	}
}

// rung is who was turned away lately and still would be, newest first.
func (d *doorbell) rung(job int64, allowed []string) []turnedAway {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := []turnedAway{}
	for _, t := range slices.Backward(d.jobs[job]) {
		if time.Since(t.At) < rungFor && len(allowed) > 0 && !firewall.Allows(allowed, t.IP) {
			out = append(out, t)
		}
	}
	return out
}

// allow changes who may connect to a job over SSH and the web, also while it runs.
func (s *Server) allow(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IPs *[]string `json:"allow_ips"` // empty: anyone
	}
	if !decode(w, r, &req) {
		return
	}
	if req.IPs == nil { // a mistyped request must not open the job to everyone
		http.Error(w, "send allow_ips: a list of addresses, or an empty list for anyone", http.StatusBadRequest)
		return
	}
	ips, err := firewall.Clean(*req.IPs)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := s.Sched.SetAllow(r.Context(), pathID(r), ips); err != nil {
		fail(w, err)
		return
	}
	reply(w, map[string]any{"allow_ips": ips})
}

// address tells callers the address this server sees them at.
func (s *Server) address(w http.ResponseWriter, r *http.Request, _ store.User) {
	ip, err := netip.ParseAddr(s.caller(r))
	if err != nil {
		http.Error(w, "your address is not known", http.StatusNotFound)
		return
	}
	reply(w, map[string]string{"ip": ip.Unmap().WithZone("").String()})
}

// finish ends a running pod early. Its machine saves its volume first.
func (s *Server) finish(w http.ResponseWriter, r *http.Request) {
	if err := s.Sched.Finish(r.Context(), pathID(r)); err != nil {
		fail(w, err)
	}
}
