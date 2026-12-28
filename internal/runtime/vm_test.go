package runtime

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHypervisor(t *testing.T) {
	kvm := filepath.Join(t.TempDir(), "kvm")
	if _, err := hypervisor("linux", kvm); err == nil {
		t.Fatal("linux without KVM was accepted")
	}
	if err := os.WriteFile(kvm, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for goos, want := range map[string]string{"linux": "qemu", "darwin": "vz"} {
		if got, err := hypervisor(goos, kvm); err != nil || got != want {
			t.Fatalf("%s: %q %v", goos, got, err)
		}
	}
	if _, err := hypervisor("windows", kvm); err == nil {
		t.Fatal("windows was accepted")
	}
}
