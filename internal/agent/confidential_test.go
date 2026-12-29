package agent

import (
	"os"
	"path/filepath"
	"testing"
)

func TestConfidentialHardware(t *testing.T) {
	for _, c := range []struct{ file, value, want string }{
		{"", "", ""},
		{"kvm_amd/parameters/sev_snp", "Y\n", "sev-snp"},
		{"kvm_amd/parameters/sev_snp", "N\n", ""},
		{"kvm_intel/parameters/tdx", "Y\n", "tdx"},
	} {
		dir := t.TempDir()
		if c.file != "" {
			path := filepath.Join(dir, c.file)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(c.value), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if got := confidentialAt(dir); got != c.want {
			t.Errorf("%s=%q: got %q, want %q", c.file, c.value, got, c.want)
		}
	}
}
