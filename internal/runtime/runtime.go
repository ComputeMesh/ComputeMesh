// Package runtime runs one job in isolation.
package runtime

import (
	"context"
	"errors"
	"os/exec"
)

// helperImage does small chores beside a job. Pinned, so it is always the same.
const helperImage = "busybox:1.37@sha256:5b0da975d434fb4475a57a353c505122dffbe8b066b7414a3a4391e20bc41028"

// Failed is an error of a job whose program had started: a crash, a wrong
// result or running out of time. Any other error is the machine's.
type Failed struct{ Err error }

func (f Failed) Error() string { return f.Err.Error() }
func (f Failed) Unwrap() error { return f.Err }

// blame marks an error of the command that ran the job's program, unless its
// exit code is one the tool itself uses for its own trouble.
func blame(err error, own ...int) error {
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() < 0 {
		return err
	}
	for _, code := range own {
		if exit.ExitCode() == code {
			return err
		}
	}
	return Failed{err}
}

// lockdown returns the isolation flags of a job container.
func lockdown(network bool, gpus int) []string {
	a := []string{"--cap-drop", "ALL", "--security-opt", "no-new-privileges"}
	if network {
		return append(a, "--pids-limit", "2048")
	}
	pids := "256"
	if gpus > 0 { // the libraries of a graphics card start many threads
		pids = "1024"
	}
	return append(a, "--network", "none", "--read-only", "--pids-limit", pids, "--user", "65534:65534")
}

// shell says whether a job's command is a shell script. It then replaces the
// image's own start program, which would take it for its arguments.
func shell(command []string) bool { return len(command) > 1 && command[0] == "sh" }

// Images of the machine's check of itself. The second is for graphics cards, whose
// tools need the usual C library.
const (
	CheckImage    = "alpine:3.23@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2"
	CheckImageGPU = "ubuntu:24.04@sha256:541f4bc68ba6724c7bbf055e3f8e9fd1be134f690a5521a22e7904249ed82f09"
)

type Spec struct {
	Name    string
	Image   string
	Command []string
	Env     []string
	CPU     int
	MemMB   int
	DiskMB  int    // the largest file a container may write; 0 is no limit
	GPUs    int    // NVIDIA GPUs; Docker on Linux only
	InDir   string // mounted read-only at /in
	OutDir  string // mounted at /out
	// MaxResult is the largest result in bytes; 0 means the usual 100 MB.
	MaxResult int64
	// ModelDir holds a model file, mounted read-only at /model.
	ModelDir  string
	ModelFile string
	// VolumeDir holds the job's volume, mounted at /data. Containers only.
	VolumeDir string
	// Serve keeps a server running: it gets a scratch /tmp.
	Serve bool
	Web   bool // the agent will Connect to it
	// Network is for CI builds on the owner's own machine: network access and a
	// writable filesystem, as the image's own user.
	Network bool
	// Wired names the helper whose closed network the job joins: see Docker.Wire.
	Wired string
	// Cluster runs Kubernetes instead of a container, until ctx ends. VM only.
	Cluster bool
	// Ready hands over the cluster's kubeconfig.
	Ready func(kubeconfig string) error
	// Unlock sends a confidential virtual machine's evidence to the customer and
	// waits for the job's key, encrypted for that virtual machine.
	Unlock func(ctx context.Context, evidence []byte) (key []byte, err error)
}

type Stats struct{ Running bool }

// Runtime is implemented by Docker now and by Kata before anyone else's code runs.
type Runtime interface {
	Run(ctx context.Context, s Spec) (logs string, err error)
	Stop(ctx context.Context, name string) error
	Stats(ctx context.Context, name string) (Stats, error)
}
