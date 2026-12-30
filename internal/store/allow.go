package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// ErrOldAgent stops a list of allowed addresses that nothing would enforce.
var ErrOldAgent = errors.New("the machine's agent is too old to limit who connects. It updates itself between jobs")

// ErrNeedsAllow stops opening a job to everyone where the owner does not want that.
var ErrNeedsAllow = errors.New("this machine's owner requires at least one allowed address")

// SetFirewall records whether a machine's agent enforces a job's allowed addresses.
func (s *Store) SetFirewall(ctx context.Context, node int64, can bool) error {
	_, err := s.DB.Exec(ctx, `UPDATE nodes SET firewall=$2 WHERE id=$1 AND firewall<>$2`, node, can)
	return err
}

// SetAllow changes who may connect to an unfinished pod; an empty list is anyone.
// A running job's machine learns it with its next renewal.
func (s *Store) SetAllow(ctx context.Context, job int64, ips []string) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		// The job is locked first, as when it is claimed.
		var target *int64
		err := tx.QueryRow(ctx, `SELECT target_node FROM jobs WHERE id=$1 AND state IN ('pending','assigned','running')
			AND (ssh_key <> '' OR web_port > 0) FOR UPDATE`, job).Scan(&target)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		var enforces, requires, running bool
		err = tx.QueryRow(ctx, `SELECT n.firewall, n.require_allow, l.id IS NOT NULL FROM nodes n
			LEFT JOIN leases l ON l.node_id=n.id AND l.job_id=$1 AND l.active
			WHERE l.id IS NOT NULL OR n.id=$2 ORDER BY l.id IS NULL LIMIT 1`, job, target).Scan(&enforces, &requires, &running)
		switch {
		case errors.Is(err, pgx.ErrNoRows): // waiting for any machine
		case err != nil:
			return err
		case len(ips) == 0 && requires:
			return ErrNeedsAllow
		case len(ips) > 0 && running && !enforces:
			return ErrOldAgent
		}
		_, err = tx.Exec(ctx, `UPDATE jobs SET allow_ips=$2 WHERE id=$1`, job, ips)
		return err
	})
}

// Allowed returns the job of a live lease and who may connect to it.
func (s *Store) Allowed(ctx context.Context, lease int64) (job int64, ips []string, err error) {
	err = s.DB.QueryRow(ctx, `SELECT j.id, j.allow_ips FROM leases l JOIN jobs j ON j.id=l.job_id WHERE l.id=$1`, lease).Scan(&job, &ips)
	return job, ips, err
}
