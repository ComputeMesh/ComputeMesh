package runtime

import (
	"context"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
)

// Build is an image to build on this machine from the given files.
type Build struct {
	Image string
	Files fs.FS // a folder with a Dockerfile
}

// Cache builds and pulls images ahead of time, so jobs, and the models inside
// their images, do not wait for a download.
func (Docker) Cache(ctx context.Context, builds []Build, pull []string) error {
	for _, b := range builds {
		if exec.CommandContext(ctx, "docker", "image", "inspect", b.Image).Run() == nil {
			continue
		}
		dir, err := os.MkdirTemp("", "mesh-build-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		if err := os.CopyFS(dir, b.Files); err != nil {
			return err
		}
		cmd := exec.CommandContext(ctx, "docker", "build", "-t", b.Image, dir)
		cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
		if err := cmd.Run(); err != nil {
			return err
		}
	}
	for _, image := range pull {
		cmd := exec.CommandContext(ctx, "docker", "pull", "--quiet", "--", image)
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return err
		}
	}
	return nil
}

// Cache does the same inside the base VM, which every job's VM is cloned from.
func (VM) Cache(ctx context.Context, builds []Build, pull []string) error {
	if len(builds)+len(pull) == 0 {
		return nil
	}
	if err := lima(ctx, nil, io.Discard, "start", "--tty=false", baseVM); err != nil {
		return err
	}
	defer func() { _ = lima(context.Background(), nil, io.Discard, "stop", baseVM) }()
	guest := func(stdin io.Reader, args ...string) error {
		return lima(ctx, stdin, io.Discard, append([]string{"shell", "--workdir", "/", baseVM}, args...)...)
	}
	for _, b := range builds {
		if guest(nil, "sudo", "nerdctl", "image", "inspect", b.Image) == nil {
			continue
		}
		dir := "/tmp/" + filepath.Base(b.Image)
		if err := guest(nil, "mkdir", "-p", dir); err != nil {
			return err
		}
		names, err := fs.Glob(b.Files, "*")
		if err != nil {
			return err
		}
		for _, name := range names {
			f, err := b.Files.Open(name)
			if err != nil {
				return err
			}
			// The names are ours, from the files built into the agent.
			err = guest(f, "sh", "-c", "cat > "+dir+"/"+name)
			f.Close()
			if err != nil {
				return err
			}
		}
		if err := guest(nil, "sudo", "nerdctl", "build", "-t", b.Image, dir); err != nil {
			return err
		}
	}
	for _, image := range pull {
		if guest(nil, "sudo", "nerdctl", "image", "inspect", image) == nil {
			continue
		}
		if err := guest(nil, "sudo", "nerdctl", "pull", "--quiet", image); err != nil {
			return err
		}
	}
	return nil
}
