package main

import "testing"

func TestOfferCannotExceedHardware(t *testing.T) {
	cpu, mem, disk, _ := realCapacity(t.TempDir(), 1<<20, 1<<30, 1<<40, 0)
	if cpu >= 1<<20 || mem >= 1<<30 || disk >= 1<<40 || mem <= 0 {
		t.Fatal(cpu, mem, disk)
	}
}

func TestAutomaticCapacity(t *testing.T) {
	cpu, mem, disk, gpus := realCapacity(t.TempDir(), 0, 0, 0, -1)
	if cpu < 1 || mem < 1 || disk < 1 || disk > maxAutoDiskMB || gpus < 0 || mem > memoryMB()/2 {
		t.Fatalf("cpu=%d mem=%d disk=%d gpus=%d", cpu, mem, disk, gpus)
	}
}
