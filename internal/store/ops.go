package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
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
	Text    string // one line, for chat
	Title   string
	Status  string
	Job     bool // else a machine
	ID      int64
	Name    string
	Machine string // where a job ran
	Seconds int
}

// Notices returns what has happened since the last call: finished jobs, and
// machines that went away or came back. Each is returned once.
func (s *Store) Notices(ctx context.Context) ([]Notice, error) {
	var out []Notice
	collect := func(sql string, fill func(*Notice, string)) error {
		rows, err := s.DB.Query(ctx, sql)
		if err != nil {
			return err
		}
		list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Notice, error) {
			var n Notice
			var state string
			err := row.Scan(&n.Account, &n.ID, &n.Name, &state, &n.Machine, &n.Seconds)
			fill(&n, state)
			n.Text = "ComputeMesh: " + strings.ToLower(n.Title[:1]) + n.Title[1:] + "."
			return n, err
		})
		out = append(out, list...)
		return err
	}
	machine := func(status, words string) func(*Notice, string) {
		return func(n *Notice, _ string) {
			n.Status, n.Title = status, fmt.Sprintf("Machine %s #%d is %s", n.Name, n.ID, words)
		}
	}
	err := errors.Join(
		// The machine by number only: its name is its owner's business.
		collect(`UPDATE jobs SET notified=true WHERE NOT notified AND batch_id IS NULL AND state IN ('succeeded','failed') RETURNING account_id, id, name, state,
			COALESCE((SELECT '#' || l.node_id FROM leases l WHERE l.job_id=jobs.id ORDER BY l.id DESC LIMIT 1), ''),
			COALESCE((SELECT sum(u.seconds) FROM usage u WHERE u.job_id=jobs.id), 0)::int`,
			func(n *Notice, state string) {
				n.Job, n.Status, n.Title = true, "Succeeded", fmt.Sprintf("Job #%d %s", n.ID, state)
				if state == "failed" {
					n.Status = "Failed"
				}
			}),
		// One message for a whole group, when nothing of it is left to do.
		collect(`WITH done AS (UPDATE jobs j SET notified=true WHERE NOT notified AND batch_id IS NOT NULL AND state IN ('succeeded','failed')
				AND NOT EXISTS (SELECT 1 FROM jobs o WHERE o.batch_id=j.batch_id AND o.state IN ('pending','assigned','running'))
				RETURNING j.id, j.account_id, j.batch_id, j.state)
			SELECT account_id, batch_id, '', count(*) FILTER (WHERE state='succeeded') || ' of ' || count(*) || CASE WHEN bool_or(state='failed') THEN ' jobs succeeded' ELSE ' jobs succeeded ' END, '',
				COALESCE((SELECT sum(u.seconds) FROM usage u JOIN jobs p ON p.id=u.job_id WHERE p.batch_id=done.batch_id), 0)::int
			FROM done GROUP BY account_id, batch_id`,
			func(n *Notice, state string) {
				n.Job, n.Status, n.Title = true, "Succeeded", fmt.Sprintf("Job group #%d finished: %s", n.ID, strings.TrimSpace(state))
				if !strings.HasSuffix(state, " ") {
					n.Status = "Failed"
				}
			}),
		// Two minutes, so a restart or a short network fault says nothing.
		collect(`UPDATE nodes n SET told_offline=true WHERE NOT `+InMaintenance+` AND NOT removed AND NOT told_offline AND last_heartbeat < now() - interval '2 minutes' RETURNING account_id, id, owner, '', '', 0`,
			machine("Offline", "offline")),
		collect(`UPDATE nodes SET told_offline=false WHERE NOT removed AND told_offline AND last_heartbeat > now() - interval '30 seconds' RETURNING account_id, id, owner, '', '', 0`,
			machine("Online", "back online")),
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
