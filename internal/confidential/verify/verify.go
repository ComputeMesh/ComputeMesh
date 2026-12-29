// Package verify decides, on the customer's own computer, whether a machine may
// have the key of a sealed job. It asks no one but the processor's maker.
package verify

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/google/go-sev-guest/abi"
	"github.com/google/go-sev-guest/kds"
	spb "github.com/google/go-sev-guest/proto/sevsnp"
	"github.com/google/go-sev-guest/validate"
	"github.com/google/go-sev-guest/verify"

	"computemesh/internal/confidential"
)

// floor is the oldest firmware and microcode accepted for one kind of processor.
type floor struct {
	name       string
	snp, ucode uint8
}

// floors has the values AMD gives for attestation in its bulletins AMD-SB-3020
// and AMD-SB-3027, by family, model and stepping. A processor that is not here is
// refused. EPYC 9005 is missing because its version numbers are laid out
// differently, which the library used here does not read yet.
var floors = map[[3]uint32]floor{
	{0x19, 0x01, 1}: {"EPYC 7003", 0x1b, 0xde},
	{0x19, 0x01, 2}: {"EPYC 7003 with 3D V-Cache", 0x1b, 0x47},
	{0x19, 0x11, 1}: {"EPYC 9004", 0x1b, 0x56},
	{0x19, 0x11, 2}: {"EPYC 9004 with 3D V-Cache", 0x1b, 0x51},
	{0x19, 0xa0, 2}: {"EPYC 9004 or 8004 (dense)", 0x1b, 0x1b},
}

// Machine is what was proven about a machine.
type Machine struct {
	Processor   string `json:"processor"`
	Chip        string `json:"chip"` // a short name for this one processor
	Measurement string `json:"measurement"`
}

// Check returns no error only if the evidence comes from a genuine, patched
// processor that runs exactly our guest, with cpus processors, and holds the
// private half of e.Key.
func Check(ctx context.Context, e confidential.Evidence, cpus int, known confidential.Measurements, options *verify.Options) (Machine, error) {
	var out Machine
	if len(e.Report) != abi.ReportSize {
		return out, errors.New("the machine sent no usable report")
	}
	report, err := abi.ReportToProto(e.Report)
	if err != nil {
		return out, fmt.Errorf("the machine's report is not readable: %w", err)
	}
	if report.GetVersion() < 3 {
		return out, errors.New("the machine's firmware is too old: its report does not name the processor")
	}
	model := [3]uint32{report.GetCpuid1EaxFms() >> 20 & 0xff, report.GetCpuid1EaxFms()>>12&0xf0 | report.GetCpuid1EaxFms()>>4&0xf, report.GetCpuid1EaxFms() & 0xf}
	if base := report.GetCpuid1EaxFms() >> 8 & 0xf; base == 0xf {
		model[0] += base
	}
	least, ok := floors[model]
	if !ok {
		return out, fmt.Errorf("this processor is not supported (family %#x, model %#x, stepping %d)", model[0], model[1], model[2])
	}

	// Who signed it: AMD's root, then this processor's own key.
	if signer, err := abi.ParseSignerInfo(report.GetSignerInfo()); err != nil || signer.SigningKey != abi.VcekReportSigner {
		return out, errors.New("the report is not signed with the processor's own key")
	}
	attestation := &spb.Attestation{Report: report, CertificateChain: &spb.CertificateChain{}}
	if len(e.Certs) > 0 {
		table := new(abi.CertTable)
		// The owner's copy only saves a download; a bad one is not used.
		if table.Unmarshal(e.Certs) == nil {
			if chain := table.Proto(); chain != nil {
				chain.Extras = nil
				attestation.CertificateChain = chain
			}
		}
	}
	if err := verify.SnpAttestationContext(ctx, attestation, options); err != nil {
		return out, fmt.Errorf("the report was not signed by a genuine processor: %w", err)
	}

	// What it says.
	if report.GetPolicy() != confidential.Policy {
		return out, fmt.Errorf("the virtual machine was started with other rules (%#x)", report.GetPolicy())
	}
	platform, err := abi.ParseSnpPlatformInfo(report.GetPlatformInfo())
	if err != nil {
		return out, fmt.Errorf("the report has unknown platform settings: %w", err)
	}
	if platform.SMTEnabled {
		return out, errors.New("hyperthreading is on; the owner must turn it off")
	}
	if !platform.AliasCheckComplete {
		return out, errors.New("the memory was not checked for tampering at start; the owner must update the firmware")
	}
	want := confidential.ReportData(e.Key)
	vmpl := 0
	parts := kds.TCBParts{SnpSpl: least.snp, UcodeSpl: least.ucode}
	policy, err := abi.ParseSnpPolicy(confidential.Policy)
	if err != nil {
		return out, err
	}
	if err := validate.SnpAttestation(attestation, &validate.Options{GuestPolicy: policy, ReportData: want[:], VMPL: &vmpl,
		MinimumTCB: parts, MinimumLaunchTCB: parts}); err != nil {
		return out, fmt.Errorf("the machine is not up to date, or its report is for another key: %w", err)
	}
	for _, guest := range known.Guests {
		expected, err := hex.DecodeString(guest.Measurements[cpus])
		if err == nil && len(expected) == abi.MeasurementSize && bytes.Equal(expected, report.GetMeasurement()) {
			chip := sha256.Sum256(report.GetChipId())
			return Machine{Processor: least.name, Chip: hex.EncodeToString(chip[:6]), Measurement: hex.EncodeToString(expected)}, nil
		}
	}
	return out, errors.New("the machine does not run the published ComputeMesh guest")
}

// Options checks against AMD's own certificates and its list of revoked ones.
func Options() *verify.Options {
	o := verify.DefaultOptions()
	o.CheckRevocations = true
	o.Now = time.Now()
	return o
}
