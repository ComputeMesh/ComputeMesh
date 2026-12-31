package api

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"net/mail"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"computemesh/internal/keycloak"
	"computemesh/internal/store"
)

// Directory holds companies and their people. Keycloak is the real one.
type Directory interface {
	Companies(ctx context.Context) ([]string, error)
	CreateCompany(ctx context.Context, name string) error
	Members(ctx context.Context, company string) ([]keycloak.Member, error)
	Add(ctx context.Context, company string, m keycloak.Member) (string, error)
	Update(ctx context.Context, m keycloak.Member) error
	Invite(ctx context.Context, email, back string) error
}

var groupName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,40}$`)

func person(first, last, email string) bool {
	a, err := mail.ParseAddress(email)
	ok := func(s string) bool { return s != "" && len(s) <= 60 && !strings.ContainsAny(s, "<>\r\n") }
	return err == nil && a.Address == email && len(email) <= 120 && ok(first) && ok(last)
}

func (s *Server) directory(w http.ResponseWriter) bool {
	if s.Directory == nil {
		http.Error(w, "company management is not set up on this server", http.StatusNotImplemented)
	}
	return s.Directory != nil
}

func (s *Server) directoryFail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, keycloak.ErrExists), errors.Is(err, store.ErrTaken), errors.Is(err, store.ErrNameTaken):
		http.Error(w, err.Error(), http.StatusConflict)
	case errors.Is(err, keycloak.ErrNotFound):
		http.Error(w, err.Error(), http.StatusNotFound)
	case errors.Is(err, store.ErrFull):
		http.Error(w, err.Error(), http.StatusTooManyRequests)
	default:
		fail(w, err)
	}
}

// One network address may ask this often. It stops one sender from filling the
// queue; a flood from many addresses has to be stopped in front of the server.
const (
	signupsPerAddress = 5
	signupWindow      = time.Hour
)

type limiter struct {
	mu   sync.Mutex
	seen map[string][]time.Time
}

// allow records an attempt and reports whether the address is within the limit.
func (l *limiter) allow(address string, now time.Time) bool {
	return l.within(address, now, signupsPerAddress, signupWindow)
}

// within allows most attempts in the given time.
func (l *limiter) within(address string, now time.Time, most int, window time.Duration) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.seen == nil || len(l.seen) > 10_000 { // bounded, even under a flood
		l.seen = map[string][]time.Time{}
	}
	recent := slices.DeleteFunc(l.seen[address], func(t time.Time) bool { return now.Sub(t) >= window })
	ok := len(recent) < most
	if ok {
		recent = append(recent, now)
	}
	l.seen[address] = recent
	return ok
}

// giveBack takes back the last attempt, for one that led to nothing.
func (l *limiter) giveBack(address string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if n := len(l.seen[address]); n > 0 {
		l.seen[address] = l.seen[address][:n-1]
	}
}

// caller is the address a request came from. Behind a proxy, name the header the
// proxy sets; without one, such a header is ignored because anyone can send it.
func (s *Server) caller(r *http.Request) string {
	if s.ClientIPHeader != "" {
		list := strings.Split(r.Header.Get(s.ClientIPHeader), ",")
		if last := strings.TrimSpace(list[len(list)-1]); last != "" {
			return last
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// signup is open to anyone, or only with a provider's invitation if NoSignup is
// set. It only records a request: the operator decides.
func (s *Server) signup(w http.ResponseWriter, r *http.Request) {
	var form struct {
		store.Signup
		Website string `json:"website"` // hidden on the page: only a bot fills it in
		Token   string `json:"invitation"`
	}
	if !decode(w, r, &form) {
		return
	}
	if s.NoSignup && form.Token == "" {
		http.Error(w, "registration is by invitation: contact the ComputeMesh operator", http.StatusForbidden)
		return
	}
	if !s.directory(w) {
		return
	}
	if form.Website != "" {
		return // answer as usual, so the bot learns nothing
	}
	req := form.Signup
	if form.Token != "" {
		i, _, err := s.Sched.InviteByToken(r.Context(), Hash(form.Token))
		if errors.Is(err, store.ErrNotFound) {
			http.Error(w, inviteOver, http.StatusNotFound)
			return
		}
		if err != nil {
			fail(w, err)
			return
		}
		req.Invite, req.Email = &i.ID, i.Email // only the invited address
	}
	req.Company = strings.ToLower(strings.TrimSpace(req.Company))
	req.First, req.Last, req.Email = strings.TrimSpace(req.First), strings.TrimSpace(req.Last), strings.ToLower(strings.TrimSpace(req.Email))
	if !groupName.MatchString(req.Company) || !person(req.First, req.Last, req.Email) || (!req.Consumer && !req.Provider) {
		http.Error(w, "give a company name (small letters, digits and hyphens), your name, your email address, and what you want to do", http.StatusBadRequest)
		return
	}
	if !s.signups.allow(s.caller(r), time.Now()) {
		http.Error(w, "too many registrations from your network: try again in an hour", http.StatusTooManyRequests)
		return
	}
	if err := s.Sched.AddSignup(r.Context(), req); err != nil {
		s.directoryFail(w, err)
	}
}

func (s *Server) operator(h userHandler) http.HandlerFunc {
	return s.user(func(w http.ResponseWriter, r *http.Request, u store.User) {
		if !u.Admin() {
			http.Error(w, "operator only", http.StatusForbidden)
			return
		}
		if s.directory(w) {
			h(w, r, u)
		}
	})
}

func (s *Server) listSignups(w http.ResponseWriter, r *http.Request, _ store.User) {
	list, err := s.Sched.Signups(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, list)
}

// decideSignup creates the company and its first admin, or drops the request.
func (s *Server) decideSignup(w http.ResponseWriter, r *http.Request, _ store.User) {
	var req struct {
		Approve bool `json:"approve"`
	}
	if !decode(w, r, &req) {
		return
	}
	ask, err := s.Sched.Signup(r.Context(), pathID(r))
	if err != nil {
		fail(w, err)
		return
	}
	password := ""
	if req.Approve {
		if password, err = s.createCompany(r.Context(), ask); err != nil {
			s.directoryFail(w, err)
			return
		}
	}
	if err := s.Sched.FinishSignup(r.Context(), ask, req.Approve); err != nil {
		fail(w, err)
		return
	}
	if !req.Approve {
		s.tell(r.Context(), ask.Email, message{subject: "Your registration was not approved",
			text: "Thank you for your interest in ComputeMesh. We could not approve this registration.\n" + fact("Company", store.CompanyLabel(ask.Company)) + fact("Status", "Not approved"),
			why:  "this address was used to register a company on ComputeMesh."})
		reply(w, map[string]string{"email": ask.Email})
		return
	}
	made, sent := s.invited(r.Context(), ask.Email, password)
	if !sent {
		s.tell(r.Context(), ask.Email, companyReady(ask.Company, "Your registration is approved"))
	}
	reply(w, made)
}

const passwordFollows = " The person who added you gives you your first password separately."

func companyReady(company, subject string) message {
	return message{subject: subject, text: "Your company is ready to use." + passwordFollows + "\n" + fact("Company", store.CompanyLabel(company)) + fact("Status", "Active"),
		button: "Sign in", page: "overview", why: "you are an admin of " + store.CompanyLabel(company) + "."}
}

// invited emails a new person their invitation. Where email is not set up, or
// sending fails, it reports false and the one-time password is handed to
// whoever added them.
func (s *Server) invited(ctx context.Context, email, password string) (map[string]any, bool) {
	if s.Mail != nil && s.PublicURL != "" {
		err := s.Directory.Invite(ctx, email, s.PublicURL+"/")
		if err == nil {
			return map[string]any{"email": email, "invited": true}, true
		}
		log.Print("invitation: ", err)
	}
	return map[string]any{"email": email, "password": password}, false
}

// resendInvite sends a new link to someone who has not chosen a password yet.
func (s *Server) resendInvite(w http.ResponseWriter, r *http.Request, _ store.User, company string) {
	members, err := s.Directory.Members(r.Context(), company)
	if err != nil {
		s.directoryFail(w, err)
		return
	}
	i := slices.IndexFunc(members, func(m keycloak.Member) bool { return m.ID == r.PathValue("member") })
	if i < 0 {
		http.Error(w, "no such person", http.StatusNotFound)
		return
	}
	m := members[i]
	if !m.Enabled || !m.Pending {
		http.Error(w, "this person is not waiting for an invitation", http.StatusConflict)
		return
	}
	if s.Mail == nil || s.PublicURL == "" {
		http.Error(w, "email is not set up", http.StatusConflict)
		return
	}
	if err := s.Directory.Invite(r.Context(), m.Email, s.PublicURL+"/"); err != nil {
		s.directoryFail(w, err)
		return
	}
	reply(w, map[string]any{"email": m.Email, "invited": true})
}

// createCompany makes the company and its first admin, and returns that
// person's one-time password.
func (s *Server) createCompany(ctx context.Context, ask store.Signup) (string, error) {
	names, err := s.Directory.Companies(ctx)
	if err == nil && !slices.Contains(names, ask.Company) {
		// A company may have chosen the name this one would be shown under.
		if err := s.Sched.NameFree(ctx, store.CompanyLabel(ask.Company)); err != nil {
			return "", err
		}
	}
	if err == nil && slices.Contains(names, ask.Company) {
		// Never add a stranger to a company that already exists, unless a
		// failed attempt left it empty.
		var members []keycloak.Member
		if members, err = s.Directory.Members(ctx, ask.Company); err == nil && len(members) > 0 {
			err = keycloak.ErrExists
		}
	} else if err == nil {
		err = s.Directory.CreateCompany(ctx, ask.Company)
	}
	if err != nil {
		return "", err
	}
	password, err := s.Directory.Add(ctx, ask.Company, keycloak.Member{First: ask.First, Last: ask.Last,
		Email: ask.Email, Admin: true, Consumer: ask.Consumer, Provider: ask.Provider})
	if err == nil {
		_, err = s.Sched.SSOAccount(ctx, "company:"+ask.Company, ask.Company)
	}
	return password, err
}

// addCompany is how the operator invites a company without a registration.
func (s *Server) addCompany(w http.ResponseWriter, r *http.Request, _ store.User) {
	var ask store.Signup
	if !decode(w, r, &ask) {
		return
	}
	ask.Company = strings.ToLower(strings.TrimSpace(ask.Company))
	ask.First, ask.Last, ask.Email = strings.TrimSpace(ask.First), strings.TrimSpace(ask.Last), strings.ToLower(strings.TrimSpace(ask.Email))
	if !groupName.MatchString(ask.Company) || !person(ask.First, ask.Last, ask.Email) || (!ask.Consumer && !ask.Provider) {
		http.Error(w, "give a company name (small letters, digits and hyphens), the admin's name and email address, and what the company will do", http.StatusBadRequest)
		return
	}
	password, err := s.createCompany(r.Context(), ask)
	if err != nil {
		s.directoryFail(w, err)
		return
	}
	made, sent := s.invited(r.Context(), ask.Email, password)
	if !sent {
		s.tell(r.Context(), ask.Email, companyReady(ask.Company, store.CompanyLabel(ask.Company)+" is on ComputeMesh"))
	}
	reply(w, made)
}

func (s *Server) listCompanies(w http.ResponseWriter, r *http.Request, _ store.User) {
	names, err := s.Directory.Companies(r.Context())
	if err != nil {
		s.directoryFail(w, err)
		return
	}
	out := []store.CompanyUse{}
	for _, name := range names {
		use, err := s.Sched.CompanyUse(r.Context(), name)
		if err != nil {
			fail(w, err)
			return
		}
		out = append(out, use)
	}
	reply(w, out)
}

func (s *Server) suspendCompany(w http.ResponseWriter, r *http.Request, _ store.User) {
	var req struct {
		Suspended bool `json:"suspended"`
	}
	name := r.PathValue("name")
	if !groupName.MatchString(name) || !decode(w, r, &req) {
		return
	}
	names, err := s.Directory.Companies(r.Context())
	if err != nil || !slices.Contains(names, name) {
		s.directoryFail(w, errors.Join(err, keycloak.ErrNotFound))
		return
	}
	id, err := s.Sched.SSOAccount(r.Context(), "company:"+name, name)
	if err == nil {
		err = s.Sched.Suspend(r.Context(), id, req.Suspended)
	}
	if err != nil {
		fail(w, err)
		return
	}
	members, err := s.Directory.Members(r.Context(), name)
	if err != nil {
		log.Print("email: ", err)
	}
	state := "active again"
	if req.Suspended {
		state = "suspended"
	}
	for _, m := range members {
		if m.Admin && m.Enabled {
			label := store.CompanyLabel(name)
			note := message{subject: label + " is " + state, text: "Your company can use ComputeMesh again.\n" + fact("Company", label) + fact("Status", "Active"),
				button: "Sign in", page: "overview", why: "you are an admin of " + label + "."}
			if req.Suspended {
				note.text = "Nobody in your company can sign in or run jobs for now. Nothing was deleted. Contact your ComputeMesh operator with questions.\n" + fact("Company", label) + fact("Status", "Suspended")
				note.button = ""
			}
			s.tell(r.Context(), m.Email, note)
		}
	}
}

// team lets a company admin act on their own company, and the operator on any.
func (s *Server) team(h func(http.ResponseWriter, *http.Request, store.User, string)) http.HandlerFunc {
	return s.user(func(w http.ResponseWriter, r *http.Request, u store.User) {
		company := u.Account
		if u.Admin() {
			company = r.URL.Query().Get("company")
		} else if !u.Company || !u.CompanyAdmin || u.KeyRole != "" && u.KeyRole != "admin" {
			http.Error(w, "only a company admin can manage people", http.StatusForbidden)
			return
		}
		if !groupName.MatchString(company) {
			http.Error(w, "unknown company", http.StatusNotFound)
			return
		}
		if s.directory(w) {
			h(w, r, u, company)
		}
	})
}

func (s *Server) listTeam(w http.ResponseWriter, r *http.Request, _ store.User, company string) {
	list, err := s.Directory.Members(r.Context(), company)
	if err != nil {
		s.directoryFail(w, err)
		return
	}
	reply(w, list)
}

func (s *Server) addMember(w http.ResponseWriter, r *http.Request, _ store.User, company string) {
	var m keycloak.Member
	if !decode(w, r, &m) {
		return
	}
	m.First, m.Last, m.Email = strings.TrimSpace(m.First), strings.TrimSpace(m.Last), strings.ToLower(strings.TrimSpace(m.Email))
	if !person(m.First, m.Last, m.Email) {
		http.Error(w, "give a first name, last name and email address", http.StatusBadRequest)
		return
	}
	password, err := s.Directory.Add(r.Context(), company, m)
	if err != nil {
		s.directoryFail(w, err)
		return
	}
	made, sent := s.invited(r.Context(), m.Email, password)
	if !sent {
		s.tell(r.Context(), m.Email, message{subject: "You were added to " + store.CompanyLabel(company),
			text:   "A company admin added you on ComputeMesh, where companies share computers and run work on each other's hardware." + passwordFollows + "\n" + fact("Company", store.CompanyLabel(company)) + fact("You sign in with", m.Email),
			button: "Sign in", page: "overview", why: "someone added this address to ComputeMesh."})
	}
	reply(w, made)
}

// updateMember changes roles, removes someone or lets them back in.
func (s *Server) updateMember(w http.ResponseWriter, r *http.Request, u store.User, company string) {
	var req keycloak.Member
	if !decode(w, r, &req) {
		return
	}
	members, err := s.Directory.Members(r.Context(), company)
	if err != nil {
		s.directoryFail(w, err)
		return
	}
	// Only people of this company can be touched, whatever id is sent.
	i := slices.IndexFunc(members, func(m keycloak.Member) bool { return m.ID == r.PathValue("member") })
	if i < 0 {
		s.directoryFail(w, keycloak.ErrNotFound)
		return
	}
	m := members[i]
	was := m.Enabled
	admins := 0
	for _, other := range members {
		if other.ID != m.ID && other.Enabled && other.Admin {
			admins++
		}
	}
	if admins == 0 && m.Admin && m.Enabled && (!req.Admin || !req.Enabled) && !u.Admin() {
		http.Error(w, "a company needs at least one admin: make someone else an admin first", http.StatusConflict)
		return
	}
	reduced := m.Admin && !req.Admin || m.Consumer && !req.Consumer || m.Provider && !req.Provider
	m.Admin, m.Consumer, m.Provider, m.Enabled = req.Admin, req.Consumer, req.Provider, req.Enabled
	id, err := s.Sched.SSOAccount(r.Context(), "company:"+company, company)
	// Removal is refused here first, so it holds even if the next step fails.
	if err == nil && !m.Enabled {
		err = s.Sched.Block(r.Context(), id, m.ID, m.Username, true)
	}
	// Like removal, a lost right is refused here before the sign-in service is told.
	if err == nil {
		err = s.Sched.SetRights(r.Context(), id, m.ID, m.Username, m.Admin, m.Consumer, m.Provider, reduced)
	}
	if err == nil {
		err = s.Directory.Update(r.Context(), m)
	}
	if err == nil && m.Enabled {
		err = s.Sched.Block(r.Context(), id, m.ID, m.Username, false)
	}
	if reduced || !m.Enabled {
		s.apps.drop(id, m.Username)
		s.apps.drop(id, company) // opened with an access key
	}
	if err == nil && !m.Enabled {
		err = s.Sched.Subscribe(r.Context(), &id, m.Username, "", nil, nil)
	}
	if err != nil {
		s.directoryFail(w, err)
		return
	}
	if was != m.Enabled {
		state := "restored"
		if !m.Enabled {
			state = "removed"
		}
		label := store.CompanyLabel(company)
		note := message{subject: "Your access to " + label + " was " + state, text: "You can sign in again.\n" + fact("Company", label) + fact("Status", "Active"),
			button: "Sign in", page: "overview", why: "you have an account on ComputeMesh."}
		if !m.Enabled {
			note.text = "You can no longer sign in, and your access keys do not work. Ask an admin of your company if this is a mistake.\n" + fact("Company", label) + fact("Status", "Removed")
			note.button = ""
		}
		s.tell(r.Context(), m.Email, note)
	}
}
