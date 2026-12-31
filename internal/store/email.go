package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// Subscribe records which emails one person wants: kinds are switched on, and
// muted are those for company admins they do not want. Without either, nothing is kept.
func (s *Store) Subscribe(ctx context.Context, account *int64, username, email string, kinds, muted []string) error {
	if len(kinds)+len(muted) == 0 {
		_, err := s.DB.Exec(ctx, `DELETE FROM email_subs WHERE COALESCE(account_id,0)=COALESCE($1::bigint,0) AND username=$2`, account, username)
		return err
	}
	_, err := s.DB.Exec(ctx, `INSERT INTO email_subs (account_id, username, email, kinds, muted) VALUES ($1,$2,$3,COALESCE($4::text[],'{}'),COALESCE($5::text[],'{}'))
		ON CONFLICT ((COALESCE(account_id, 0)), username) DO UPDATE SET email=EXCLUDED.email, kinds=EXCLUDED.kinds, muted=EXCLUDED.muted`, account, username, email, kinds, muted)
	return err
}

func (s *Store) Subscribed(ctx context.Context, account *int64, username string) (kinds, muted []string, err error) {
	err = s.DB.QueryRow(ctx, `SELECT kinds, muted FROM email_subs
		WHERE COALESCE(account_id,0)=COALESCE($1::bigint,0) AND username=$2`, account, username).Scan(&kinds, &muted)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return kinds, muted, err
}

// Subscribers returns the addresses to tell about something of this kind in an
// account. A suspended account is told nothing.
func (s *Store) Subscribers(ctx context.Context, account *int64, kind string) ([]string, error) {
	rows, err := s.DB.Query(ctx, `SELECT email FROM email_subs e WHERE COALESCE(account_id,0)=COALESCE($1::bigint,0) AND $2 = ANY(kinds)
		AND NOT EXISTS (SELECT 1 FROM accounts a WHERE a.id=e.account_id AND a.suspended)`, account, kind)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// Muted returns the people of a company who do not want this kind of email.
func (s *Store) Muted(ctx context.Context, company, kind string) ([]string, error) {
	rows, err := s.DB.Query(ctx, `SELECT e.username FROM email_subs e JOIN accounts a ON a.id=e.account_id
		WHERE a.external_id='company:'||$1 AND $2 = ANY(e.muted)`, company, kind)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

type Email struct {
	ID                     int64
	Address, Subject, Body string
}

func (s *Store) QueueEmail(ctx context.Context, address, subject, body string) error {
	_, err := s.DB.Exec(ctx, `INSERT INTO email_outbox (address, subject, body) VALUES ($1,$2,$3)`, address, subject, body)
	return err
}

// DueEmails takes messages to send now. Unless EmailSent is called they come
// due again later, five times in all.
func (s *Store) DueEmails(ctx context.Context) ([]Email, error) {
	if _, err := s.DB.Exec(ctx, `DELETE FROM email_outbox WHERE tries >= 5 AND next_at <= now()`); err != nil {
		return nil, err
	}
	rows, err := s.DB.Query(ctx, `UPDATE email_outbox SET tries=tries+1, next_at=now() + (tries+1) * interval '5 minutes'
		WHERE id IN (SELECT id FROM email_outbox WHERE next_at <= now() ORDER BY id LIMIT 20 FOR UPDATE SKIP LOCKED)
		RETURNING id, address, subject, body`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Email])
}

func (s *Store) EmailSent(ctx context.Context, id int64) error {
	_, err := s.DB.Exec(ctx, `DELETE FROM email_outbox WHERE id=$1`, id)
	return err
}
