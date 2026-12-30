package store

import (
	"context"

	"github.com/jackc/pgx/v5"
)

type Part struct {
	ID        int64  `json:"id"`
	State     string `json:"state"`
	OutputKey string `json:"-"`
	// Of a job group: the file it works on, where, and for how long so far.
	File    string  `json:"file,omitempty"`
	Machine string  `json:"machine,omitempty"`
	Seconds float64 `json:"seconds,omitempty"`
}

// Batch lists the parts of a split job or job group, in order. id is the first
// part. A file that was tried again counts with its last job only.
func (s *Store) Batch(ctx context.Context, id int64) ([]Part, error) {
	rows, err := s.DB.Query(ctx, `SELECT id, state, output_key, input_object,
		COALESCE((SELECT n.owner || ' #' || n.id FROM leases l JOIN nodes n ON n.id=l.node_id WHERE l.job_id=p.id ORDER BY l.id DESC LIMIT 1), ''),
		COALESCE((SELECT sum(seconds) FROM usage u WHERE u.job_id=p.id), 0)::float8
		FROM (SELECT DISTINCT ON (COALESCE(NULLIF(input_object, ''), id::text)) id, state, output_key, input_object
			FROM jobs WHERE batch_id=$1 ORDER BY COALESCE(NULLIF(input_object, ''), id::text), id DESC) p
		ORDER BY input_object, id`, id)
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
