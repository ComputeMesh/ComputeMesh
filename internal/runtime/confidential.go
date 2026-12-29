package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"strings"
	"time"

	"computemesh/internal/confidential"
	"computemesh/internal/guest"
)

// Confidential runs each job in a virtual machine whose memory the processor
// encrypts (AMD SEV-SNP). This side is the machine's owner: it can start and stop
// the virtual machine, but it only ever holds the sealed job and sealed result.
type Confidential struct {
	Dir string // holds the guest's files and cached images
	// plain starts the guest without memory encryption. Tests only: such a guest
	// has no report, so no customer gives it a key.
	plain bool
}

const (
	// guestSpareMB is what the guest's kernel and page tables need beside the job.
	guestSpareMB = 512
	// unlockWait is how long the customer's computer has to check the evidence.
	unlockWait = 10 * time.Minute
	// A cached image not used for this long is deleted.
	imageKept = 7 * 24 * time.Hour
)

var guestFiles = []string{"OVMF.fd", "vmlinuz", "initrd"}

// Prepare checks that this machine can run confidential jobs, and says what the
// owner has to change if not.
func (c Confidential) Prepare(ctx context.Context) error {
	if goruntime.GOOS != "linux" || goruntime.GOARCH != "amd64" {
		return errors.New("confidential jobs need Linux on an AMD EPYC server")
	}
	if v, _ := os.ReadFile("/sys/module/kvm_amd/parameters/sev_snp"); !strings.ContainsAny(string(v), "Y1") {
		return errors.New("AMD SEV-SNP is not on: enable it in the BIOS, and use Linux 6.11 or newer")
	}
	if v, err := os.ReadFile("/sys/devices/system/cpu/smt/active"); err != nil || strings.TrimSpace(string(v)) != "0" {
		return errors.New("hyperthreading (SMT) is on: turn it off in the BIOS")
	}
	for _, dev := range []string{"/dev/kvm", "/dev/sev"} {
		f, err := os.OpenFile(dev, os.O_RDWR, 0)
		if err != nil {
			return fmt.Errorf("this user cannot use %s (join the kvm group, or allow it with a udev rule): %w", dev, err)
		}
		f.Close()
	}
	out, err := exec.CommandContext(ctx, "qemu-system-x86_64", "-object", "sev-snp-guest,help").CombinedOutput()
	if err != nil || !strings.Contains(string(out), "kernel-hashes") {
		return errors.New("confidential jobs need QEMU 9.1 or newer (qemu-system-x86_64)")
	}
	known, err := confidential.Published()
	if err != nil {
		return err
	}
	if len(known.Guests) == 0 {
		return errors.New("this version has no confidential guest yet")
	}
	for _, name := range guestFiles {
		raw, err := os.ReadFile(filepath.Join(c.Dir, name))
		if err != nil {
			return fmt.Errorf("the confidential guest is not installed: %w", err)
		}
		if sum := sha256.Sum256(raw); hex.EncodeToString(sum[:]) != known.Guests[0].Files[name] {
			return fmt.Errorf("%s is not the published file; customers would refuse this machine", name)
		}
	}
	return nil
}

// Evidence starts an empty guest and returns what a customer would be shown.
func (c Confidential) Evidence(ctx context.Context) (confidential.Evidence, error) {
	var e confidential.Evidence
	seen := errors.New("seen")
	dir, err := os.MkdirTemp(c.Dir, "check-")
	if err != nil {
		return e, err
	}
	defer os.RemoveAll(dir)
	empty := filepath.Join(dir, "empty")
	if err := os.WriteFile(empty, make([]byte, 512), 0o600); err != nil {
		return e, err
	}
	_, err = c.boot(ctx, dir, empty, empty, 1, guestSpareMB, 1<<20, func(_ context.Context, raw []byte) ([]byte, error) {
		return nil, errors.Join(json.Unmarshal(raw, &e), seen)
	})
	if !errors.Is(err, seen) {
		return e, err
	}
	return e, nil
}

// Run starts a virtual machine for one sealed job.
func (c Confidential) Run(ctx context.Context, s Spec) (string, error) {
	switch {
	case s.Unlock == nil:
		return "", errors.New("this machine runs confidential jobs only")
	case s.GPUs > 0, s.Network, s.Serve, s.Cluster, s.ModelDir != "", s.VolumeDir != "":
		return "", errors.New("confidential machines run batch jobs only, without a network, GPU, model or volume")
	case s.CPU < 1 || s.CPU > confidential.MaxCPU:
		return "", fmt.Errorf("a confidential job can have at most %d CPUs", confidential.MaxCPU)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	fcRunning.Store(s.Name, cancel)
	defer fcRunning.Delete(s.Name)

	image, unpacked, err := c.image(ctx, s.Image)
	if err != nil {
		return "", err
	}
	work, err := os.MkdirTemp(c.Dir, "vm-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(work)
	input := filepath.Join(s.InDir, "input")
	st, err := os.Stat(input)
	if err != nil {
		return "", err
	}
	most := int64(maxResult)
	if s.MaxResult > 0 {
		most = s.MaxResult
	}
	mem := s.MemMB + int(unpacked>>20) + int(st.Size()>>20) + guestSpareMB
	size, err := c.boot(ctx, work, image, input, s.CPU, mem, most, s.Unlock)
	if err != nil {
		return "", err
	}
	in, err := os.Open(filepath.Join(work, "out.img"))
	if err != nil {
		return "", err
	}
	defer in.Close()
	out, err := os.Create(filepath.Join(s.OutDir, "result"))
	if err != nil {
		return "", err
	}
	_, err = io.CopyN(out, in, size)
	return "", errors.Join(err, out.Close())
}

// boot runs one guest to its end and returns the size of the sealed result it
// left in work/out.img.
func (c Confidential) boot(ctx context.Context, work, image, input string, cpus, memMB int, most int64,
	unlock func(context.Context, []byte) ([]byte, error)) (int64, error) {
	st, err := os.Stat(input)
	if err != nil {
		return 0, err
	}
	// A disk is a whole number of sectors; the guest is told the real size.
	if st.Size()%512 != 0 {
		if err := os.Truncate(input, (st.Size()/512+1)*512); err != nil {
			return 0, err
		}
	}
	output, port := filepath.Join(work, "out.img"), filepath.Join(work, "port")
	if err := os.WriteFile(output, nil, 0o600); err != nil {
		return 0, err
	}
	if err := os.Truncate(output, (most/512+1)*512); err != nil { // sparse
		return 0, err
	}
	l, err := net.Listen("unix", port)
	if err != nil {
		return 0, err
	}
	defer l.Close()
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	var console tail
	cmd := exec.CommandContext(ctx, "qemu-system-x86_64", c.arguments(image, input, output, port, cpus, memMB)...)
	cmd.Stdout, cmd.Stderr, cmd.WaitDelay = &console, &console, waitDelay
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	ended := make(chan error, 1)
	go func() {
		err := cmd.Wait()
		l.Close() // it will not call any more
		ended <- err
	}()
	started, size, err := converse(ctx, l, st.Size(), unlock)
	if err != nil {
		timedOut := ctx.Err()
		stop()
		<-ended
		if started && timedOut != nil {
			return 0, Failed{timedOut}
		}
		if last := lastLine(console.b); last != "" && !started {
			err = fmt.Errorf("%w: %s", err, last)
		}
		return 0, err
	}
	stop() // it has nothing left to do
	<-ended
	if size < 0 || size > most {
		return 0, Failed{errors.New("the result is larger than allowed")}
	}
	return size, nil
}

// converse is the host's side of guest.Message. started says the customer has
// given the key, so what follows is the job's own doing.
func converse(ctx context.Context, l net.Listener, size int64, unlock func(context.Context, []byte) ([]byte, error)) (started bool, result int64, err error) {
	conn, err := l.Accept()
	if err != nil {
		return false, 0, errors.New("the confidential virtual machine did not start")
	}
	defer conn.Close()
	defer context.AfterFunc(ctx, func() { conn.Close() })()
	// The guest runs the customer's program: read no more than it needs.
	say, hear := json.NewEncoder(conn), json.NewDecoder(io.LimitReader(conn, 2*confidential.MaxEvidence))
	if err := say.Encode(guest.Message{Size: size}); err != nil {
		return false, 0, err
	}
	var m guest.Message
	if err := hear.Decode(&m); err != nil {
		return false, 0, errors.New("the confidential virtual machine stopped before it could show its evidence")
	}
	if m.Error != "" {
		return false, 0, fmt.Errorf("the confidential virtual machine: %.300q", m.Error)
	}
	waiting, stop := context.WithTimeout(ctx, unlockWait)
	defer stop()
	key, err := unlock(waiting, m.Evidence)
	if err != nil {
		if errors.Is(waiting.Err(), context.DeadlineExceeded) {
			err = Failed{errors.New("the customer's computer did not send the job's key in time; keep mesh running until the job is done")}
		}
		return false, 0, err
	}
	if err := say.Encode(guest.Message{Key: key}); err != nil {
		return false, 0, err
	}
	m = guest.Message{}
	if err := hear.Decode(&m); err != nil {
		return true, 0, errors.New("the confidential virtual machine stopped without a result")
	}
	if m.Error != "" {
		return true, 0, fmt.Errorf("the confidential virtual machine: %.300q", m.Error)
	}
	return true, m.Size, nil
}

func (c Confidential) arguments(image, input, output, port string, cpus, memMB int) []string {
	mem := strconv.Itoa(memMB) + "M"
	// A comma separates QEMU's options, so one in a path is written twice.
	quote := func(path string) string { return strings.ReplaceAll(path, ",", ",,") }
	a := []string{"-nodefaults", "-no-user-config", "-display", "none", "-serial", "stdio", "-no-reboot",
		"-sandbox", "on,obsolete=deny,elevateprivileges=deny,spawn=deny,resourcecontrol=deny",
		"-smp", strconv.Itoa(cpus), "-m", mem,
		"-kernel", filepath.Join(c.Dir, "vmlinuz"), "-initrd", filepath.Join(c.Dir, "initrd"), "-append", confidential.CommandLine,
		"-chardev", "socket,id=port,path=" + quote(port), "-device", "virtio-serial-pci,disable-legacy=on", "-device", "virtserialport,chardev=port,name=mesh"}
	if c.plain {
		a = append(a, "-machine", "q35", "-cpu", "max")
	} else {
		a = append(a, "-enable-kvm", "-cpu", confidential.CPUModel, "-bios", filepath.Join(c.Dir, "OVMF.fd"),
			"-machine", "q35,confidential-guest-support=sev,memory-backend=ram",
			"-object", "memory-backend-memfd,id=ram,share=true,prealloc=false,size="+mem,
			"-object", fmt.Sprintf("sev-snp-guest,id=sev,policy=%#x,cbitpos=51,reduced-phys-bits=1,kernel-hashes=on", confidential.Policy))
	}
	// The order gives the guest's names: vda, vdb, vdc.
	for i, d := range []struct{ path, readOnly string }{{image, "on"}, {input, "on"}, {output, "off"}} {
		id := "disk" + strconv.Itoa(i)
		a = append(a, "-drive", "if=none,format=raw,id="+id+",readonly="+d.readOnly+",file="+quote(d.path),
			"-device", "virtio-blk-pci,disable-legacy=on,drive="+id)
	}
	return a
}

// image returns the archive of an image and its unpacked size, fetching it once.
func (c Confidential) image(ctx context.Context, name string) (string, int64, error) {
	_, _, digest, err := confidential.ParseImage(name)
	if err != nil {
		return "", 0, err
	}
	cache := filepath.Join(c.Dir, "images")
	if err := os.MkdirAll(cache, 0o700); err != nil {
		return "", 0, err
	}
	old, err := os.ReadDir(cache)
	if err != nil {
		return "", 0, err
	}
	start := strings.TrimPrefix(digest, "sha256:") + "-"
	for _, e := range old {
		path := filepath.Join(cache, e.Name())
		if size, err := strconv.ParseInt(strings.TrimPrefix(e.Name(), start), 10, 64); err == nil && strings.HasPrefix(e.Name(), start) {
			now := time.Now()
			return path, size, os.Chtimes(path, now, now)
		}
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > imageKept {
			_ = os.Remove(path)
		}
	}
	part, err := os.CreateTemp(cache, "part-")
	if err != nil {
		return "", 0, err
	}
	defer os.Remove(part.Name())
	defer part.Close()
	size, err := confidential.Fetch(ctx, http.DefaultClient, name, part)
	if err != nil {
		return "", 0, fmt.Errorf("fetching the image: %w", err)
	}
	end, err := part.Seek(0, io.SeekEnd)
	if err != nil {
		return "", 0, err
	}
	if err := errors.Join(part.Truncate((end/512+1)*512), part.Close()); err != nil {
		return "", 0, err
	}
	path := filepath.Join(cache, start+strconv.FormatInt(size, 10))
	return path, size, os.Rename(part.Name(), path)
}

func (Confidential) Stop(ctx context.Context, name string) error {
	return Firecracker{}.Stop(ctx, name)
}

func (Confidential) Stats(ctx context.Context, name string) (Stats, error) {
	return Firecracker{}.Stats(ctx, name)
}
