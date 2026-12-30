package agent

import (
	"net"
	"net/netip"
	"sync"
	"time"

	"computemesh/internal/api"
)

// door is where the other machines of a group reach this one: one port, on
// private addresses only, and open only while somebody is expected. The check
// of the network and a job on several machines can need it at the same time,
// and a firewall between the machines allows just this port. So they share it.
type door struct {
	mu        sync.Mutex
	open      []net.Listener
	addresses []string
	check     func(net.Conn) // answers a check; nil: none goes on
	job       func(net.Conn) // answers the machines of a job
}

const (
	doorPlaces = 32   // connections answered at once
	tlsHello   = 0x16 // the first byte of a job's; a check starts with a machine's number
)

// answer opens the door for one of the two, and returns where it is. leave
// closes it again when the other does not need it.
func (d *door) answer(who *func(net.Conn), f func(net.Conn)) (addresses []string, leave func()) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.open) == 0 {
		places := make(chan struct{}, doorPlaces)
		for _, ip := range privateIPs() {
			l, err := net.Listen("tcp", netip.AddrPortFrom(ip, api.GroupPort).String())
			if err != nil { // some other program has it
				l, err = net.Listen("tcp", netip.AddrPortFrom(ip, 0).String())
			}
			if err != nil {
				continue
			}
			d.open, d.addresses = append(d.open, l), append(d.addresses, l.Addr().String())
			go d.serve(l, places)
		}
	}
	*who = f
	return d.addresses, sync.OnceFunc(func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		*who = nil
		if d.check == nil && d.job == nil {
			for _, l := range d.open {
				l.Close()
			}
			d.open, d.addresses = nil, nil
		}
	})
}

func (d *door) serve(l net.Listener, places chan struct{}) {
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		select {
		case places <- struct{}{}:
			go func() { d.pass(c); <-places }()
		default:
			c.Close()
		}
	}
}

// pass hands a connection to the one it is for. That one closes it.
func (d *door) pass(c net.Conn) {
	first := make([]byte, 1)
	_ = c.SetReadDeadline(time.Now().Add(linkWait))
	if _, err := c.Read(first); err != nil {
		c.Close()
		return
	}
	_ = c.SetReadDeadline(time.Time{})
	d.mu.Lock()
	f := d.check
	if first[0] == tlsHello {
		f = d.job
	}
	d.mu.Unlock()
	if f == nil {
		c.Close()
		return
	}
	f(&begun{Conn: c, first: first})
}
