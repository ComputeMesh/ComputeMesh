package runtime

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
)

// Sweep ends virtual machines a crashed agent left running, and deletes their disks.
func (f Firecracker) Sweep(context.Context) error { return sweep(f.Dir, "/proc") }

func (c Confidential) Sweep(context.Context) error { return sweep(c.Dir, "/proc") }

// sweep works on the folders each virtual machine gets under dir. A process that
// names one of them on its command line is a virtual machine of ours.
func sweep(dir, proc string) error {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	var errs []error
	for _, kind := range []string{"vm-", "check-"} {
		left, _ := filepath.Glob(filepath.Join(dir, kind+"*"))
		if len(left) == 0 {
			continue
		}
		lines, _ := filepath.Glob(filepath.Join(proc, "[0-9]*", "cmdline"))
		for _, l := range lines {
			pid, _ := strconv.Atoi(filepath.Base(filepath.Dir(l)))
			line, err := os.ReadFile(l)
			if err != nil || pid <= 1 || pid == os.Getpid() || !bytes.Contains(line, []byte(filepath.Join(dir, kind))) {
				continue
			}
			vm, err := os.FindProcess(pid)
			if err == nil {
				err = vm.Kill()
			}
			if err != nil && !errors.Is(err, os.ErrProcessDone) {
				errs = append(errs, err)
			}
		}
		for _, d := range left {
			errs = append(errs, os.RemoveAll(d))
		}
	}
	return errors.Join(errs...)
}
