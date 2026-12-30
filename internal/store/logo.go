package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// LogoReview is a new logo that waits for the operator.
type LogoReview struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Logo string `json:"logo"`
}

// A logo is known by the hash of its content; "" is none.
func logoHash(column string) string { return `COALESCE(encode(sha256(` + column + `), 'hex'), '')` }

// SetLogo keeps a company's new logo until the operator approves it; nil removes
// the logo at once.
func (s *Store) SetLogo(ctx context.Context, account int64, png []byte) error {
	if png == nil {
		return s.changed(ctx, `UPDATE accounts SET logo=NULL, logo_new=NULL WHERE id=$1`, account)
	}
	return s.changed(ctx, `UPDATE accounts SET logo_new=$2 WHERE id=$1`, account, png)
}

// Logo returns an approved logo, or one that waits to its own company and the operator.
func (s *Store) Logo(ctx context.Context, u User, hash string) (png []byte, err error) {
	err = s.DB.QueryRow(ctx, `SELECT CASE WHEN encode(sha256(logo), 'hex')=$1 THEN logo ELSE logo_new END FROM accounts
		WHERE encode(sha256(logo), 'hex')=$1 OR (encode(sha256(logo_new), 'hex')=$1 AND ($2 OR id=$3)) LIMIT 1`, hash, u.Admin(), u.ID).Scan(&png)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return png, err
}

// ApproveLogo shows a new logo to other companies, or drops it. The hash makes
// sure it is still the picture that was looked at.
func (s *Store) ApproveLogo(ctx context.Context, account int64, hash string, yes bool) error {
	return s.changed(ctx, `WITH done AS (UPDATE accounts SET logo=CASE WHEN $3 THEN logo_new ELSE logo END, logo_new=NULL
			WHERE id=$1 AND encode(sha256(logo_new), 'hex')=$2 RETURNING id)
		INSERT INTO notices (account_id, node_id, kind, title, text) SELECT id, 0, 'logo',
			CASE WHEN $3 THEN 'Your logo is approved' ELSE 'Your logo was not approved' END,
			CASE WHEN $3 THEN 'Other companies see it now.' ELSE 'Use a logo that belongs to your company, and upload it again.' END FROM done`, account, hash, yes)
}
