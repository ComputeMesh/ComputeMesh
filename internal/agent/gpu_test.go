package agent

import "testing"

func TestParseGPU(t *testing.T) {
	g := parseGPU("NVIDIA A100, 40960\nTesla T4, 15360\n")
	if g == nil || g.Model != "Tesla T4" || g.MemMB != 15360 {
		t.Fatalf("%+v", g)
	}
	if g := parseGPU("No devices were found\n"); g != nil {
		t.Fatalf("%+v", g)
	}
}
