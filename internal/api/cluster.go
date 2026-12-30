package api

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"computemesh/internal/store"
)

// A cluster needs at least this much to run Kubernetes and something on it.
const (
	clusterMemMB  = 2048
	clusterDiskMB = 4096
)

// createCluster rents a Kubernetes cluster on a chosen machine for some hours.
// It is queued and billed like a job, and released by cancelling it.
func (s *Server) createCluster(w http.ResponseWriter, r *http.Request, u store.User) {
	var req struct {
		Node  int64  `json:"node_id"`
		Name  string `json:"name"`
		CPU   int    `json:"cpu"`
		MemMB int    `json:"mem_mb"`
		Hours int    `json:"hours"`
	}
	if !decode(w, r, &req) {
		return
	}
	if s.SignalOnly {
		http.Error(w, "rented clusters are off: kubectl traffic would pass through this server", http.StatusBadRequest)
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = "cluster"
	}
	if req.CPU < 1 || req.MemMB < clusterMemMB || req.Hours < 1 || req.Hours > 24 || len(name) > 100 {
		http.Error(w, fmt.Sprintf("a cluster needs at least 1 CPU and %d MB, for 1 to 24 hours", clusterMemMB), http.StatusBadRequest)
		return
	}
	// The caller's own machine, or a partner's that offers clusters.
	nodes, err := s.Sched.Nodes(r.Context(), u)
	if err != nil {
		fail(w, err)
		return
	}
	var fits store.Node
	if i := slices.IndexFunc(nodes, func(n store.NodeSummary) bool {
		return n.ID == req.Node && n.Isolated && !n.BatchOnly && n.Blocked == "" && n.RemoveAt == nil && (!u.Admin() || n.Operator)
	}); i >= 0 {
		fits = nodes[i].Node
	} else {
		var offers []store.Offer
		if s.Sched.Share {
			if offers, err = s.Sched.Offers(r.Context(), u); err != nil {
				fail(w, err)
				return
			}
		}
		i = slices.IndexFunc(offers, func(o store.Offer) bool {
			return o.Partner && o.ID == req.Node && (o.EndsAt == nil || o.Mine != 0) && o.Clusters && !o.Standard
		})
		if i < 0 {
			http.Error(w, "that machine does not offer clusters to you", http.StatusBadRequest)
			return
		}
		o := offers[i]
		fits = store.Node{Arch: o.Arch, CPU: o.CPU, MemMB: o.MemMB, DiskMB: o.DiskMB}
	}
	if req.CPU > fits.CPU || req.MemMB > fits.MemMB || clusterDiskMB > fits.DiskMB {
		http.Error(w, fmt.Sprintf("too big for that machine: it offers %d CPU, %d MB memory and %d MB disk (a cluster needs %d MB)",
			fits.CPU, fits.MemMB, fits.DiskMB, clusterDiskMB), http.StatusBadRequest)
		return
	}
	j := store.Job{Name: name, Image: "kubernetes", Cluster: true, AccountID: u.ID, Target: req.Node, Arch: fits.Arch,
		CPU: req.CPU, MemMB: req.MemMB, DiskMB: clusterDiskMB, TimeoutS: req.Hours * 3600, InputKey: "in-" + Token(), Room: s.maxJobs()}
	if err := s.Blobs.Put(j.InputKey, strings.NewReader("")); err != nil {
		fail(w, err)
		return
	}
	id, err := s.Sched.CreateJob(r.Context(), j)
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, map[string]int64{"id": id})
}

// putKubeconfig is how the machine hands over a cluster once it is ready.
func (s *Server) putKubeconfig(w http.ResponseWriter, r *http.Request, node int64) {
	var req struct {
		Kubeconfig string `json:"kubeconfig"`
	}
	if !decode(w, r, &req) {
		return
	}
	sealed, err := s.seal(req.Kubeconfig)
	if err == nil {
		err = s.Sched.SetKubeconfig(r.Context(), pathID(r), node, sealed)
	}
	// A cluster that is ready is running: its owner may connect at once,
	// without waiting for the machine's next check-in.
	if err == nil {
		err = s.Sched.Renew(r.Context(), pathID(r), node)
	}
	if err != nil {
		fail(w, err)
	}
}

func (s *Server) kubeconfig(w http.ResponseWriter, r *http.Request) {
	sealed, err := s.Sched.Kubeconfig(r.Context(), pathID(r))
	if errors.Is(err, store.ErrNotFound) {
		http.Error(w, "the cluster is not ready, or was released", http.StatusNotFound)
		return
	}
	var plain string
	if err == nil {
		plain, err = s.open(sealed)
	}
	if err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/yaml")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(plain))
}

func (s *Server) setClusters(w http.ResponseWriter, r *http.Request, u store.User) {
	var req struct {
		On bool `json:"on"`
	}
	if !decode(w, r, &req) {
		return
	}
	if err := s.Sched.SetClusters(r.Context(), u, pathID(r), req.On); err != nil {
		fail(w, err)
	}
}
