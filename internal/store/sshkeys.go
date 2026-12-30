package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// MaxSSHKeys is how many public keys one person may save.
const MaxSSHKeys = 10

var (
	ErrTooManySSHKeys = errors.New("you already have 10 SSH keys: delete one first")
	ErrSSHKeyKnown    = errors.New("you have already saved this key")
)

// SSHKey is a public key a person saved. It opens nothing by itself: it is copied
// into the jobs they choose it for.
type SSHKey struct {
	ID          int64     `json:"id"`
	Name        string    `json:"name"`
	Key         string    `json:"key"`
	Fingerprint string    `json:"fingerprint"`
	Created     time.Time `json:"created_at"`
}

// SSHKeys lists the caller's own keys, never a colleague's.
func (s *Store) SSHKeys(ctx context.Context, u User) ([]SSHKey, error) {
	rows, err := s.DB.Query(ctx, `SELECT id, name, key, fingerprint, created_at FROM ssh_keys
		WHERE account_id IS NOT DISTINCT FROM $1 AND owner=$2 ORDER BY id`, u.ID, u.Name)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[SSHKey])
}

// AddSSHKey saves a key and tells the account, so that a key someone else added
// in a person's name does not go unnoticed.
func (s *Store) AddSSHKey(ctx context.Context, u User, k SSHKey) (id int64, err error) {
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if u.ID != nil { // so that keys added at the same moment count each other
			if _, err := tx.Exec(ctx, `SELECT 1 FROM accounts WHERE id=$1 FOR UPDATE`, u.ID); err != nil {
				return err
			}
		}
		var n int
		var known bool
		if err := tx.QueryRow(ctx, `SELECT count(*), COALESCE(bool_or(fingerprint=$3), false) FROM ssh_keys
			WHERE account_id IS NOT DISTINCT FROM $1 AND owner=$2`, u.ID, u.Name, k.Fingerprint).Scan(&n, &known); err != nil {
			return err
		}
		if known {
			return ErrSSHKeyKnown
		}
		if n >= MaxSSHKeys {
			return ErrTooManySSHKeys
		}
		if u.ID != nil {
			if _, err := tx.Exec(ctx, `INSERT INTO notices (account_id, node_id, kind, text) VALUES ($1, 0, 'sshkey', $2)`,
				u.ID, u.Name+" saved the SSH key \""+k.Name+"\". If that was not you, delete it under Settings and change your password."); err != nil {
				return err
			}
		}
		return tx.QueryRow(ctx, `INSERT INTO ssh_keys (account_id, owner, name, key, fingerprint) VALUES ($1,$2,$3,$4,$5) RETURNING id`,
			u.ID, u.Name, k.Name, k.Key, k.Fingerprint).Scan(&id)
	})
	return id, err
}

// DeleteSSHKey removes one of the caller's own keys. Jobs that have it keep it.
func (s *Store) DeleteSSHKey(ctx context.Context, u User, id int64) error {
	return s.changed(ctx, `DELETE FROM ssh_keys WHERE id=$1 AND account_id IS NOT DISTINCT FROM $2 AND owner=$3`, id, u.ID, u.Name)
}
