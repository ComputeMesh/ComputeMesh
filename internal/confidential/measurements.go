package confidential

import (
	_ "embed"
	"encoding/json"
)

// measurements.json is written by guest/build.sh. Anyone can build the guest
// again and compare.
//
//go:embed measurements.json
var published []byte

// Measurements describe the releases of the guest that are accepted, newest first.
type Measurements struct {
	Guests []Release `json:"guests"`
}

// Release is one build of the guest.
type Release struct {
	Files        map[string]string `json:"files"`        // SHA-256 of each file
	Measurements map[int]string    `json:"measurements"` // by the number of processors
}

// Published returns the measurements that came with this program.
func Published() (m Measurements, err error) {
	err = json.Unmarshal(published, &m)
	return m, err
}
