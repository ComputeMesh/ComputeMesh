package store

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"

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
func (s *Store) CreateEnrollToken(ctx context.Context, u User, tokenHash string, count int, group, nodeType string) error {
	_, err := s.DB.Exec(ctx, `INSERT INTO enroll_tokens (token_hash, account_id, created_by, uses, pool, node_type, expiry)
		VALUES ($1,$2,$3,$4,$5,$6, now() + CASE WHEN $4 > 1 THEN interval '4 hours' ELSE interval '1 hour' END)`, tokenHash, u.ID, cmp.Or(u.FullName, u.Name), count, group, nodeType)
	return err
}

// CancelEnrollToken ends a command that adds machines before its time is over.
func (s *Store) CancelEnrollToken(ctx context.Context, u User, tokenHash string) error {
	return s.changed(ctx, `DELETE FROM enroll_tokens WHERE token_hash=$1 AND account_id IS NOT DISTINCT FROM $2::bigint`, tokenHash, u.ID)
}

// notApproved is why a machine that nobody has approved takes no jobs.
const notApproved = "Waiting for your approval"

// ApproveNode lets a new machine of the caller's own company take jobs.
func (s *Store) ApproveNode(ctx context.Context, u User, node int64) error {
	if !manages(u) {
		return ErrNotFound
	}
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var group string
		err := tx.QueryRow(ctx, `UPDATE nodes SET join_code='', join_from='', blocked=CASE WHEN blocked=$3 THEN '' ELSE blocked END
			WHERE id=$1 AND account_id IS NOT DISTINCT FROM $2::bigint AND NOT removed AND join_code <> '' RETURNING join_pool`, node, u.ID, notApproved).Scan(&group)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil || group == "" {
			return err
		}
		// A full group stays as it is. Otherwise its earlier check no longer holds.
		_, err = tx.Exec(ctx, `UPDATE nodes SET pool=$3, join_pool='', links=NULL, link_asked=NULL, link_word='', link_addresses=NULL, link_group=0
			WHERE account_id IS NOT DISTINCT FROM $2::bigint AND NOT removed AND (id=$1 OR pool=$3)
			AND (SELECT count(*) FROM nodes WHERE account_id IS NOT DISTINCT FROM $2::bigint AND NOT removed AND pool=$3) < $4`, node, u.ID, group, MaxGroup)
		return err
	})
}

// printable is a name that a machine chose for itself, fit for a message.
func printable(name string) string {
	name = strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return -1
	}, name)
	return string([]rune(name)[:min(60, len([]rune(name)))])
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
// With a JoinCode the machine takes no jobs until its company approves it.
func (s *Store) Redeem(ctx context.Context, enrollHash string, n Node, nodeHash string) (id int64, err error) {
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var account *int64
		var by, group, nodeType string
		err := tx.QueryRow(ctx, `UPDATE enroll_tokens SET uses=uses-1 WHERE token_hash=$1 AND expiry > now() AND uses > 0
			RETURNING account_id, created_by, pool, node_type`, enrollHash).Scan(&account, &by, &group, &nodeType)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM enroll_tokens WHERE uses < 1 OR expiry < now()`); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO nodes (owner, token_hash, arch, cpu, mem_mb, disk_mb, schedule, account_id, gpus, isolated, added_by, sandboxed, batch_only, private, confidential, green, reach_ask, reach_asked, join_code, join_from, blocked, join_pool, node_type)
			-- with billing on, a company's machine is shared only once its owner says so, with a price
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,
			-- its network is checked once by itself, if it comes online within the hour
			22001, now() + interval '1 hour', $17, $18, CASE WHEN $17='' THEN '' ELSE $19 END, $20, $21) RETURNING id`,
			n.Owner, nodeHash, n.Arch, n.CPU, n.MemMB, n.DiskMB, n.Schedule, account, n.GPUs, n.Isolated, by, n.Sandboxed, n.BatchOnly, account != nil && s.Pricing != nil, n.Confidential, n.Green, n.JoinCode, n.JoinFrom, notApproved, group, nodeType).Scan(&id); err != nil || n.JoinCode == "" || account == nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO notices (account_id, node_id, kind, title, text, mailed) VALUES ($1, $2, 'join', $3, $4, false)`, account, id,
			fmt.Sprintf("Machine %s wants to join", printable(n.Owner)), fmt.Sprintf("Its number is %s, and it connected from %s with a command made by %s. Approve it only if the same number is on its screen. If you do not know it, remove it.", n.JoinCode, cmp.Or(n.JoinFrom, "an unknown address"), cmp.Or(by, "your company")))
		return err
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
