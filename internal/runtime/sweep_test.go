package runtime

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// Virtual machines of a crashed agent are ended and their disks deleted. Other
// programs and the runtime's own files stay.
func TestSweepVMs(t *testing.T) {
	dir, proc := t.TempDir(), t.TempDir()
	start := func(line string) (*exec.Cmd, chan struct{}) {
		c := exec.Command("sleep", "60")
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Process.Kill() })
		at := filepath.Join(proc, strconv.Itoa(c.Process.Pid))
		if err := os.Mkdir(at, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(at, "cmdline"), []byte(line), 0o600); err != nil {
			t.Fatal(err)
		}
		ended := make(chan struct{})
		go func() { _ = c.Wait(); close(ended) }()
		return c, ended
	}
	for _, d := range []string{"vm-1", "check-2", "disks"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	_, vm := start("firecracker\x00--config-file\x00" + dir + "/vm-1/vm.json\x00")
	_, other := start("firecracker\x00--config-file\x00/elsewhere/vm-1/vm.json\x00")
	if err := sweep(dir, proc); err != nil {
		t.Fatal(err)
	}
	select {
	case <-vm:
	case <-time.After(5 * time.Second):
		t.Error("the virtual machine still runs")
	}
	select {
	case <-other:
		t.Error("another program was ended")
	case <-time.After(300 * time.Millisecond):
	}
	left, _ := os.ReadDir(dir)
	if len(left) != 1 || left[0].Name() != "disks" {
		t.Error("left: ", left)
	}
}
