package agent

import (
	"context"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// A container writes its result and volume to folders on this machine, which
// have no size of their own. The agent measures them while the job runs.

var (
	errDiskFull = errors.New("the job used more disk than it asked for")
	errHostDisk = errors.New("this machine is almost out of disk space")
)

const (
	diskCheck = 2 * time.Second
	maxFiles  = 200_000 // files also take room that their size does not show
	freeFloor = 1 << 30 // always left for the machine's owner
)

// keeper is a runtime whose jobs leave files here that belong to another user.
type keeper interface {
	Used(ctx context.Context, dir string) (int64, error)
	Open(ctx context.Context, dir string) error
}

// used is how many bytes the files below dir take on the disk. A sparse file
// counts for what it holds.
func used(dir string) (total int64, err error) {
	files := 0
	err = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil // deleted while we look
		}
		if err != nil {
			return err
		}
		if files++; files > maxFiles {
			return errDiskFull
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		if st, ok := info.Sys().(*syscall.Stat_t); ok {
			total += int64(st.Blocks) * 512
		}
		return nil
	})
	return total, err
}

func free(dir string) int64 {
	var st syscall.Statfs_t
	if syscall.Statfs(dir, &st) != nil {
		return -1
	}
	return int64(st.Bavail) * int64(st.Bsize)
}

// limitDisk returns a context that ends, with the reason as its cause, when the
// job's folders outgrow limit or the machine runs short of space. The second
// check also catches files a job deletes but keeps open.
func (a *Agent) limitDisk(ctx context.Context, limit int64, dirs ...string) (context.Context, context.CancelCauseFunc) {
	ctx, stop := context.WithCancelCause(ctx)
	if !a.mounts() || limit <= 0 { // a VM or pod has a disk of its own
		return ctx, stop
	}
	// Images are downloaded to Docker's folder, which may be on another disk.
	watched := map[string]int64{}
	for _, dir := range []string{a.Home, "/var/lib/docker"} {
		if n := free(dir); n > 0 {
			watched[dir] = min(freeFloor, n/2) // a nearly full disk may still run small jobs
		}
	}
	go func() {
		tick := time.NewTicker(diskCheck)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
			for dir, floor := range watched {
				if n := free(dir); n >= 0 && n < floor {
					stop(errHostDisk)
					return
				}
			}
			var total int64
			for _, dir := range dirs {
				if dir == "" {
					continue
				}
				n, err := used(dir)
				if k, ok := a.Runtime.(keeper); ok && errors.Is(err, fs.ErrPermission) {
					n, err = k.Used(ctx, dir)
					tick.Reset(5 * diskCheck) // this starts a container
				}
				if errors.Is(err, errDiskFull) {
					stop(errDiskFull)
					return
				}
				if err != nil && ctx.Err() == nil {
					log.Print("could not measure a job's disk use: ", err)
				}
				total += n
			}
			if total > limit {
				stop(errDiskFull)
				return
			}
		}
	}()
	return ctx, stop
}

// open makes what a finished job left in dir readable to the agent, if it is not.
func (a *Agent) open(dir string) {
	k, ok := a.Runtime.(keeper)
	if !ok || os.Geteuid() == 0 {
		return
	}
	closed := false
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			var f *os.File
			if f, err = os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0); err == nil {
				f.Close()
			}
		}
		if errors.Is(err, fs.ErrPermission) {
			closed = true
			return fs.SkipAll
		}
		return nil
	})
	if closed {
		a.unlock(k, dir)
	}
}

func (a *Agent) unlock(k keeper, dir string) {
	ctx, stop := context.WithTimeout(context.Background(), 2*time.Minute)
	defer stop()
	if err := k.Open(ctx, dir); err != nil {
		log.Print("could not open a job's files: ", err)
	}
}

// clean deletes a job's files, also the ones its own user locked.
func (a *Agent) clean(dir string) {
	err := os.RemoveAll(dir)
	if k, ok := a.Runtime.(keeper); ok && err != nil {
		a.unlock(k, dir)
		err = os.RemoveAll(dir)
	}
	if err != nil {
		log.Print("a finished job's files could not be deleted: ", err)
	}
}
