package runtime

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"
)

// Jobs that work together get a closed network. Each job's container sees one
// network card, and nothing else: no way to the machine it runs on, to its
// owner's network or to the internet. The other end of that card is the agent,
// which passes what a job sends to the other machines of the same job only.
//
// The card is made by a helper container without any network. It runs this very
// program, hands the card over a socket in a folder and then only keeps it alive.

const (
	// WireMTU is the largest packet. Big ones save work; they travel inside TCP.
	WireMTU  = 32000
	wireCard = "mesh0"
	wireNet  = "10.213.0."
)

// Wire describes one machine's place in such a network.
type Wire struct {
	Node, Nodes int    // the first is 1
	Dir         string // an empty folder of the agent's own
}

// WireIP is the address of a node.
func WireIP(node int) [4]byte { return [4]byte{10, 213, 0, byte(node)} }

// WireMAC is the hardware address of a node's card.
func WireMAC(node int) [6]byte { return [6]byte{2, 0, 10, 213, 0, byte(node)} }

func wireArgs(name string, w Wire) []string {
	a := []string{"run", "-i", "--rm", "--name", name, "--hostname", "node-" + strconv.Itoa(w.Node), "--network", "none", "--read-only", "--log-driver", "none",
		"--security-opt", "no-new-privileges", "--cap-drop", "ALL", "--cap-add", "NET_ADMIN", "--memory", "128m", "--pids-limit", "64",
		"--device", "/dev/net/tun", "-v", w.Dir + ":/wire"}
	for i := 1; i <= w.Nodes; i++ {
		a = append(a, "--add-host", fmt.Sprintf("node-%d:%s%d", i, wireNet, i))
	}
	return append(a, "--entrypoint", "/wire/agent", helperImage, "wire", strconv.Itoa(w.Node))
}

// wireNetwork puts a job's container on the card of that helper.
func wireNetwork(a []string, helper string) []string {
	for i := range a {
		if a[i] == "--network" && a[i+1] == "none" {
			a[i+1] = "container:" + helper
		}
	}
	return a
}

// Wire makes the card and returns the agent's end of it. stop removes it.
func (Docker) Wire(ctx context.Context, name string, w Wire) (card *os.File, stop func(), err error) {
	if w.Node < 1 || w.Node > w.Nodes || w.Nodes > 250 {
		return nil, nil, errors.New("not a node of this network")
	}
	// The helper is root without the right to pass by file permissions.
	if err := os.Chmod(w.Dir, 0o755); err != nil {
		return nil, nil, err
	}
	if err := copySelf(filepath.Join(w.Dir, "agent")); err != nil {
		return nil, nil, err
	}
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(w.Dir, "s"), Net: "unix"})
	if err != nil {
		return nil, nil, err
	}
	defer l.Close()
	if err := os.Chmod(filepath.Join(w.Dir, "s"), 0o777); err != nil { // the folder above is private
		return nil, nil, err
	}
	run, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(run, "docker", wireArgs(name, w)...)
	var out tail
	cmd.Stdout, cmd.Stderr, cmd.WaitDelay = &out, &out, waitDelay
	in, err := cmd.StdinPipe() // it ends when this closes, also if the agent crashes
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		cancel()
		return nil, nil, err
	}
	ended := make(chan struct{})
	go func() { _ = cmd.Wait(); l.Close(); close(ended) }()
	stop = func() {
		in.Close()
		_ = Docker{}.Stop(context.WithoutCancel(ctx), name)
		cancel()
		<-ended
	}
	_ = l.SetDeadline(time.Now().Add(2 * time.Minute)) // the helper's image may have to be fetched
	c, err := l.AcceptUnix()
	if err == nil {
		card, err = takeCard(c)
		c.Close()
	}
	if err != nil {
		stop()
		return nil, nil, fmt.Errorf("the closed network could not be made: %w: %s", err, out.b)
	}
	return card, stop, nil
}

// VerifyWire tries whether this machine can make such a card.
func (d Docker) VerifyWire(ctx context.Context, dir string) error {
	dir, err := os.MkdirTemp(dir, "wire-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	card, stop, err := d.Wire(ctx, "mesh-"+filepath.Base(dir), Wire{Node: 1, Nodes: 1, Dir: dir})
	if err != nil {
		return err
	}
	card.Close()
	stop()
	return nil
}
