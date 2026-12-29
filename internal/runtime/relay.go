package runtime

import (
	"context"
	"os/exec"
	"strconv"
)

// A job's web app listens inside its container, which has no network. The agent
// reaches it by running a small program there. Images need not bring one: a copy
// is mounted read-only, with the libraries it needs.
const (
	relayVolume = "computemesh-relay"
	relayDir    = "/.mesh"
)

// relayArgs fills at, a volume or folder, with that program.
func relayArgs(at string) []string {
	return []string{"run", "--rm", "--network", "none", "--read-only", "--security-opt", "no-new-privileges", "--cap-drop", "ALL",
		"-v", at + ":/relay", helperImage, "sh", "-c", "cp -f /bin/busybox /lib/*.so* /relay/ && cp -f /lib/ld-linux* /relay/ld"}
}

func connectArgs(name string, port int) []string {
	return []string{"exec", "-i", name, relayDir + "/ld", "--library-path", relayDir, relayDir + "/busybox", "nc", "127.0.0.1", strconv.Itoa(port)}
}

// Connect joins its stdin and stdout to a port inside a job's container.
func (Docker) Connect(ctx context.Context, name string, port int) *exec.Cmd {
	return exec.CommandContext(ctx, "docker", connectArgs(name, port)...)
}

// Connect joins its stdin and stdout to a port inside the job's container in its VM.
func (VM) Connect(ctx context.Context, name string, port int) *exec.Cmd {
	return exec.CommandContext(ctx, "limactl", append([]string{"shell", "--workdir", "/", name, "sudo", "nerdctl"}, connectArgs("job", port)...)...)
}
