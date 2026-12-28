package api

import (
	"io"
	"net/http"
	"strings"
	"time"

	"computemesh/internal/store"
)

// connect joins the job's owner to the Kubernetes API of a rented cluster, over
// a connection the machine opens. It is for the owner only.
func (s *Server) connect(w http.ResponseWriter, r *http.Request, u store.User) {
	job := pathID(r)
	if err := s.Sched.Owns(r.Context(), u, job); err != nil {
		fail(w, err)
		return
	}
	j, err := s.Sched.Job(r.Context(), job)
	if err != nil {
		fail(w, err)
		return
	}
	if !j.Cluster || j.State != "running" {
		http.Error(w, "this cluster is not running", http.StatusConflict)
		return
	}
	if !strings.EqualFold(r.Header.Get("Upgrade"), "mesh-tunnel") {
		http.Error(w, "use the mesh kube command", http.StatusBadRequest)
		return
	}
	machine, err := s.dialJob(r.Context(), job)
	if err != nil {
		http.Error(w, "the machine did not connect: its agent may need an update", http.StatusBadGateway)
		return
	}
	defer machine.Close()
	conn, buf, err := http.NewResponseController(w).Hijack()
	if err != nil {
		http.Error(w, "cannot tunnel", http.StatusInternalServerError)
		return
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Time{})
	if _, err := conn.Write([]byte("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: mesh-tunnel\r\n\r\n")); err != nil {
		return
	}
	// Removing the person, or reducing their rights, closes the connection.
	defer s.apps.hold(account(u.ID), u.Name, conn)()
	go func() {
		_, _ = io.Copy(machine, buf)
		machine.Close()
	}()
	_, _ = io.Copy(conn, machine)
}
