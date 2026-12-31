package agent

import (
	"math"
	"testing"
)

func TestLoad(t *testing.T) {
	if total, idle := cpuTicks("cpu  10 20 30 400 50 6 7 8 100 0\ncpu0 1 1 1 1 1 1 1 1 1 1\n"); total != 531 || idle != 450 {
		t.Fatal("cpu: ", total, idle)
	}
	if total, idle := cpuTicks(""); total != 0 || idle != 0 {
		t.Fatal("cpu of a system without /proc: ", total, idle)
	}
	stats := "   8 0 sda 5 0 100 0 7 0 300 0 0 0 0\n   8 1 sda1 5 0 100 0 7 0 300 0 0 0 0\n 7 0 loop0 1 0 9 0 0 0 0 0 0 0 0\nbroken\n"
	if n := diskBytes(stats, func(name string) bool { return name == "sda" }); n != 400*512 {
		t.Fatal("disk: ", n)
	}
	if m := memUsed("MemTotal:       1000 kB\nMemFree: 10 kB\nMemAvailable:    250 kB\n"); m == nil || *m != 75 {
		t.Fatal("memory: ", m)
	}
	if memUsed("") != nil {
		t.Fatal("memory without an answer")
	}
	used, mem := gpuLoad("80, 1000, 4000\n40, 3000, 4000\n")
	if used == nil || mem == nil || *used != 60 || *mem != 50 {
		t.Fatal("graphics cards: ", used, mem)
	}
	if used, mem = gpuLoad("[N/A], 1000, 4000\n"); used != nil || mem == nil || *mem != 25 {
		t.Fatal("a card that does not say how busy it is: ", used, mem)
	}
	var l load
	first := l.measure(t.Context(), t.TempDir(), false)
	if first.CPU != nil || first.IO != nil {
		t.Fatal("one sample cannot say how busy a machine was")
	}
	if d := first.Disk; d == nil || math.IsNaN(*d) || *d < 0 || *d > 100 {
		t.Fatal("disk space: ", d)
	}
}
