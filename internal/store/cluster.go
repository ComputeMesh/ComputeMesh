package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// SetClusters lets partners rent clusters on a machine, or stops new ones.
// Only a machine that runs work in its own VM can.
func (s *Store) SetClusters(ctx context.Context, u User, node int64, on bool) error {
	if !manages(u) {
		return ErrNotFound
	}
	tag, err := s.DB.Exec(ctx, `UPDATE nodes SET clusters=$3 WHERE id=$1 AND NOT removed AND ((isolated AND NOT batch_only) OR NOT $3)
		AND account_id IS NOT DISTINCT FROM $2::bigint`, node, u.ID, on)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// SetKubeconfig keeps a running cluster's access file, already encrypted, if
// the node holds the lease.
func (s *Store) SetKubeconfig(ctx context.Context, lease, node int64, sealed []byte) error {
	tag, err := s.DB.Exec(ctx, `UPDATE jobs SET kubeconfig=$3 FROM leases l
		WHERE l.id=$1 AND l.node_id=$2 AND l.active AND l.expiry > now() AND jobs.id=l.job_id AND jobs.cluster`, lease, node, sealed)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrLeaseGone
	}
	return err
}

// Kubeconfig returns a running cluster's encrypted access file.
func (s *Store) Kubeconfig(ctx context.Context, job int64) ([]byte, error) {
	var sealed []byte
	err := s.DB.QueryRow(ctx, `SELECT kubeconfig FROM jobs WHERE id=$1 AND state='running' AND kubeconfig IS NOT NULL`, job).Scan(&sealed)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return sealed, err
}
