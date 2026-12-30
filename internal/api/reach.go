package api

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"computemesh/internal/ci"
	"computemesh/internal/store"
)

// seenAt is a machine's public address: the one its request came from, or one it
// found on its own network cards when it is on the same private network as this
// server. direct says the address is the machine's own, not a router's.
func (s *Server) seenAt(r *http.Request, own []string) (ip string, direct bool) {
	own = own[:min(len(own), 8)]
	if from, err := netip.ParseAddr(s.caller(r)); err == nil && ci.Public(from) {
		ip = from.Unmap().String()
		return ip, slices.Contains(own, ip)
	}
	for _, a := range own {
		if ip, err := netip.ParseAddr(a); err == nil && ci.Public(ip) {
			return ip.Unmap().String(), true
		}
	}
	return "", false
}

// checkReach is the owner asking whether a port on their machine can be reached
// from the internet. The machine then opens it for a moment and calls reached.
func (s *Server) checkReach(w http.ResponseWriter, r *http.Request, u store.User) {
	var req struct {
		Port int `json:"port"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.Port < 1024 || req.Port > 65535 {
		http.Error(w, "the port must be from 1024 to 65535", http.StatusBadRequest)
		return
	}
	if err := s.Sched.AskReach(r.Context(), u, pathID(r), req.Port); err != nil {
		fail(w, err)
	}
}

// reached is a machine saying the port its owner asked about is open for a
// moment. This server connects back once, only to the address the request came
// from, and expects to read the machine's word there. Nothing is sent, and what
// is read is only compared.
func (s *Server) reached(w http.ResponseWriter, r *http.Request, node int64) {
	var req struct {
		Port int    `json:"port"`
		Word string `json:"word"` // "": the port is in use on the machine
	}
	if pathID(r) != node {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if !decode(w, r, &req) {
		return
	}
	if len(req.Word) > 100 || (req.Word != "" && len(req.Word) < 16) {
		http.Error(w, "bad word", http.StatusBadRequest)
		return
	}
	if err := s.Sched.TakeReach(r.Context(), node, req.Port); err != nil {
		fail(w, err)
		return
	}
	ip, err := netip.ParseAddr(s.caller(r))
	result, ssh := "private", false
	if err == nil && (ci.Public(ip) || s.ReachAny) {
		host := make(chan bool, 1)
		go func() { host <- strings.HasPrefix(greeting(r.Context(), ip, 22, 4), "SSH-") }()
		switch {
		case req.Word == "":
			result = "busy"
		case greeting(r.Context(), ip, req.Port, len(req.Word)) == req.Word:
			result = "open"
		default:
			result = "closed"
		}
		ssh = <-host
	}
	if err := s.Sched.SetReach(r.Context(), node, req.Port, result, ssh); err != nil {
		fail(w, err)
	}
}

// greeting is the first n bytes a port says to whoever connects, or less.
func greeting(ctx context.Context, ip netip.Addr, port, n int) string {
	d := net.Dialer{Timeout: 4 * time.Second}
	c, err := d.DialContext(ctx, "tcp", net.JoinHostPort(ip.Unmap().String(), strconv.Itoa(port)))
	if err != nil {
		return ""
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(4 * time.Second))
	said := make([]byte, n)
	got, _ := io.ReadFull(c, said)
	return string(said[:got])
}
