// Package guest runs inside the virtual machines jobs get: it starts one job as an
// unprivileged user and hands back what came out.
//
// It is all a confidential virtual machine contains, so any change here, or in
// package confidential, changes what customers measure: run guest/build.sh -publish.
package guest

import "encoding/json"

// MaxLog is the most of a job's output that is kept.
const MaxLog = 64 << 10

// Spec is what the host tells the program inside the microVM.
type Spec struct {
	Command []string `json:"command"`
	Env     []string `json:"env"`
	Dir     string   `json:"dir"`
	MemMB   int      `json:"mem_mb"`
	Result  int64    `json:"result"` // the largest result accepted
}

// Status is what the guest reports back. The host trusts none of it beyond
// the job's own success.
type Status struct {
	Exit  int    `json:"exit"`
	Error string `json:"error,omitempty"`
}

// Message is what a confidential virtual machine and its host tell each
// other. The host is not trusted: it can at most keep the job from running.
type Message struct {
	Size     int64           `json:"size,omitempty"`     // host: the sealed job; guest: the sealed result
	Evidence json.RawMessage `json:"evidence,omitempty"` // guest
	Key      []byte          `json:"key,omitempty"`      // host
	Error    string          `json:"error,omitempty"`    // guest, before the job's program starts
}
