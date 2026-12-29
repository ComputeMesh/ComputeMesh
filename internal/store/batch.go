package store

import (
	"context"

	"github.com/jackc/pgx/v5"
)

type Part struct {
	ID        int64  `json:"id"`
	State     string `json:"state"`
	OutputKey string `json:"-"`
}

// Batch lists the parts of a split job, in order. id is the first part.
func (s *Store) Batch(ctx context.Context, id int64) ([]Part, error) {
	rows, err := s.DB.Query(ctx, `SELECT id, state, output_key FROM jobs WHERE batch_id=$1 ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Part])
}

// CheckOf returns the second run of a job.
func (s *Store) CheckOf(ctx context.Context, id int64) (Job, error) {
	return s.scanJob(s.DB.QueryRow(ctx, `SELECT `+jobCols+` FROM jobs WHERE check_of=$1 ORDER BY id DESC LIMIT 1`, id))
}

// SetBatch marks a job as part of the batch that starts with first.
func (s *Store) SetBatch(ctx context.Context, job, first int64) error {
	_, err := s.DB.Exec(ctx, `UPDATE jobs SET batch_id=$2 WHERE id=$1`, job, first)
	return err
}
