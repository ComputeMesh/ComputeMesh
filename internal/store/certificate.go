package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// Certificate describes a data centre certificate a company holds.
type Certificate struct {
	Kind   string `json:"kind"`   // such as "ISO/IEC 27001"
	Issuer string `json:"issuer"` // who issued it
	Number string `json:"number"`
	Site   string `json:"site"`  // the data centre it covers
	Until  string `json:"until"` // the last day it is valid, 2006-01-02
	Link   string `json:"link"`  // where it can be looked up; may be ""
}

// CertificateReview is one that waits for the operator.
type CertificateReview struct {
	ID   int64       `json:"id"`
	Name string      `json:"name"`
	Hash string      `json:"hash"`
	Cert Certificate `json:"certificate"`
}

const certHash = `md5(certificate_new::text)`

// validCert is the approved certificate of the account a, or NULL once it has run out.
const validCert = `CASE WHEN (a.certificate->>'until')::date >= (now() AT TIME ZONE 'UTC')::date THEN a.certificate END`

// SetCertificate keeps a certificate until the operator has checked it. nil takes
// back the badge and whatever waits.
func (s *Store) SetCertificate(ctx context.Context, account int64, c *Certificate) error {
	if c == nil {
		return s.changed(ctx, `UPDATE accounts SET certificate=NULL, certificate_new=NULL WHERE id=$1`, account)
	}
	return s.changed(ctx, `UPDATE accounts SET certificate_new=$2 WHERE id=$1`, account, c)
}

// ApproveCertificate shows the badge, or drops the request. The hash makes sure
// it is still what the operator looked at.
func (s *Store) ApproveCertificate(ctx context.Context, account int64, hash string, yes bool) error {
	return s.changed(ctx, `WITH done AS (UPDATE accounts SET certificate=CASE WHEN $3 THEN certificate_new ELSE certificate END, certificate_new=NULL
			WHERE id=$1 AND `+certHash+`=$2 RETURNING id)
		INSERT INTO notices (account_id, node_id, kind, title, text, mailed) SELECT id, 0, 'certificate',
			CASE WHEN $3 THEN 'Your data centre certificate is checked' ELSE 'Your data centre certificate was not accepted' END,
			CASE WHEN $3 THEN 'Your company now has the badge "Checked data centre", until the certificate runs out.'
				ELSE 'The operator could not confirm it. Check the number, the issuer and the link, and send it again.' END, false FROM done`, account, hash, yes)
}

// RevokeCertificate is the operator taking a badge away.
func (s *Store) RevokeCertificate(ctx context.Context, account int64) error {
	return s.changed(ctx, `UPDATE accounts SET certificate=NULL WHERE id=$1 AND certificate IS NOT NULL`, account)
}

func (s *Store) certificates(ctx context.Context) ([]CertificateReview, error) {
	rows, err := s.DB.Query(ctx, `SELECT id, name, `+certHash+`, certificate_new FROM accounts WHERE certificate_new IS NOT NULL ORDER BY name`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[CertificateReview])
}

// ownCertificate is what a company sees of its own: the approved one and the one that waits.
func (s *Store) ownCertificate(ctx context.Context, account *int64) (now, waiting *Certificate, err error) {
	err = s.DB.QueryRow(ctx, `SELECT certificate, certificate_new FROM accounts WHERE id=$1`, account).Scan(&now, &waiting)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return now, waiting, err
}
