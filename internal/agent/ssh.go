package agent

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"slices"
	"sync"
	"time"

	"github.com/creack/pty"
	"golang.org/x/crypto/ssh"
)

// sheller is a runtime that can open a shell inside a job's container.
type sheller interface {
	Shell(ctx context.Context, name string, tty bool, command string) *exec.Cmd
}

// pod lets the job's owner open SSH sessions in its container, on a port the
// machine's owner opened. Nothing but that container can be reached through it.
type pod struct {
	box   sheller
	name  string
	owner ssh.PublicKey
	host  ssh.Signer
}

const (
	maxSessions = 4
	maxPeers    = 16 // signed-in connections at once
	maxWaiting  = 16 // connections still signing in; a new one replaces the oldest
	maxPerPeer  = 6  // of either from one address
	signInTime  = 10 * time.Second
	maxKnown    = 10_000 // addresses remembered
	maxFailures = 10     // then an address is ignored until the pod ends
)

func newPod(box sheller, name, key string, host ssh.Signer) (*pod, error) {
	owner, _, _, _, err := ssh.ParseAuthorizedKey([]byte(key))
	if err != nil {
		return nil, errors.New("the job's SSH key cannot be read")
	}
	return &pod{box: box, name: name, owner: owner, host: host}, nil
}

// hostKey is this machine's SSH identity, made on first use. It stays the same,
// so ssh does not warn when another pod listens on the same address.
func hostKey(path string) (ssh.Signer, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		var private ed25519.PrivateKey
		if _, private, err = ed25519.GenerateKey(rand.Reader); err != nil {
			return nil, err
		}
		var block *pem.Block
		if block, err = ssh.MarshalPrivateKey(private, ""); err != nil {
			return nil, err
		}
		data = pem.EncodeToMemory(block)
		err = os.WriteFile(path, data, 0o600)
	}
	if err != nil {
		return nil, err
	}
	return ssh.ParsePrivateKey(data)
}

// listen serves connections until ctx ends, which also closes the port. Those
// not signed in are counted apart, so strangers cannot keep the owner out.
func (p *pod) listen(ctx context.Context, l net.Listener) {
	defer context.AfterFunc(ctx, func() { l.Close() })()
	var mu sync.Mutex
	open, failed, signed := map[string]int{}, map[string]int{}, 0
	var waiting []net.Conn // oldest first
	leave := func(c net.Conn) {
		if i := slices.Index(waiting, c); i >= 0 {
			waiting = slices.Delete(waiting, i, i+1)
		}
	}
	for {
		c, err := l.Accept()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return
			}
			time.Sleep(100 * time.Millisecond)
			continue
		}
		peer, _, _ := net.SplitHostPort(c.RemoteAddr().String())
		mu.Lock()
		if open[peer] >= maxPerPeer || failed[peer] >= maxFailures {
			mu.Unlock()
			c.Close()
			continue
		}
		open[peer]++
		if len(waiting) >= maxWaiting {
			waiting[0].Close()
			waiting = waiting[1:]
		}
		waiting = append(waiting, c)
		mu.Unlock()
		go func() {
			defer c.Close()
			defer context.AfterFunc(ctx, func() { c.Close() })()
			admitted := false
			signedIn, err := p.serve(ctx, c, func() bool {
				mu.Lock()
				defer mu.Unlock()
				leave(c)
				if admitted = signed < maxPeers; admitted {
					signed++
				}
				return admitted
			})
			mu.Lock()
			leave(c)
			if open[peer]--; open[peer] == 0 {
				delete(open, peer)
			}
			if admitted {
				signed--
			}
			if !signedIn {
				if len(failed) >= maxKnown { // bounded, even under a flood
					clear(failed)
				}
				failed[peer]++
			}
			mu.Unlock()
			if signedIn && err != nil && ctx.Err() == nil && !errors.Is(err, io.EOF) {
				log.Print("ssh: ", err)
			}
		}()
	}
}

// serve speaks SSH on one connection. Only sessions are allowed: no forwarding.
// admit is asked once the owner has signed in.
func (p *pod) serve(ctx context.Context, c net.Conn, admit func() bool) (signedIn bool, err error) {
	config := &ssh.ServerConfig{MaxAuthTries: 3, PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
		if !bytes.Equal(key.Marshal(), p.owner.Marshal()) {
			return nil, errors.New("not the job's key")
		}
		return nil, nil
	}}
	config.AddHostKey(p.host)
	// A peer that never signs in is dropped.
	late := time.AfterFunc(signInTime, func() { c.Close() })
	server, channels, requests, err := ssh.NewServerConn(c, config)
	late.Stop()
	if err != nil {
		return false, err
	}
	defer server.Close()
	if !admit() {
		return true, errors.New("too many connections")
	}
	go ssh.DiscardRequests(requests)
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	open := make(chan struct{}, maxSessions)
	for n := range channels {
		if n.ChannelType() != "session" {
			_ = n.Reject(ssh.UnknownChannelType, "only shells and commands are allowed")
			continue
		}
		select {
		case open <- struct{}{}:
		default:
			_ = n.Reject(ssh.ResourceShortage, "too many sessions")
			continue
		}
		channel, asks, err := n.Accept()
		if err != nil {
			return true, err
		}
		go func() {
			defer func() { <-open }()
			p.session(ctx, channel, asks)
		}()
	}
	return true, server.Wait()
}

func (p *pod) session(ctx context.Context, channel ssh.Channel, asks <-chan *ssh.Request) {
	ctx, stop := context.WithCancel(ctx)
	defer stop() // ends the command when the person leaves
	defer channel.Close()
	var size *pty.Winsize
	var terminal *os.File
	started := false
	window := func(b []byte) *pty.Winsize {
		if len(b) < 8 {
			return nil
		}
		return &pty.Winsize{Cols: uint16(binary.BigEndian.Uint32(b)), Rows: uint16(binary.BigEndian.Uint32(b[4:]))}
	}
	finished := make(chan struct{})
	for {
		var req *ssh.Request
		var ok bool
		select {
		case req, ok = <-asks:
		case <-finished:
			return
		case <-ctx.Done():
			return
		}
		if !ok {
			return
		}
		accepted := false
		switch req.Type {
		case "pty-req":
			var m struct {
				Term       string
				Cols, Rows uint32
				W, H       uint32
				Modes      string
			}
			if ssh.Unmarshal(req.Payload, &m) == nil && !started {
				size, accepted = &pty.Winsize{Cols: uint16(m.Cols), Rows: uint16(m.Rows)}, true
			}
		case "window-change":
			if w := window(req.Payload); w != nil && terminal != nil {
				accepted = pty.Setsize(terminal, w) == nil
			}
		case "shell", "exec":
			var m struct{ Command string }
			if started || (req.Type == "exec" && ssh.Unmarshal(req.Payload, &m) != nil) {
				break
			}
			cmd := p.box.Shell(ctx, p.name, size != nil, m.Command)
			cmd.WaitDelay = 2 * time.Second
			var wait func() error
			if size != nil {
				f, err := pty.StartWithSize(cmd, size)
				if err != nil {
					log.Print("ssh: ", err)
					break
				}
				terminal = f
				go func() { _, _ = io.Copy(f, channel) }()
				copied := make(chan struct{})
				go func() { _, _ = io.Copy(channel, f); close(copied) }()
				wait = func() error {
					err := cmd.Wait()
					select {
					case <-copied:
					case <-time.After(time.Second):
					}
					f.Close()
					return err
				}
			} else {
				in, err := cmd.StdinPipe()
				if err != nil {
					break
				}
				cmd.Stdout, cmd.Stderr = channel, channel.Stderr()
				if err := cmd.Start(); err != nil {
					log.Print("ssh: ", err)
					break
				}
				go func() { _, _ = io.Copy(in, channel); in.Close() }()
				wait = cmd.Wait
			}
			started, accepted = true, true
			go func() {
				code := 0
				var exit *exec.ExitError
				if err := wait(); errors.As(err, &exit) {
					code = exit.ExitCode()
				} else if err != nil {
					code = 255
				}
				_, _ = channel.SendRequest("exit-status", false, binary.BigEndian.AppendUint32(nil, uint32(code)))
				close(finished)
			}()
		}
		if req.WantReply {
			_ = req.Reply(accepted, nil)
		}
	}
}
