package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
)

// Attempt is one try at running a job on one machine.
type Attempt struct {
	Machine string     `json:"machine"`
	Outcome string     `json:"outcome"`
	Started *time.Time `json:"started_at"`
	Ended   *time.Time `json:"ended_at"`
	// The machine as it was then; null for runs before this was recorded.
	Node json.RawMessage `json:"node"`
}

func (s *Store) Attempts(ctx context.Context, job int64) ([]Attempt, error) {
	rows, err := s.DB.Query(ctx, `SELECT n.owner || ' #' || n.id,
		CASE WHEN l.active THEN 'running' ELSE COALESCE(u.status, l.outcome, 'ended') END,
		l.started_at, l.ended_at, l.node_info
		FROM leases l JOIN nodes n ON n.id=l.node_id LEFT JOIN usage u ON u.lease_id=l.id
		WHERE l.job_id=$1 ORDER BY l.id`, job)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (a Attempt, err error) {
		err = r.Scan(&a.Machine, &a.Outcome, &a.Started, &a.Ended, &a.Node)
		return a, err
	})
}
