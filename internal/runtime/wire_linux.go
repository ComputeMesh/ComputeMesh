package runtime

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"unsafe"
)

func copySelf(to string) error {
	from, err := os.Open("/proc/self/exe") // also after an update replaced the file
	if err != nil {
		return err
	}
	defer from.Close()
	f, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, from)
	return errors.Join(err, f.Chmod(0o755), f.Close())
}

// takeCard receives an open network card.
func takeCard(c *net.UnixConn) (*os.File, error) {
	b, extra := make([]byte, 1), make([]byte, syscall.CmsgSpace(4))
	_, n, _, _, err := c.ReadMsgUnix(b, extra)
	if err != nil {
		return nil, err
	}
	m, err := syscall.ParseSocketControlMessage(extra[:n])
	if err != nil || len(m) != 1 {
		return nil, errors.New("no network card came")
	}
	fd, err := syscall.ParseUnixRights(&m[0])
	if err != nil || len(fd) != 1 {
		return nil, errors.New("no network card came")
	}
	syscall.CloseOnExec(fd[0])
	if err := syscall.SetNonblock(fd[0], true); err != nil { // so that closing it ends a read
		syscall.Close(fd[0])
		return nil, err
	}
	return os.NewFile(uintptr(fd[0]), wireCard), nil
}

// RunWire is what the helper container runs: "agent wire NODE".
func RunWire(args []string) error {
	node := 0
	if len(args) == 1 {
		node, _ = strconv.Atoi(args[0])
	}
	if node < 1 || node > 250 {
		return errors.New("which node?")
	}
	fd, err := syscall.Open("/dev/net/tun", syscall.O_RDWR|syscall.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	const setIff, setAddress, tap, noInfo, ethernet = 0x400454ca, 0x8924, 0x2, 0x1000, 1
	set := func(request uintptr, fill func(data []byte)) error {
		var r [40]byte // struct ifreq: a name of 16 bytes, then what the request needs
		copy(r[:15], wireCard)
		fill(r[16:])
		if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), request, uintptr(unsafe.Pointer(&r[0]))); e != 0 {
			return e
		}
		return nil
	}
	if err := set(setIff, func(d []byte) { binary.NativeEndian.PutUint16(d, tap|noInfo) }); err != nil {
		return fmt.Errorf("making the network card: %w", err)
	}
	mac := WireMAC(node)
	if err := set(setAddress, func(d []byte) { binary.NativeEndian.PutUint16(d, ethernet); copy(d[2:], mac[:]) }); err != nil {
		return fmt.Errorf("naming the network card: %w", err)
	}
	for _, a := range [][]string{{"link", "set", wireCard, "mtu", strconv.Itoa(WireMTU)},
		{"addr", "add", wireNet + strconv.Itoa(node) + "/24", "dev", wireCard}, {"link", "set", wireCard, "up"}} {
		if out, err := exec.Command("ip", a...).CombinedOutput(); err != nil {
			return fmt.Errorf("ip %v: %w: %s", a, err, out)
		}
	}
	c, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: "/wire/s", Net: "unix"})
	if err != nil {
		return err
	}
	if _, _, err := c.WriteMsgUnix([]byte{1}, syscall.UnixRights(fd), nil); err != nil {
		return err
	}
	c.Close()
	// The network lives as long as this container.
	_, err = io.Copy(io.Discard, os.Stdin)
	return err
}
