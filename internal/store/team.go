package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// A team is one job for each of several machines that stand in one private
// network and work together. Its jobs share a batch and start with a closed
// network between them, which the agents make: see internal/agent/mesh.go.

var ErrTeamEnded = errors.New("this job runs on several machines together: deploy all of it again")

// TeamMachines returns the machines a team of target could run on, target
// first: those the company owns or has booked now, whose agents can connect jobs
// and reached all others of the same group.
func (s *Store) TeamMachines(ctx context.Context, account *int64, target int64, j Job) ([]int64, error) {
	rows, err := s.DB.Query(ctx, `SELECT n.id FROM nodes n JOIN nodes m ON m.id=$2 AND m.account_id IS NOT DISTINCT FROM n.account_id
		WHERE n.pool<>'' AND n.pool=m.pool AND n.wires AND NOT n.removed AND n.remove_at IS NULL AND n.blocked='' AND `+connected+` IS NOT NULL
		  AND (n.account_id IS NOT DISTINCT FROM $1::bigint OR EXISTS (SELECT 1 FROM bookings b
			WHERE b.node_id=n.id AND b.consumer=$1 AND b.state='booked' AND b.starts_at <= now() AND b.ends_at > now() + interval '3 minutes'))
		  AND n.arch=m.arch AND n.cpu >= $3 AND n.mem_mb >= $4 AND n.disk_mb >= $5 AND n.gpus >= $6 AND ($6 = 0 OR n.gpu_mem_mb >= $7)
		ORDER BY n.id<>$2, n.last_heartbeat > now() - interval '30 seconds' DESC, n.id`, account, target, j.CPU, j.MemMB, j.DiskMB, j.GPUs, j.GPUMemMB)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}

// MeshPeer is another machine of a team that runs now.
type MeshPeer struct {
	Node      int      `json:"node"`
	Cert      string   `json:"cert"` // the fingerprint of the key it made for this run
	Addresses []string `json:"addresses"`
}

// JoinMesh records how a machine is reached by the others of its team, and
// returns those. Only the machine that runs the job now can ask.
func (s *Store) JoinMesh(ctx context.Context, lease, node int64, cert string, addresses []string) (nodes int, peers []MeshPeer, done []int, err error) {
	var job int64
	err = s.DB.QueryRow(ctx, `UPDATE leases l SET mesh_cert=$3, mesh_addresses=$4 FROM jobs j
		WHERE l.id=$1 AND l.node_id=$2 AND l.active AND l.expiry > now() AND j.id=l.job_id AND j.team_size > 1 RETURNING j.id, j.team_size`,
		lease, node, cert, addresses).Scan(&job, &nodes)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil, nil, ErrLeaseGone
	} else if err != nil {
		return 0, nil, nil, err
	}
	rows, err := s.DB.Query(ctx, `SELECT o.team_node, l.mesh_cert, l.mesh_addresses FROM jobs j JOIN jobs o ON o.batch_id=j.batch_id AND o.id<>j.id
			AND o.account_id IS NOT DISTINCT FROM j.account_id AND o.team_size=j.team_size
		JOIN leases l ON l.job_id=o.id AND l.active AND l.expiry > now() AND l.mesh_cert<>'' WHERE j.id=$1 ORDER BY o.team_node`, job)
	if err != nil {
		return 0, nil, nil, err
	}
	if peers, err = pgx.CollectRows(rows, pgx.RowToStructByPos[MeshPeer]); err != nil {
		return 0, nil, nil, err
	}
	rows, err = s.DB.Query(ctx, `SELECT o.team_node FROM jobs j JOIN jobs o ON o.batch_id=j.batch_id AND o.id<>j.id WHERE j.id=$1 AND o.state='succeeded'`, job)
	if err != nil {
		return 0, nil, nil, err
	}
	done, err = pgx.CollectRows(rows, pgx.RowTo[int])
	return nodes, peers, done, err
}

// EndTeams stops what is left of a team when one of its jobs has failed or was
// cancelled: the others would wait for it until their time is up. It also
// deletes the addresses of runs that are over.
func (s *Store) EndTeams(ctx context.Context) error {
	if _, err := s.DB.Exec(ctx, `UPDATE leases SET mesh_cert='', mesh_addresses=NULL WHERE NOT active AND mesh_cert<>''`); err != nil {
		return err
	}
	rows, err := s.DB.Query(ctx, `SELECT j.id FROM jobs j WHERE j.team_size > 1 AND j.state IN ('pending','assigned','running')
		AND EXISTS (SELECT 1 FROM jobs o WHERE o.batch_id=j.batch_id AND o.state IN ('failed','cancelled')) ORDER BY j.id`)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := s.Cancel(ctx, id); err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
	}
	return nil
}
