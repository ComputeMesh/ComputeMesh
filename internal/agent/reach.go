package agent

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"log"
	"net"
	"net/netip"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"computemesh/internal/api"
	"computemesh/internal/ci"
)

// network is what the owner is told about how this machine can be reached.
type network struct {
	mu        sync.Mutex
	at        time.Time
	ips       []string
	ssh       bool
	answering atomic.Bool
}

const lookEach = 5 * time.Minute

// look finds this machine's own public addresses, and whether an SSH server
// runs here. Private addresses are not reported here: see link.go.
func (n *network) look(ctx context.Context) (ips []string, ssh bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.at.IsZero() || time.Since(n.at) > lookEach {
		n.ips, n.ssh, n.at = publicIPs(), sshRuns(ctx, "127.0.0.1:22"), time.Now()
	}
	return n.ips, n.ssh
}

func publicIPs() []string {
	found := []string{}
	list, err := net.InterfaceAddrs()
	if err != nil {
		return found
	}
	for _, a := range list {
		p, err := netip.ParsePrefix(a.String())
		if err == nil && ci.Public(p.Addr()) && len(found) < 8 {
			found = append(found, p.Addr().Unmap().String())
		}
	}
	return found
}

// sshRuns reads the first bytes an SSH server says to anyone who connects.
func sshRuns(ctx context.Context, address string) bool {
	d := net.Dialer{Timeout: time.Second}
	c, err := d.DialContext(ctx, "tcp", address)
	if err != nil {
		return false
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(time.Second))
	said := make([]byte, 4)
	_, err = io.ReadFull(c, said)
	return err == nil && string(said) == "SSH-"
}

// services are the well-known ports in use on this machine's own network
// address. What listens on 127.0.0.1 only cannot be reached from outside.
func services(ctx context.Context) []int {
	found := []int{}
	own := ""
	list, _ := net.InterfaceAddrs()
	for _, a := range list {
		if p, err := netip.ParsePrefix(a.String()); err == nil && p.Addr().Is4() && p.Addr().IsGlobalUnicast() {
			own = p.Addr().String()
			break
		}
	}
	if own == "" {
		return found
	}
	d := net.Dialer{Timeout: 500 * time.Millisecond}
	for _, port := range api.WellKnown {
		if c, err := d.DialContext(ctx, "tcp", net.JoinHostPort(own, strconv.Itoa(port))); err == nil {
			c.Close()
			found = append(found, port)
		}
	}
	return found
}

// spares opens a few unused ports, chosen by the system, that nobody has a
// reason to allow in a firewall. If they can be reached, so can everything else.
func (a *Agent) spares() (open []api.Spare, leave func()) {
	var all []net.Listener
	for range 3 {
		l, err := net.Listen("tcp", ":0")
		if err != nil {
			break
		}
		all = append(all, l)
		open = append(open, api.Spare{Port: l.Addr().(*net.TCPAddr).Port, Word: tell(l)})
	}
	return open, func() {
		for _, l := range all {
			l.Close()
		}
	}
}

// tell says one random word to whoever connects, and reads nothing.
func tell(l net.Listener) string {
	word := rand.Text()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			_ = c.SetDeadline(time.Now().Add(time.Second))
			_, _ = io.WriteString(c, word)
			c.Close()
		}
	}()
	return word
}

// answer checks this machine's network because its owner asked: which places it
// can connect to, and which of its ports can be reached. For that it opens the
// asked port and a few unused ones for some seconds. The server says what it found.
func (a *Agent) answer(ctx context.Context, port int) {
	if port < 1024 || port > 65535 || a.network.answering.Swap(true) {
		return
	}
	go func() {
		defer a.network.answering.Store(false)
		out := a.outgoing(ctx)
		running, all := services(ctx), listening("/proc/net/tcp", "/proc/net/tcp6")
		word := ""
		if l, err := net.Listen("tcp", ":"+strconv.Itoa(port)); err == nil {
			defer l.Close()
			word = tell(l)
		} else {
			log.Printf("port %d could not be opened for the check: %v", port, err)
		}
		spares, leave := a.spares()
		defer leave()
		if _, err := a.post(ctx, fmt.Sprintf("/v1/nodes/%d/reached", a.ID), map[string]any{"port": port, "word": word, "services": running,
			"listens": all, "spares": spares, "out": out}, nil); err != nil {
			log.Printf("the check of port %d failed: %v", port, err)
		}
	}()
}
