package agent

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// GPU names the graphics cards a machine offers and how much memory one has.
type GPU struct {
	Model string `json:"model"`
	MemMB int    `json:"mem_mb"` // the smallest card, so every card can take the job
}

// DetectGPU asks nvidia-smi. It returns nil where there is no NVIDIA card.
func DetectGPU(ctx context.Context) *GPU {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "nvidia-smi", "--query-gpu=name,memory.total", "--format=csv,noheader,nounits").Output()
	if err != nil {
		return nil
	}
	return parseGPU(string(out))
}

// parseGPU reads lines such as "Tesla T4, 15360".
func parseGPU(out string) *GPU {
	var g *GPU
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		name, mem, ok := strings.Cut(line, ",")
		mb, err := strconv.Atoi(strings.TrimSpace(mem))
		if !ok || err != nil || mb <= 0 {
			continue
		}
		if g == nil || mb < g.MemMB {
			g = &GPU{Model: strings.TrimSpace(name), MemMB: mb}
		}
	}
	return g
}
