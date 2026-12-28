package runtime

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestQuantity(t *testing.T) {
	for in, want := range map[string]float64{"8": 8, "7900m": 7.9, "16Ki": 16 << 10, "2Gi": 2 << 30, "5M": 5e6, "": 0} {
		if got := quantity(in); got != want {
			t.Errorf("%q: %v, want %v", in, got, want)
		}
	}
}

func TestPodIsLockedDown(t *testing.T) {
	b, err := json.Marshal(pod(Spec{Name: "mesh-lease-1", Image: "x", CPU: 1, MemMB: 64,
		Env: []string{"A=$(HOSTNAME)"}, Command: []string{"echo", "$(A)"}}, "gvisor"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"automountServiceAccountToken":false`, `"runAsNonRoot":true`, `"allowPrivilegeEscalation":false`,
		`"drop":["ALL"]`, `"runtimeClassName":"gvisor"`, `"$$(HOSTNAME)"`, `"$$(A)"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("missing %s", want)
		}
	}
	for _, never := range []string{`privileged":true`, "hostPath", "hostNetwork"} {
		if strings.Contains(string(b), never) {
			t.Errorf("must not contain %s", never)
		}
	}
}
