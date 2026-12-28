package api

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"computemesh/internal/ci"
	"computemesh/internal/store"
)

// GitHub tokens are stored encrypted with the server's secret.
func (s *Server) aead() (cipher.AEAD, error) {
	block, err := aes.NewCipher(s.Secret)
	if err != nil {
		return nil, errors.New("CI/CD is off: the server has no secret key")
	}
	return cipher.NewGCM(block)
}

func (s *Server) seal(token string) ([]byte, error) {
	a, err := s.aead()
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, a.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return a.Seal(nonce, nonce, []byte(token), nil), nil
}

func (s *Server) open(sealed []byte) (string, error) {
	a, err := s.aead()
	if err != nil {
		return "", err
	}
	if len(sealed) < a.NonceSize() {
		return "", errors.New("the stored token is damaged: connect the repository again")
	}
	plain, err := a.Open(nil, sealed[:a.NonceSize()], sealed[a.NonceSize():], nil)
	if err != nil {
		return "", errors.New("the stored token cannot be read: connect the repository again")
	}
	return string(plain), nil
}

func (s *Server) githubAPI() string {
	if s.GitHub != "" {
		return s.GitHub
	}
	return "https://api.github.com"
}

// ciManager limits connections to those who may spend the company's machines.
// gitlab is the client for a connection: gitlab.com, or the user's own server,
// which is called only with safeguards.
func (s *Server) gitlab(address string) *ci.GitLab {
	if address != "" {
		return &ci.GitLab{URL: address, Client: ci.Client(address, s.CIHosts)}
	}
	if s.GitLab != "" {
		return &ci.GitLab{URL: s.GitLab}
	}
	return &ci.GitLab{URL: "https://gitlab.com"}
}

// unregister removes a GitLab runner that is no longer wanted. It is best
// effort: the connection is replaced or forgotten either way.
func (s *Server) unregister(ctx context.Context, conn store.CIConnection) {
	if conn.Provider != "gitlab" {
		return
	}
	token, err := s.open(conn.Runner)
	if err == nil {
		g := s.gitlab(conn.URL)
		g.RunnerToken = token
		err = g.Unregister(ctx)
	}
	if err != nil {
		log.Printf("could not remove the GitLab runner of %s: %v", conn.Repo, err)
	}
}

func (s *Server) ciManager(h userHandler) http.HandlerFunc {
	return s.consumer(func(w http.ResponseWriter, r *http.Request, u store.User) {
		if u.Company && !u.CompanyAdmin {
			http.Error(w, "only a company admin can manage CI/CD", http.StatusForbidden)
			return
		}
		h(w, r, u)
	})
}

func (s *Server) listCI(w http.ResponseWriter, r *http.Request, u store.User) {
	list, err := s.Sched.CIConnections(r.Context(), u)
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, list)
}

func (s *Server) connectCI(w http.ResponseWriter, r *http.Request, u store.User) {
	var req struct {
		Provider string `json:"provider"`
		Repo     string `json:"repo"`
		Token    string `json:"token"`
		CPU      int    `json:"cpu"`
		MemMB    int    `json:"mem_mb"`
		Arch     string `json:"arch"`
		URL      string `json:"url"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.Provider == "" {
		req.Provider = "github"
	}
	// People paste the address from the browser.
	repo := strings.TrimSpace(req.Repo)
	repo = strings.TrimPrefix(strings.TrimPrefix(repo, "https://github.com/"), "https://gitlab.com/")
	repo = strings.TrimSuffix(strings.Trim(repo, "/"), ".git")
	token := strings.TrimSpace(req.Token)
	valid := req.Provider == "github" && ci.ValidRepo(repo) || req.Provider == "gitlab" && ci.ValidProject(repo)
	if !valid || token == "" || len(token) > 500 || req.CPU < 1 || req.CPU > 64 ||
		req.MemMB < 1024 || req.MemMB > 262144 || (req.Arch != "amd64" && req.Arch != "arm64") {
		http.Error(w, "give a repository as OWNER/NAME, a token, and at least 1 CPU and 1024 MB", http.StatusBadRequest)
		return
	}
	address := ""
	if url := strings.TrimRight(strings.TrimSpace(req.URL), "/"); req.Provider == "gitlab" && url != "" && url != "https://gitlab.com" {
		var err error
		if address, err = ci.Address(url); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		repo = strings.Trim(strings.TrimPrefix(repo, address+"/"), "/")
		if !ci.ValidProject(repo) {
			http.Error(w, "give the project as GROUP/PROJECT", http.StatusBadRequest)
			return
		}
	}
	conn := store.CIConnection{URL: address, Account: u.ID, Provider: req.Provider, Repo: repo, CPU: req.CPU, MemMB: req.MemMB, Arch: req.Arch}
	var err error
	if conn.Token, err = s.seal(token); err != nil { // before anything is created elsewhere
		fail(w, err)
		return
	}
	old, err := s.Sched.CIConnections(r.Context(), u)
	if err != nil {
		fail(w, err)
		return
	}
	if req.Provider == "gitlab" {
		g := s.gitlab(address)
		g.Token, g.Project, g.Tag = token, repo, "computemesh"
		runner, err := g.Register(r.Context())
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if conn.Runner, err = s.seal(runner); err != nil {
			fail(w, err)
			return
		}
	} else if err := (&ci.Connector{API: s.githubAPI(), Token: token, Repo: repo}).Check(r.Context()); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := s.Sched.SaveCI(r.Context(), conn); err != nil {
		fail(w, err)
		return
	}
	// Reconnecting replaced the runner, so the earlier one goes.
	for _, o := range old {
		if o.Provider == conn.Provider && o.URL == conn.URL && o.Repo == conn.Repo {
			s.unregister(r.Context(), o)
		}
	}
}

func (s *Server) disconnectCI(w http.ResponseWriter, r *http.Request, u store.User) {
	list, err := s.Sched.CIConnections(r.Context(), u)
	if err != nil {
		fail(w, err)
		return
	}
	id := pathID(r)
	if err := s.Sched.DeleteCI(r.Context(), u, id); err != nil {
		fail(w, err)
		return
	}
	for _, conn := range list {
		if conn.ID == id {
			s.unregister(r.Context(), conn)
		}
	}
}

// PollCI looks at every connected repository once. seen remembers, per
// connection, which GitHub jobs already have a runner.
func (s *Server) PollCI(ctx context.Context, seen map[int64]map[int64]bool) {
	list, err := s.Sched.AllCIConnections(ctx)
	if err != nil {
		log.Print(err)
		return
	}
	for _, conn := range list {
		if seen[conn.ID] == nil {
			seen[conn.ID] = map[int64]bool{}
		}
		started, problem := 0, ""
		job := store.Job{CPU: conn.CPU, MemMB: conn.MemMB, DiskMB: 4096, TimeoutS: 3600, Arch: conn.Arch, AccountID: conn.Account}
		deploy := func(ctx context.Context, j store.Job) error {
			j.InputKey = "in-" + Token()
			if err := s.Blobs.Put(j.InputKey, strings.NewReader("")); err != nil {
				return err
			}
			_, err := s.Sched.CreateJob(ctx, j)
			if err == nil {
				started++
			}
			return err
		}
		token, err := s.open(conn.Token)
		switch {
		case err != nil:
		case conn.Provider == "gitlab":
			var runner string
			if runner, err = s.open(conn.Runner); err == nil {
				g := s.gitlab(conn.URL)
				g.Token, g.Project, g.Tag, g.RunnerToken = token, conn.Repo, "computemesh", runner
				g.Job, g.Seen, g.Deploy = job, seen[conn.ID], deploy
				err = g.Poll(ctx)
			}
		default:
			err = (&ci.Connector{API: s.githubAPI(), Token: token, Repo: conn.Repo, Label: "computemesh",
				Job: job, Seen: seen[conn.ID], Deploy: deploy}).Poll(ctx)
		}
		if err != nil {
			problem = err.Error()
		}
		if err := s.Sched.CIChecked(ctx, conn.ID, started, problem); err != nil {
			log.Print(err)
		}
	}
}

// RunCI polls until ctx ends.
func (s *Server) RunCI(ctx context.Context) {
	seen := map[int64]map[int64]bool{}
	for {
		s.PollCI(ctx, seen)
		select {
		case <-ctx.Done():
			return
		case <-time.After(30 * time.Second):
		}
	}
}
