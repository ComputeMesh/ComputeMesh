package api

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"computemesh/internal/store"
)

// MeshPeers is what a machine learns about the others of its job.
type MeshPeers struct {
	Nodes int              `json:"nodes"`
	Peers []store.MeshPeer `json:"peers"`
	Done  []int            `json:"done"` // finished well: nobody waits for them
}

var certPrint = regexp.MustCompile(`^[0-9a-f]{64}$`)

// joinMesh connects the machines that run one job together. They get each
// other's private addresses and fingerprints; the keys never leave them.
func (s *Server) joinMesh(w http.ResponseWriter, r *http.Request, node int64) {
	var req struct {
		Cert      string   `json:"cert"`
		Addresses []string `json:"addresses"`
	}
	if !decode(w, r, &req) {
		return
	}
	if !certPrint.MatchString(req.Cert) || len(req.Addresses) == 0 || !privateAddresses(req.Addresses) {
		http.Error(w, "bad fingerprint or addresses", http.StatusBadRequest)
		return
	}
	var res MeshPeers
	var err error
	if res.Nodes, res.Peers, res.Done, err = s.Sched.JoinMesh(r.Context(), pathID(r), node, req.Cert, req.Addresses); err != nil {
		fail(w, err)
		return
	}
	reply(w, res)
}

// checkTeam says what a job on several machines cannot be.
func checkTeam(j store.Job, req SubmitRequest) error {
	switch {
	case j.Nodes < 0 || j.Nodes > store.MaxGroup:
		return fmt.Errorf("a job runs on up to %d machines together", store.MaxGroup)
	case j.Target == 0:
		return errors.New("choose one of the machines that are to work together: your own, or booked by you")
	case j.Network || j.Cluster || j.Confidential || j.Always || j.Endpoint > 0 || j.Volume != "" || req.Split > 1 || req.Verify || req.InputFolder != "":
		return errors.New("a job on several machines cannot also be a cluster, an endpoint, confidential, always on, split or checked, or use a folder, a volume or network access")
	case j.OutputURL != "":
		return errors.New("each machine has its own result: use your connected storage instead of an output link")
	case len(j.OutputObject) > 880:
		return errors.New("the name of the result is too long")
	}
	return nil
}

// submitTeam queues one job for each machine.
func (s *Server) submitTeam(w http.ResponseWriter, r *http.Request, j store.Job) {
	on, err := s.Sched.TeamMachines(r.Context(), j.AccountID, j.Target, j)
	if err != nil {
		fail(w, err)
		return
	}
	if len(on) == 0 || on[0] != j.Target {
		http.Error(w, "this machine cannot work together with others: its owner has to group it, check the private network and use an up-to-date Linux agent, and you have to own or have booked it now", http.StatusBadRequest)
		return
	}
	if len(on) < j.Nodes {
		http.Error(w, fmt.Sprintf("only %d of your machines can work together with this one", len(on)), http.StatusBadRequest)
		return
	}
	name, result := j.Name, j.OutputObject
	s.submitAll(w, r, j.Nodes, func(i int) (store.Job, error) {
		j.Target, j.TeamNode, j.Spread = on[i], i+1, false
		j.Name = strings.TrimSpace(shorten(name, 80) + fmt.Sprintf(" (node-%d)", i+1))
		if i > 0 && result != "" { // node-1 writes the one with the plain name
			j.OutputObject = fmt.Sprintf("%s.node-%d", result, i+1)
		}
		return j, nil
	})
}
