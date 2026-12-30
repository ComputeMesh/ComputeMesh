package runtime

import (
	"strings"
	"testing"
)

func TestLockdown(t *testing.T) {
	closed, open := strings.Join(lockdown(false, 0), " "), strings.Join(lockdown(true, 0), " ")
	if !strings.Contains(closed, "--network none") || !strings.Contains(closed, "--read-only") {
		t.Fatal(closed)
	}
	if strings.Contains(open, "--network") || !strings.Contains(open, "--cap-drop ALL") {
		t.Fatal(open)
	}
}
