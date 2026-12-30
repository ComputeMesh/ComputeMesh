package api

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"computemesh/internal/runtime"
	"computemesh/internal/store"
)

// trialScript measures a machine from inside a job and prints one figure a line.
// It takes about 15 seconds. A job can write to /out only, and the agent deletes
// what is there afterwards. $CORES is set by the server, because a container
// also sees the processors it may not use.
const trialScript = `now() { read -r a _ < /proc/uptime; echo $((${a%.*} * 100 + 1${a#*.} - 100)); }
work() { n=0; s=$(now); e=$s; while [ $((e - s)) -lt $1 ]; do sha256sum /out/z > /dev/null; n=$((n + 1)); e=$(now); done; echo $((n * 800 / (e - s))); }
b=$(now)
dd if=/dev/zero of=/out/z bs=1048576 count=8 2> /dev/null || exit 1
echo "core $(work 400)"
i=0; while [ $i -lt $CORES ]; do work 600 > /out/w$i & i=$((i + 1)); done; wait
t=0; for f in /out/w*; do t=$((t + $(cat $f))); done; echo "all $t"
s=$(now); if dd if=/dev/zero of=/out/t bs=1048576 count=256 conv=fsync 2> /dev/null; then e=$(now); echo "disk $((25600 / (e - s + 1)))"; fi
if [ "$GPUS" -gt 0 ]; then nvidia-smi --query-gpu=name,memory.total,driver_version --format=csv,noheader > /out/g || exit 1; sed 's/^/gpu /' /out/g; fi
echo "took $(($(now) - b))"`

const (
	trialLimit = 5 * 60 // seconds; a slow disk may need them
	trialCores = 100    // each takes two processes, of the 256 a job may have
)

// trialResult is what the test measured. The program ran on the provider's
// machine, so it shows how the machine is, but does not prove it.
type trialResult struct {
	store.Trial
	Core float64  `json:"core_mb_s"` // hashing on one CPU; 0 is not measured
	All  float64  `json:"all_mb_s"`  // on all of them at once
	Disk float64  `json:"disk_mb_s"` // writing
	GPU  []string `json:"gpu"`       // each card the job saw
}

// readTrial takes the figures from what the job printed. Anything else in there
// is ignored: it comes from somebody else's machine.
func readTrial(t store.Trial) trialResult {
	r := trialResult{Trial: t, GPU: []string{}}
	if t.State != "succeeded" {
		return r
	}
	took := 0.0
	for _, l := range strings.Split(t.Logs, "\n") {
		name, value, _ := strings.Cut(strings.TrimSpace(l), " ")
		n, err := strconv.ParseFloat(value, 64)
		if err != nil || !(n >= 0 && n < 1e7) {
			n = 0
		}
		switch name {
		case "core":
			r.Core = n
		case "all":
			r.All = n
		case "disk":
			r.Disk = n
		case "took":
			took = n / 100
		case "gpu":
			if len(r.GPU) < 64 {
				r.GPU = append(r.GPU, clip(value, 200))
			}
		}
	}
	if took > 0 && t.Seconds > took {
		r.Start = float64(int((t.Seconds-took)*10)) / 10
	}
	return r
}

func (s *Server) setTrials(w http.ResponseWriter, r *http.Request, u store.User) {
	var req struct {
		On bool `json:"on"`
	}
	if !decode(w, r, &req) {
		return
	}
	if err := s.Sched.SetTrials(r.Context(), u, pathID(r), req.On); err != nil {
		fail(w, err)
	}
}

func (s *Server) trials(w http.ResponseWriter, r *http.Request, u store.User) {
	list, err := s.Sched.Trials(r.Context(), u)
	if err != nil {
		fail(w, err)
		return
	}
	out := []trialResult{}
	for _, t := range list {
		out = append(out, readTrial(t))
	}
	reply(w, out)
}

// try starts a free test of a partner's machine. The caller only names the
// machine: image, command, size and time limit are always the server's.
func (s *Server) try(w http.ResponseWriter, r *http.Request, u store.User) {
	var req struct {
		Node int64 `json:"node_id"`
	}
	if !decode(w, r, &req) {
		return
	}
	var offers []store.Offer
	if s.Sched.Share {
		var err error
		if offers, err = s.Sched.Offers(r.Context(), u); err != nil {
			fail(w, err)
			return
		}
	}
	i := slices.IndexFunc(offers, func(o store.Offer) bool { return o.Partner && o.Trials && o.ID == req.Node && req.Node != 0 })
	if i < 0 {
		fail(w, store.ErrNoTrial)
		return
	}
	o, soon := offers[i], time.Now().Add(10*time.Minute)
	if o.Busy || o.EndsAt != nil || o.Maintenance != nil && o.Maintenance.From.Before(soon) ||
		slices.ContainsFunc(o.Booked, func(p store.Period) bool { return p.From.Before(soon) }) {
		fail(w, store.ErrTrialBusy)
		return
	}
	cores := min(o.CPU, trialCores)
	j := store.Job{Trial: true, Name: fmt.Sprintf("Free test of machine #%d", o.ID), AccountID: u.ID, Target: o.ID, Arch: o.Arch,
		Image: runtime.CheckImage, Command: []string{"sh", "-c", trialScript}, Env: []string{"CORES=" + strconv.Itoa(cores), "GPUS=" + strconv.Itoa(o.GPUs)},
		CPU: cores, MemMB: min(o.MemMB, 1024), DiskMB: min(o.DiskMB, 1024), GPUs: o.GPUs, TimeoutS: trialLimit,
		AllowStandard: true, Interruptible: true, KeepLogs: true, Room: s.maxJobs(), InputKey: "in-" + Token()}
	if o.GPUs > 0 {
		j.Image = runtime.CheckImageGPU
	}
	if err := s.Blobs.Put(j.InputKey, strings.NewReader("")); err != nil {
		fail(w, err)
		return
	}
	id, err := s.Sched.CreateJob(r.Context(), j)
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, map[string]int64{"id": id})
}
