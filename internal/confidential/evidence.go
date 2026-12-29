package confidential

import (
	"crypto/hpke"
	"crypto/sha512"
	"errors"
)

const (
	// Policy is what the processor enforces on the virtual machine: no
	// debugging, no migration, and no start while hyperthreading is on. Bit 17
	// is always set.
	Policy = 0x20000
	// CPUModel is the processor the virtual machine sees. It is part of the
	// measurement.
	CPUModel = "EPYC-v4"
	// CommandLine is the guest kernel's. It is part of the measurement.
	CommandLine = "console=ttyS0 quiet loglevel=1 panic=-1 efi=noruntime"
	// MaxEvidence is the most a machine may send as its evidence.
	MaxEvidence = 32 << 10
	// MaxCPU is the largest virtual machine there is a measurement for.
	MaxCPU = 64
)

// Job is what the customer asks for. It is sealed together with the input, and
// the guest follows it, not what the machine's owner says.
type Job struct {
	Image   string   `json:"image"` // pinned by digest
	Command []string `json:"command,omitempty"`
	Env     []string `json:"env,omitempty"`
	MemMB   int      `json:"mem_mb"`
	Result  int64    `json:"result"` // the largest result, in bytes
}

// Evidence shows what a virtual machine is, before it is given a key.
type Evidence struct {
	Report []byte `json:"report"`          // signed by the processor
	Certs  []byte `json:"certs,omitempty"` // the processor's certificates, if the owner has them
	Key    []byte `json:"key"`             // made inside the virtual machine; the report names it
}

// ReportData ties a guest's key to its report.
func ReportData(guestKey []byte) [64]byte {
	return sha512.Sum512(append([]byte("computemesh guest key v1\x00"), guestKey...))
}

// The key exchange holds up against today's computers and quantum ones.
func kem() hpke.KEM { return hpke.MLKEM768X25519() }

var wrapInfo = []byte("computemesh confidential job key v1")

// GuestKey is the pair a virtual machine makes when it starts.
type GuestKey struct{ private hpke.PrivateKey }

func NewGuestKey() (GuestKey, error) {
	k, err := kem().GenerateKey()
	return GuestKey{k}, err
}

func (k GuestKey) Public() []byte { return k.private.PublicKey().Bytes() }

// Unwrap opens a job key that was wrapped for this virtual machine.
func (k GuestKey) Unwrap(wrapped []byte) ([]byte, error) {
	secret, err := hpke.Open(k.private, hpke.HKDFSHA256(), hpke.AES256GCM(), wrapInfo, wrapped)
	if err != nil || len(secret) != 32 {
		return nil, errors.New("the job key was not made for this virtual machine")
	}
	return secret, nil
}

// Wrap encrypts a job key so that only the holder of guestKey can use it. Check
// the evidence that came with guestKey first.
func Wrap(guestKey, secret []byte) ([]byte, error) {
	pub, err := kem().NewPublicKey(guestKey)
	if err != nil {
		return nil, err
	}
	return hpke.Seal(pub, hpke.HKDFSHA256(), hpke.AES256GCM(), wrapInfo, secret)
}
