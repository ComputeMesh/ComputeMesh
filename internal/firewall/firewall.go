// Package firewall decides which internet addresses may connect to a job.
package firewall

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
)

const (
	// MaxRules is the most addresses and ranges one job may allow.
	MaxRules = 20
	// The widest ranges allowed. A list that lets in half the internet is no list.
	minBits4, minBits6 = 16, 32
	maxBlocked         = 20 // addresses remembered until they are reported
)

// Clean checks what a person typed and writes it one way: addresses, or ranges
// such as 203.0.113.0/24.
func Clean(rules []string) ([]string, error) {
	out := []string{}
	for _, r := range rules {
		if r = strings.TrimSpace(r); r == "" {
			continue
		}
		p, err := parse(r)
		if err != nil {
			return nil, fmt.Errorf("%.60q is not an IP address or a range such as 203.0.113.0/24", r)
		}
		if a := p.Addr(); a.IsUnspecified() || a.IsMulticast() || a.IsLoopback() {
			return nil, fmt.Errorf("%s is not an address someone can connect from", r)
		}
		if (p.Addr().Is4() && p.Bits() < minBits4) || (p.Addr().Is6() && p.Bits() < minBits6) {
			return nil, fmt.Errorf("%s is too wide: the widest range is /%d for IPv4 and /%d for IPv6", r, minBits4, minBits6)
		}
		s := p.String()
		if p.IsSingleIP() {
			s = p.Addr().String()
		}
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	if len(out) > MaxRules {
		return nil, fmt.Errorf("a job can allow up to %d addresses and ranges", MaxRules)
	}
	return out, nil
}

func parse(r string) (netip.Prefix, error) {
	if strings.Contains(r, "/") {
		p, err := netip.ParsePrefix(r)
		if err == nil && p.Addr().Is4In6() {
			err = errors.New("write IPv4 ranges as IPv4")
		}
		return p.Masked(), err
	}
	a, err := netip.ParseAddr(r)
	if err != nil {
		return netip.Prefix{}, err
	}
	a = a.Unmap().WithZone("")
	return netip.PrefixFrom(a, a.BitLen()), nil
}

// Allows says whether cleaned rules let an address in.
func Allows(rules []string, address string) bool {
	a, err := netip.ParseAddr(address)
	return err == nil && slices.ContainsFunc(rules, func(r string) bool {
		p, err := parse(r)
		return err == nil && p.Contains(a.Unmap())
	})
}

// Gate is the list of one running job. The zero value is not usable: see New.
type Gate struct {
	mu      sync.Mutex
	rules   []netip.Prefix
	open    map[*admitted]netip.Addr
	blocked []string // newest last, since the last Blocked
}

// New makes a gate. Without rules it lets everyone in.
func New(rules []string) (*Gate, error) {
	g := &Gate{open: map[*admitted]netip.Addr{}}
	return g, g.Set(rules)
}

// Set replaces the rules and ends the connections they no longer allow. On an
// error the old rules stay.
func (g *Gate) Set(rules []string) error {
	list := make([]netip.Prefix, len(rules))
	for i, r := range rules {
		p, err := parse(r)
		if err != nil {
			return fmt.Errorf("the list of allowed addresses cannot be read: %w", err)
		}
		list[i] = p
	}
	g.mu.Lock()
	g.rules = list
	var end []*admitted
	for c, from := range g.open {
		if !g.allows(from) {
			end = append(end, c)
		}
	}
	g.mu.Unlock()
	for _, c := range end {
		c.Close()
	}
	return nil
}

func (g *Gate) allows(from netip.Addr) bool {
	return len(g.rules) == 0 || slices.ContainsFunc(g.rules, func(p netip.Prefix) bool { return p.Contains(from) })
}

// Blocked returns the addresses turned away since it was last called.
func (g *Gate) Blocked() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := g.blocked
	g.blocked = nil
	return out
}

// admit returns the connection to use, or nil if its address is not allowed.
func (g *Gate) admit(c net.Conn) net.Conn {
	var from netip.Addr
	if at, err := netip.ParseAddrPort(c.RemoteAddr().String()); err == nil {
		from = at.Addr().Unmap().WithZone("")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.allows(from) {
		if s := from.String(); len(g.blocked) < maxBlocked && !slices.Contains(g.blocked, s) {
			g.blocked = append(g.blocked, s)
		}
		return nil
	}
	in := &admitted{Conn: c, gate: g}
	g.open[in] = from
	return in
}

type admitted struct {
	net.Conn
	gate *Gate
}

func (a *admitted) Close() error {
	a.gate.mu.Lock()
	delete(a.gate.open, a)
	a.gate.mu.Unlock()
	return a.Conn.Close()
}

// Listen passes on the allowed connections of l. The others are closed before a
// single byte is read from them or sent to them.
func (g *Gate) Listen(l net.Listener) net.Listener { return gated{l, g} }

type gated struct {
	net.Listener
	gate *Gate
}

func (l gated) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		if in := l.gate.admit(c); in != nil {
			return in, nil
		}
		c.Close()
	}
}
