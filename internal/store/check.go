package store

import (
	"context"
	"time"
)

// Check is what a machine's agent measured on it. It is the machine's own word:
// good for finding faults, not proof.
type Check struct {
	OK    bool    `json:"ok"`            // the test job ran, with the graphics cards if it has any
	Error string  `json:"error"`         // why not
	Disk  float64 `json:"disk_mb_s"`     // writing; 0 is not measured
	Down  float64 `json:"download_mbit"` // from this server; 0 is not measured
	GPU   string  `json:"gpu"`           // what the test job saw; "" is none
	Took  float64 `json:"start_s"`       // how long the test job needed
}

// checkEvery is how often a machine checks itself without being asked.
const checkEvery = 30 * 24 * time.Hour

// CheckDue says whether a machine is to check itself when it is next free.
// One that failed tries again after a day.
func (s *Store) CheckDue(ctx context.Context, node int64) (due bool, err error) {
	err = s.DB.QueryRow(ctx, `SELECT check_asked OR checked_at IS NULL OR checked_at < now() - $2::interval
		OR (NOT (checked->>'ok')::boolean AND checked_at < now() - interval '1 day') FROM nodes WHERE id=$1`, node, checkEvery.String()).Scan(&due)
	return due, err
}

// AskCheck is the owner wanting a new check. The machine does it between jobs.
func (s *Store) AskCheck(ctx context.Context, u User, node int64) error {
	if !manages(u) {
		return ErrNotFound
	}
	return s.changed(ctx, `UPDATE nodes SET check_asked=true WHERE id=$1 AND NOT removed AND account_id IS NOT DISTINCT FROM $2::bigint`, node, u.ID)
}

// SetCheck records a check and tells the owner when a machine starts to fail it.
func (s *Store) SetCheck(ctx context.Context, node int64, c Check) error {
	_, err := s.DB.Exec(ctx, `WITH before AS (SELECT id, COALESCE((checked->>'ok')::boolean, true) AS ok FROM nodes WHERE id=$1),
		done AS (UPDATE nodes SET checked=$2, checked_at=now(), check_asked=false WHERE id=$1 RETURNING id, account_id, owner)
		INSERT INTO notices (account_id, node_id, kind, title, text, mailed)
		SELECT d.account_id, d.id, 'check', format('Machine %s #%s did not pass its check', d.owner, d.id),
			format('The test job did not work on machine %s #%s: %s', d.owner, d.id, $3::text), false
		FROM done d JOIN before b USING (id) WHERE b.ok AND NOT $4 AND d.account_id IS NOT NULL`, node, c, c.Error, c.OK)
	return err
}
