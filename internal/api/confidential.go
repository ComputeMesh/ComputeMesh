package api

import (
	"errors"
	"net/http"

	"computemesh/internal/confidential"
	"computemesh/internal/store"
)

// The messages of confidential jobs pass through here, and nothing else: what a
// machine says about itself, and a key only that machine can open.

const maxWrappedKey = 4 << 10

type (
	evidenceMessage struct {
		Lease    int64  `json:"lease,omitempty"`
		Evidence []byte `json:"evidence,omitempty"`
	}
	keyMessage struct {
		Lease int64  `json:"lease,omitempty"`
		Key   []byte `json:"key,omitempty"`
	}
)

func (s *Server) putEvidence(w http.ResponseWriter, r *http.Request, node int64) {
	var m evidenceMessage
	if !decodeMax(w, r, &m, 2*confidential.MaxEvidence) {
		return
	}
	if len(m.Evidence) == 0 || len(m.Evidence) > confidential.MaxEvidence {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if err := s.Sched.PutEvidence(r.Context(), pathID(r), node, m.Evidence); err != nil {
		fail(w, err)
	}
}

func (s *Server) wrappedKey(w http.ResponseWriter, r *http.Request, node int64) {
	key, err := s.Sched.WrappedKey(r.Context(), pathID(r), node)
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, keyMessage{Key: key})
}

func (s *Server) evidence(w http.ResponseWriter, r *http.Request) {
	lease, evidence, err := s.Sched.Evidence(r.Context(), pathID(r))
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, evidenceMessage{Lease: lease, Evidence: evidence})
}

func (s *Server) putKey(w http.ResponseWriter, r *http.Request) {
	var m keyMessage
	if !decodeMax(w, r, &m, 2*maxWrappedKey) {
		return
	}
	if len(m.Key) == 0 || len(m.Key) > maxWrappedKey {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if err := s.Sched.PutWrappedKey(r.Context(), pathID(r), m.Lease, m.Key); err != nil {
		fail(w, err)
	}
}

// checkConfidential refuses what a sealed job cannot have. What the job runs is
// inside the seal, so it is not given here.
func (s *Server) checkConfidential(j store.Job, req SubmitRequest) error {
	switch {
	case !s.Confidential:
		return errors.New("confidential jobs are not available on this server")
	case req.Type != "" || req.YAML != "" || req.From != 0 || req.Split > 1 || req.Verify || len(j.Command) > 0 || len(j.Env) > 0:
		return errors.New("a confidential job is prepared with the mesh command, which seals its command and variables")
	case j.Network || j.Always || j.Cluster || j.Endpoint > 0 || j.GPUs > 0 || j.SSHKey != "" || j.Volume != "" || j.ModelObject != "":
		return errors.New("confidential jobs are batch jobs without a network, GPU, SSH, model or volume")
	case j.Arch != "amd64" || j.CPU > confidential.MaxCPU:
		return errors.New("confidential jobs run on amd64 machines with at most 64 CPUs")
	}
	return nil
}
