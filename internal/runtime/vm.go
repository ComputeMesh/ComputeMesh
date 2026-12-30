package runtime

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"strings"
	"time"
)

// VM runs every job in its own disposable Lima VM with no host folders mounted,
// using Apple's hypervisor on macOS and QEMU with KVM on Linux.
// Inside it the job is a locked-down container without a network.
type VM struct{}

const (
	// ssh children can keep output pipes open after limactl is killed; without
	// this, cancel, pause and timeout would hang and leave the VM running.
	waitDelay  = 5 * time.Second
	baseVM     = "mesh-base"
	overheadMB = 512 // memory the guest needs on top of the job's limit
	maxResult  = 100 << 20
	guestDir   = "/var/tmp/job"
)

func lima(ctx context.Context, stdin io.Reader, stdout io.Writer, args ...string) error {
	cmd := exec.CommandContext(ctx, "limactl", args...)
	cmd.WaitDelay = waitDelay
	var errOut tail
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, &errOut
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("limactl %s: %w: %s", args[0], err, lastLine(errOut.b))
	}
	return nil
}

func lastLine(b []byte) string {
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	return lines[len(lines)-1]
}

// hypervisor picks the Lima VM type and checks the host can really run it.
func hypervisor(goos, kvm string) (string, error) {
	switch goos {
	case "darwin":
		return "vz", nil
	case "linux":
		// Without KVM, QEMU would emulate the CPU and be far too slow.
		f, err := os.OpenFile(kvm, os.O_RDWR, 0)
		if err != nil {
			return "", fmt.Errorf("the VM runtime needs KVM (is %s there, and are you in the kvm group?): %w", kvm, err)
		}
		return "qemu", f.Close()
	}
	return "", fmt.Errorf("the VM runtime does not support %s", goos)
}

// Prepare builds the base image once and removes VMs left over from a crash.
func (v VM) Prepare(ctx context.Context) error {
	vmType, err := hypervisor(goruntime.GOOS, "/dev/kvm")
	if err != nil {
		return err
	}
	var list strings.Builder
	if err := lima(ctx, nil, &list, "list", "--quiet"); err != nil {
		return fmt.Errorf("is Lima installed (https://lima-vm.io)? %w", err)
	}
	found := false
	for _, name := range strings.Fields(list.String()) {
		switch {
		case name == baseVM:
			found = true
		case strings.HasPrefix(name, "mesh-lease-"):
			if err := v.Stop(ctx, name); err != nil {
				return err
			}
		}
	}
	if found {
		return nil
	}
	if err := lima(ctx, nil, io.Discard, "start", "--tty=false", "--name="+baseVM, "--vm-type="+vmType,
		"--mount-none", "--containerd=system", "--cpus=1", "--memory=1", "--disk=10", "template:default"); err != nil {
		return err
	}
	return lima(ctx, nil, io.Discard, "stop", baseVM)
}

// vmMemory is the VM's size in GiB, written exactly: the hypervisor refuses a
// size that is not a whole number of MiB.
func vmMemory(jobMB int) string {
	return strconv.FormatFloat(float64(jobMB+overheadMB)/1024, 'f', -1, 64)
}

func containerArgs(s Spec) []string {
	a := []string{"sudo", "nerdctl", "run", "--rm", "--name", "job",
		"--cpus", fmt.Sprint(s.CPU),
		"--memory", fmt.Sprintf("%dm", s.MemMB),
		"-v", guestDir + "/in:/in:ro", "-v", guestDir + "/out:/out",
	}
	if s.Web {
		a = append(a, "-v", guestDir+"/relay:"+relayDir+":ro")
	}
	a = append(a, lockdown(s.Network, 0)...)
	modelDir := ""
	if s.ModelDir != "" {
		modelDir = guestDir + "/model"
	}
	a = append(a, extras(s, modelDir)...)
	for _, e := range s.Env {
		a = append(a, "-e", e)
	}
	command := s.Command
	if shell(command) {
		a, command = append(a, "--entrypoint", command[0]), command[1:]
	}
	a = append(a, s.Image)
	return append(a, command...)
}

// limited fails once more than left bytes are written, protecting the host disk.
type limited struct {
	w    io.Writer
	left int64
}

func (l *limited) Write(p []byte) (int, error) {
	if int64(len(p)) > l.left {
		return 0, errors.New("result is larger than 100 MB")
	}
	l.left -= int64(len(p))
	return l.w.Write(p)
}

func (v VM) Run(ctx context.Context, s Spec) (string, error) {
	if s.GPUs > 0 {
		return "", errors.New("the VM runtime has no GPU access")
	}
	// Deleting uses its own context so cancelled jobs are still cleaned up.
	defer func() { _ = v.Stop(context.Background(), s.Name) }()
	if s.Cluster {
		return v.cluster(ctx, s)
	}
	if err := lima(ctx, nil, io.Discard, "clone", "--tty=false",
		"--cpus", fmt.Sprint(s.CPU), "--memory", vmMemory(s.MemMB),
		baseVM, s.Name); err != nil {
		return "", err
	}
	if err := lima(ctx, nil, io.Discard, "start", "--tty=false", s.Name); err != nil {
		return "", err
	}
	guest := func(stdin io.Reader, stdout io.Writer, args ...string) error {
		return lima(ctx, stdin, stdout, append([]string{"shell", "--workdir", "/", s.Name}, args...)...)
	}
	input, err := os.Open(filepath.Join(s.InDir, "input"))
	if err != nil {
		return "", err
	}
	defer input.Close()
	if err := guest(input, io.Discard, "sh", "-c",
		"mkdir -p "+guestDir+"/in "+guestDir+"/out && chmod 777 "+guestDir+"/out && cat > "+guestDir+"/in/input"); err != nil {
		return "", err
	}
	if s.ModelDir != "" {
		model, err := os.Open(filepath.Join(s.ModelDir, s.ModelFile))
		if err != nil {
			return "", err
		}
		defer model.Close()
		// The name was cleaned by the agent: letters, digits, dot, dash, underscore.
		if err := guest(model, io.Discard, "sh", "-c", "mkdir -p "+guestDir+"/model && cat > "+guestDir+"/model/"+s.ModelFile); err != nil {
			return "", err
		}
	}
	// mesh.local images are built into the base VM and exist in no registry.
	if strings.HasPrefix(s.Image, "mesh.local/") {
		if err := guest(nil, io.Discard, "sudo", "nerdctl", "image", "inspect", s.Image); err != nil {
			return "", errors.New("job types are not installed here: run tools/install.sh")
		}
	} else if guest(nil, io.Discard, "sudo", "nerdctl", "image", "inspect", s.Image) != nil {
		// Images are pinned by digest, so one already here is the right one.
		if err := guest(nil, io.Discard, "sudo", "nerdctl", "pull", "--quiet", s.Image); err != nil {
			return "", err
		}
	}

	if s.Web {
		if err := guest(nil, io.Discard, append([]string{"sudo", "nerdctl"}, relayArgs(guestDir+"/relay")...)...); err != nil {
			return "", fmt.Errorf("preparing the way to the web app: %w", err)
		}
	}

	var out tail
	cmd := exec.CommandContext(ctx, "limactl", append([]string{"shell", "--workdir", "/", s.Name}, containerArgs(s)...)...)
	cmd.Stdout, cmd.Stderr = &out, &out
	cmd.WaitDelay = waitDelay
	runErr := cmd.Run()
	logs := strings.ToValidUTF8(strings.ReplaceAll(string(out.b), "\x00", ""), "?")
	if runErr != nil {
		if ctx.Err() != nil {
			return logs, Failed{runErr}
		}
		// 125 is the container tool's own trouble, 255 the connection to the VM.
		return logs, blame(runErr, 125, 255)
	}

	f, err := os.Create(filepath.Join(s.OutDir, "result"))
	if err != nil {
		return logs, err
	}
	defer f.Close() // second close below reports write errors
	// Refuse symlinks: only a regular file written by the job is returned.
	most := int64(maxResult)
	if s.MaxResult > 0 {
		most = s.MaxResult
	}
	err = guest(nil, &limited{f, most}, "sudo", "sh", "-c",
		// No result is fine; anything other than a regular file is refused.
		"f="+guestDir+"/out/result; if test -e $f || test -L $f; then test -f $f && ! test -L $f && cat $f; fi")
	if err != nil {
		return logs, Failed{fmt.Errorf("/out/result is not usable: %w", err)}
	}
	return logs, f.Close()
}

// Exec runs a command inside the job's container, in the job's own VM. Lima
// quotes each argument for the guest's shell.
func (VM) Exec(ctx context.Context, name string, stdin io.Reader, stdout io.Writer, args ...string) error {
	return lima(ctx, stdin, stdout, append([]string{"shell", "--workdir", "/", name, "sudo", "nerdctl", "exec", "-i", "job"}, args...)...)
}

// Warn sends the job SIGTERM inside its VM.
func (VM) Warn(ctx context.Context, name string) error {
	return lima(ctx, nil, io.Discard, "shell", "--workdir", "/", name, "sudo", "nerdctl", "kill", "--signal=TERM", "job")
}

func (VM) Stop(ctx context.Context, name string) error {
	return lima(ctx, nil, io.Discard, "delete", "--force", name)
}

func (VM) Stats(ctx context.Context, name string) (Stats, error) {
	var out strings.Builder
	err := lima(ctx, nil, &out, "list", "--format", "{{.Status}}", name)
	return Stats{Running: strings.TrimSpace(out.String()) == "Running"}, err
}

// Shell opens a shell, or runs command, inside the job's container in its VM.
func (VM) Shell(ctx context.Context, name string, tty bool, command string) *exec.Cmd {
	return exec.CommandContext(ctx, "limactl", append([]string{"shell", "--workdir", "/", name, "sudo", "nerdctl"}, shellArgs(tty, "job", command)...)...)
}
