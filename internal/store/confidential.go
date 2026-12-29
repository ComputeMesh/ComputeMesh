package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// PutEvidence keeps what a confidential virtual machine says about itself until
// the job's owner has checked it. Each run may say it once.
func (s *Store) PutEvidence(ctx context.Context, lease, node int64, evidence []byte) error {
	tag, err := s.DB.Exec(ctx, `UPDATE leases l SET evidence=$3 FROM jobs j
		WHERE l.id=$1 AND l.node_id=$2 AND l.active AND l.expiry > now() AND l.evidence IS NULL AND l.wrapped_key IS NULL AND j.id=l.job_id AND j.confidential`, lease, node, evidence)
	if err == nil && tag.RowsAffected() == 0 {
		err = ErrLeaseGone
	}
	return err
}

// Evidence returns what the machine running the job sent, and its lease; nil if
// it has not sent anything yet or already has its key.
func (s *Store) Evidence(ctx context.Context, job int64) (lease int64, evidence []byte, err error) {
	err = s.DB.QueryRow(ctx, `SELECT id, evidence FROM leases WHERE job_id=$1 AND active AND evidence IS NOT NULL AND wrapped_key IS NULL`, job).Scan(&lease, &evidence)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return lease, evidence, err
}

// PutWrappedKey stores the job's key, encrypted for the virtual machine of this lease.
func (s *Store) PutWrappedKey(ctx context.Context, job, lease int64, key []byte) error {
	tag, err := s.DB.Exec(ctx, `UPDATE leases SET wrapped_key=$3, evidence=NULL WHERE id=$2 AND job_id=$1 AND active AND evidence IS NOT NULL AND wrapped_key IS NULL`, job, lease, key)
	if err == nil && tag.RowsAffected() == 0 {
		err = ErrLeaseGone
	}
	return err
}

// WrappedKey returns the key for the virtual machine of this lease; nil if the
// job's owner has not sent it yet.
func (s *Store) WrappedKey(ctx context.Context, lease, node int64) (key []byte, err error) {
	err = s.DB.QueryRow(ctx, `SELECT wrapped_key FROM leases WHERE id=$1 AND node_id=$2 AND active`, lease, node).Scan(&key)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrLeaseGone
	}
	return key, err
}
