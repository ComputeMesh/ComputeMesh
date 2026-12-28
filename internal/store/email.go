package store

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// Subscribe records or removes one person's wish to be emailed.
func (s *Store) Subscribe(ctx context.Context, account *int64, username, email string, on bool) error {
	if !on {
		_, err := s.DB.Exec(ctx, `DELETE FROM email_subs WHERE COALESCE(account_id,0)=COALESCE($1::bigint,0) AND username=$2`, account, username)
		return err
	}
	_, err := s.DB.Exec(ctx, `INSERT INTO email_subs (account_id, username, email) VALUES ($1,$2,$3)
		ON CONFLICT ((COALESCE(account_id, 0)), username) DO UPDATE SET email=$3`, account, username, email)
	return err
}

func (s *Store) Subscribed(ctx context.Context, account *int64, username string) (on bool, err error) {
	err = s.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM email_subs
		WHERE COALESCE(account_id,0)=COALESCE($1::bigint,0) AND username=$2)`, account, username).Scan(&on)
	return on, err
}

// Subscribers returns the addresses to tell about an account. A suspended
// account is told nothing.
func (s *Store) Subscribers(ctx context.Context, account *int64) ([]string, error) {
	rows, err := s.DB.Query(ctx, `SELECT email FROM email_subs e WHERE COALESCE(account_id,0)=COALESCE($1::bigint,0)
		AND NOT EXISTS (SELECT 1 FROM accounts a WHERE a.id=e.account_id AND a.suspended)`, account)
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
