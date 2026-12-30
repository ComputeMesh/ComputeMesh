package agent

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"net"
	"os"
	"testing"
	"time"

	"computemesh/internal/api"
	"computemesh/internal/runtime"
	"computemesh/internal/store"
)

// fakeCard stands in for a container's network card.
type fakeCard struct {
	out  chan []byte // what the job sends
	in   chan []byte // what reaches it
	gone chan struct{}
}

func newCard() *fakeCard {
	return &fakeCard{make(chan []byte, 10), make(chan []byte, 10), make(chan struct{})}
}
func (c *fakeCard) Close() error { close(c.gone); return nil }
func (c *fakeCard) Read(b []byte) (int, error) {
	select {
	case p := <-c.out:
		return copy(b, p), nil
	case <-c.gone:
		return 0, os.ErrClosed
	}
}
func (c *fakeCard) Write(b []byte) (int, error) {
	c.in <- append([]byte(nil), b...)
	return len(b), nil
}

func packet(from, to int, text string) []byte {
	b := make([]byte, meshFrame+20)
	dst, src, ip := runtime.WireMAC(to), runtime.WireMAC(from), runtime.WireIP(from)
	copy(b, dst[:])
	copy(b[6:], src[:])
	binary.BigEndian.PutUint16(b[12:], ipv4)
	copy(b[meshFrame+12:], ip[:])
	return append(b, text...)
}

func (c *fakeCard) gets(t *testing.T, want string) {
	t.Helper()
	select {
	case p := <-c.in:
		if got := string(p[meshFrame+20:]); got != want {
			t.Fatalf("got %q, not %q", got, want)
		}
	case <-time.After(3 * time.Second):
		if want != "" {
			t.Fatalf("%q did not arrive", want)
		}
	}
}

func (c *fakeCard) silent(t *testing.T, why string) {
	t.Helper()
	select {
	case p := <-c.in:
		t.Fatalf("%s: %q arrived", why, p)
	case <-time.After(300 * time.Millisecond):
	}
}

// Two customers use machines in the same private network at the same time.
func TestMesh(t *testing.T) {
	if len(privateIPs()) == 0 {
		t.Skip("this computer has no private address")
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	type side struct {
		*mesh
		card *fakeCard
		door *door
		at   []string
	}
	start := func(node int) side {
		card := newCard()
		m, err := newMesh(node, card)
		if err != nil {
			t.Fatal(err)
		}
		go m.pump()
		d := &door{}
		at, leave := d.answer(&d.job, func(c net.Conn) { _ = m.prove(ctx, c, 0) })
		t.Cleanup(leave)
		return side{m, card, d, at}
	}
	a1, a2, b1, b2 := start(1), start(2), start(1), start(2)
	peer := func(s side) store.MeshPeer { return store.MeshPeer{Node: s.node, Cert: s.print, Addresses: s.at} }
	team := func(p ...store.MeshPeer) api.MeshPeers { return api.MeshPeers{Nodes: len(p) + 1, Peers: p} }

	// The first does not know the second yet, and refuses it.
	if a2.meet(ctx, team(peer(a1))) {
		t.Fatal("connected to a machine that does not expect it")
	}
	a1.meet(ctx, team(peer(a2)))
	if !a2.meet(ctx, team(peer(a1))) || !a1.meet(ctx, team(peer(a2))) {
		t.Fatal("A's machines do not connect")
	}
	b1.meet(ctx, team(peer(b2)))
	if !b2.meet(ctx, team(peer(b1))) {
		t.Fatal("B's machines do not connect")
	}
	a1.card.out <- packet(1, 2, "for a2")
	a2.card.gets(t, "for a2")
	b2.card.out <- packet(2, 1, "for b1")
	b1.card.gets(t, "for b1")
	a1.card.silent(t, "from the other customer")
	all := packet(1, 2, "for all")
	copy(all, []byte{255, 255, 255, 255, 255, 255})
	a1.card.out <- all
	a2.card.gets(t, "for all")
	b2.card.silent(t, "from the other customer")

	// B's machine is even told where A's is, and calls it.
	b2.mu.Lock()
	b2.know = map[string]int{a1.print: 1}
	b2.mu.Unlock()
	call := func() net.Conn {
		c, err := net.Dial("tcp", a1.at[0])
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	if b2.prove(ctx, call(), 1) == nil {
		t.Fatal("B got into A's network")
	}
	// Showing A's certificate without its key does not help, nor does showing none.
	thief := b2.mesh.tls(1, new(int), new(string))
	thief.Certificates = []tls.Certificate{{Certificate: a2.cert.Certificate, PrivateKey: b2.cert.PrivateKey}}
	bare := &tls.Config{InsecureSkipVerify: true}
	old := &tls.Config{InsecureSkipVerify: true, MaxVersion: tls.VersionTLS12, Certificates: []tls.Certificate{a2.cert}}
	for name, conf := range map[string]*tls.Config{"a stolen certificate": thief, "no certificate": bare, "an old protocol": old} {
		c := tls.Client(call(), conf)
		_ = c.SetDeadline(time.Now().Add(3 * time.Second))
		if n, err := c.Read(make([]byte, 1)); err == nil {
			t.Fatal(name, " was let in: ", n)
		}
		c.Close()
	}
	// Nor can one of the job's machines call itself another, or send for one.
	if a2.prove(ctx, call(), 3) == nil {
		t.Fatal("a1 passed for node 3")
	}
	a1.card.silent(t, "after the attacks")
	a2.card.out <- packet(3, 1, "as somebody else")
	a2.mu.Lock()
	l := a2.lines[1]
	a2.mu.Unlock()
	l.out <- packet(3, 1, "as somebody else, past the first check")
	six := packet(2, 1, "another protocol")
	binary.BigEndian.PutUint16(six[12:], 0x86dd)
	a2.card.out <- six
	a1.card.silent(t, "a false sender")
	a2.card.out <- packet(2, 1, "still there")
	a1.card.gets(t, "still there")

	// When the server no longer names a machine, its connection ends.
	if a1.meet(ctx, api.MeshPeers{Nodes: 2}) {
		t.Fatal("complete without the second")
	}
	a2.card.out <- packet(2, 1, "after the end")
	a1.card.silent(t, "a machine that left")
	if a2.meet(ctx, team(peer(a1))) {
		t.Fatal("back in without being named")
	}
	if !a1.meet(ctx, api.MeshPeers{Nodes: 2, Done: []int{2}}) {
		t.Fatal("waits for one that has finished")
	}
	for _, s := range []side{a1, a2, b1, b2} {
		s.close()
	}
}

// Whatever the server says, an agent calls private addresses only.
func TestMeshStaysPrivate(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	called := make(chan struct{})
	go func() {
		if c, err := l.Accept(); err == nil {
			c.Close()
			close(called)
		}
	}()
	m, err := newMesh(2, newCard())
	if err != nil {
		t.Fatal(err)
	}
	if m.meet(context.Background(), api.MeshPeers{Nodes: 2, Peers: []store.MeshPeer{{Node: 1, Cert: m.print, Addresses: []string{l.Addr().String(), "8.8.8.8:443", "169.254.169.254:80", "x"}}}}) {
		t.Fatal("connected")
	}
	select {
	case <-called:
		t.Fatal("it called an address that is not private")
	default:
	}
}

// A job starts while the check of the network still goes on. Both use the one
// port that the firewall allows, and neither gets the other's connections.
func TestDoorIsShared(t *testing.T) {
	if len(privateIPs()) == 0 {
		t.Skip("this computer has no private address")
	}
	ctx, word, d := context.Background(), []byte("a word for this check"), &door{}
	at, endCheck := d.answer(&d.check, func(c net.Conn) { defer c.Close(); _ = answerLink(c, word, 1) })
	one, err := newMesh(1, newCard())
	if err != nil {
		t.Fatal(err)
	}
	two, err := newMesh(2, newCard())
	if err != nil {
		t.Fatal(err)
	}
	defer one.close()
	defer two.close()
	also, endJob := d.answer(&d.job, func(c net.Conn) { _ = one.prove(ctx, c, 0) })
	if also[0] != at[0] {
		t.Fatalf("the job got another port: %s, not %s", also[0], at[0])
	}
	one.meet(ctx, api.MeshPeers{Nodes: 2, Peers: []store.MeshPeer{{Node: 2, Cert: two.print}}})
	join := func() bool {
		return two.meet(ctx, api.MeshPeers{Nodes: 2, Peers: []store.MeshPeer{{Node: 1, Cert: one.print, Addresses: at}}})
	}
	check := func() error { _, _, err := askLink(ctx, at[0], word, 2, 1, false); return err }
	if err := check(); err != nil || !join() || check() != nil {
		t.Fatal("not both at the same time: ", err)
	}
	endCheck()
	if check() == nil {
		t.Fatal("a check is answered after its end")
	}
	two.meet(ctx, api.MeshPeers{Nodes: 2})
	if !join() {
		t.Fatal("the job's door closed with the check")
	}
	endJob()
	if c, err := net.DialTimeout("tcp", at[0], time.Second); err == nil {
		c.Close()
		t.Fatal("the port stays open")
	}
}
