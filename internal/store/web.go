package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// WebAddress is where the owner says a machine is reached; "" if it offers no
// web apps.
func (s *Store) WebAddress(ctx context.Context, node int64) (host string, err error) {
	err = s.DB.QueryRow(ctx, `SELECT ssh_host FROM nodes WHERE id=$1 AND web AND NOT removed AND blocked=''`, node).Scan(&host)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return host, err
}

// WebCertificate returns a machine's certificate and the hash of the key it is
// for; "" if it has none.
func (s *Store) WebCertificate(ctx context.Context, node int64) (key, cert string, err error) {
	err = s.DB.QueryRow(ctx, `SELECT web_key, web_cert FROM nodes WHERE id=$1`, node).Scan(&key, &cert)
	return key, cert, err
}

// MayIssue allows one try for a certificate per machine and day, or per 10
// minutes while it has none: authorities limit how many they issue.
func (s *Store) MayIssue(ctx context.Context, node int64) (bool, error) {
	tag, err := s.DB.Exec(ctx, `UPDATE nodes SET web_cert_at=now() WHERE id=$1 AND (web_cert_at IS NULL
		OR web_cert_at < now() - CASE WHEN web_cert='' THEN interval '10 minutes' ELSE interval '1 day' END)`, node)
	return tag.RowsAffected() == 1, err
}

// SetWebCertificate keeps a new certificate, which is public.
func (s *Store) SetWebCertificate(ctx context.Context, node int64, key, cert string) error {
	_, err := s.DB.Exec(ctx, `UPDATE nodes SET web_key=$2, web_cert=$3 WHERE id=$1`, node, key, cert)
	return err
}
