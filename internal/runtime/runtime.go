// Package runtime runs one job in isolation.
package runtime

import "context"

// lockdown returns the isolation flags of a job container.
func lockdown(network bool) []string {
	a := []string{"--cap-drop", "ALL", "--security-opt", "no-new-privileges"}
	if network {
		return append(a, "--pids-limit", "2048")
	}
	return append(a, "--network", "none", "--read-only", "--pids-limit", "256", "--user", "65534:65534")
}

type Spec struct {
	Name    string
	Image   string
	Command []string
	Env     []string
	CPU     int
	MemMB   int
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
	// Network is for CI builds on the owner's own machine: network access and a
	// writable filesystem, as the image's own user.
	Network bool
	// Cluster runs Kubernetes instead of a container, until ctx ends. VM only.
	Cluster bool
	// Ready hands over the cluster's kubeconfig.
	Ready func(kubeconfig string) error
}

type Stats struct{ Running bool }

// Runtime is implemented by Docker now and by Kata before anyone else's code runs.
type Runtime interface {
	Run(ctx context.Context, s Spec) (logs string, err error)
	Stop(ctx context.Context, name string) error
	Stats(ctx context.Context, name string) (Stats, error)
}
