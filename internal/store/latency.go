package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// Target is a place a customer wants machines to measure their latency to.
type Target struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Host string `json:"host"`
	Kind string `json:"kind"` // "service" or "storage"
}

// Measurement is what one machine last found for one target. MS is -1 when
// there was no answer.
type Measurement struct {
	Node   int64     `json:"node"`
	Target int64     `json:"target"`
	MS     int       `json:"ms"`
	At     time.Time `json:"at"`
}

const maxTargets = 5

var ErrTargets = errors.New("at most 5 places, each with its own name")

// lends is true when machine n may work for the account that owns target t.
const lends = `(n.account_id IS NULL OR n.account_id IS NOT DISTINCT FROM t.account_id OR EXISTS (
	SELECT 1 FROM partners p JOIN accounts c ON c.external_id = 'company:' || p.company
	WHERE p.accepted AND p.owner = n.account_id AND c.id = t.account_id))`

func (s *Store) Targets(ctx context.Context, account *int64) ([]Target, error) {
	rows, err := s.DB.Query(ctx, `SELECT id, name, host, kind FROM latency_targets
		WHERE account_id IS NOT DISTINCT FROM $1::bigint ORDER BY kind DESC, name`, account)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Target])
}

func (s *Store) AddTarget(ctx context.Context, account *int64, name, host string) error {
	tag, err := s.DB.Exec(ctx, `INSERT INTO latency_targets (account_id, name, host)
		SELECT $1::bigint, $2, $3 WHERE (SELECT count(*) FROM latency_targets
			WHERE account_id IS NOT DISTINCT FROM $1::bigint AND kind='service') < $4
		ON CONFLICT DO NOTHING`, account, name, host, maxTargets)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrTargets
	}
	return err
}

func (s *Store) RemoveTarget(ctx context.Context, account *int64, id int64) error {
	_, err := s.DB.Exec(ctx, `DELETE FROM latency_targets WHERE id=$1 AND kind='service'
		AND account_id IS NOT DISTINCT FROM $2::bigint`, id, account)
	return err
}

// StorageTarget keeps the target for the account's connected storage in step
// with it; host "" means none is connected.
func (s *Store) StorageTarget(ctx context.Context, account *int64, host string) error {
	_, err := s.DB.Exec(ctx, `DELETE FROM latency_targets WHERE kind='storage'
		AND account_id IS NOT DISTINCT FROM $1::bigint AND host <> $2`, account, host)
	if err != nil || host == "" {
		return err
	}
	_, err = s.DB.Exec(ctx, `INSERT INTO latency_targets (account_id, name, host, kind)
		VALUES ($1, 'My storage', $2, 'storage') ON CONFLICT DO NOTHING`, account, host)
	return err
}

// Due lists a few places the machine should measure now: more often while it
// runs a job.
func (s *Store) Due(ctx context.Context, node int64) ([]Target, error) {
	rows, err := s.DB.Query(ctx, `SELECT t.id, t.name, t.host, t.kind FROM latency_targets t, nodes n
		WHERE n.id=$1 AND n.probes AND n.blocked='' AND `+lends+`
		AND NOT EXISTS (SELECT 1 FROM latency l WHERE l.node_id=n.id AND l.target_id=t.id AND l.at > now() -
			CASE WHEN EXISTS (SELECT 1 FROM leases WHERE node_id=n.id AND active) THEN interval '1 minute' ELSE interval '5 minutes' END)
		ORDER BY t.id LIMIT 3`, node)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Target])
}

// Measured records a machine's figure, if it was one it may be asked for.
func (s *Store) Measured(ctx context.Context, node, target int64, ms int) error {
	_, err := s.DB.Exec(ctx, `INSERT INTO latency (node_id, target_id, ms)
		SELECT n.id, t.id, $3 FROM latency_targets t, nodes n WHERE n.id=$1 AND t.id=$2 AND n.probes AND `+lends+`
		AND NOT EXISTS (SELECT 1 FROM latency l WHERE l.node_id=n.id AND l.target_id=t.id AND l.at > now() - interval '30 seconds')`,
		node, target, ms)
	if err == nil {
		_, err = s.DB.Exec(ctx, `DELETE FROM latency WHERE node_id=$1 AND at < now() - interval '24 hours'`, node)
	}
	return err
}

// Latencies is the newest figure from each machine the account may use, for
// each of its targets.
func (s *Store) Latencies(ctx context.Context, account *int64) ([]Measurement, error) {
	rows, err := s.DB.Query(ctx, `SELECT DISTINCT ON (l.node_id, l.target_id) l.node_id, l.target_id, l.ms, l.at
		FROM latency l JOIN latency_targets t ON t.id=l.target_id JOIN nodes n ON n.id=l.node_id
		WHERE t.account_id IS NOT DISTINCT FROM $1::bigint AND NOT n.removed AND `+lends+`
		ORDER BY l.node_id, l.target_id, l.at DESC`, account)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Measurement])
}

// JobLatency is the last day's figures for the machine running the job.
func (s *Store) JobLatency(ctx context.Context, account *int64, job, target int64) ([]Measurement, error) {
	rows, err := s.DB.Query(ctx, `SELECT l.node_id, l.target_id, l.ms, l.at FROM latency l
		JOIN latency_targets t ON t.id=l.target_id JOIN leases a ON a.node_id=l.node_id
		WHERE a.job_id=$2 AND a.active AND l.target_id=$3 AND t.account_id IS NOT DISTINCT FROM $1::bigint
		AND l.at >= a.started_at - interval '1 hour' ORDER BY l.at DESC LIMIT 120`, account, job, target)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Measurement])
}

// OwnsTarget reports whether the target is one of the account's.
func (s *Store) OwnsTarget(ctx context.Context, account *int64, id int64) (ok bool, err error) {
	err = s.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM latency_targets WHERE id=$1 AND account_id IS NOT DISTINCT FROM $2::bigint)`, id, account).Scan(&ok)
	return ok, err
}
