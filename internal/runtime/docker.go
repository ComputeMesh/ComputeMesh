package runtime

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
)

// Docker shares the host kernel, so without a Sandbox it is for your own trusted
// code only. Sandbox "runsc" runs each job under gVisor instead.
type Docker struct{ Sandbox string }

const maxLog = 64 << 10

// tail keeps the last maxLog bytes so a noisy job cannot exhaust host memory.
type tail struct{ b []byte }

func (t *tail) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if len(t.b) > maxLog {
		t.b = append(t.b[:0], t.b[len(t.b)-maxLog:]...)
	}
	return len(p), nil
}

func args(s Spec) []string {
	a := []string{"run", "--rm", "--name", s.Name,
		"--cpus", fmt.Sprint(s.CPU),
		"--memory", fmt.Sprintf("%dm", s.MemMB),
		"--memory-swap", fmt.Sprintf("%dm", s.MemMB),
		"-v", s.InDir + ":/in:ro", "-v", s.OutDir + ":/out"}
	if s.VolumeDir != "" {
		a = append(a, "-v", s.VolumeDir+":/data")
	}
	if s.Web {
		a = append(a, "-v", relayVolume+":"+relayDir+":ro")
	}
	a = append(a, lockdown(s.Network, s.GPUs)...)
	if s.Wired != "" {
		a = wireNetwork(a, s.Wired)
	}
	// What a job prints is read as it comes; a copy kept by Docker could fill the disk.
	a = append(a, "--log-driver", "none")
	if s.DiskMB > 0 && !s.Network {
		a = append(a, "--ulimit", fmt.Sprintf("fsize=%d", int64(s.DiskMB)<<20))
	}
	a = append(a, extras(s, s.ModelDir)...)
	if s.GPUs > 0 {
		a = append(a, "--gpus", fmt.Sprint(s.GPUs))
	}
	for _, e := range s.Env {
		a = append(a, "-e", e)
	}
	command := s.Command
	if shell(command) {
		a, command = append(a, "--entrypoint", command[0]), command[1:]
	}
	a = append(a, "--", s.Image)
	return append(a, command...)
}

// Verify checks that the sandbox is really gVisor, not just a runtime with its name.
func extras(s Spec, modelDir string) []string {
	var a []string
	if modelDir != "" {
		a = append(a, "-v", modelDir+":/model:ro", "-e", "MODEL=/model/"+s.ModelFile)
	}
	if s.Serve {
		a = append(a, "--tmpfs", "/tmp:size=512m")
	}
	return a
}

// Exec runs a command inside a running job's container.
func (Docker) Exec(ctx context.Context, name string, stdin io.Reader, stdout io.Writer, args ...string) error {
	cmd := exec.CommandContext(ctx, "docker", append([]string{"exec", "-i", name}, args...)...)
	cmd.Stdin, cmd.Stdout, cmd.WaitDelay = stdin, stdout, waitDelay
	return cmd.Run()
}

func (d Docker) Verify(ctx context.Context) error {
	out, err := exec.CommandContext(ctx, "docker", "run", "--rm", "--runtime="+d.Sandbox,
		"--network", "none", "--cap-add", "SYSLOG", CheckImage, "dmesg").CombinedOutput()
	if err != nil {
		return fmt.Errorf("cannot run a gVisor container: %w: %s", err, out)
	}
	if !strings.Contains(string(out), "gVisor") {
		return fmt.Errorf("the %q Docker runtime is not gVisor", d.Sandbox)
	}
	return nil
}

// VerifyGPU checks that a sandboxed container can really use a GPU.
func (d Docker) VerifyGPU(ctx context.Context) error {
	out, err := exec.CommandContext(ctx, "docker", "run", "--rm", "--runtime="+d.Sandbox, "--gpus", "1",
		"--network", "none", CheckImageGPU, "nvidia-smi", "-L").CombinedOutput()
	if err != nil {
		return fmt.Errorf("gVisor cannot use the GPU (is runsc set up with --nvproxy?): %w: %s", err, out)
	}
	return nil
}

func (d Docker) command(s Spec) []string {
	a := args(s)
	if d.Sandbox != "" {
		a = append([]string{a[0], "--runtime=" + d.Sandbox}, a[1:]...)
	}
	return a
}

func (d Docker) Run(ctx context.Context, s Spec) (string, error) {
	if s.Cluster {
		return "", errors.New("clusters need the VM runtime")
	}
	if s.Web {
		// Nothing of the customer's runs with this volume writable.
		if out, err := exec.CommandContext(ctx, "docker", relayArgs(relayVolume)...).CombinedOutput(); err != nil {
			return "", fmt.Errorf("preparing the way to the web app: %w: %s", err, out)
		}
	}
	cmd := exec.CommandContext(ctx, "docker", d.command(s)...)
	var out tail
	cmd.Stdout, cmd.Stderr = &out, &out
	// Killing the CLI does not stop the container, so remove it explicitly.
	began := false
	cmd.Cancel = func() error {
		// Out of time while the image is still downloading is not the job's doing.
		st, _ := d.Stats(context.Background(), s.Name)
		began = st.Running
		_ = d.Stop(context.Background(), s.Name)
		return cmd.Process.Kill()
	}
	cmd.WaitDelay = waitDelay
	err := cmd.Run()
	if ctx.Err() == nil {
		err = blame(err, 125) // 125: Docker could not start it
	} else if err != nil && began {
		err = Failed{err}
	}
	return strings.ToValidUTF8(strings.ReplaceAll(string(out.b), "\x00", ""), "?"), err
}

func (Docker) Stop(ctx context.Context, name string) error {
	return exec.CommandContext(ctx, "docker", "rm", "-f", name).Run()
}

// chore runs a small command as root in a container that sees only dir. A job's
// files belong to its unprivileged user, so the agent alone cannot always read
// or delete them.
func (d Docker) chore(ctx context.Context, dir, mode, command string) ([]byte, error) {
	// gVisor's own threads count towards the limit too, more of them on more processors.
	a := []string{"run", "--rm", "--network", "none", "--read-only", "--log-driver", "none", "--security-opt", "no-new-privileges",
		"--cap-drop", "ALL", "--cap-add", "DAC_OVERRIDE", "--cap-add", "FOWNER", "--memory", "256m", "--pids-limit", "2048", "-v", dir + ":/x" + mode}
	if d.Sandbox != "" {
		a = append(a, "--runtime="+d.Sandbox)
	}
	out, err := exec.CommandContext(ctx, "docker", append(a, helperImage, "sh", "-c", command)...).Output()
	var failed *exec.ExitError
	if errors.As(err, &failed) {
		err = fmt.Errorf("%w: %s", err, lastLine(failed.Stderr))
	}
	return out, err
}

// Used is how many bytes dir takes on the disk, whoever owns what is in it.
func (d Docker) Used(ctx context.Context, dir string) (int64, error) {
	out, err := d.chore(ctx, dir, ":ro", "du -sk /x | cut -f1")
	if err != nil {
		return 0, err
	}
	kb, err := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
	return kb << 10, err
}

// Open lets the agent read and delete everything a finished job left in dir.
func (d Docker) Open(ctx context.Context, dir string) error {
	_, err := d.chore(ctx, dir, "", "chmod -R a+rwX /x")
	return err
}

// Volumes says containers here can mount one.
func (Docker) Volumes() bool { return true }

// Warn sends the job SIGTERM: it may save its work before the machine is
// reclaimed. A program that does not handle the signal carries on until then.
func (Docker) Warn(ctx context.Context, name string) error {
	return exec.CommandContext(ctx, "docker", "kill", "--signal=TERM", name).Run()
}

func (Docker) Stats(ctx context.Context, name string) (Stats, error) {
	out, err := exec.CommandContext(ctx, "docker", "inspect", "-f", "{{.State.Running}}", name).Output()
	if err != nil {
		return Stats{}, err
	}
	return Stats{Running: strings.TrimSpace(string(out)) == "true"}, nil
}

// Shell opens a shell, or runs command, inside a job's container.
func (Docker) Shell(ctx context.Context, name string, tty bool, command string) *exec.Cmd {
	return exec.CommandContext(ctx, "docker", shellArgs(tty, name, command)...)
}

func shellArgs(tty bool, name, command string) []string {
	a := []string{"exec", "-i"}
	if tty {
		a = append(a, "-t", "-e", "TERM=xterm-256color")
	}
	a = append(a, name, "sh")
	if command != "" {
		a = append(a, "-c", command)
	}
	return a
}
