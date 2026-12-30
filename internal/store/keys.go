package store

import (
	"cmp"
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// MaxKeys is how many access keys one account may have.
const MaxKeys = 10

var ErrTooManyKeys = errors.New("this account already has 10 access keys: revoke one first")

// AccessKey lets a tool, such as an AI assistant, deploy jobs for an account.
type AccessKey struct {
	ID      int64      `json:"id"`
	Name    string     `json:"name"`
	By      string     `json:"created_by"`
	Created time.Time  `json:"created_at"`
	Used    *time.Time `json:"used_at"`
	Role    string     `json:"role"`       // "viewer", "jobs", "manager" or "admin"
	Expires *time.Time `json:"expires_at"` // nil: until revoked
}

// CreateAccessKey stores a key that works for this many days; 0 is until revoked.
// A key made with another key belongs to the person who made the first one, so
// that all of them end when that person is removed.
func (s *Store) CreateAccessKey(ctx context.Context, u User, name, role, hash string, days int) error {
	if role == "manager" && (!manages(u) || !u.Provider) || role == "admin" && !(u.Company && u.CompanyAdmin) {
		return ErrNotFound
	}
	tag, err := s.DB.Exec(ctx, `INSERT INTO access_keys (account_id, name, created_by, key_hash, role, consumer, provider, expires_at)
		SELECT $1,$2,$3,$4,$6,$7,$8, now() + NULLIF($9::int, 0) * interval '1 day' WHERE (SELECT count(*) FROM access_keys WHERE account_id IS NOT DISTINCT FROM $1) < $5`,
		u.ID, name, cmp.Or(u.KeyBy, u.Name), hash, MaxKeys, role, u.Consumer, u.Provider, days)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrTooManyKeys
	}
	return err
}

func (s *Store) AccessKeys(ctx context.Context, u User) ([]AccessKey, error) {
	rows, err := s.DB.Query(ctx, `SELECT id, name, created_by, created_at, used_at, role, expires_at FROM access_keys
		WHERE account_id IS NOT DISTINCT FROM $1 ORDER BY id`, u.ID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[AccessKey])
}

// RevokeAccessKey deletes a key. Members may revoke their own; a company admin any.
func (s *Store) RevokeAccessKey(ctx context.Context, u User, id int64) error {
	return s.changed(ctx, `DELETE FROM access_keys WHERE id=$1 AND account_id IS NOT DISTINCT FROM $2
		AND ($3 OR created_by=$4)`, id, u.ID, manages(u), u.Name)
}

// UserByAccessKey finds the account a key belongs to, and notes the use.
func (s *Store) UserByAccessKey(ctx context.Context, hash string) (User, error) {
	var u User
	err := s.DB.QueryRow(ctx, `WITH k AS (UPDATE access_keys SET used_at=now() WHERE key_hash=$1 AND (expires_at IS NULL OR expires_at > now())
			RETURNING account_id, role, consumer, provider, created_by)
		SELECT k.account_id, COALESCE(a.name, 'Operator'), k.role, k.consumer, k.provider,
			COALESCE(a.external_id LIKE 'company:%', false), k.created_by
		FROM k LEFT JOIN accounts a ON a.id=k.account_id`, hash).Scan(&u.ID, &u.Name, &u.KeyRole, &u.Consumer, &u.Provider, &u.Company, &u.KeyBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return u, ErrNotFound
	}
	// Only manager and admin keys, made by someone allowed to, act for the company.
	u.Account, u.CompanyAdmin = u.Name, u.Company && (u.KeyRole == "manager" || u.KeyRole == "admin")
	return u, err
}
