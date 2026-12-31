package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// CompanyInvite is a provider's invitation to a company that is not here yet. It
// holds a person's name and address, so it is deleted once it is used or over.
type CompanyInvite struct {
	ID         int64     `json:"id"`
	Company    string    `json:"company"` // as the provider wrote it
	First      string    `json:"first_name"`
	Last       string    `json:"last_name"`
	Email      string    `json:"email"`
	By         string    `json:"by"`
	Expires    time.Time `json:"expires_at"`
	Registered bool      `json:"registered"` // the operator has to approve the company
}

const (
	inviteDays     = 14
	maxInvitesOpen = 50
)

var (
	ErrInvited     = errors.New("you have already invited this address: send that invitation again instead")
	ErrNoOffer     = errors.New("your offer must be in the marketplace first: show your company under Marketplace, Your offer, and wait for the operator's approval")
	ErrInvitesFull = errors.New("you have too many open invitations: withdraw some first")
	ErrListFull    = errors.New("you can invite up to 200 companies")
)

// offers is a provider whose offer the operator approved. Only then may it have
// strangers emailed.
const offers = `EXISTS (SELECT 1 FROM listings WHERE account_id=$1 AND listed AND approved)`

// InviteKnown puts a company that is already here on the provider's list. Whether
// the name exists is not said, or a provider could find out who is here.
func (s *Store) InviteKnown(ctx context.Context, owner int64, company string) error {
	tag, err := s.DB.Exec(ctx, `INSERT INTO listings (account_id, allowed) VALUES ($1, ARRAY[lower($2::text)])
		ON CONFLICT (account_id) DO UPDATE SET allowed = array_append(array_remove(listings.allowed, lower($2)), lower($2))
		WHERE cardinality(array_remove(listings.allowed, lower($2))) < 200`, owner, company)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrListFull
	}
	return err
}

// Uninvite takes such a company off the list again.
func (s *Store) Uninvite(ctx context.Context, owner int64, company string) error {
	return s.changed(ctx, uninvite, owner, company)
}

// InviteNew keeps an invitation. token is the hash of the secret in its link.
func (s *Store) InviteNew(ctx context.Context, owner int64, i CompanyInvite, token string) (time.Time, error) {
	var ready bool
	var open int
	if err := s.DB.QueryRow(ctx, `SELECT `+offers+`, (SELECT count(*) FROM company_invites WHERE owner=$1)`, owner).Scan(&ready, &open); err != nil {
		return time.Time{}, err
	}
	if !ready {
		return time.Time{}, ErrNoOffer
	}
	if open >= maxInvitesOpen {
		return time.Time{}, ErrInvitesFull
	}
	var until time.Time
	err := s.DB.QueryRow(ctx, `INSERT INTO company_invites (owner, company, first_name, last_name, email, invited_by, token, expires_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7, now() + make_interval(days => $8)) RETURNING expires_at`,
		owner, i.Company, i.First, i.Last, i.Email, i.By, token, inviteDays).Scan(&until)
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		err = ErrInvited
	}
	return until, err
}

const (
	inviteCols = `i.id, i.company, i.first_name, i.last_name, i.email, i.invited_by, i.expires_at, EXISTS (SELECT 1 FROM signups g WHERE g.invite=i.id)`
	inviteOpen = `(i.expires_at > now() OR EXISTS (SELECT 1 FROM signups g WHERE g.invite=i.id))`
)

func (s *Store) CompanyInvites(ctx context.Context, owner int64) ([]CompanyInvite, error) {
	rows, err := s.DB.Query(ctx, `SELECT `+inviteCols+` FROM company_invites i WHERE owner=$1 AND `+inviteOpen+` ORDER BY i.id DESC`, owner)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[CompanyInvite])
}

// RenewInvite gives an invitation a new link and time. The old link stops working.
func (s *Store) RenewInvite(ctx context.Context, owner, id int64, token string) (CompanyInvite, error) {
	rows, err := s.DB.Query(ctx, `UPDATE company_invites i SET token=$3, expires_at=now() + make_interval(days => $4)
		WHERE i.id=$2 AND i.owner=$1 AND `+offers+` AND NOT EXISTS (SELECT 1 FROM signups g WHERE g.invite=i.id) RETURNING `+inviteCols, owner, id, token, inviteDays)
	if err != nil {
		return CompanyInvite{}, err
	}
	return oneInvite(rows)
}

func oneInvite(rows pgx.Rows) (CompanyInvite, error) {
	i, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[CompanyInvite])
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNotFound
	}
	return i, err
}

// WithdrawInvite deletes an invitation. A registration already made stays with
// the operator, without the provider's name.
func (s *Store) WithdrawInvite(ctx context.Context, owner, id int64) error {
	return s.changed(ctx, `DELETE FROM company_invites WHERE owner=$1 AND id=$2`, owner, id)
}

// InviteByToken finds what a link stands for, and the provider's short name.
func (s *Store) InviteByToken(ctx context.Context, token string) (i CompanyInvite, provider string, err error) {
	rows, err := s.DB.Query(ctx, `SELECT `+inviteCols+` FROM company_invites i JOIN accounts a ON a.id=i.owner AND NOT a.suspended
		WHERE i.token=$1 AND `+inviteOpen, token)
	if err != nil {
		return i, "", err
	}
	if i, err = oneInvite(rows); err != nil {
		return i, "", err
	}
	err = s.DB.QueryRow(ctx, `SELECT a.name FROM company_invites i JOIN accounts a ON a.id=i.owner WHERE i.id=$1`, i.ID).Scan(&provider)
	return i, provider, err
}

// DeclineCompanyInvite is the no of somebody who has the link. The provider is told.
func (s *Store) DeclineCompanyInvite(ctx context.Context, token string) error {
	return s.changed(ctx, `WITH gone AS (DELETE FROM company_invites i WHERE token=$1 AND NOT EXISTS (SELECT 1 FROM signups g WHERE g.invite=i.id) RETURNING owner, company)
		INSERT INTO notices (account_id, node_id, kind, title, text, mailed)
		SELECT owner, 0, 'partner', company || ' declined your invitation', 'Their contact details are deleted.', false FROM gone`, token)
}

// FinishSignup drops a request that the operator decided. If a provider invited
// the company, that company is now on the provider's list, and the invitation with
// its personal data is deleted.
func (s *Store) FinishSignup(ctx context.Context, r Signup, approved bool) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM signups WHERE id=$1`, r.ID); err != nil || r.Invite == nil {
			return err
		}
		var owner int64
		var company string
		err := tx.QueryRow(ctx, `DELETE FROM company_invites WHERE id=$1 RETURNING owner, company`, *r.Invite).Scan(&owner, &company)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // withdrawn meanwhile
		}
		if err != nil {
			return err
		}
		title, text := company+" could not join", "The operator did not approve the registration. Your invitation has ended."
		if approved {
			title, text = CompanyLabel(r.Company)+" joined ComputeMesh", "They can now accept your conditions. You are told when they do."
			if _, err := tx.Exec(ctx, `UPDATE listings SET allowed = array_append(array_remove(allowed, lower($2)), lower($2)) WHERE account_id=$1`, owner, r.Company); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `INSERT INTO notices (account_id, node_id, kind, title, text, mailed) VALUES ($1, 0, 'partner', $2, $3, false)`, owner, title, text)
		return err
	})
}

// forgetInvites deletes invitations nobody used in time.
func (s *Store) forgetInvites(ctx context.Context) error {
	_, err := s.DB.Exec(ctx, `DELETE FROM company_invites i WHERE NOT `+inviteOpen)
	return err
}
