package store

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// Day is one day of an account's activity.
type Day struct {
	Date      string  `json:"date"`
	Succeeded int     `json:"succeeded"` // the account's own jobs, by the day submitted
	Failed    int     `json:"failed"`
	Cancelled int     `json:"cancelled"`
	Spent     int64   `json:"spent"`
	Earned    int64   `json:"earned"`       // the platform's fees for the operator
	Busy      float64 `json:"busy_seconds"` // time the account's machines spent on jobs
}

// Stats returns the last 14 days in the time zone, including empty ones. Jobs are always the account's own; the operator's money
// and machine time are platform totals.
func (s *Store) Stats(ctx context.Context, u User, zone string) ([]Day, error) {
	rows, err := s.DB.Query(ctx, `WITH days AS (
		SELECT generate_series((now() AT TIME ZONE $2)::date - 13, (now() AT TIME ZONE $2)::date, '1 day')::date AS d)
		SELECT to_char(d, 'YYYY-MM-DD'), j.ok, j.bad, j.off, m.spent, m.earned, b.busy FROM days
		CROSS JOIN LATERAL (SELECT
			count(*) FILTER (WHERE state='succeeded')::int AS ok,
			count(*) FILTER (WHERE state='failed')::int AS bad,
			count(*) FILTER (WHERE state='cancelled')::int AS off
			FROM jobs WHERE (created_at AT TIME ZONE $2)::date = d AND account_id IS NOT DISTINCT FROM $1::bigint) j
		CROSS JOIN LATERAL (SELECT
			COALESCE(-sum(amount) FILTER (WHERE kind='charge'), 0)::bigint AS spent,
			COALESCE(sum(amount) FILTER (WHERE kind = CASE WHEN $1::bigint IS NULL THEN 'fee' ELSE 'earning' END), 0)::bigint AS earned
			FROM ledger WHERE (created_at AT TIME ZONE $2)::date = d AND ($1::bigint IS NULL OR account_id = $1)) m
		CROSS JOIN LATERAL (SELECT COALESCE(sum(extract(epoch FROM l.ended_at - l.started_at)), 0)::float8 AS busy
			FROM leases l JOIN nodes n ON n.id=l.node_id
			WHERE (l.ended_at AT TIME ZONE $2)::date = d AND ($1::bigint IS NULL OR n.account_id = $1)) b
		ORDER BY d`, u.ID, zone)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Day])
}
