package agent

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"computemesh/internal/runtime"
	"computemesh/internal/store"
)

const loadEvery = time.Minute

// load measures how busy this machine is, for its owner's graphs. Whole-machine
// figures only: never which programs run, or what they do.
type load struct {
	busy  atomic.Bool
	ready atomic.Pointer[store.Load] // goes out with the next heartbeat
	at    time.Time                  // the last sample; only the sampler touches what follows
	total uint64                     // CPU time, in ticks
	idle  uint64
	bytes uint64 // read from and written to disks
}

// sample measures in the background, at most once a minute, so that a slow answer
// never delays a heartbeat.
func (a *Agent) sample(ctx context.Context) {
	if _, cluster := a.Runtime.(runtime.Kube); cluster || !a.load.busy.CompareAndSwap(false, true) {
		return // a cluster's jobs run on other machines
	}
	if time.Since(a.load.at) < loadEvery {
		a.load.busy.Store(false)
		return
	}
	go func() {
		defer a.load.busy.Store(false)
		a.load.ready.Store(a.load.measure(ctx, a.Home, a.GPU != nil))
	}()
}

func (l *load) measure(ctx context.Context, home string, gpu bool) *store.Load {
	var out store.Load
	now := time.Now()
	stat, _ := os.ReadFile("/proc/stat")
	total, idle := cpuTicks(string(stat))
	disks, _ := os.ReadFile("/proc/diskstats")
	bytes := diskBytes(string(disks), func(name string) bool {
		_, err := os.Stat(filepath.Join("/sys/block", name, "device")) // a real disk, not a partition or a layer on one
		return err == nil
	})
	if !l.at.IsZero() {
		if total > l.total && idle >= l.idle {
			out.CPU = ptr(100 * (1 - float64(idle-l.idle)/float64(total-l.total)))
		}
		if len(disks) > 0 && bytes >= l.bytes {
			out.IO = ptr(float64(bytes-l.bytes) / 1e6 / now.Sub(l.at).Seconds())
		}
	}
	l.at, l.total, l.idle, l.bytes = now, total, idle, bytes
	if mem, err := os.ReadFile("/proc/meminfo"); err == nil {
		out.Mem = memUsed(string(mem))
	}
	var fs syscall.Statfs_t
	if syscall.Statfs(home, &fs) == nil && fs.Blocks > 0 {
		out.Disk = ptr(100 * (1 - float64(fs.Bavail)/float64(fs.Blocks)))
	}
	if gpu {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if answer, err := exec.CommandContext(ctx, "nvidia-smi", "--query-gpu=utilization.gpu,memory.used,memory.total", "--format=csv,noheader,nounits").Output(); err == nil {
			out.GPU, out.GPUMem = gpuLoad(string(answer))
		}
	}
	return &out
}

func ptr(f float64) *float64 { return &f }

// cpuTicks reads the first line of /proc/stat: all processors together.
func cpuTicks(stat string) (total, idle uint64) {
	line, _, _ := strings.Cut(stat, "\n")
	f := strings.Fields(line)
	if len(f) < 6 || f[0] != "cpu" {
		return 0, 0
	}
	for i, s := range f[1:min(len(f), 9)] { // what follows is counted in these already
		n, _ := strconv.ParseUint(s, 10, 64)
		total += n
		if i == 3 || i == 4 { // idle, and waiting for a disk
			idle += n
		}
	}
	return total, idle
}

// diskBytes adds up what /proc/diskstats says was read and written.
func diskBytes(stats string, real func(name string) bool) (sum uint64) {
	for lines := bufio.NewScanner(strings.NewReader(stats)); lines.Scan(); {
		f := strings.Fields(lines.Text())
		if len(f) < 10 || !real(f[2]) {
			continue
		}
		read, _ := strconv.ParseUint(f[5], 10, 64)
		written, _ := strconv.ParseUint(f[9], 10, 64)
		sum += (read + written) * 512 // always sectors of this size
	}
	return sum
}

// memUsed is the share of memory that programs could not get, from /proc/meminfo.
func memUsed(info string) *float64 {
	var total, free float64
	for lines := bufio.NewScanner(strings.NewReader(info)); lines.Scan(); {
		f := strings.Fields(lines.Text())
		if len(f) < 2 {
			continue
		}
		n, _ := strconv.ParseFloat(f[1], 64)
		switch f[0] {
		case "MemTotal:":
			total = n
		case "MemAvailable:":
			free = n
		}
	}
	if total <= 0 {
		return nil
	}
	return ptr(100 * (1 - free/total))
}

// gpuLoad reads lines such as "87, 12000, 15360": the average use of the cards,
// and the share of their memory taken. A card may not say how busy it is.
func gpuLoad(out string) (used, mem *float64) {
	var sum, cards, taken, total float64
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		f := strings.Split(line, ",")
		if len(f) != 3 {
			continue
		}
		if n, err := strconv.ParseFloat(strings.TrimSpace(f[0]), 64); err == nil {
			sum, cards = sum+n, cards+1
		}
		a, err1 := strconv.ParseFloat(strings.TrimSpace(f[1]), 64)
		b, err2 := strconv.ParseFloat(strings.TrimSpace(f[2]), 64)
		if err1 == nil && err2 == nil {
			taken, total = taken+a, total+b
		}
	}
	if cards > 0 {
		used = ptr(sum / cards)
	}
	if total > 0 {
		mem = ptr(100 * taken / total)
	}
	return used, mem
}
