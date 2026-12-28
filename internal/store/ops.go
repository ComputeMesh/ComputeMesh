package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

type Event struct {
	Actor  string    `json:"actor"`
	Action string    `json:"action"`
	At     time.Time `json:"at"`
}

func (s *Store) Audit(ctx context.Context, account *int64, actor, action string) error {
	_, err := s.DB.Exec(ctx, `INSERT INTO audit (account_id, actor, action) VALUES ($1,$2,$3)`, account, actor, action)
	return err
}

// Activity returns the account's newest entries. No account sees another's.
func (s *Store) Activity(ctx context.Context, account *int64) ([]Event, error) {
	rows, err := s.DB.Query(ctx, `SELECT actor, action, at FROM audit
		WHERE account_id IS NOT DISTINCT FROM $1::bigint ORDER BY id DESC LIMIT 100`, account)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Event])
}

// Unfinished counts an account's jobs that are waiting or running.
func (s *Store) Unfinished(ctx context.Context, account *int64) (n int, err error) {
	err = s.DB.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE account_id IS NOT DISTINCT FROM $1
		AND state IN ('pending','assigned','running')`, account).Scan(&n)
	return n, err
}

// Webhook returns the sealed address, or ErrNotFound.
func (s *Store) Webhook(ctx context.Context, account *int64) ([]byte, error) {
	var sealed []byte
	err := s.DB.QueryRow(ctx, `SELECT url FROM webhooks WHERE COALESCE(account_id,0) = COALESCE($1::bigint,0)`, account).Scan(&sealed)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNotFound
	}
	return sealed, err
}

// SetWebhook stores the sealed address; nil removes it.
func (s *Store) SetWebhook(ctx context.Context, account *int64, sealed []byte) error {
	if sealed == nil {
		_, err := s.DB.Exec(ctx, `DELETE FROM webhooks WHERE COALESCE(account_id,0) = COALESCE($1::bigint,0)`, account)
		return err
	}
	_, err := s.DB.Exec(ctx, `INSERT INTO webhooks (account_id, url) VALUES ($1,$2)
		ON CONFLICT ((COALESCE(account_id, 0))) DO UPDATE SET url=$2`, account, sealed)
	return err
}

type Notice struct {
	Account *int64
	Text    string
}

// Notices returns what has happened since the last call: finished jobs, and
// machines that went away or came back. Each is returned once.
func (s *Store) Notices(ctx context.Context) ([]Notice, error) {
	var out []Notice
	collect := func(sql string, text func(int64, string) string) error {
		rows, err := s.DB.Query(ctx, sql)
		if err != nil {
			return err
		}
		var account *int64
		var id int64
		var what string
		_, err = pgx.ForEachRow(rows, []any{&account, &id, &what}, func() error {
			var a *int64
			if account != nil {
				v := *account
				a = &v
			}
			out = append(out, Notice{a, text(id, what)})
			return nil
		})
		return err
	}
	err := errors.Join(
		collect(`UPDATE jobs SET notified=true WHERE NOT notified AND state IN ('succeeded','failed') RETURNING account_id, id, state`,
			func(id int64, state string) string { return fmt.Sprintf("ComputeMesh: job #%d %s.", id, state) }),
		// Two minutes, so a restart or a short network fault says nothing.
		collect(`UPDATE nodes SET told_offline=true WHERE NOT removed AND NOT told_offline AND last_heartbeat < now() - interval '2 minutes' RETURNING account_id, id, owner`,
			func(id int64, name string) string {
				return fmt.Sprintf("ComputeMesh: machine %s #%d is offline.", name, id)
			}),
		collect(`UPDATE nodes SET told_offline=false WHERE NOT removed AND told_offline AND last_heartbeat > now() - interval '30 seconds' RETURNING account_id, id, owner`,
			func(id int64, name string) string {
				return fmt.Sprintf("ComputeMesh: machine %s #%d is back online.", name, id)
			}),
	)
	return out, err
}

// Totals are the numbers a monitoring system watches.
func (s *Store) Totals(ctx context.Context) (map[string]int, error) {
	rows, err := s.DB.Query(ctx, `SELECT 'computemesh_jobs{state="' || state || '"}', count(*) FROM jobs GROUP BY state
		UNION ALL SELECT 'computemesh_machines{online="' || COALESCE(last_heartbeat > now() - interval '30 seconds', false) || '"}', count(*)
		FROM nodes WHERE NOT removed GROUP BY 1`)
	if err != nil {
		return nil, err
	}
	out := map[string]int{}
	var name string
	var n int
	_, err = pgx.ForEachRow(rows, []any{&name, &n}, func() error { out[name] = n; return nil })
	return out, err
}
