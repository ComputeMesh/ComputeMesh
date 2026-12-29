package agent

import (
	"os"
	"path/filepath"
	"strings"
)

// ConfidentialHardware says whether this Linux host has confidential virtual
// machines switched on: "sev-snp" (AMD), "tdx" (Intel) or "". It does not mean
// jobs use them: they do not yet, and nothing is attested.
func ConfidentialHardware() string { return confidentialAt("/sys/module") }

func confidentialAt(modules string) string {
	for _, c := range []struct{ file, name string }{
		{"kvm_amd/parameters/sev_snp", "sev-snp"},
		{"kvm_intel/parameters/tdx", "tdx"},
	} {
		b, err := os.ReadFile(filepath.Join(modules, c.file))
		if v := strings.TrimSpace(string(b)); err == nil && (v == "Y" || v == "1") {
			return c.name
		}
	}
	return ""
}
