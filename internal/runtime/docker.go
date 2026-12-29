package runtime

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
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
	a = append(a, lockdown(s.Network)...)
	a = append(a, extras(s, s.ModelDir)...)
	if s.GPUs > 0 {
		a = append(a, "--gpus", fmt.Sprint(s.GPUs))
	}
	for _, e := range s.Env {
		a = append(a, "-e", e)
	}
	a = append(a, "--", s.Image)
	return append(a, s.Command...)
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
		"--network", "none", "--cap-add", "SYSLOG", "alpine:3.20", "dmesg").CombinedOutput()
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
		"--network", "none", "ubuntu:24.04", "nvidia-smi", "-L").CombinedOutput()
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
	cmd := exec.CommandContext(ctx, "docker", d.command(s)...)
	var out tail
	cmd.Stdout, cmd.Stderr = &out, &out
	// Killing the CLI does not stop the container, so remove it explicitly.
	cmd.Cancel = func() error {
		_ = d.Stop(context.Background(), s.Name)
		return cmd.Process.Kill()
	}
	cmd.WaitDelay = waitDelay
	err := cmd.Run()
	return strings.ToValidUTF8(strings.ReplaceAll(string(out.b), "\x00", ""), "?"), err
}

func (Docker) Stop(ctx context.Context, name string) error {
	return exec.CommandContext(ctx, "docker", "rm", "-f", name).Run()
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
