package runtime

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"sync"
)

// Firecracker runs each job in its own microVM with no network device. The
// job's image becomes a read-only disk, its input arrives on a second disk, and
// the guest writes logs and the result to a third. It runs batch jobs only: no
// network, notebooks, model servers, clusters or GPUs.
//
// The firecracker process runs as the agent's user with its own system call
// filter; the jailer, which needs root, is not used.
type Firecracker struct {
	Dir string // holds the firecracker binary, the guest kernel and cached disks
}

const (
	guestMount = "/.mesh" // inside the guest: the init program
	guestInit  = guestMount + "/init"
	// fcOverheadMB is what the guest's kernel needs beside the job.
	fcOverheadMB = 128
	maxGuestLog  = 64 << 10
)

// guestSpec is what the host tells the program inside the microVM.
type guestSpec struct {
	Command []string `json:"command"`
	Env     []string `json:"env"`
	Dir     string   `json:"dir"`
	MemMB   int      `json:"mem_mb"`
	Result  int64    `json:"result"` // the largest result accepted
}

// guestStatus is what the guest reports back. The host trusts none of it beyond
// the job's own success.
type guestStatus struct {
	Exit  int    `json:"exit"`
	Error string `json:"error,omitempty"`
}

var fcRunning sync.Map // name → context.CancelFunc

func (f Firecracker) binary() string { return filepath.Join(f.Dir, "firecracker") }
func (f Firecracker) kernel() string { return filepath.Join(f.Dir, "vmlinux") }

// Prepare checks the host has what a microVM needs.
func (f Firecracker) Prepare(ctx context.Context) error {
	if goruntime.GOOS != "linux" {
		return errors.New("firecracker runs on Linux only")
	}
	kvm, err := os.OpenFile("/dev/kvm", os.O_RDWR, 0)
	if err != nil {
		return fmt.Errorf("firecracker needs KVM (is /dev/kvm there, and are you in the kvm group?): %w", err)
	}
	kvm.Close()
	for _, file := range []string{f.binary(), f.kernel()} {
		if _, err := os.Stat(file); err != nil {
			return fmt.Errorf("firecracker is not installed here (run the installer with -runtime firecracker): %w", err)
		}
	}
	if _, err := exec.LookPath("mkfs.ext4"); err != nil {
		return errors.New("firecracker needs mkfs.ext4 (the e2fsprogs package)")
	}
	if err := docker(ctx, io.Discard, "info"); err != nil {
		return fmt.Errorf("firecracker needs Docker to fetch job images: %w", err)
	}
	return nil
}

// Verify boots one microVM, so a machine that cannot is never listed.
func (f Firecracker) Verify(ctx context.Context) error {
	if err := f.Prepare(ctx); err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "mesh-fc-verify-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err := os.WriteFile(filepath.Join(dir, "input"), []byte("ok"), 0o600); err != nil {
		return err
	}
	logs, err := f.Run(ctx, Spec{Name: "mesh-fc-verify", Image: helperImage, Command: []string{"cp", "/in/input", "/out/result"},
		CPU: 1, MemMB: 128, InDir: dir, OutDir: dir})
	if err != nil {
		return fmt.Errorf("a test microVM did not work: %w %s", err, lastLine([]byte(logs)))
	}
	if got, err := os.ReadFile(filepath.Join(dir, "result")); err != nil || string(got) != "ok" {
		return errors.New("a test microVM returned no result")
	}
	return nil
}

func docker(ctx context.Context, stdout io.Writer, args ...string) error {
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.WaitDelay = waitDelay
	var errOut tail
	cmd.Stdout, cmd.Stderr = stdout, &errOut
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("docker %s: %w: %s", args[0], err, lastLine(errOut.b))
	}
	return nil
}

type imageConfig struct {
	ID     string `json:"Id"`
	Config struct {
		Entrypoint, Cmd, Env []string
		WorkingDir           string
	}
}

func inspect(ctx context.Context, image string) (c imageConfig, err error) {
	var out bytes.Buffer
	if docker(ctx, &out, "image", "inspect", image) != nil {
		if err = docker(ctx, io.Discard, "pull", "--quiet", image); err != nil {
			return c, err
		}
		out.Reset()
		if err = docker(ctx, &out, "image", "inspect", image); err != nil {
			return c, err
		}
	}
	var list []imageConfig
	if err = json.Unmarshal(out.Bytes(), &list); err == nil && len(list) != 1 {
		err = errors.New("unexpected image description")
	}
	if err == nil {
		c = list[0]
	}
	return c, err
}

// disk returns the image as a bootable read-only disk, building it once.
func (f Firecracker) disk(ctx context.Context, image, id string) (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	info, err := os.Stat(self)
	if err != nil {
		return "", err
	}
	cache := filepath.Join(f.Dir, "disks")
	if err := os.MkdirAll(cache, 0o700); err != nil {
		return "", err
	}
	// The disk holds a copy of this program, so an update makes a new one.
	disk := filepath.Join(cache, fmt.Sprintf("%.24s-%d-%d.ext4", strings.TrimPrefix(id, "sha256:"), info.Size(), info.ModTime().Unix()))
	if _, err := os.Stat(disk); err == nil {
		return disk, nil
	}
	work, err := os.MkdirTemp(cache, "build-")
	if err != nil {
		return "", err
	}
	defer func() {
		// Images hold read-only directories, which would stop the removal.
		_ = filepath.WalkDir(work, func(path string, d fs.DirEntry, err error) error {
			if err == nil && d.IsDir() {
				_ = os.Chmod(path, 0o700)
			}
			return nil
		})
		_ = os.RemoveAll(work)
	}()
	root, archive := filepath.Join(work, "root"), filepath.Join(work, "image.tar")
	if err := os.Mkdir(root, 0o755); err != nil {
		return "", err
	}
	var made bytes.Buffer
	if err := docker(ctx, &made, "create", "--network", "none", image, "none"); err != nil {
		return "", err
	}
	container := strings.TrimSpace(made.String())
	defer func() { _ = docker(context.Background(), io.Discard, "rm", "-f", container) }()
	if err := docker(ctx, io.Discard, "export", "-o", archive, container); err != nil {
		return "", err
	}
	if out, err := exec.CommandContext(ctx, "tar", "-xf", archive, "-C", root, "--no-same-owner", "--exclude=dev/*").CombinedOutput(); err != nil {
		return "", fmt.Errorf("unpacking the image: %w: %s", err, lastLine(out))
	}
	// Whatever the image has at these names, a link included, is removed first,
	// so nothing below can be written outside the image.
	for _, name := range []string{guestMount, "proc", "sys", "dev", "tmp", "in", "out", "model"} {
		p := filepath.Join(root, name)
		if st, err := os.Lstat(p); err == nil && (!st.IsDir() || name == guestMount) {
			if err := os.RemoveAll(p); err != nil {
				return "", err
			}
		}
		if err := os.Mkdir(p, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
			return "", err
		}
	}
	if err := copyFile(self, filepath.Join(root, guestInit), 0o755); err != nil {
		return "", err
	}
	var size int64
	if err := filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err == nil {
			size += info.Size() + 4096
		}
		return err
	}); err != nil {
		return "", err
	}
	part := filepath.Join(work, "disk.ext4")
	blocks := fmt.Sprintf("%dk", (size+size/4)/1024+32<<10)
	if out, err := exec.CommandContext(ctx, "mkfs.ext4", "-q", "-F", "-d", root, part, blocks).CombinedOutput(); err != nil {
		return "", fmt.Errorf("making the disk: %w: %s", err, lastLine(out))
	}
	return disk, os.Rename(part, disk)
}

func copyFile(from, to string, mode os.FileMode) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	defer out.Close()
	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Close()
}

// jobDisk writes the job's files as an archive the guest reads from a raw disk.
func jobDisk(path string, spec guestSpec, s Spec) (size int64, err error) {
	f, err := os.Create(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	w := tar.NewWriter(f)
	add := func(name string, from io.Reader, n int64) error {
		size += n
		if err := w.WriteHeader(&tar.Header{Name: name, Mode: 0o444, Size: n, Typeflag: tar.TypeReg}); err != nil {
			return err
		}
		_, err := io.CopyN(w, from, n)
		return err
	}
	addFile := func(name, from string) error {
		in, err := os.Open(from)
		if err != nil {
			return err
		}
		defer in.Close()
		st, err := in.Stat()
		if err != nil {
			return err
		}
		return add(name, in, st.Size())
	}
	raw, err := json.Marshal(spec)
	if err != nil {
		return 0, err
	}
	if err := add("spec.json", bytes.NewReader(raw), int64(len(raw))); err != nil {
		return 0, err
	}
	if err := addFile("in/input", filepath.Join(s.InDir, "input")); err != nil {
		return 0, err
	}
	if s.ModelDir != "" {
		// The name was cleaned by the agent: letters, digits, dot, dash, underscore.
		if err := addFile("model/"+s.ModelFile, filepath.Join(s.ModelDir, s.ModelFile)); err != nil {
			return 0, err
		}
	}
	if err := w.Close(); err != nil {
		return 0, err
	}
	// A disk is a whole number of sectors.
	end, err := f.Seek(0, io.SeekEnd)
	if err != nil {
		return 0, err
	}
	if err := f.Truncate((end/(1<<20) + 1) << 20); err != nil {
		return 0, err
	}
	return size, f.Close()
}

// readOutput takes the logs, status and result off the disk the guest wrote.
// The guest ran someone's code, so only these three names are read, each up to
// its limit, and only the result is written to the host.
func readOutput(disk io.Reader, outDir string, most int64) (logs string, status *guestStatus, err error) {
	r := tar.NewReader(disk)
	for range 3 {
		h, err := r.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return logs, status, errors.New("the microVM left no readable output")
		}
		limit := map[string]int64{"log": maxGuestLog, "status.json": 4096, "result": most}[h.Name]
		if h.Typeflag != tar.TypeReg || h.Size < 0 || h.Size > limit {
			return logs, status, fmt.Errorf("the microVM's output is not usable (%.40q)", h.Name)
		}
		switch h.Name {
		case "log":
			raw, err := io.ReadAll(r)
			if err != nil {
				return logs, status, err
			}
			logs = strings.ToValidUTF8(strings.ReplaceAll(string(raw), "\x00", ""), "?")
		case "status.json":
			status = &guestStatus{}
			if err := json.NewDecoder(r).Decode(status); err != nil {
				return logs, nil, err
			}
		case "result":
			out, err := os.Create(filepath.Join(outDir, "result"))
			if err != nil {
				return logs, status, err
			}
			_, err = io.Copy(out, r)
			if err := errors.Join(err, out.Close()); err != nil {
				return logs, status, err
			}
		}
	}
	return logs, status, nil
}

// Run boots a microVM for one job and waits for it to power off.
func (f Firecracker) Run(ctx context.Context, s Spec) (string, error) {
	switch {
	case s.GPUs > 0:
		return "", errors.New("a microVM has no GPU access")
	case s.Network, s.Serve, s.Cluster:
		return "", errors.New("microVM machines run batch jobs only, without a network")
	case strings.HasPrefix(s.Image, "mesh.local/"):
		return "", errors.New("ready-made job types are not installed on microVM machines")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	fcRunning.Store(s.Name, cancel)
	defer fcRunning.Delete(s.Name)

	image, err := inspect(ctx, s.Image)
	if err != nil {
		return "", err
	}
	root, err := f.disk(ctx, s.Image, image.ID)
	if err != nil {
		return "", err
	}
	work, err := os.MkdirTemp(f.Dir, "vm-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(work)

	// As with containers: a command replaces the image's arguments, not its entrypoint.
	command := s.Command
	if len(command) == 0 {
		command = image.Config.Cmd
	}
	command = append(append([]string{}, image.Config.Entrypoint...), command...)
	most := int64(maxResult)
	if s.MaxResult > 0 {
		most = s.MaxResult
	}
	spec := guestSpec{Command: command, Env: append(append([]string{}, image.Config.Env...), s.Env...),
		Dir: image.Config.WorkingDir, MemMB: s.MemMB, Result: most}
	input, output := filepath.Join(work, "job.img"), filepath.Join(work, "out.img")
	carried, err := jobDisk(input, spec, s)
	if err != nil {
		return "", err
	}
	out, err := os.Create(output)
	if err != nil {
		return "", err
	}
	defer out.Close()
	// Sparse: it takes only what the guest writes.
	if err := out.Truncate(most + 1<<20); err != nil {
		return "", err
	}
	type drive struct {
		ID       string `json:"drive_id"`
		Path     string `json:"path_on_host"`
		Root     bool   `json:"is_root_device"`
		ReadOnly bool   `json:"is_read_only"`
	}
	config, err := json.Marshal(map[string]any{
		"boot-source": map[string]string{"kernel_image_path": f.kernel(),
			"boot_args": "console=ttyS0 reboot=k panic=1 pci=off quiet loglevel=1 init=" + guestInit},
		// The order gives the guest's names: vda, vdb, vdc.
		"drives": []drive{{"root", root, true, true}, {"job", input, false, true}, {"out", output, false, false}},
		// The input is copied into the guest's memory, beside the job's own.
		"machine-config": map[string]any{"vcpu_count": s.CPU, "mem_size_mib": s.MemMB + fcOverheadMB + int(carried>>20) + 1},
	})
	if err != nil {
		return "", err
	}
	conf := filepath.Join(work, "vm.json")
	if err := os.WriteFile(conf, config, 0o600); err != nil {
		return "", err
	}
	var console tail
	cmd := exec.CommandContext(ctx, f.binary(), "--no-api", "--config-file", conf)
	cmd.Stdout, cmd.Stderr = &console, &console
	cmd.WaitDelay = waitDelay
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", Failed{ctx.Err()} // the microVM was running
		}
		return "", fmt.Errorf("firecracker: %w: %s", err, lastLine(console.b))
	}
	logs, status, err := readOutput(io.NewSectionReader(out, 0, most+1<<20), s.OutDir, most)
	switch {
	case err != nil:
		return logs, err
	case status == nil:
		return logs, fmt.Errorf("the microVM stopped without a result: %s", lastLine(console.b))
	case status.Error != "":
		return logs, Failed{errors.New(status.Error)}
	case status.Exit != 0:
		return logs, Failed{fmt.Errorf("exit status %d", status.Exit)}
	}
	return logs, nil
}

// Stop ends the job's microVM.
func (Firecracker) Stop(_ context.Context, name string) error {
	if cancel, ok := fcRunning.Load(name); ok {
		cancel.(context.CancelFunc)()
	}
	return nil
}

func (Firecracker) Stats(_ context.Context, name string) (Stats, error) {
	_, ok := fcRunning.Load(name)
	return Stats{Running: ok}, nil
}
