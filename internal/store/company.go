package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Signup is a company asking to join.
type Signup struct {
	ID       int64     `json:"id"`
	Company  string    `json:"company"`
	First    string    `json:"first_name"`
	Last     string    `json:"last_name"`
	Email    string    `json:"email"`
	Consumer bool      `json:"consumer"`
	Provider bool      `json:"provider"`
	Created  time.Time `json:"created_at"`
	Invite   *int64    `json:"-"` // the provider's invitation it came from
	From     string    `json:"invited_by"`
}

var (
	ErrTaken = errors.New("that company name or email address is already waiting for approval")
	ErrFull  = errors.New("registrations are paused: try again later")
)

// maxSignups stops anyone filling the queue without end.
const maxSignups = 200

func (s *Store) AddSignup(ctx context.Context, r Signup) error {
	tag, err := s.DB.Exec(ctx, `INSERT INTO signups (company, first_name, last_name, email, consumer, provider, invite)
		SELECT $1,$2,$3,$4,$5,$6,(SELECT id FROM company_invites WHERE id=$8) WHERE (SELECT count(*) FROM signups) < $7`,
		r.Company, r.First, r.Last, r.Email, r.Consumer, r.Provider, maxSignups, r.Invite)
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return ErrTaken
	}
	if err == nil && tag.RowsAffected() == 0 {
		return ErrFull
	}
	return err
}

const signupCols = `id, company, first_name, last_name, email, consumer, provider, created_at, invite,
	COALESCE((SELECT a.name FROM company_invites i JOIN accounts a ON a.id=i.owner WHERE i.id=signups.invite), '')`

func (s *Store) Signups(ctx context.Context) ([]Signup, error) {
	rows, err := s.DB.Query(ctx, `SELECT `+signupCols+` FROM signups ORDER BY id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Signup])
}

func (s *Store) Signup(ctx context.Context, id int64) (Signup, error) {
	rows, err := s.DB.Query(ctx, `SELECT `+signupCols+` FROM signups WHERE id=$1`, id)
	if err != nil {
		return Signup{}, err
	}
	r, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Signup])
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNotFound
	}
	return r, err
}

// CompanyUse is what a company has in ComputeMesh.
type CompanyUse struct {
	Name      string `json:"name"`
	Suspended bool   `json:"suspended"`
	Machines  int    `json:"machines"`
	Jobs      int    `json:"jobs"`
}

func (s *Store) CompanyUse(ctx context.Context, name string) (CompanyUse, error) {
	u := CompanyUse{Name: name}
	err := s.DB.QueryRow(ctx, `SELECT a.suspended,
		(SELECT count(*) FROM nodes n WHERE n.account_id=a.id AND NOT n.removed),
		(SELECT count(*) FROM jobs j WHERE j.account_id=a.id)
		FROM accounts a WHERE a.external_id='company:'||$1`, name).Scan(&u.Suspended, &u.Machines, &u.Jobs)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil // nobody from it has signed in yet
	}
	return u, err
}

// Suspend stops a company, or lets it back. Stopping cancels its unfinished
// jobs and revokes its access keys; nothing is deleted.
func (s *Store) Suspend(ctx context.Context, account int64, on bool) error {
	if _, err := s.DB.Exec(ctx, `UPDATE accounts SET suspended=$2 WHERE id=$1`, account, on); err != nil || !on {
		return err
	}
	rows, err := s.DB.Query(ctx, `SELECT id FROM jobs WHERE account_id=$1 AND state IN ('pending','assigned','running')`, account)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := s.Cancel(ctx, id); err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
	}
	_, err = s.DB.Exec(ctx, `DELETE FROM access_keys WHERE account_id=$1`, account)
	return err
}

func (s *Store) Suspended(ctx context.Context, account int64) (on bool, err error) {
	err = s.DB.QueryRow(ctx, `SELECT suspended FROM accounts WHERE id=$1`, account).Scan(&on)
	return on, err
}

// revokeKeysOf revokes the keys a person made. Older keys made with another key
// name the company instead of a person, so they go too.
func (s *Store) revokeKeysOf(ctx context.Context, account int64, username string) error {
	if _, err := s.DB.Exec(ctx, `DELETE FROM ssh_keys WHERE account_id=$1 AND owner=$2`, account, username); err != nil {
		return err
	}
	_, err := s.DB.Exec(ctx, `DELETE FROM access_keys WHERE account_id=$1 AND (created_by=$2
		OR created_by=(SELECT name FROM accounts WHERE id=$1))`, account, username)
	return err
}

// Block refuses a removed person at once, and revokes the keys they made.
func (s *Store) Block(ctx context.Context, account int64, subject, username string, on bool) error {
	if !on {
		_, err := s.DB.Exec(ctx, `DELETE FROM blocked_users WHERE subject=$1`, subject)
		return err
	}
	if _, err := s.DB.Exec(ctx, `INSERT INTO blocked_users VALUES ($1) ON CONFLICT DO NOTHING`, subject); err != nil {
		return err
	}
	err := s.revokeKeysOf(ctx, account, username)
	return err
}

func (s *Store) Blocked(ctx context.Context, subject string) (on bool, err error) {
	err = s.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM blocked_users WHERE subject=$1)`, subject).Scan(&on)
	return on, err
}

// SetRights records what a person may do from now on. reduced also revokes the
// access keys they made, which carry the rights they had then.
func (s *Store) SetRights(ctx context.Context, account int64, subject, username string, admin, consumer, provider, reduced bool) error {
	if _, err := s.DB.Exec(ctx, `INSERT INTO member_rights (subject, admin, consumer, provider) VALUES ($1,$2,$3,$4)
		ON CONFLICT (subject) DO UPDATE SET admin=$2, consumer=$3, provider=$4, changed_at=now()`,
		subject, admin, consumer, provider); err != nil || !reduced {
		return err
	}
	err := s.revokeKeysOf(ctx, account, username)
	return err
}

// Rights narrows what a token claims to what was last allowed. It can only take
// away, and only for an hour: by then every older token has run out.
func (s *Store) Rights(ctx context.Context, subject string, admin, consumer, provider bool) (bool, bool, bool, error) {
	var a, c, p bool
	err := s.DB.QueryRow(ctx, `SELECT admin, consumer, provider FROM member_rights
		WHERE subject=$1 AND changed_at > now() - interval '1 hour'`, subject).Scan(&a, &c, &p)
	if errors.Is(err, pgx.ErrNoRows) {
		return admin, consumer, provider, nil
	}
	return admin && a, consumer && c, provider && p, err
}
