package runtime

import (
	"slices"
	"strings"
	"testing"
)

func TestDockerArgsLockDown(t *testing.T) {
	a := args(Spec{Name: "j", Image: "img", Command: []string{"--privileged"}, CPU: 1, MemMB: 64})
	line := strings.Join(a, " ")
	for _, want := range []string{"--network none", "--read-only", "--cap-drop ALL", "--memory 64m"} {
		if !strings.Contains(line, want) {
			t.Errorf("missing %q in %s", want, line)
		}
	}
	// Job arguments must come after the image so Docker never reads them as options.
	if slices.Index(a, "--privileged") < slices.Index(a, "img") {
		t.Error("command placed before image")
	}
}

func TestVMContainerIsLockedDown(t *testing.T) {
	line := strings.Join(containerArgs(Spec{Image: "img", CPU: 1, MemMB: 64}), " ")
	for _, want := range []string{"--network none", "--read-only", "--cap-drop ALL", "--user 65534"} {
		if !strings.Contains(line, want) {
			t.Errorf("missing %q in %s", want, line)
		}
	}
}
