package agent

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"sync"
	"time"

	"computemesh/internal/api"
	"computemesh/internal/runtime"
)

// Machines that run one job together connect their containers. A job's packets
// leave its container at the agent, never on the owner's network. The agents
// carry them over TLS, directly between the machines.
//
// Each machine makes a new key for each run and tells the server only its
// fingerprint. The server tells the fingerprints to the machines of the same
// job. A connection counts only if both sides prove to hold the key of such a
// fingerprint, so machines of other customers, or anybody else in the network,
// are refused before a single packet passes.

const (
	meshPoll   = 2 * time.Second // while somebody is missing
	meshRest   = 10 * time.Second
	meshWait   = 5 * time.Second // for a connection to be proven
	meshAlive  = 30 * time.Second
	meshQueue  = 256 // packets on their way to one machine
	meshFrame  = 14  // bytes before a packet
	meshHello  = 32  // connections proven at once
	ipv4, arps = 0x0800, 0x0806
)

type wirer interface {
	Wire(ctx context.Context, name string, w runtime.Wire) (*os.File, func(), error)
	VerifyWire(ctx context.Context, dir string) error
}

// TryWire finds out whether jobs here can get a closed network. It does not hold up the start.
func (a *Agent) TryWire(ctx context.Context) {
	box, ok := a.Runtime.(wirer)
	if !ok || goruntime.GOOS != "linux" {
		return
	}
	go func() {
		if err := box.VerifyWire(ctx, a.Home); err != nil {
			log.Printf("jobs that work together on several machines are not offered: %v", err)
			return
		}
		a.wires.Store(true)
	}()
}

type mesh struct {
	node  int
	card  io.ReadWriteCloser
	cert  tls.Certificate
	print string

	mu    sync.Mutex
	know  map[string]int // fingerprint to node: who may connect now
	lines map[int]*line
}

// line is the connection to one other machine.
type line struct {
	conn  net.Conn
	print string
	out   chan []byte
	once  sync.Once
	gone  chan struct{}
}

func (l *line) close() { l.once.Do(func() { close(l.gone); l.conn.Close() }) }

func newMesh(node int, card io.ReadWriteCloser) (*mesh, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	// Only the fingerprint counts, so the certificate says nothing.
	t := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Unix(0, 0), NotAfter: time.Unix(1<<33, 0)}
	der, err := x509.CreateCertificate(rand.Reader, t, t, key.Public(), key)
	if err != nil {
		return nil, err
	}
	return &mesh{node: node, card: card, cert: tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, print: fingerprint(der),
		know: map[string]int{}, lines: map[int]*line{}}, nil
}

func fingerprint(der []byte) string { h := sha256.Sum256(der); return hex.EncodeToString(h[:]) }

// tls is one connection's setup. who learns which node proved itself. want
// limits that to one node; 0 is any the server named.
func (m *mesh) tls(want int, who *int, print *string) *tls.Config {
	return &tls.Config{
		MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{m.cert}, SessionTicketsDisabled: true,
		ClientAuth: tls.RequireAnyClientCert,
		// The usual check of names and authorities is replaced by the one below,
		// which runs on both sides and for every connection.
		InsecureSkipVerify: true,
		VerifyConnection: func(s tls.ConnectionState) error {
			if len(s.PeerCertificates) == 0 {
				return errors.New("no proof")
			}
			p := fingerprint(s.PeerCertificates[0].Raw)
			m.mu.Lock()
			node, ok := m.know[p]
			m.mu.Unlock()
			if !ok || node == m.node || (want != 0 && node != want) {
				return errors.New("not a machine of this job")
			}
			*who, *print = node, p
			return nil
		},
	}
}

// prove turns a plain connection into a line, or closes it.
func (m *mesh) prove(ctx context.Context, c net.Conn, want int) error {
	ctx, stop := context.WithTimeout(ctx, meshWait)
	defer stop()
	node, print := 0, ""
	conf := m.tls(want, &node, &print)
	t := tls.Server(c, conf)
	if want != 0 {
		t = tls.Client(c, conf)
	}
	err := t.HandshakeContext(ctx)
	// In TLS 1.3 the side that calls is done before the other has checked it.
	hello := []byte{1}
	if err == nil {
		_ = t.SetDeadline(time.Now().Add(meshWait))
		if want == 0 {
			_, err = t.Write(hello)
		} else {
			_, err = io.ReadFull(t, hello)
		}
	}
	if err != nil {
		c.Close()
		return err
	}
	_ = t.SetDeadline(time.Time{})
	l := &line{conn: t, print: print, out: make(chan []byte, meshQueue), gone: make(chan struct{})}
	m.mu.Lock()
	if m.know[print] != node { // no longer
		m.mu.Unlock()
		l.close()
		return errors.New("not a machine of this job")
	}
	old := m.lines[node]
	m.lines[node] = l
	m.mu.Unlock()
	if old != nil {
		old.close()
	}
	go m.send(l)
	go m.receive(l, node)
	return nil
}

func (m *mesh) drop(node int, l *line) {
	l.close()
	m.mu.Lock()
	if m.lines[node] == l {
		delete(m.lines, node)
	}
	m.mu.Unlock()
}

func (m *mesh) send(l *line) {
	defer l.close()
	w := bufio.NewWriterSize(l.conn, 256<<10)
	quiet := time.NewTicker(meshAlive / 3)
	defer quiet.Stop()
	for {
		select {
		case <-l.gone:
			return
		case <-quiet.C: // so that the other side notices when this one is gone
			_, _ = w.Write([]byte{0, 0})
		case b := <-l.out:
			_, _ = w.Write(binary.BigEndian.AppendUint16(nil, uint16(len(b))))
			_, _ = w.Write(b)
		}
		if len(l.out) == 0 {
			_ = l.conn.SetWriteDeadline(time.Now().Add(meshAlive))
			if w.Flush() != nil {
				return
			}
		}
	}
}

func (m *mesh) receive(l *line, node int) {
	defer m.drop(node, l)
	r, b := bufio.NewReaderSize(l.conn, 256<<10), make([]byte, 65536)
	for {
		_ = l.conn.SetReadDeadline(time.Now().Add(meshAlive))
		if _, err := io.ReadFull(r, b[:2]); err != nil {
			return
		}
		n := int(binary.BigEndian.Uint16(b))
		if n == 0 {
			continue
		}
		if n > meshFrame+runtime.WireMTU {
			return
		}
		if _, err := io.ReadFull(r, b[:n]); err != nil {
			return
		}
		if to, ok := frame(b[:n], node); ok && (to == m.node || to == 0) {
			if _, err := m.card.Write(b[:n]); errors.Is(err, os.ErrClosed) {
				return
			}
		}
	}
}

// frame says where a packet goes, 0 being everybody. It is not ok unless it
// really comes from that node and is plain IPv4, or asks who has an address.
func frame(b []byte, from int) (to int, ok bool) {
	if len(b) < meshFrame+20 || [6]byte(b[6:12]) != runtime.WireMAC(from) {
		return 0, false
	}
	switch binary.BigEndian.Uint16(b[12:]) {
	case ipv4:
		if [4]byte(b[meshFrame+12:]) != runtime.WireIP(from) {
			return 0, false
		}
	case arps:
		if len(b) < meshFrame+28 || [4]byte(b[meshFrame+14:]) != runtime.WireIP(from) {
			return 0, false
		}
	default:
		return 0, false
	}
	if b[0]&1 == 1 {
		return 0, true
	}
	to = int(b[5])
	return to, to != 0 && [6]byte(b[:6]) == runtime.WireMAC(to)
}

// pump passes on what the job sends, until the card is closed.
func (m *mesh) pump() {
	b := make([]byte, 65536)
	for {
		n, err := m.card.Read(b)
		if err != nil {
			return
		}
		to, ok := frame(b[:n], m.node)
		if !ok {
			continue
		}
		p := append([]byte(nil), b[:n]...)
		m.mu.Lock()
		var lines []*line
		if to != 0 {
			if l := m.lines[to]; l != nil {
				lines = append(lines, l)
			}
		} else {
			for _, l := range m.lines {
				lines = append(lines, l)
			}
		}
		m.mu.Unlock()
		for _, l := range lines {
			select {
			case l.out <- p:
			default: // full, as in any network: the job's TCP sends it again
			}
		}
	}
}

// meet makes the lines match what the server says now, and reports whether
// nobody is missing.
func (m *mesh) meet(ctx context.Context, now api.MeshPeers) bool {
	know := map[string]int{}
	for _, p := range now.Peers {
		know[p.Cert] = p.Node
	}
	m.mu.Lock()
	m.know = know
	have := map[int]bool{m.node: true}
	for node, l := range m.lines {
		if know[l.print] == node {
			have[node] = true
		} else {
			l.close()
			delete(m.lines, node)
		}
	}
	m.mu.Unlock()
	var all sync.WaitGroup
	for _, p := range now.Peers {
		if have[p.Node] || p.Node > m.node { // the later one of two calls
			continue
		}
		all.Go(func() {
			for _, address := range p.Addresses[:min(len(p.Addresses), api.LinkAddresses)] {
				to, err := netip.ParseAddrPort(address)
				if err != nil || !api.PrivateAddress(to.Addr()) {
					continue // never anywhere else, whatever the server says
				}
				d := net.Dialer{Timeout: linkWait}
				c, err := d.DialContext(ctx, "tcp", to.String())
				if err == nil && m.prove(ctx, c, p.Node) == nil {
					return
				}
			}
		})
	}
	all.Wait()
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.lines)+1+len(now.Done) >= now.Nodes
}

// listen answers the machines of this job on private addresses.
func (m *mesh) listen(ctx context.Context) (addresses []string) {
	places := make(chan struct{}, meshHello)
	for _, ip := range privateIPs() {
		l, err := listenPrivate(ip)
		if err != nil {
			continue
		}
		context.AfterFunc(ctx, func() { l.Close() })
		addresses = append(addresses, l.Addr().String())
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				select {
				case places <- struct{}{}:
					go func() { _ = m.prove(ctx, c, 0); <-places }()
				default:
					c.Close()
				}
			}
		}()
	}
	return addresses
}

func (m *mesh) close() {
	m.card.Close()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.know = nil
	for node, l := range m.lines {
		l.close()
		delete(m.lines, node)
	}
}

// joinTeam gives a job its place among the machines it runs on, and returns when
// all of them are connected. Then the container can start.
func (a *Agent) joinTeam(ctx context.Context, c api.ClaimResponse, scratch string, spec *runtime.Spec) (stop func(), err error) {
	box, ok := a.Runtime.(wirer)
	if !ok || !a.wires.Load() {
		return nil, errors.New("this machine cannot connect a job with others")
	}
	dir := filepath.Join(scratch, "wire")
	if err := os.Mkdir(dir, 0o700); err != nil {
		return nil, err
	}
	name, node, nodes := fmt.Sprintf("mesh-wire-%d", c.ID), c.Job.TeamNode, c.Job.Nodes
	card, unmake, err := box.Wire(ctx, name, runtime.Wire{Node: node, Nodes: nodes, Dir: dir})
	if err != nil {
		return nil, err
	}
	m, err := newMesh(node, card)
	if err != nil {
		card.Close()
		unmake()
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	stop = func() { cancel(); m.close(); unmake() }
	go m.pump()
	addresses := m.listen(ctx)
	if len(addresses) == 0 {
		stop()
		return nil, errors.New("this machine has no private address")
	}
	ready := make(chan struct{})
	go func() {
		all := false
		for ctx.Err() == nil {
			var now api.MeshPeers
			if _, err := a.post(ctx, fmt.Sprintf("/v1/leases/%d/mesh", c.ID), map[string]any{"cert": m.print, "addresses": addresses}, &now); err == nil {
				here := m.meet(ctx, now)
				if here && !all {
					all = true
					close(ready)
				}
				if here {
					wait(ctx, meshRest)
					continue
				}
			}
			wait(ctx, meshPoll)
		}
	}()
	select {
	case <-ctx.Done():
		err := context.Cause(ctx)
		stop()
		return nil, fmt.Errorf("the other machines of this job did not all connect: %w", err)
	case <-ready:
	}
	spec.Wired = name
	// The names that PyTorch and others read. What the customer set wins.
	spec.Env = append([]string{"MASTER_ADDR=node-1", "MASTER_PORT=29500", "NNODES=" + strconv.Itoa(nodes), "NODE_RANK=" + strconv.Itoa(node-1),
		"GLOO_SOCKET_IFNAME=mesh0", "NCCL_SOCKET_IFNAME=mesh0"}, spec.Env...)
	return stop, nil
}

func wait(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}
