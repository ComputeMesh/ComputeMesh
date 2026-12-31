package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// Watch is a machine a company waits for. It gets one notice when such a machine
// is free, and then the watch is over.
type Watch struct {
	ID       int64     `json:"id"`
	GPUModel string    `json:"gpu_model"`  // part of the name; "" is any
	GPUMemMB int       `json:"gpu_mem_mb"` // of one card
	GPUs     int       `json:"gpus"`
	CPU      int       `json:"cpu"`
	MemMB    int       `json:"mem_mb"`
	MaxPrice int64     `json:"max_price"` // per hour; 0 is any
	Created  time.Time `json:"created_at"`
}

const (
	maxWatches = 10
	watchFor   = 90 * 24 * time.Hour
)

var ErrManyWatches = errors.New("you can wait for 10 kinds of machine at a time: delete one first")

func (s *Store) Watches(ctx context.Context, u User) ([]Watch, error) {
	rows, err := s.DB.Query(ctx, `SELECT id, gpu_model, gpu_mem_mb, gpus, cpu, mem_mb, max_price, created_at FROM watches WHERE account_id=$1 ORDER BY id`, u.ID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Watch])
}

func (s *Store) AddWatch(ctx context.Context, u User, w Watch) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		// The lock keeps two requests at once from both being the tenth.
		if _, err := tx.Exec(ctx, `SELECT 1 FROM accounts WHERE id=$1 FOR UPDATE`, u.ID); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO watches (account_id, gpu_model, gpu_mem_mb, gpus, cpu, mem_mb, max_price)
			SELECT $1::bigint,$2,$3,$4,$5,$6,$7 WHERE (SELECT count(*) FROM watches WHERE account_id=$1) < $8`, u.ID, w.GPUModel, w.GPUMemMB, w.GPUs, w.CPU, w.MemMB, w.MaxPrice, maxWatches)
		if err == nil && tag.RowsAffected() == 0 {
			return ErrManyWatches
		}
		return err
	})
}

func (s *Store) DeleteWatch(ctx context.Context, u User, id int64) error {
	return s.changed(ctx, `DELETE FROM watches WHERE id=$1 AND account_id=$2`, id, u.ID)
}

// watched tells companies about machines they wait for. A machine of a partner is
// named; of another listed company only that it exists, as in the marketplace.
func (s *Store) watched(ctx context.Context) error {
	_, err := s.DB.Exec(ctx, `WITH old AS (DELETE FROM watches WHERE created_at < now() - $1::interval),
		hit AS (SELECT DISTINCT ON (w.id) w.id, w.account_id, n.id AS node, a.name, x.partner, n.gpus, n.gpu_model, n.cpu, n.mem_mb
			FROM watches w JOIN accounts c ON c.id=w.account_id AND NOT c.suspended
			JOIN nodes n ON n.account_id IS DISTINCT FROM w.account_id AND n.cpu >= w.cpu AND n.mem_mb >= w.mem_mb AND n.gpus >= w.gpus
				AND (w.gpu_mem_mb = 0 OR n.gpu_mem_mb >= w.gpu_mem_mb) AND strpos(lower(n.gpu_model), lower(w.gpu_model)) > 0
			JOIN accounts a ON a.id=n.account_id AND NOT a.suspended
			CROSS JOIN LATERAL (SELECT EXISTS (SELECT 1 FROM partners p WHERE p.accepted AND p.owner=a.id AND c.external_id='company:' || p.company) AS partner) x
			WHERE w.created_at >= now() - $1::interval AND NOT n.removed AND (n.isolated OR n.sandboxed) AND NOT n.private AND NOT n.paused AND n.blocked=''
				AND n.reclaim_at IS NULL AND n.remove_at IS NULL AND NOT `+InMaintenance+` AND n.last_heartbeat > now() - interval '30 seconds'
				AND (NOT $2 OR n.price > 0) AND (w.max_price = 0 OR price_for(n.id, w.account_id, true) <= w.max_price)
				AND NOT EXISTS (SELECT 1 FROM leases l WHERE l.node_id=n.id AND l.active)
				AND NOT EXISTS (SELECT 1 FROM bookings b WHERE b.node_id=n.id AND b.state='booked' AND b.starts_at <= now() + interval '10 minutes' AND b.ends_at > now())
				AND NOT paused_for(a.id, w.account_id) AND (x.partner OR EXISTS (SELECT 1 FROM listings v WHERE v.account_id=a.id AND v.listed AND v.approved) AND NOT hidden_from(a.id, w.account_id))
			ORDER BY w.id, x.partner DESC, price_for(n.id, w.account_id, true), n.id),
		done AS (DELETE FROM watches w USING hit WHERE w.id=hit.id)
		INSERT INTO notices (account_id, node_id, kind, title, text, mailed)
		SELECT account_id, CASE WHEN partner THEN node ELSE 0 END, 'free', 'A machine you wait for is free',
			CASE WHEN partner THEN 'Machine #' || node || ' of ' || name ELSE 'A machine of ' || name END || ' is free now: '
			|| CASE WHEN gpus > 0 THEN gpus || ' × ' || COALESCE(NULLIF(gpu_model, ''), 'GPU') || ', ' ELSE '' END || cpu || ' CPU, ' || mem_mb / 1024 || ' GB memory. '
			|| CASE WHEN partner THEN 'It is not kept for you, so deploy soon.' ELSE 'Request access to the company first. The machine is not kept for you.' END, false
		FROM hit`, watchFor.String(), s.Pricing != nil)
	return err
}
