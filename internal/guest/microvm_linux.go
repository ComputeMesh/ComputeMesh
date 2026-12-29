package guest

import (
	"archive/tar"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// MicroVM is the first and only program inside a Firecracker microVM. It runs
// one job as an unprivileged user, writes what came out and powers off.
func MicroVM() {
	if os.Getpid() != 1 {
		return // never on a real machine
	}
	logs := &tail{}
	status := Status{Exit: -1}
	spec, err := guestPrepare()
	if err == nil {
		status, err = guestRun(spec, logs)
	}
	if err != nil {
		status.Error = "inside the microVM: " + err.Error()
	}
	if err := guestReport(spec, status, logs.b); err != nil {
		os.Stdout.WriteString("report: " + err.Error() + "\n")
	}
	syscall.Sync()
	// With reboot=k this ends the firecracker process.
	_ = syscall.Reboot(syscall.LINUX_REBOOT_CMD_RESTART)
	select {}
}

const safeMount = syscall.MS_NOSUID | syscall.MS_NODEV

// guestMounts sets up what a job sees beside its image, below root.
func guestMounts(root string) error {
	const safe = safeMount
	mounts := []struct {
		kind, at, data string
		flags          uintptr
	}{
		{"proc", "/proc", "", safe | syscall.MS_NOEXEC},
		{"sysfs", "/sys", "", safe | syscall.MS_NOEXEC},
		{"devtmpfs", "/dev", "", syscall.MS_NOSUID},
		{"cgroup2", "/sys/fs/cgroup", "", safe | syscall.MS_NOEXEC},
		{"tmpfs", "/tmp", "mode=1777,size=50%", safe},
		{"tmpfs", "/in", "mode=0755,size=90%", safe},
		{"tmpfs", "/out", "mode=1777,size=50%", safe},
	}
	for _, m := range mounts {
		// The kernel may have mounted /dev already.
		if err := syscall.Mount(m.kind, root+m.at, m.kind, m.flags, m.data); err != nil && !errors.Is(err, syscall.EBUSY) {
			return errors.New("mounting " + m.at + ": " + err.Error())
		}
	}
	return nil
}

func guestPrepare() (spec Spec, err error) {
	if err := guestMounts(""); err != nil {
		return spec, err
	}
	disk, err := os.Open("/dev/vdb")
	if err != nil {
		return spec, err
	}
	defer disk.Close()
	r := tar.NewReader(disk)
	for {
		h, err := r.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return spec, err
		}
		if h.Name == "spec.json" {
			if err := json.NewDecoder(r).Decode(&spec); err != nil {
				return spec, err
			}
			continue
		}
		// The host wrote these names: in/input and model/<file>. A model is put
		// under /in's tmpfs and linked, since the root disk is read-only.
		to := filepath.Join("/in", strings.TrimPrefix(filepath.Clean(h.Name), "in/"))
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return spec, err
		}
		f, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o444)
		if err != nil {
			return spec, err
		}
		_, err = io.Copy(f, r)
		if err := errors.Join(err, f.Close()); err != nil {
			return spec, err
		}
	}
	if err := syscall.Mount("", "/in", "", safeMount|syscall.MS_REMOUNT|syscall.MS_RDONLY, ""); err != nil {
		return spec, err
	}
	if _, err := os.Stat("/in/model"); err == nil {
		if err := syscall.Mount("/in/model", "/model", "", syscall.MS_BIND, ""); err != nil {
			return spec, err
		}
	}
	return spec, nil
}

func guestRun(spec Spec, logs io.Writer) (status Status, err error) {
	status.Exit = -1
	if len(spec.Command) == 0 {
		return status, errors.New("the image names no command, and the job gives none")
	}
	// Limits are the job's own, whatever room the microVM has to spare.
	const group = "/sys/fs/cgroup/job"
	if err := os.WriteFile("/sys/fs/cgroup/cgroup.subtree_control", []byte("+memory +pids"), 0o644); err != nil {
		return status, err
	}
	if err := os.Mkdir(group, 0o755); err != nil {
		return status, err
	}
	for file, value := range map[string]string{"memory.max": strconv.Itoa(spec.MemMB << 20), "pids.max": "256"} {
		if err := os.WriteFile(filepath.Join(group, file), []byte(value), 0o644); err != nil {
			return status, err
		}
	}
	dir, err := os.Open(group)
	if err != nil {
		return status, err
	}
	defer dir.Close()

	env := append([]string{"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin", "HOME=/tmp"}, spec.Env...)
	for _, e := range env {
		if value, ok := strings.CutPrefix(e, "PATH="); ok {
			os.Setenv("PATH", value) // where the command is looked for
		}
	}
	// Nothing the job starts can gain rights. The setting belongs to the thread
	// that starts it.
	runtime.LockOSThread()
	const setNoNewPrivileges = 38
	if _, _, errno := syscall.RawSyscall(syscall.SYS_PRCTL, setNoNewPrivileges, 1, 0); errno != 0 {
		return status, errno
	}
	cmd := exec.Command(spec.Command[0], spec.Command[1:]...)
	cmd.Env, cmd.Stdout, cmd.Stderr = env, logs, logs
	cmd.Dir = spec.Dir
	if cmd.Dir == "" {
		cmd.Dir = "/"
	}
	cmd.WaitDelay = waitDelay
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: 65534, Gid: 65534},
		UseCgroupFD: true, CgroupFD: int(dir.Fd())}
	err = cmd.Run()
	if events, readErr := os.ReadFile(filepath.Join(group, "memory.events")); readErr == nil {
		for _, line := range strings.Split(string(events), "\n") {
			if n, ok := strings.CutPrefix(line, "oom_kill "); ok && n != "0" {
				return status, errors.New("the job ran out of memory")
			}
		}
	}
	// Whatever the job left running ends with it, before the result is read.
	_ = os.WriteFile(filepath.Join(group, "cgroup.kill"), []byte("1"), 0o644)
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		status.Exit = exit.ExitCode()
	case err != nil:
		return status, err
	default:
		status.Exit = 0
	}
	return status, nil
}

func guestReport(spec Spec, status Status, logs []byte) error {
	disk, err := os.OpenFile("/dev/vdc", os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	defer disk.Close()
	return errors.Join(writeOutput(disk, spec, status, logs), disk.Sync())
}

// writeOutput writes what readOutput reads.
func writeOutput(to io.Writer, spec Spec, status Status, logs []byte) error {
	w := tar.NewWriter(to)
	add := func(name string, size int64, from io.Reader) error {
		if err := w.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: size, Typeflag: tar.TypeReg}); err != nil {
			return err
		}
		_, err := io.CopyN(w, from, size)
		return err
	}
	if err := add("log", int64(len(logs)), strings.NewReader(string(logs))); err != nil {
		return err
	}
	// The result: only a regular file, never something a link points at.
	var result *os.File
	st, err := os.Lstat("/out/result")
	switch {
	case status.Exit != 0 || errors.Is(err, os.ErrNotExist):
	case err != nil || !st.Mode().IsRegular():
		status.Error = "/out/result is not a usable file"
	case st.Size() > spec.Result:
		status.Error = "result is larger than allowed"
	default:
		if result, err = os.OpenFile("/out/result", os.O_RDONLY|syscall.O_NOFOLLOW, 0); err != nil {
			status.Error = "/out/result cannot be read"
		}
	}
	raw, err := json.Marshal(status)
	if err != nil {
		return err
	}
	if err := add("status.json", int64(len(raw)), strings.NewReader(string(raw))); err != nil {
		return err
	}
	if result != nil {
		defer result.Close()
		if err := add("result", st.Size(), result); err != nil {
			return err
		}
	}
	return w.Close()
}

const waitDelay = 5 * time.Second

// tail keeps the end of what a job prints.
type tail struct{ b []byte }

func (t *tail) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if n := len(t.b) - MaxLog; n > 0 {
		t.b = append(t.b[:0], t.b[n:]...)
	}
	return len(p), nil
}
