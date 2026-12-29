package agent

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"net"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

type shell struct{}

func (shell) Shell(ctx context.Context, _ string, _ bool, command string) *exec.Cmd {
	return exec.CommandContext(ctx, "sh", "-c", command)
}

// from gives each connection its own address, as strangers would have.
type from struct {
	net.Listener
	n int
}

type addressed struct {
	net.Conn
	addr string
}

func (a addressed) RemoteAddr() net.Addr {
	ap, _ := net.ResolveTCPAddr("tcp", a.addr)
	return ap
}

func (f *from) Accept() (net.Conn, error) {
	c, err := f.Listener.Accept()
	if err != nil {
		return nil, err
	}
	f.n++
	return addressed{c, "192.0.2." + strconv.Itoa(f.n%250+1) + ":1"}, nil
}

// Strangers who connect and never sign in cannot keep the pod's owner out.
func TestStrangersDoNotBlockOwner(t *testing.T) {
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	mine, err := ssh.NewSignerFromKey(private)
	if err != nil {
		t.Fatal(err)
	}
	host, err := hostKey(filepath.Join(t.TempDir(), "key"))
	if err != nil {
		t.Fatal(err)
	}
	p, err := newPod(shell{}, "x", string(ssh.MarshalAuthorizedKey(mine.PublicKey())), host)
	if err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	go p.listen(ctx, &from{Listener: l})
	for range 3 * maxWaiting {
		c, err := net.Dial("tcp", l.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
	}
	client, err := ssh.Dial("tcp", l.Addr().String(), &ssh.ClientConfig{User: "pod", Timeout: 5 * time.Second,
		Auth: []ssh.AuthMethod{ssh.PublicKeys(mine)}, HostKeyCallback: ssh.FixedHostKey(host.PublicKey())})
	if err != nil {
		t.Fatal("the owner was kept out: ", err)
	}
	defer client.Close()
	s, err := client.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	if out, err := s.Output("echo in"); err != nil || string(out) != "in\n" {
		t.Fatalf("%q %v", out, err)
	}
}

// SSH and browsers share a port, also for an SSH client that waits for the
// greeting, and strangers who stay silent keep neither out.
func TestSplit(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	shells, browsers := split(ctx, l)
	kind := make(chan string, 200)
	first := func(name string, l net.Listener) {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			b := make([]byte, 3)
			_ = c.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
			n, _ := c.Read(b)
			for n > 0 && n < 3 {
				m, err := c.Read(b[n:])
				if err != nil {
					break
				}
				n += m
			}
			kind <- name + " " + string(b[:n])
			c.Close()
		}
	}
	for range 2 * maxSniffing {
		c, err := net.Dial("tcp", l.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
	}
	go first("shell", shells)
	go first("browser", browsers)
	for says, want := range map[string]string{"SSH": "shell SSH", "\x16\x03\x01": "browser \x16\x03\x01"} {
		c, err := net.Dial("tcp", l.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		_, _ = c.Write([]byte(says))
		if got := <-kind; got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
	select {
	case got := <-kind:
		if got != "shell " {
			t.Errorf("a silent client: %q", got)
		}
	case <-time.After(2 * sniffTime):
		t.Error("a silent client was never passed on")
	}
}
