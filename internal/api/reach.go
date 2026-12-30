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
	"sync"
	"time"

	"computemesh/internal/ci"
	"computemesh/internal/store"
)

// WellKnown are ports of services that are rarely meant for the internet. A check
// tries no others, whatever a machine says: Windows file sharing, databases,
// remote desktops, Docker, Kubernetes, and tools for notebooks and AI models.
var WellKnown = []int{445, 2375, 2376, 3306, 3389, 5432, 5900, 6379, 6443, 8888, 9200, 10250, 11434, 27017}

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
// moment. This server connects back, only to the address the request came from,
// and expects to read the machine's word there. It also tries port 22 and the
// well-known services the machine says it runs. Nothing is sent, and what is read
// is only compared.
func (s *Server) reached(w http.ResponseWriter, r *http.Request, node int64) {
	var req struct {
		Port int    `json:"port"`
		Word string `json:"word"` // "": the port is in use on the machine
		// Services are the well-known ports in use on the machine.
		Services []int `json:"services"`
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
	result, ssh, open := "private", false, []int{}
	if err == nil && (ci.Public(ip) || s.ReachAny) {
		host := make(chan bool, 1)
		go func() { host <- strings.HasPrefix(greeting(r.Context(), ip, 22, 4), "SSH-") }()
		answers := make([]bool, len(WellKnown))
		var tries sync.WaitGroup
		for i, port := range WellKnown {
			if port != req.Port && slices.Contains(req.Services, port) {
				tries.Go(func() { answers[i] = connects(r.Context(), ip, port) })
			}
		}
		switch {
		case req.Word == "":
			result = "busy"
		case greeting(r.Context(), ip, req.Port, len(req.Word)) == req.Word:
			result = "open"
		default:
			result = "closed"
		}
		ssh = <-host
		tries.Wait()
		for i, port := range WellKnown {
			if answers[i] {
				open = append(open, port)
			}
		}
	}
	if err := s.Sched.SetReach(r.Context(), node, req.Port, result, ssh, open); err != nil {
		fail(w, err)
	}
}

// connects reports whether a port accepts a connection, and closes it at once.
func connects(ctx context.Context, ip netip.Addr, port int) bool {
	d := net.Dialer{Timeout: 4 * time.Second}
	c, err := d.DialContext(ctx, "tcp", net.JoinHostPort(ip.Unmap().String(), strconv.Itoa(port)))
	if err != nil {
		return false
	}
	c.Close()
	return true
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
