package runtime

import (
	"fmt"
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

// A shell script must not become the arguments of an image's own start program.
func TestShellScriptReplacesEntrypoint(t *testing.T) {
	script, plain := Spec{Image: "img", Command: []string{"sh", "-c", "a b"}}, Spec{Image: "img", Command: []string{"serve", "x"}}
	for _, x := range []struct {
		args []string
		want string
	}{{args(script), "--entrypoint sh -- img -c a b"}, {containerArgs(script), "--entrypoint sh img -c a b"}, {args(plain), "-- img serve x"}, {containerArgs(plain), " img serve x"}} {
		if line := strings.Join(x.args, " "); !strings.HasSuffix(line, x.want) || strings.Contains(line, "entrypoint") != strings.Contains(x.want, "entrypoint") {
			t.Errorf("%s does not end with %s", line, x.want)
		}
	}
	if s, p := fmt.Sprint(pod(script, "")), fmt.Sprint(pod(plain, "")); !strings.Contains(s, "command:[sh -c a b]") || !strings.Contains(p, "args:[serve x]") {
		t.Error(s, p)
	}
}
