package api

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"log"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"computemesh/internal/pki"
	"computemesh/internal/store"
)

// Web apps in pods are opened straight on the machine, unlike notebooks. This
// server only names them, gets the machine's certificate, and tells the machine
// who may come in.

const (
	linkLife = time.Minute
	// A pod runs for a day at most, and its certificate must outlast it.
	certLeft = 25 * time.Hour
	// OpenPath is where a link from openWeb is exchanged for a session.
	OpenPath = "/_mesh/open"
)

// What a session is good for; a notebook's is zero.
const (
	webLink    = 1 // opens an app once
	webSession = 2
)

// openWeb gives the job's owner a link that works once, for a minute.
func (s *Server) openWeb(w http.ResponseWriter, r *http.Request, u store.User) {
	if s.Web == nil {
		http.Error(w, "web apps are not set up on this server", http.StatusNotImplemented)
		return
	}
	if err := s.Sched.Owns(r.Context(), u, pathID(r)); err != nil {
		fail(w, err)
		return
	}
	j, err := s.Sched.Job(r.Context(), pathID(r))
	if err != nil {
		fail(w, err)
		return
	}
	node, err := s.Sched.RunsOn(r.Context(), j.ID)
	if err != nil {
		fail(w, err)
		return
	}
	if j.State != "running" || !j.WebReady || node == 0 {
		http.Error(w, "the app cannot be opened yet, or has stopped", http.StatusConflict)
		return
	}
	key := s.apps.add(session{job: j.ID, account: account(u.ID), user: u.Name, until: time.Now().Add(linkLife), web: webLink})
	address := url.URL{Scheme: "https", Host: net.JoinHostPort(s.Web.Host(j.ID, node), strconv.Itoa(j.SSHPort)), Path: OpenPath, RawQuery: "key=" + key}
	reply(w, map[string]string{"url": address.String()})
}

// Visit is a machine's question about someone at the door of a job's app.
type Visit struct {
	Link    string `json:"link,omitempty"`    // exchanged for a session, once
	Session string `json:"session,omitempty"` // still allowed?
}

func (s *Server) visit(w http.ResponseWriter, r *http.Request, node int64) {
	var v Visit
	if !decode(w, r, &v) {
		return
	}
	job, err := s.Sched.LeaseJob(r.Context(), pathID(r), node)
	if err != nil {
		fail(w, err)
		return
	}
	if v.Link != "" {
		// Checked before it is used up: another machine cannot spoil it.
		if got, ok := s.apps.find(v.Link); ok && got.web == webLink && got.job == job && s.allowed(r.Context(), v.Link) && s.apps.end(v.Link) {
			got.web, got.until = webSession, time.Now().Add(sessionLife)
			reply(w, Visit{Session: s.apps.add(got)})
			return
		}
	} else if got, ok := s.apps.find(v.Session); ok && got.web == webSession && got.job == job && s.allowed(r.Context(), v.Session) {
		reply(w, v)
		return
	}
	http.Error(w, "not allowed", http.StatusForbidden)
}

// webCertificate gives a machine the certificate for its apps' names. It answers
// 202 while the certificate is on its way.
func (s *Server) webCertificate(w http.ResponseWriter, r *http.Request, node int64) {
	var req struct {
		CSR string `json:"csr"`
	}
	if !decode(w, r, &req) {
		return
	}
	job, err := s.Sched.LeaseJob(r.Context(), pathID(r), node)
	if err != nil {
		fail(w, err)
		return
	}
	j, err := s.Sched.Job(r.Context(), job)
	if err != nil {
		fail(w, err)
		return
	}
	if s.Web == nil || j.WebPort == 0 {
		http.Error(w, "this job has no web app", http.StatusConflict)
		return
	}
	csr, err := pki.Check([]byte(req.CSR))
	if err == nil {
		err = s.Web.CheckRequest(csr, node)
	}
	if err != nil {
		http.Error(w, "unusable certificate request", http.StatusBadRequest)
		return
	}
	key := Hash(string(csr.RawSubjectPublicKeyInfo))
	known, cert, err := s.Sched.WebCertificate(r.Context(), node)
	if err != nil {
		fail(w, err)
		return
	}
	if known == key && GoodCertificate(cert, s.Web.Wildcard(node)) {
		reply(w, map[string]string{"cert": cert})
		return
	}
	may, err := s.Sched.MayIssue(r.Context(), node)
	if err != nil {
		fail(w, err)
		return
	}
	if may {
		go func() {
			ctx, stop := context.WithTimeout(context.Background(), 5*time.Minute)
			defer stop()
			cert, err := s.Web.Issue(ctx, csr, node)
			if err == nil {
				err = s.Sched.SetWebCertificate(ctx, node, key, cert)
			}
			if err != nil {
				log.Printf("certificate for machine %d: %v", node, err)
			}
		}()
	}
	w.WriteHeader(http.StatusAccepted)
}

// GoodCertificate says a certificate is for name and need not be renewed yet.
func GoodCertificate(chain, name string) bool {
	block, _ := pem.Decode([]byte(chain))
	if block == nil {
		return false
	}
	c, err := x509.ParseCertificate(block.Bytes)
	if err != nil || c.VerifyHostname(strings.Replace(name, "*", "x", 1)) != nil {
		return false
	}
	// Renewed when a third of its life is left, whatever the authority grants.
	return time.Until(c.NotAfter) > max(certLeft, c.NotAfter.Sub(c.NotBefore)/3)
}

func (s *Server) webReady(w http.ResponseWriter, r *http.Request, node int64) {
	if err := s.Sched.WebReady(r.Context(), pathID(r), node); err != nil {
		fail(w, err)
	}
}

// webNames is what a machine needs to serve j's app.
func (s *Server) webNames(j store.Job, node int64) (host, wildcard string) {
	if s.Web == nil || j.WebPort == 0 {
		return "", ""
	}
	return s.Web.Host(j.ID, node), s.Web.Wildcard(node)
}
