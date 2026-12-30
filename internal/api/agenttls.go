package api

import (
	"net/http"
	"strconv"
)

// AgentHandler serves the agent port: only what a machine needs, so it can face
// the internet while the web app stays private. Everything except enrolling
// requires the machine's certificate.
func (s *Server) AgentHandler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("POST /v1/nodes/enroll", s.enroll)
	// certified also requires the certificate to be this machine's own.
	certified := func(h func(http.ResponseWriter, *http.Request, int64)) http.HandlerFunc {
		return s.node(func(w http.ResponseWriter, r *http.Request, id int64) {
			if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 || r.TLS.PeerCertificates[0].Subject.CommonName != certName(id) {
				// Not 401: that would make the agent delete its identity.
				http.Error(w, "this machine's certificate is required", http.StatusForbidden)
				return
			}
			h(w, r, id)
		})
	}
	m.HandleFunc("POST /v1/nodes/{id}/heartbeat", certified(s.heartbeat))
	m.HandleFunc("POST /v1/nodes/{id}/reached", certified(s.reached))
	m.HandleFunc("POST /v1/nodes/{id}/checked", certified(s.checked))
	m.HandleFunc("POST /v1/nodes/{id}/claim", certified(s.claim))
	m.HandleFunc("POST /v1/leases/{id}/renew", certified(s.renew))
	m.HandleFunc("POST /v1/leases/{id}/release", certified(s.release))
	m.HandleFunc("POST /v1/leases/{id}/complete", certified(s.complete))
	m.HandleFunc("POST /v1/leases/{id}/kubeconfig", certified(s.putKubeconfig))
	m.HandleFunc("POST /v1/leases/{id}/ssh", certified(s.listening))
	m.HandleFunc("POST /v1/leases/{id}/certificate", certified(s.webCertificate))
	m.HandleFunc("POST /v1/leases/{id}/web", certified(s.webReady))
	m.HandleFunc("POST /v1/leases/{id}/visit", certified(s.visit))
	m.HandleFunc("POST /v1/leases/{id}/evidence", certified(s.putEvidence))
	m.HandleFunc("POST /v1/leases/{id}/key", certified(s.wrappedKey))
	m.HandleFunc("POST /v1/nodes/{id}/certificate", certified(s.renewCert))
	m.HandleFunc("POST /v1/leases/{id}/next", certified(s.next))
	m.HandleFunc("POST /v1/leases/{id}/tunnel/{conn}", certified(s.tunnel))
	m.HandleFunc("POST /v1/leases/{id}/reply", certified(s.takeReply))
	m.HandleFunc("POST /v1/leases/{id}/stream/{ask}", certified(s.takeStream))
	files := func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
			http.Error(w, "a machine certificate is required", http.StatusForbidden)
			return
		}
		s.Blobs.ServeHTTP(w, r)
	}
	m.HandleFunc("GET /downloads/{name}", download)
	m.HandleFunc("GET /blobs/{key}", files)
	m.HandleFunc("PUT /blobs/{key}", files)
	return m
}

func certName(node int64) string { return "node-" + strconv.FormatInt(node, 10) }
