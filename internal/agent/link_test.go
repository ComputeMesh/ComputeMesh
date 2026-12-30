package agent

import (
	"context"
	"net"
	"net/netip"
	"testing"

	"computemesh/internal/api"
)

// Two machines measure their connection; one with another word learns nothing.
func TestLink(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	ended := make(chan error, 9)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); ended <- answerLink(c, []byte("the right word"), 2) }()
		}
	}()
	ctx, at := context.Background(), l.Addr().String()
	ms, mbps, err := askLink(ctx, at, []byte("the right word"), 1, 2, true)
	if err != nil || ms <= 0 || ms > 1000 || mbps < 10 {
		t.Fatalf("%v ms, %v Mbit/s, %v", ms, mbps, err)
	}
	if err := <-ended; err != nil {
		t.Fatal(err)
	}
	if _, _, err := askLink(ctx, at, []byte("the wrong word"), 1, 2, false); err == nil || <-ended == nil {
		t.Fatal("connected with a wrong word")
	}
	// Private addresses repeat: the machine that answers may be a different one.
	if _, _, err := askLink(ctx, at, []byte("the right word"), 1, 3, false); err == nil || <-ended == nil {
		t.Fatal("took machine 2 for machine 3")
	}
	// Whatever the server says, only private networks are tried.
	if r := tryLink(ctx, []byte("the right word"), 1, api.LinkPeer{ID: 2, Addresses: []string{at, "nonsense"}}); r.OK {
		t.Fatal("connected outside a private network")
	}
	for a, want := range map[string]bool{"10.1.2.3": true, "192.168.0.9": true, "172.20.0.1": true, "100.80.1.1": true, "fd00::1": true, "::ffff:10.0.0.1": true,
		"127.0.0.1": false, "169.254.169.254": false, "8.8.8.8": false, "::1": false, "fe80::1": false, "0.0.0.0": false} {
		if api.PrivateAddress(netip.MustParseAddr(a)) != want {
			t.Error(a, "is private:", !want)
		}
	}
}
