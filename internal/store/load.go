package store

import (
	"context"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
)

// Load is how busy a machine is, as its agent says. Percent, except IO; nil: not
// known. Only the machine's owner sees it: it could tell others about the
// owner's or a customer's work.
type Load struct {
	CPU    *float64 `json:"cpu"`
	Mem    *float64 `json:"mem"`
	Disk   *float64 `json:"disk"` // space taken
	IO     *float64 `json:"io"`   // MB/s, read and written
	GPU    *float64 `json:"gpu"`
	GPUMem *float64 `json:"gpu_mem"`
}

// LoadPoint is the average of a few minutes.
type LoadPoint struct {
	At time.Time `json:"at"`
	Load
}

func within(f *float64, most float64) *float64 {
	if f == nil || math.IsNaN(*f) {
		return nil
	}
	n := min(max(*f, 0), most)
	return &n
}

// SetLoad keeps one figure a minute, for a day.
func (s *Store) SetLoad(ctx context.Context, node int64, l Load) error {
	_, err := s.DB.Exec(ctx, `INSERT INTO node_load (node_id, at, cpu, mem, disk, io, gpu, gpu_mem)
		VALUES ($1, date_trunc('minute', now()), $2, $3, $4, $5, $6, $7) ON CONFLICT DO NOTHING`,
		node, within(l.CPU, 100), within(l.Mem, 100), within(l.Disk, 100), within(l.IO, 1e6), within(l.GPU, 100), within(l.GPUMem, 100))
	return err
}

// Loads is the last day of a machine of the caller's own, oldest first.
func (s *Store) Loads(ctx context.Context, u User, node int64) ([]LoadPoint, error) {
	var own bool
	if err := s.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM nodes WHERE id=$1 AND NOT removed AND account_id IS NOT DISTINCT FROM $2::bigint)`, node, u.ID).Scan(&own); err != nil {
		return nil, err
	}
	if !own {
		return nil, ErrNotFound
	}
	rows, err := s.DB.Query(ctx, `SELECT date_bin('10 minutes', at, 'epoch'), avg(cpu)::float8, avg(mem)::float8, avg(disk)::float8, avg(io)::float8, avg(gpu)::float8, avg(gpu_mem)::float8
		FROM node_load WHERE node_id=$1 AND at > now() - interval '24 hours' GROUP BY 1 ORDER BY 1`, node)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (p LoadPoint, err error) {
		err = r.Scan(&p.At, &p.CPU, &p.Mem, &p.Disk, &p.IO, &p.GPU, &p.GPUMem)
		return p, err
	})
}

// Up is how much of the time a machine was online. Time this server was down, and
// announced maintenance, count neither for nor against it.
type Up struct {
	Since   string     `json:"since"`   // the first day counted
	Percent *float64   `json:"percent"` // of at most 30 days; nil in the first week
	Days    []*float64 `json:"days"`    // percent, oldest first, the last is today (UTC); nil: nothing to count
}

const upDays = 30

// countUp runs once a minute. Heartbeats count the minutes a machine is online.
func (s *Store) countUp(ctx context.Context) error {
	if _, err := s.DB.Exec(ctx, `INSERT INTO node_days (node_id, day, excused)
		SELECT n.id, (now() AT TIME ZONE 'UTC')::date, 1 FROM nodes n WHERE NOT n.removed AND n.up_since IS NOT NULL AND `+InMaintenance+` AND n.last_heartbeat < now() - interval '1 minute'
		ON CONFLICT (node_id, day) DO UPDATE SET excused=node_days.excused+1`); err != nil {
		return err
	}
	// The minute that has just begun is left out: not every machine has reported in it.
	if _, err := s.DB.Exec(ctx, `UPDATE nodes n SET up_at=now(), up=(
		WITH days AS (SELECT d::date AS day FROM generate_series(GREATEST((n.up_since AT TIME ZONE 'UTC')::date, (now() AT TIME ZONE 'UTC')::date - $1::int + 1)::timestamp, (now() AT TIME ZONE 'UTC')::date::timestamp, interval '1 day') d),
		counted AS (SELECT d.day, COALESCE(m.minutes, 0) AS minutes, GREATEST(0, LEAST(COALESCE(u.minutes, 0) - CASE WHEN d.day = (now() AT TIME ZONE 'UTC')::date THEN 1 ELSE 0 END,
			floor(extract(epoch FROM LEAST(date_trunc('minute', now()), (d.day + 1)::timestamp AT TIME ZONE 'UTC') - n.up_since) / 60)) - COALESCE(m.excused, 0)) AS due
			FROM days d LEFT JOIN uptime u ON u.day=d.day LEFT JOIN node_days m ON m.node_id=n.id AND m.day=d.day)
		SELECT jsonb_build_object('since', to_char(n.up_since AT TIME ZONE 'UTC', 'YYYY-MM-DD'),
			'percent', CASE WHEN n.up_since < now() - interval '7 days' AND sum(due) > 0 THEN floor(1000 * sum(LEAST(minutes, due)) / sum(due)) / 10 END,
			'days', jsonb_agg(CASE WHEN due > 0 THEN floor(1000 * LEAST(minutes, due) / due) / 10 END ORDER BY day)) FROM counted)
		WHERE NOT n.removed AND n.up_since IS NOT NULL AND (n.up_at IS NULL OR n.up_at < now() - interval '10 minutes')`, upDays); err != nil {
		return err
	}
	if _, err := s.DB.Exec(ctx, `DELETE FROM node_load WHERE at < now() - interval '24 hours'`); err != nil {
		return err
	}
	_, err := s.DB.Exec(ctx, `DELETE FROM node_days WHERE day < (now() AT TIME ZONE 'UTC')::date - $1::int`, upDays)
	return err
}
