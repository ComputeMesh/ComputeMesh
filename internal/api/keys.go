package api

import (
	"errors"
	"net/http"
	"regexp"
	"strings"

	"computemesh/internal/store"
)

// What each role of access key may call. Each includes the one before it. Admin
// does all its company can, team and keys included; the operator's routes check
// for the operator themselves. The other roles reach only two storage folders.
var keyRoles = func() map[string]*regexp.Regexp {
	const (
		read   = `GET /v1/(me|jobs|jobs/\d+|jobs/\d+/(logs|evidence)|address|batches/\d+/result|capacity|nodes|job-types)`
		money  = `GET /v1/(billing|market|notices|bookings|watches|trials)`
		deploy = `POST /v1/(jobs|jobs/\d+/(cancel|key|allow|finish)|batches/\d+/cancel|endpoints/\d+/[A-Za-z0-9/_.-]*)|GET /v1/storage/files|POST /v1/(watches|trials)|DELETE /v1/watches/\d+`
		reach  = `GET /v1/jobs/\d+/(kubeconfig|connect)` // use a rented cluster
		manage = `POST /v1/nodes/\d+/(price|access|reclaim|pods|check|test|maintenance|booking|trials)|POST /v1/groups(/check)?|POST /v1/bookings(/\d+/(accept|decline|end))?`
		admin  = `(GET|POST|DELETE) /v1/.+`
	)
	any := func(rules ...string) *regexp.Regexp {
		return regexp.MustCompile("^(" + strings.Join(rules, "|") + ")$")
	}
	return map[string]*regexp.Regexp{
		"viewer":  any(read, money),
		"jobs":    any(read, money, deploy, reach),
		"manager": any(read, money, deploy, reach, manage),
		"admin":   any(read, money, deploy, reach, manage, admin),
	}
}()

// What an access key may read from the account's storage, and where the results
// of its jobs go. Files elsewhere in the bucket stay out of an assistant's reach.
const (
	keyInputs  = "assistant/"
	keyResults = "computemesh-results/"
)

// inFolder also refuses "..", which a proxy could resolve to another folder.
func inFolder(object, folder string) bool {
	return object == "" || strings.HasPrefix(object, folder) && !strings.Contains(object, "..")
}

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
		Days int    `json:"days"` // 0: until revoked
	}
	if !decode(w, r, &req) {
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || len(name) > 60 {
		http.Error(w, "give the key a name of at most 60 characters", http.StatusBadRequest)
		return
	}
	if req.Days < 0 || req.Days > 3650 {
		http.Error(w, "a key can last up to 3650 days, or 0 for no end", http.StatusBadRequest)
		return
	}
	if req.Role == "" {
		req.Role = "jobs"
	}
	if keyRoles[req.Role] == nil || (req.Role == "jobs" && !u.Consumer) {
		http.Error(w, "your account cannot create a key with that role", http.StatusBadRequest)
		return
	}
	if req.Role == "admin" && (!u.Company || !u.CompanyAdmin) {
		http.Error(w, "only a company admin can create an admin key", http.StatusForbidden)
		return
	}
	key := "cm_" + Token()
	err := s.Sched.CreateAccessKey(r.Context(), u, name, req.Role, Hash(key), req.Days)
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
		return
	}
	// Connections opened with a key are held in the account's name.
	s.apps.drop(account(u.ID), u.Account)
}
