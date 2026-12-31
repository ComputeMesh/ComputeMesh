package main

import (
	goruntime "runtime"
	"testing"

	"computemesh/internal/runtime"
)

func TestOfferCannotExceedHardware(t *testing.T) {
	cpu, mem, disk, _ := realCapacity(t.TempDir(), 1<<20, 1<<30, 1<<40, 0)
	if cpu >= 1<<20 || mem >= 1<<30 || disk >= 1<<40 || mem <= 0 {
		t.Fatal(cpu, mem, disk)
	}
}

func TestOfferEverythingOrLess(t *testing.T) {
	cpu, mem, _, _ := realCapacity(t.TempDir(), everything, everything, 0, 0)
	if cpu != goruntime.NumCPU() || mem != memoryMB()-reservedMB(memoryMB()) {
		t.Fatal(cpu, mem)
	}
	if cpu, mem, disk, _ := realCapacity(t.TempDir(), 1, 700, 900, 0); cpu != 1 || mem != 700 || disk != 900 {
		t.Fatal("a limit is not kept:", cpu, mem, disk)
	}
}

func TestSystemKeepsMemory(t *testing.T) {
	for total, want := range map[int]int{1024: 512, 4096: 1024, 16384: 1024, 262144: 13107} {
		if got := reservedMB(total); got != want {
			t.Errorf("of %d MB, %d are kept, not %d", total, got, want)
		}
	}
	node := runtime.Node{CPU: 8, MemMB: 16384, DiskMB: 1000}
	if cpu, mem, _ := clusterOffer(node, everything, everything, 0); cpu != 8 || mem != 15360 {
		t.Error("a cluster offers", cpu, mem)
	}
	if cpu, mem, _ := clusterOffer(node, 0, 0, 0); cpu != 4 || mem != 8192 {
		t.Error("half a cluster is", cpu, mem)
	}
}

func TestAutomaticCapacity(t *testing.T) {
	cpu, mem, disk, gpus := realCapacity(t.TempDir(), 0, 0, 0, -1)
	if cpu < 1 || mem < 1 || disk < 1 || disk > maxAutoDiskMB || gpus < 0 || mem > memoryMB()/2 {
		t.Fatalf("cpu=%d mem=%d disk=%d gpus=%d", cpu, mem, disk, gpus)
	}
}
