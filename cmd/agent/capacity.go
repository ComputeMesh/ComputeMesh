package main

import (
	"log"
	"os"
	"os/exec"
	goruntime "runtime"
	"strconv"
	"strings"
	"syscall"

	"computemesh/internal/runtime"
)

const reservedMB = 512 // left for the owner's own system

// memoryMB returns physical memory, or 0 if it cannot be read.
func memoryMB() int {
	if goruntime.GOOS == "darwin" {
		out, err := exec.Command("sysctl", "-n", "hw.memsize").Output()
		if err != nil {
			return 0
		}
		n, _ := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
		return int(n >> 20)
	}
	data, _ := os.ReadFile("/proc/meminfo")
	for _, line := range strings.Split(string(data), "\n") {
		if f := strings.Fields(line); len(f) > 1 && f[0] == "MemTotal:" {
			kb, _ := strconv.Atoi(f[1])
			return kb >> 10
		}
	}
	return 0
}

func gpuCount() int {
	out, err := exec.Command("nvidia-smi", "-L").Output()
	if err != nil {
		return 0
	}
	return strings.Count(string(out), "GPU ")
}

// limit lowers an offer to what the machine really has.
func limit(name string, offered, actual int) int {
	if offered > actual {
		log.Printf("you offered %d %s but only %d is available: offering %d", offered, name, actual, actual)
		return actual
	}
	return offered
}

// By default a machine offers half of itself, so its owner can keep working.
const (
	maxAutoDiskMB = 50 * 1024
	everything    = -1 // all CPUs, or all memory but what the system needs
)

// realCapacity measures the machine. Values of 0 (GPUs: -1) are chosen
// automatically; others are upper limits. It caps the offer. It guards against mistakes, not against an owner
// who modifies the agent: that needs benchmarks run by the server.
func realCapacity(dir string, cpu, mem, disk, gpus int) (int, int, int, int) {
	if cpu == everything {
		cpu = goruntime.NumCPU()
	}
	if cpu <= 0 {
		cpu = max(goruntime.NumCPU()/2, 1)
	}
	cpu = limit("CPUs", cpu, goruntime.NumCPU())
	total := memoryMB()
	if total == 0 {
		log.Fatal("cannot read this machine's memory")
	}
	if mem == everything {
		mem = max(total-reservedMB, 0)
	}
	if mem <= 0 {
		mem = min(total/2, max(total-reservedMB, 0))
	}
	mem = limit("MB memory", mem, max(total-reservedMB, 0))
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		log.Fatal("cannot read free disk space: ", err)
	}
	free := int(uint64(st.Bavail) * uint64(st.Bsize) >> 20)
	if disk <= 0 {
		disk = min(free/2, maxAutoDiskMB)
	}
	disk = limit("MB disk", disk, free)
	if gpus < 0 {
		gpus = gpuCount()
	}
	if gpus > 0 {
		gpus = limit("GPUs", gpus, gpuCount())
	}
	return cpu, mem, disk, gpus
}

// detectRuntime picks the strongest runtime this machine can run: VM, then gVisor.
func detectRuntime() string {
	if goruntime.GOOS == "darwin" {
		return "vm"
	}
	if _, err := exec.LookPath("limactl"); err == nil {
		if f, err := os.OpenFile("/dev/kvm", os.O_RDWR, 0); err == nil {
			f.Close()
			return "vm"
		}
	}
	out, _ := exec.Command("docker", "info", "-f", "{{json .Runtimes}}").Output()
	if strings.Contains(string(out), `"runsc"`) {
		return "gvisor"
	}
	return "docker"
}

// clusterOffer offers half of the biggest node, or less if the owner says so.
func clusterOffer(n runtime.Node, cpu, mem, disk int) (int, int, int) {
	if cpu == everything {
		cpu = n.CPU
	}
	if mem == everything {
		mem = n.MemMB
	}
	if cpu <= 0 {
		cpu = max(n.CPU/2, 1)
	}
	if mem <= 0 {
		mem = n.MemMB / 2
	}
	if disk <= 0 {
		disk = min(n.DiskMB/2, maxAutoDiskMB)
	}
	return limit("CPUs", cpu, n.CPU), limit("MB memory", mem, n.MemMB), limit("MB disk", disk, n.DiskMB)
}
