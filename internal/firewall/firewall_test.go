package firewall

import (
	"io"
	"net"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestClean(t *testing.T) {
	got, err := Clean([]string{" 203.0.113.7 ", "", "203.0.113.7/32", "198.51.100.9/24", "::ffff:192.0.2.1", "2001:db8::1", "2001:db8:1::/48"})
	want := []string{"203.0.113.7", "198.51.100.0/24", "192.0.2.1", "2001:db8::1", "2001:db8:1::/48"}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("%v %v", got, err)
	}
	for _, bad := range []string{"0.0.0.0/0", "::/0", "128.0.0.0/1", "10.0.0.0/8", "example.com", "1.2.3", "1.2.3.4/33", "0.0.0.0", "127.0.0.1", "224.0.0.1", "::ffff:0.0.0.0/96", "2001::/16", "1.2.3.4; rm"} {
		if got, err := Clean([]string{bad}); err == nil {
			t.Errorf("%s was taken as %v", bad, got)
		}
	}
	var many []string
	for i := range MaxRules + 1 {
		many = append(many, "203.0.113."+string(rune('0'+i/10))+string(rune('0'+i%10)))
	}
	if _, err := Clean(many); err == nil {
		t.Error("no limit")
	}
}

func TestGate(t *testing.T) {
	base, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer base.Close()
	g, err := New([]string{"203.0.113.7"})
	if err != nil {
		t.Fatal(err)
	}
	l := g.Listen(base)
	in := make(chan net.Conn, 4)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			_, _ = c.Write([]byte("hi"))
			in <- c
		}
	}()
	// try connects and says what it read before the connection ended or went quiet.
	try := func() (net.Conn, string) {
		c, err := net.Dial("tcp", base.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
		b := make([]byte, 2)
		n, _ := io.ReadFull(c, b)
		return c, string(b[:n])
	}
	c, got := try()
	c.Close()
	if got != "" {
		t.Fatal("let in an address that is not on the list")
	}
	if b := g.Blocked(); len(b) != 1 || !strings.HasPrefix(b[0], "127.") || len(g.Blocked()) != 0 {
		t.Fatal("blocked: ", b)
	}
	if err := g.Set([]string{"127.0.0.1"}); err != nil {
		t.Fatal(err)
	}
	c, got = try()
	defer c.Close()
	if got != "hi" {
		t.Fatal("kept out an address on the list")
	}
	// A list that cannot be read changes nothing.
	if g.Set([]string{"nonsense"}) == nil || len(g.rules) != 1 {
		t.Fatal("bad rules were taken")
	}
	// Taken off the list, a connection that is open ends.
	if err := g.Set([]string{"203.0.113.7"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Read(make([]byte, 1)); err != io.EOF {
		t.Fatal("still connected: ", err)
	}
	(<-in).Close()
	if len(g.open) != 0 {
		t.Fatal("ended connections are still counted")
	}
}
