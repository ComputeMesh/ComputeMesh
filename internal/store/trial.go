package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// A trial is a free test of a partner's machine: a job this server writes itself,
// so that nobody computes for free. Its owner allows it for each machine.
const trialEvery = 30 * 24 * time.Hour

var (
	ErrNoTrial    = errors.New("free tests are not offered on this machine now: its owner may not allow them, or it is offline")
	ErrTrialDone  = errors.New("your company has tested this machine already: one free test every 30 days")
	ErrTrialAgain = errors.New("three tests of this machine did not finish today: try again tomorrow, or ask its owner")
	ErrTrialTerms = errors.New("the conditions you agreed on with the owner do not allow a test of this machine now")
	ErrTrialBusy  = errors.New("this machine is busy, booked or in maintenance: test it when it is free")
)

// Trial is one free test and what it measured.
type Trial struct {
	Job     int64     `json:"job_id"`
	Node    int64     `json:"node_id"`
	Company string    `json:"company"`
	State   string    `json:"state"`
	Created time.Time `json:"created_at"`
	CPU     int       `json:"cpu"`
	MemMB   int       `json:"mem_mb"`
	GPUs    int       `json:"gpus"`
	Start   float64   `json:"start_s"` // starting and finishing the job, without the work itself
	Logs    string    `json:"-"`
	Seconds float64   `json:"-"` // from the machine taking the job to its end
}

// SetTrials says whether partners may test a machine for free.
func (s *Store) SetTrials(ctx context.Context, u User, node int64, on bool) error {
	if !manages(u) {
		return ErrNotFound
	}
	return s.changed(ctx, `UPDATE nodes SET trials=$3 WHERE id=$1 AND NOT removed AND account_id IS NOT DISTINCT FROM $2::bigint`, node, u.ID, on)
}

// mayTry checks, as a trial is stored, that the company may have another one.
func mayTry(ctx context.Context, tx pgx.Tx, j Job) error {
	// The lock makes two tests asked for at the same moment count each other.
	if _, err := tx.Exec(ctx, `SELECT 1 FROM accounts WHERE id=$1 FOR UPDATE`, j.AccountID); err != nil {
		return err
	}
	var breach string
	if err := tx.QueryRow(ctx, `SELECT COALESCE((SELECT terms_breach(p.agreement, now(), $3, price_for(n.id, $1, false), n.country, n.isolated)
		FROM nodes n JOIN partners p ON p.owner = n.account_id AND p.accepted JOIN accounts c ON c.external_id = 'company:' || p.company
		WHERE n.id = $2 AND c.id = $1), '')`, j.AccountID, j.Target, j.TimeoutS).Scan(&breach); err != nil {
		return err
	}
	if breach != "" {
		return fmt.Errorf("%w: %s", ErrTrialTerms, breach)
	}
	var done, lately bool
	if err := tx.QueryRow(ctx, `SELECT COALESCE(bool_or(state NOT IN ('failed','cancelled')), false), count(*) FILTER (WHERE created_at > now() - interval '1 day') >= 3
		FROM jobs WHERE account_id=$1 AND trial_node=$2 AND created_at > now() - $3::interval`, j.AccountID, j.Target, trialEvery.String()).Scan(&done, &lately); err != nil {
		return err
	}
	if done {
		return ErrTrialDone
	}
	if lately {
		return ErrTrialAgain
	}
	return nil
}

// Trials are a company's tests of the last 30 days, newest first.
func (s *Store) Trials(ctx context.Context, u User) ([]Trial, error) {
	rows, err := s.DB.Query(ctx, `SELECT j.id, j.trial_node, COALESCE(a.name, 'ComputeMesh'), j.state, j.created_at, j.cpu, j.mem_mb, j.gpus, 0::float8, j.logs,
		COALESCE((SELECT extract(epoch FROM l.ended_at - l.started_at) FROM leases l WHERE l.job_id=j.id AND NOT l.active ORDER BY l.id DESC LIMIT 1), 0)::float8
		FROM jobs j JOIN nodes n ON n.id=j.trial_node LEFT JOIN accounts a ON a.id=n.account_id
		WHERE j.account_id=$1 AND j.created_at > now() - $2::interval ORDER BY j.id DESC LIMIT 100`, u.ID, trialEvery.String())
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Trial])
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].Logs, err = s.Open(list[i].Logs); err != nil {
			return nil, err
		}
	}
	return list, nil
}

// EndTrials gives up on tests that cannot start: they never move to another machine.
func (s *Store) EndTrials(ctx context.Context) error {
	_, err := s.DB.Exec(ctx, `UPDATE jobs j SET state='cancelled' WHERE j.trial_node IS NOT NULL AND j.state='pending'
		AND (j.target_node IS NULL OR j.created_at < now() - interval '1 hour' OR NOT EXISTS (SELECT 1 FROM nodes n WHERE n.id=j.target_node AND n.trials))`)
	return err
}
