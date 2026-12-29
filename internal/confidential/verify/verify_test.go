package verify

import (
	"context"
	"encoding/hex"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/google/go-sev-guest/abi"
	"github.com/google/go-sev-guest/kds"
	spb "github.com/google/go-sev-guest/proto/sevsnp"
	sevtest "github.com/google/go-sev-guest/testing"
	"github.com/google/go-sev-guest/verify"
	"github.com/google/go-sev-guest/verify/trust"

	"computemesh/internal/confidential"
)

func TestCheck(t *testing.T) {
	now := time.Now()
	good := kds.TCBParts{BlSpl: 4, SnpSpl: 0x1b, UcodeSpl: 0xde}
	chip := [abi.ChipIDSize]byte{1, 2, 3}
	// A processor's own certificate names its firmware, so each firmware has one.
	signer := func(parts kds.TCBParts) *sevtest.AmdSigner {
		tcb, err := kds.ComposeTCBParts(parts)
		if err != nil {
			t.Fatal(err)
		}
		const product = "Milan-B1"
		b := &sevtest.AmdSignerBuilder{Keys: sevtest.DefaultAmdKeys(), ProductName: product, HWID: chip, TCB: tcb,
			ArkCreationTime: now, AskCreationTime: now, AsvkCreationTime: now, VcekCreationTime: now, VlekCreationTime: now,
			VcekCustom: sevtest.CertOverride{Extensions: sevtest.CustomExtensions(parts, chip[:], "", product)}}
		s, err := b.TestOnlyCertChain()
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	key, err := confidential.NewGuestKey()
	if err != nil {
		t.Fatal(err)
	}
	measured := strings.Repeat("ab", 48)
	known := confidential.Measurements{Guests: []confidential.Release{{Measurements: map[int]string{1: strings.Repeat("cd", 48), 2: measured}}}}
	const smt, aliasChecked = 1, 1 << 5

	type test struct {
		name    string
		parts   kds.TCBParts
		change  func(*spb.Report)
		tamper  func(*confidential.Evidence)
		cpus    int
		noRoot  bool // check against AMD's real certificates
		refused string
	}
	run := func(c test) error {
		if c.parts == (kds.TCBParts{}) {
			c.parts = good
		}
		if c.cpus == 0 {
			c.cpus = 2
		}
		s := signer(c.parts)
		data := confidential.ReportData(key.Public())
		measurement, _ := hex.DecodeString(measured)
		raw := sevtest.CreateRawReport(&sevtest.TestReportOptions{ReportData: data[:], FMS: abi.FmsToCpuid1Eax(0x19, 1, 1), Version: 3})
		r, err := abi.ReportToProto(raw[:])
		if err != nil {
			t.Fatal(err)
		}
		r.Policy, r.PlatformInfo, r.Measurement, r.ChipId = confidential.Policy, aliasChecked, measurement, chip[:]
		r.ReportedTcb, r.CurrentTcb, r.CommittedTcb, r.LaunchTcb = uint64(s.TCB), uint64(s.TCB), uint64(s.TCB), uint64(s.TCB)
		if c.change != nil {
			c.change(r)
		}
		signed, err := abi.ReportToAbiBytes(r)
		if err != nil {
			t.Fatal(err)
		}
		var x, y *big.Int
		if x, y, err = s.Sign(abi.SignedComponent(signed)); err != nil {
			t.Fatal(err)
		}
		if err := abi.SetSignature(x, y, signed); err != nil {
			t.Fatal(err)
		}
		certs, err := s.CertTableBytes()
		if err != nil {
			t.Fatal(err)
		}
		e := confidential.Evidence{Report: signed, Certs: certs, Key: key.Public()}
		if c.tamper != nil {
			c.tamper(&e)
		}
		o := &verify.Options{DisableCertFetching: true, Now: now.Add(time.Hour)}
		if !c.noRoot {
			o.TrustedRoots = map[string][]*trust.AMDRootCerts{"Milan": {{Product: "Milan", ProductLine: "Milan", ProductCerts: &trust.ProductCerts{Ark: s.Ark, Ask: s.Ask, Asvk: s.Asvk}}}}
		}
		m, err := Check(context.Background(), e, c.cpus, known, o)
		if err == nil && (m.Processor != "EPYC 7003" || m.Measurement != measured || m.Chip == "") {
			t.Errorf("%s: %+v", c.name, m)
		}
		return err
	}
	for _, c := range []test{
		{name: "genuine and patched"},
		{name: "not signed by AMD", noRoot: true, refused: "genuine"},
		{name: "changed after signing", tamper: func(e *confidential.Evidence) { e.Report[0x90] ^= 1 }, refused: "genuine"},
		{name: "another key", tamper: func(e *confidential.Evidence) { e.Key = append([]byte{}, e.Key[1:]...) }, refused: "another key"},
		{name: "no report", tamper: func(e *confidential.Evidence) { e.Report = nil }, refused: "no usable report"},
		{name: "other guest", change: func(r *spb.Report) { r.Measurement = make([]byte, 48) }, refused: "published"},
		{name: "other number of processors", cpus: 1, refused: "published"},
		{name: "number of processors never measured", cpus: 9, refused: "published"},
		{name: "debugging allowed", change: func(r *spb.Report) { r.Policy |= 1 << 19 }, refused: "other rules"},
		{name: "hyperthreading allowed", change: func(r *spb.Report) { r.Policy |= 1 << 16 }, refused: "other rules"},
		{name: "migration allowed", change: func(r *spb.Report) { r.Policy |= 1 << 18 }, refused: "other rules"},
		{name: "hyperthreading on", change: func(r *spb.Report) { r.PlatformInfo |= smt }, refused: "hyperthreading"},
		{name: "memory not checked", change: func(r *spb.Report) { r.PlatformInfo = 0 }, refused: "tampering"},
		{name: "old firmware", parts: kds.TCBParts{BlSpl: 4, SnpSpl: 0x1a, UcodeSpl: 0xde}, refused: "up to date"},
		{name: "old microcode", parts: kds.TCBParts{BlSpl: 4, SnpSpl: 0x1b, UcodeSpl: 0xdd}, refused: "up to date"},
		{name: "started on old firmware", change: func(r *spb.Report) { r.LaunchTcb = 0 }, refused: "up to date"},
		{name: "firmware can be rolled back", change: func(r *spb.Report) { r.CommittedTcb = 0 }, refused: "up to date"},
		{name: "less trusted level", change: func(r *spb.Report) { r.Vmpl = 1 }, refused: "up to date"},
		{name: "unknown processor", change: func(r *spb.Report) { r.Cpuid1EaxFms = abi.FmsToCpuid1Eax(0x17, 1, 2) }, refused: "not supported"},
		{name: "other model's certificate", change: func(r *spb.Report) { r.Cpuid1EaxFms = abi.FmsToCpuid1Eax(0x19, 0x11, 1) }, refused: "genuine"},
		{name: "other chip's certificate", change: func(r *spb.Report) { r.ChipId = make([]byte, 64); r.ChipId[0] = 9 }, refused: "up to date"},
		{name: "a cloud's key", change: func(r *spb.Report) {
			r.SignerInfo = abi.ComposeSignerInfo(abi.SignerInfo{SigningKey: abi.VlekReportSigner})
		}, refused: "own key"},
	} {
		err := run(c)
		if c.refused == "" && err != nil || c.refused != "" && (err == nil || !strings.Contains(err.Error(), c.refused)) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}
