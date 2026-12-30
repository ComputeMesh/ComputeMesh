package agent

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

// keptModels holds the model files whose jobs asked to keep them.
const keptModels = "kept-models"

var leaseDir = regexp.MustCompile(`^lease-[0-9]+$`)

// sweeper is a runtime with files of its own to clear after a crash.
type sweeper interface {
	Sweep(ctx context.Context) error
}

// sweep removes what jobs left behind if the agent or the machine stopped in the
// middle of one: running containers, files, and disks of virtual machines. It
// runs before the first job, and touches only what this agent made.
func (a *Agent) sweep(ctx context.Context) {
	ctx, stop := context.WithTimeout(ctx, 2*time.Minute)
	defer stop()
	dir := filepath.Join(a.Home, "scratch")
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if !e.IsDir() || !leaseDir.MatchString(e.Name()) {
			continue
		}
		log.Printf("removing what is left of an interrupted job (%s)", e.Name())
		// First what still runs, as it may be writing. Mostly there is nothing.
		if err := a.Runtime.Stop(ctx, "mesh-"+e.Name()); err != nil {
			log.Printf("nothing to stop for %s: %v", e.Name(), err)
		}
		a.clean(filepath.Join(dir, e.Name()))
	}
	if s, ok := a.Runtime.(sweeper); ok {
		if err := s.Sweep(ctx); err != nil {
			log.Print("an interrupted job's virtual machine could not be removed: ", err)
		}
	}
	// Older agents kept every model here without asking.
	if err := os.RemoveAll(filepath.Join(a.Home, "models")); err != nil {
		log.Print(err)
	}
}

// spotless reports whether nothing of an earlier job is left, and tries again to
// delete what is. Until then this machine takes no job: the next customer must
// never share it with the files of the last one.
func (a *Agent) spotless() bool {
	dir := filepath.Join(a.Home, "scratch")
	left := func() (dirs []string, err error) {
		entries, err := os.ReadDir(dir)
		for _, e := range entries {
			if leaseDir.MatchString(e.Name()) {
				dirs = append(dirs, filepath.Join(dir, e.Name()))
			}
		}
		if errors.Is(err, os.ErrNotExist) {
			err = nil
		}
		return dirs, err
	}
	dirs, err := left()
	if err == nil && len(dirs) == 0 {
		a.unclean.Store(false)
		return true
	}
	for _, d := range dirs {
		a.clean(d)
	}
	dirs, err = left()
	clean := err == nil && len(dirs) == 0
	if a.unclean.Swap(!clean) == clean && !clean {
		log.Print("this machine takes no jobs until the files of the last one are deleted")
	}
	return clean
}

// erase removes all customers' data. The machine has left ComputeMesh.
func (a *Agent) erase() {
	for _, d := range []string{"scratch", keptModels, "models"} {
		a.clean(filepath.Join(a.Home, d))
	}
}
