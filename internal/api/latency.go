package api

import (
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"computemesh/internal/store"
)

// Only public names, on the HTTPS port: machines of other companies connect to
// these, so they must not be a way into anyone's private network. The agent
// refuses private addresses too.
var publicName = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)

func privateName(host string) bool {
	for _, end := range []string{".local", ".internal", ".localhost", ".lan", ".home", ".corp"} {
		if strings.HasSuffix(host, end) {
			return true
		}
	}
	return false
}

// syncStorage makes the connected storage one of the places to measure.
func (s *Server) syncStorage(r *http.Request, account *int64) error {
	c, err := s.Sched.StorageOf(r.Context(), account)
	if errors.Is(err, store.ErrNotFound) {
		return s.Sched.StorageTarget(r.Context(), account, "")
	}
	if err != nil {
		return err
	}
	host := "s3." + c.Region + ".amazonaws.com"
	if c.Endpoint != "" {
		u, err := url.Parse(c.Endpoint)
		if err != nil || (u.Port() != "" && u.Port() != "443") {
			return s.Sched.StorageTarget(r.Context(), account, "")
		}
		host = strings.ToLower(u.Hostname())
	}
	if !publicName.MatchString(host) || privateName(host) {
		host = ""
	}
	return s.Sched.StorageTarget(r.Context(), account, host)
}

func (s *Server) latencies(w http.ResponseWriter, r *http.Request, u store.User) {
	if err := s.syncStorage(r, u.ID); err != nil {
		fail(w, err)
		return
	}
	targets, err := s.Sched.Targets(r.Context(), u.ID)
	if err != nil {
		fail(w, err)
		return
	}
	results, err := s.Sched.Latencies(r.Context(), u.ID)
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, map[string]any{"targets": targets, "results": results})
}

const errTargetRole = "only a company admin can change the places machines measure"

func (s *Server) addTarget(w http.ResponseWriter, r *http.Request, u store.User) {
	if u.Company && !u.CompanyAdmin {
		http.Error(w, errTargetRole, http.StatusForbidden)
		return
	}
	var req struct {
		Name string `json:"name"`
		Host string `json:"host"`
	}
	if !decode(w, r, &req) {
		return
	}
	name, host := strings.TrimSpace(req.Name), strings.ToLower(strings.TrimSpace(req.Host))
	if name == "" || len(name) > 40 || name == "My storage" {
		http.Error(w, "give the place a name of at most 40 characters", http.StatusBadRequest)
		return
	}
	if !publicName.MatchString(host) || privateName(host) {
		http.Error(w, "enter a public host name such as api.example.com, without https:// or a port", http.StatusBadRequest)
		return
	}
	if err := s.Sched.AddTarget(r.Context(), u.ID, name, host); errors.Is(err, store.ErrTargets) {
		http.Error(w, err.Error(), http.StatusBadRequest)
	} else if err != nil {
		fail(w, err)
	}
}

func (s *Server) removeTarget(w http.ResponseWriter, r *http.Request, u store.User) {
	if u.Company && !u.CompanyAdmin {
		http.Error(w, errTargetRole, http.StatusForbidden)
		return
	}
	if err := s.Sched.RemoveTarget(r.Context(), u.ID, pathID(r)); err != nil {
		fail(w, err)
	}
}

func (s *Server) jobLatency(w http.ResponseWriter, r *http.Request, u store.User) {
	if err := s.Sched.Owns(r.Context(), u, pathID(r)); err != nil {
		fail(w, err)
		return
	}
	target, _ := strconv.ParseInt(r.URL.Query().Get("target"), 10, 64)
	list, err := s.Sched.JobLatency(r.Context(), u.ID, pathID(r), target)
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, list)
}
