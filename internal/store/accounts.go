package store

import (
	"cmp"
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// User is whoever holds an API key. A nil ID is the operator, who sees everything.
type User struct {
	ID           *int64
	Name         string // the person or key holder
	Account      string // the company or person that owns jobs and machines
	FullName     string // from single sign-on
	Email        string // from single sign-on
	Company      bool   // the account is shared by a company
	CompanyAdmin bool   // may act for the company in the marketplace
	Consumer     bool   // may deploy jobs
	Provider     bool   // may share hardware
	KeyRole      string // set when signed in with an access key
	KeyBy        string // the person that access key belongs to
}

func (u User) Admin() bool { return u.ID == nil }

func (s *Store) CreateAccount(ctx context.Context, name, keyHash string) error {
	_, err := s.DB.Exec(ctx, `INSERT INTO accounts (name, key_hash) VALUES ($1,$2)`, name, keyHash)
	return err
}

func (s *Store) UserByKey(ctx context.Context, keyHash string) (User, error) {
	var u User
	err := s.DB.QueryRow(ctx, `SELECT id, name FROM accounts WHERE key_hash=$1`, keyHash).Scan(&u.ID, &u.Name)
	if errors.Is(err, pgx.ErrNoRows) {
		return u, ErrNotFound
	}
	return u, err
}

// SSOAccount finds or creates the account for a company or user from sign-on.
func (s *Store) SSOAccount(ctx context.Context, external, name string) (id int64, err error) {
	err = s.DB.QueryRow(ctx, `INSERT INTO accounts (name, external_id) VALUES ($1,$2)
		ON CONFLICT (external_id) DO UPDATE SET name=excluded.name RETURNING id`, name, external).Scan(&id)
	return id, err
}

// MaxEnroll is the most machines one token can add.
const MaxEnroll = 50

// CreateEnrollToken allows count machines to join the user's account: one
// within an hour, several within a day.
func (s *Store) CreateEnrollToken(ctx context.Context, u User, tokenHash string, count int) error {
	_, err := s.DB.Exec(ctx, `INSERT INTO enroll_tokens (token_hash, account_id, created_by, uses, expiry)
		VALUES ($1,$2,$3,$4, now() + CASE WHEN $4 > 1 THEN interval '1 day' ELSE interval '1 hour' END)`, tokenHash, u.ID, cmp.Or(u.FullName, u.Name), count)
	return err
}

// NameAdder puts a person's name on the machines they added under their sign-in
// name, which is often an email address.
func (s *Store) NameAdder(ctx context.Context, u User) error {
	if u.FullName == "" || u.FullName == u.Name {
		return nil
	}
	_, err := s.DB.Exec(ctx, `UPDATE nodes SET added_by=$3 WHERE added_by=$2 AND account_id IS NOT DISTINCT FROM $1::bigint`, u.ID, u.Name, u.FullName)
	return err
}

// Redeem spends one use of an enrollment token and adds the node in one transaction.
func (s *Store) Redeem(ctx context.Context, enrollHash string, n Node, nodeHash string) (id int64, err error) {
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var account *int64
		var by string
		err := tx.QueryRow(ctx, `UPDATE enroll_tokens SET uses=uses-1 WHERE token_hash=$1 AND expiry > now() AND uses > 0
			RETURNING account_id, created_by`, enrollHash).Scan(&account, &by)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM enroll_tokens WHERE uses < 1 OR expiry < now()`); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `INSERT INTO nodes (owner, token_hash, arch, cpu, mem_mb, disk_mb, schedule, account_id, gpus, isolated, added_by, sandboxed, batch_only, private, confidential, green, reach_ask, reach_asked)
			-- with billing on, a company's machine is shared only once its owner says so, with a price
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,
			-- its network is checked once by itself, if it comes online within the hour
			22001, now() + interval '1 hour') RETURNING id`,
			n.Owner, nodeHash, n.Arch, n.CPU, n.MemMB, n.DiskMB, n.Schedule, account, n.GPUs, n.Isolated, by, n.Sandboxed, n.BatchOnly, account != nil && s.Pricing != nil, n.Confidential, n.Green).Scan(&id)
	})
	return id, err
}

// Owns reports ErrNotFound unless the job belongs to the user's account, so IDs reveal
// nothing. The operator is a tenant like any other here: it sees only its own jobs.
func (s *Store) Owns(ctx context.Context, u User, job int64) error {
	var ok bool
	err := s.DB.QueryRow(ctx, `SELECT account_id IS NOT DISTINCT FROM $2::bigint FROM jobs WHERE id=$1`, job, u.ID).Scan(&ok)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !ok) {
		return ErrNotFound
	}
	return err
}

var ErrInUse = errors.New("cancel your unfinished jobs before you stop deploying, and stop your machines before you stop providing")

// ChosenRoles applies what a person picked in Settings over the sign-on roles.
func (s *Store) ChosenRoles(ctx context.Context, id int64, consumer, provider bool) (bool, bool, error) {
	err := s.DB.QueryRow(ctx, `SELECT COALESCE(consumer, $2), COALESCE(provider, $3) FROM accounts WHERE id=$1`,
		id, consumer, provider).Scan(&consumer, &provider)
	return consumer, provider, err
}

// ChooseRoles refuses to hide a role that still has work or machines running.
func (s *Store) ChooseRoles(ctx context.Context, id int64, consumer, provider bool) error {
	tag, err := s.DB.Exec(ctx, `UPDATE accounts SET consumer=$2, provider=$3 WHERE id=$1
		AND ($2 OR NOT EXISTS (SELECT 1 FROM jobs WHERE account_id=$1 AND state IN ('pending','assigned','running')))
		AND ($3 OR NOT EXISTS (SELECT 1 FROM nodes WHERE account_id=$1 AND NOT paused
			AND last_heartbeat > now() - interval '30 seconds'))`, id, consumer, provider)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrInUse
	}
	return err
}
