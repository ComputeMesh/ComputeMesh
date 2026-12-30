package agent

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/netip"
	"sync"
	"time"

	"computemesh/internal/api"
)

// The machines of a group find out whether they reach each other over their
// owner's private network. The server hands each of them the same secret word
// and the others' private addresses; nothing of the test passes through it.
//
// Each opens a port for a short time, on its private addresses only. Whoever
// connects must prove to know the word, and so must the machine that answers:
// private addresses repeat, so the one that answers may be somebody else's.
// Nothing is sent but proofs and zeros, and no job takes part.

const (
	linkOpen  = 2 * time.Minute // as long as the server waits for results
	linkWait  = 3 * time.Second // for a connection or an answer
	linkSpeed = time.Second     // the speed test sends for so long
	linkPeers = 32              // connections answered at once
)

type links struct {
	mu    sync.Mutex
	word  string         // of the check that goes on, or went on last
	tried map[int64]bool // peers of that check
}

// privateIPs are this machine's addresses in private networks.
func privateIPs() []netip.Addr {
	var found []netip.Addr
	list, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	for _, a := range list {
		if p, err := netip.ParsePrefix(a.String()); err == nil && api.PrivateAddress(p.Addr()) && len(found) < api.LinkAddresses {
			found = append(found, p.Addr().Unmap())
		}
	}
	return found
}

// listenPrivate opens the port machines of a group use with each other, the only
// one a firewall between them has to allow. Any other if that one is taken.
func listenPrivate(ip netip.Addr) (net.Listener, error) {
	l, err := net.Listen("tcp", netip.AddrPortFrom(ip, api.GroupPort).String())
	if err != nil {
		l, err = net.Listen("tcp", netip.AddrPortFrom(ip, 0).String())
	}
	return l, err
}

// link does what is new in the server's order. It never holds up a heartbeat.
func (a *Agent) link(ctx context.Context, o *api.LinkOrder) {
	if o == nil || len(o.Word) < 16 {
		return
	}
	a.links.mu.Lock()
	defer a.links.mu.Unlock()
	if a.links.word != o.Word {
		a.links.word, a.links.tried = o.Word, map[int64]bool{a.ID: true}
		go a.openLink(ctx, o.Word)
	}
	var todo []api.LinkPeer
	for _, p := range o.Peers {
		if !a.links.tried[p.ID] && len(p.Addresses) > 0 {
			a.links.tried[p.ID] = true
			todo = append(todo, p)
		}
	}
	if len(todo) == 0 {
		return
	}
	go func() {
		found := make([]api.LinkResult, len(todo))
		for i, p := range todo { // one after another, or they would slow each other down
			found[i] = tryLink(ctx, []byte(o.Word), a.ID, p)
		}
		if err := retry(ctx, func() (int, error) {
			return a.post(ctx, fmt.Sprintf("/v1/nodes/%d/links", a.ID), map[string]any{"word": o.Word, "links": found}, nil)
		}); err != nil {
			log.Printf("the check of the private network failed: %v", err)
		}
	}()
}

// openLink answers the other machines until the check is over.
func (a *Agent) openLink(ctx context.Context, word string) {
	ctx, stop := context.WithTimeout(ctx, linkOpen)
	defer stop()
	addresses := []string{}
	places := make(chan struct{}, linkPeers)
	for _, ip := range privateIPs() {
		l, err := listenPrivate(ip)
		if err != nil {
			continue
		}
		defer l.Close()
		addresses = append(addresses, l.Addr().String())
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				select {
				case places <- struct{}{}:
					go func() {
						defer func() { c.Close(); <-places }()
						_ = answerLink(c, []byte(word), a.ID)
					}()
				default:
					c.Close()
				}
			}
		}()
	}
	if _, err := a.post(ctx, fmt.Sprintf("/v1/nodes/%d/link", a.ID), map[string]any{"word": word, "addresses": addresses}, nil); err != nil {
		log.Printf("the check of the private network failed: %v", err)
		return
	}
	<-ctx.Done()
}

const nonce = 32

// proof shows that a side knows the word, for this connection and these two machines only.
func proof(word []byte, side string, asks, answers int64, a, b []byte) []byte {
	h := hmac.New(sha256.New, word)
	fmt.Fprintf(h, "mesh link %s %d %d ", side, asks, answers)
	h.Write(a)
	h.Write(b)
	return h.Sum(nil)
}

func answerLink(c net.Conn, word []byte, own int64) error {
	_ = c.SetDeadline(time.Now().Add(linkWait))
	hello := make([]byte, 8+nonce)
	if _, err := io.ReadFull(c, hello); err != nil {
		return err
	}
	asks, theirs, mine := int64(binary.BigEndian.Uint64(hello)), hello[8:], make([]byte, nonce)
	_, _ = rand.Read(mine)
	// They prove it first: a stranger learns nothing, not even that this is a machine of the group.
	if _, err := c.Write(mine); err != nil {
		return err
	}
	said := make([]byte, sha256.Size)
	if _, err := io.ReadFull(c, said); err != nil {
		return err
	}
	if !hmac.Equal(said, proof(word, "asks", asks, own, theirs, mine)) {
		return errors.New("wrong word")
	}
	if _, err := c.Write(proof(word, "answers", asks, own, theirs, mine)); err != nil {
		return err
	}
	what := make([]byte, 1)
	for {
		if _, err := io.ReadFull(c, what); err != nil {
			return err
		}
		if what[0] == 's' {
			break
		}
		if _, err := c.Write(what); err != nil { // an echo, for the delay
			return err
		}
	}
	_ = c.SetDeadline(time.Now().Add(linkSpeed + linkWait))
	n, err := io.Copy(io.Discard, c)
	if err != nil {
		return err
	}
	return binary.Write(c, binary.BigEndian, n)
}

// tryLink connects to a peer at each of its addresses until it proves who it is.
func tryLink(ctx context.Context, word []byte, own int64, p api.LinkPeer) api.LinkResult {
	res := api.LinkResult{ID: p.ID}
	for _, address := range p.Addresses[:min(len(p.Addresses), api.LinkAddresses)] {
		to, err := netip.ParseAddrPort(address)
		if err != nil || !api.PrivateAddress(to.Addr()) {
			continue // never anywhere else, whatever the server says
		}
		if ms, mbps, err := askLink(ctx, to.String(), word, own, p.ID, p.Speed); err == nil {
			res.OK, res.MS, res.Mbps = true, ms, mbps
			return res
		}
	}
	return res
}

func askLink(ctx context.Context, address string, word []byte, own, peer int64, speed bool) (ms, mbps float64, err error) {
	d := net.Dialer{Timeout: linkWait}
	conn, err := d.DialContext(ctx, "tcp", address)
	if err != nil {
		return 0, 0, err
	}
	defer conn.Close()
	c := conn.(*net.TCPConn)
	_ = c.SetDeadline(time.Now().Add(linkWait))
	hello := make([]byte, 8+nonce)
	binary.BigEndian.PutUint64(hello, uint64(own))
	_, _ = rand.Read(hello[8:])
	if _, err := c.Write(hello); err != nil {
		return 0, 0, err
	}
	theirs := make([]byte, nonce)
	if _, err := io.ReadFull(c, theirs); err != nil {
		return 0, 0, err
	}
	if _, err := c.Write(proof(word, "asks", own, peer, hello[8:], theirs)); err != nil {
		return 0, 0, err
	}
	said := make([]byte, sha256.Size)
	if _, err := io.ReadFull(c, said); err != nil {
		return 0, 0, err
	}
	if !hmac.Equal(said, proof(word, "answers", own, peer, hello[8:], theirs)) {
		return 0, 0, errors.New("another machine answers there")
	}
	best := linkWait
	for range 10 {
		start := time.Now()
		if _, err := c.Write([]byte{'e'}); err != nil {
			return 0, 0, err
		}
		if _, err := io.ReadFull(c, said[:1]); err != nil {
			return 0, 0, err
		}
		best = min(best, time.Since(start))
	}
	ms = float64(best.Microseconds()) / 1000
	if !speed {
		return ms, 0, nil
	}
	_ = c.SetDeadline(time.Now().Add(linkSpeed + linkWait))
	if _, err := c.Write([]byte{'s'}); err != nil {
		return ms, 0, nil
	}
	zeros, start := make([]byte, 256<<10), time.Now()
	for time.Since(start) < linkSpeed {
		if _, err := c.Write(zeros); err != nil {
			return ms, 0, nil
		}
	}
	_ = c.CloseWrite()
	var got int64
	if err := binary.Read(c, binary.BigEndian, &got); err != nil {
		return ms, 0, nil // connected all the same
	}
	return ms, float64(got) * 8 / 1e6 / time.Since(start).Seconds(), nil
}
