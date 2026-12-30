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

// WellKnown are ports of services that are rarely meant for the internet: Windows file sharing, databases,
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

const (
	mostListens = 40 // programs of one machine that are tried
	mostSpares  = 3
	mostOut     = 10
	// The machine waits 15 seconds for the answer.
	reachTime = 12 * time.Second
)

// Spare is a port a machine opened for a moment, and the word it says there.
type Spare struct {
	Port int    `json:"port"`
	Word string `json:"word"`
}

func badWord(w string) bool { return len(w) < 16 || len(w) > 100 }

// reached is a machine saying the port its owner asked about is open for a
// moment. This server connects back, only to the address the request came from,
// and expects to read the machine's word there. It also tries port 22, the
// well-known services the machine says it runs, and its other programs. Those
// only once a word was read: without that the address may be somebody else's.
// Nothing is sent, and what is read is only compared.
func (s *Server) reached(w http.ResponseWriter, r *http.Request, node int64) {
	var req struct {
		Port int    `json:"port"`
		Word string `json:"word"` // "": the port is in use on the machine
		// Services are the well-known ports in use on the machine.
		Services []int            `json:"services"`
		Listens  []int            `json:"listens"` // all ports in use, where the agent can tell
		Spares   []Spare          `json:"spares"`
		Out      []store.Outgoing `json:"out"`
	}
	if pathID(r) != node {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if !decode(w, r, &req) {
		return
	}
	bad := (req.Word != "" && badWord(req.Word)) || len(req.Spares) > mostSpares || len(req.Out) > mostOut
	for _, p := range req.Spares {
		bad = bad || badWord(p.Word) || p.Port < 1024 || p.Port > 65535
	}
	for _, o := range req.Out {
		bad = bad || len(o.Name) > 60 || len(o.Host) > 253 || o.MS < 0 || !slices.Contains([]string{"", "dns", "blocked", "refused", "tls", "failed"}, o.Error)
	}
	if bad {
		http.Error(w, "bad report", http.StatusBadRequest)
		return
	}
	sshHost, err := s.Sched.TakeReach(r.Context(), node, req.Port)
	if err != nil {
		fail(w, err)
		return
	}
	more := store.NetReport{Listens: []store.Listener{}, Spare: len(req.Spares), Out: req.Out}
	if more.Out == nil {
		more.Out = []store.Outgoing{}
	}
	slices.Sort(req.Listens)
	for _, p := range slices.Compact(req.Listens) {
		if p > 0 && p <= 65535 && p != req.Port && len(more.Listens) < mostListens {
			more.Listens = append(more.Listens, store.Listener{Port: p})
		}
	}
	ip, err := netip.ParseAddr(s.caller(r))
	result, ssh, open := "private", false, []int{}
	if err == nil && (ci.Public(ip) || s.ReachAny) {
		ctx, stop := context.WithTimeout(r.Context(), reachTime)
		defer stop()
		more.Host = leadsTo(ctx, sshHost, ip)
		var tries sync.WaitGroup
		tries.Go(func() { ssh = strings.HasPrefix(greeting(ctx, ip, 22, 4), "SSH-") })
		answers := make([]bool, len(WellKnown))
		for i, port := range WellKnown {
			if port != req.Port && slices.Contains(req.Services, port) {
				tries.Go(func() { answers[i] = connects(ctx, ip, port) })
			}
		}
		spares := make([]bool, len(req.Spares))
		for i, p := range req.Spares {
			tries.Go(func() { spares[i] = greeting(ctx, ip, p.Port, len(p.Word)) == p.Word })
		}
		switch {
		case req.Word == "":
			result = "busy"
		case greeting(ctx, ip, req.Port, len(req.Word)) == req.Word:
			result = "open"
		default:
			result = "closed"
		}
		tries.Wait()
		for _, ok := range spares {
			if ok {
				more.SpareOpen++
			}
		}
		theirs := result == "open" || more.SpareOpen > 0
		for i := range more.Listens {
			l := &more.Listens[i]
			known := slices.Index(WellKnown, l.Port)
			tried := true
			var answered bool
			switch {
			case l.Port == 22:
				answered = ssh
			case known >= 0 && slices.Contains(req.Services, l.Port):
				answered = answers[known]
			case theirs:
				tries.Go(func() {
					if l.State = "closed"; connects(ctx, ip, l.Port) {
						l.State = "open"
					}
				})
				continue
			default:
				tried = false
			}
			if answered {
				l.State = "open"
			} else if tried {
				l.State = "closed"
			}
		}
		tries.Wait()
		for i, port := range WellKnown {
			if answers[i] {
				open = append(open, port)
			}
		}
	}
	if err := s.Sched.SetReach(r.Context(), node, req.Port, result, ssh, open, more); err != nil {
		fail(w, err)
	}
}

// leadsTo says whether the address an owner typed belongs to their machine. A
// name is only looked up; nothing connects to it.
func leadsTo(ctx context.Context, host string, ip netip.Addr) string {
	if host == "" {
		return ""
	}
	found := []netip.Addr{}
	if a, err := netip.ParseAddr(host); err == nil {
		found = append(found, a)
	} else {
		ctx, stop := context.WithTimeout(ctx, 4*time.Second)
		defer stop()
		if found, err = net.DefaultResolver.LookupNetIP(ctx, "ip", host); err != nil {
			return "unknown"
		}
	}
	said := "" // of the other kind, IPv4 or IPv6: nothing can be said
	for _, a := range found {
		if a.Unmap() == ip.Unmap() {
			return "ok"
		}
		if a.Unmap().Is4() == ip.Unmap().Is4() {
			said = "other"
		}
	}
	return said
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
