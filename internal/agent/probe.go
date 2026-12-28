package agent

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"sync"
	"syscall"
	"time"

	"computemesh/internal/api"
)

type probes struct {
	mu   sync.Mutex
	busy bool
	done []api.Probed
}

var carrierNAT = netip.MustParsePrefix("100.64.0.0/10")

// public refuses every address inside the owner's own network or this machine.
func public(_, address string, _ syscall.RawConn) error {
	a, err := netip.ParseAddrPort(address)
	if err != nil {
		return err
	}
	ip := a.Addr().Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || carrierNAT.Contains(ip) {
		return errors.New("not a public address")
	}
	return nil
}

// connectTime is how long opening a connection to host's HTTPS port takes, in
// milliseconds, or -1. Nothing is sent.
func connectTime(ctx context.Context, host string) int {
	ctx, stop := context.WithTimeout(ctx, 3*time.Second)
	defer stop()
	// The name is looked up first, so that only the connection is timed.
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip4", host)
	if err != nil || len(ips) == 0 {
		return -1
	}
	d := net.Dialer{Control: public}
	start := time.Now()
	c, err := d.DialContext(ctx, "tcp", netip.AddrPortFrom(ips[0].Unmap(), 443).String())
	if err != nil {
		return -1
	}
	c.Close()
	return max(1, int(time.Since(start).Milliseconds()))
}

// take hands over what has been measured since last time.
func (p *probes) take() []api.Probed {
	p.mu.Lock()
	defer p.mu.Unlock()
	done := p.done
	p.done = nil
	return done
}

// measure works through the server's list without holding up the heartbeat.
func (p *probes) measure(ctx context.Context, list []api.Probe) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.busy || len(list) == 0 {
		return
	}
	p.busy = true
	go func() {
		for _, t := range list[:min(len(list), 3)] {
			ms := connectTime(ctx, t.Host)
			p.mu.Lock()
			p.done = append(p.done, api.Probed{ID: t.ID, MS: ms})
			p.mu.Unlock()
		}
		p.mu.Lock()
		p.busy = false
		p.mu.Unlock()
	}()
}

// recent keeps the last few round trips. The shortest is the distance; the rest
// is this machine or the network being busy.
type recent struct {
	mu   sync.Mutex
	last [6]int64
	n    int
}

func (r *recent) add(ms int64) int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.last[r.n%len(r.last)] = ms
	r.n++
	for _, v := range r.last[:min(r.n, len(r.last))] {
		ms = min(ms, v)
	}
	return ms
}
