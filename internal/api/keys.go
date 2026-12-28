package api

import (
	"errors"
	"net/http"
	"regexp"
	"strings"

	"computemesh/internal/store"
)

// What each role of access key may call. No role manages partners, adds or
// removes machines, touches credit or handles keys.
var keyRoles = func() map[string]*regexp.Regexp {
	const (
		read   = `GET /v1/(me|jobs|jobs/\d+|jobs/\d+/logs|batches/\d+/result|capacity|nodes|job-types)`
		money  = `GET /v1/(billing|market)`
		deploy = `POST /v1/(jobs|jobs/\d+/cancel|endpoints/\d+/[A-Za-z0-9/_.-]*)`
		reach  = `GET /v1/jobs/\d+/(kubeconfig|connect)` // use a rented cluster
		manage = `POST /v1/nodes/\d+/(price|access)`
	)
	any := func(rules ...string) *regexp.Regexp {
		return regexp.MustCompile("^(" + strings.Join(rules, "|") + ")$")
	}
	return map[string]*regexp.Regexp{
		"viewer":  any(read, money),
		"jobs":    any(read, deploy, reach),
		"manager": any(read, money, deploy, reach, manage),
	}
}()

func (s *Server) listKeys(w http.ResponseWriter, r *http.Request, u store.User) {
	keys, err := s.Sched.AccessKeys(r.Context(), u)
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, keys)
}

func (s *Server) createKey(w http.ResponseWriter, r *http.Request, u store.User) {
	var req struct {
		Name string `json:"name"`
		Role string `json:"role"`
	}
	if !decode(w, r, &req) {
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || len(name) > 60 {
		http.Error(w, "give the key a name of at most 60 characters", http.StatusBadRequest)
		return
	}
	if req.Role == "" {
		req.Role = "jobs"
	}
	if keyRoles[req.Role] == nil || (req.Role == "jobs" && !u.Consumer) {
		http.Error(w, "your account cannot create a key with that role", http.StatusBadRequest)
		return
	}
	key := "cm_" + Token()
	err := s.Sched.CreateAccessKey(r.Context(), u, name, req.Role, Hash(key))
	if errors.Is(err, store.ErrNotFound) {
		http.Error(w, "only someone who manages your machines can create a manager key", http.StatusForbidden)
		return
	}
	if errors.Is(err, store.ErrTooManyKeys) {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, map[string]string{"key": key})
}

func (s *Server) revokeKey(w http.ResponseWriter, r *http.Request, u store.User) {
	if err := s.Sched.RevokeAccessKey(r.Context(), u, pathID(r)); err != nil {
		fail(w, err)
	}
}
