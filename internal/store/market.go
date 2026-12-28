package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// Company is what others see in the marketplace: totals only, never machines.
type Company struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	About     string `json:"about"`
	CPU       int    `json:"cpu"` // of online machines that can be shared
	MemMB     int    `json:"mem_mb"`
	Online    int    `json:"online"`
	Standard  int    `json:"standard"`   // how many of those use gVisor, not a VM
	PriceFrom int64  `json:"price_from"` // lowest and highest hourly price
	PriceTo   int64  `json:"price_to"`
	Jobs      int    `json:"jobs"`   // completed successfully on its machines
	Status    string `json:"status"` // "", "requested" or "partner", as seen by the caller
}

type Listing struct {
	About    string `json:"about"`
	Listed   bool   `json:"listed"`
	Approved bool   `json:"approved"`
}

type Request struct {
	Company  string `json:"company"`
	Accepted bool   `json:"accepted"`
}

type Review struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	About    string `json:"about"`
	Approved bool   `json:"approved"`
}

type Market struct {
	Mine      Listing   `json:"mine"`
	Companies []Company `json:"companies"`
	Incoming  []Request `json:"incoming"`
	Reviews   []Review  `json:"reviews,omitempty"` // operator only
}

const usable = `n.account_id = a.id AND NOT n.removed AND (n.isolated OR n.sandboxed) AND NOT n.private AND NOT n.paused AND n.blocked='' AND n.last_heartbeat > now() - interval '30 seconds' AND (NOT $3 OR n.price > 0)`

func (s *Store) Market(ctx context.Context, u User) (m Market, err error) {
	// The caller sees listed companies, and any it already has a partnership or request with.
	rows, err := s.DB.Query(ctx, `SELECT a.id, a.name, v.about,
		COALESCE((SELECT sum(cpu) FROM nodes n WHERE `+usable+`), 0)::int,
		COALESCE((SELECT sum(mem_mb) FROM nodes n WHERE `+usable+`), 0)::int,
		(SELECT count(*) FROM nodes n WHERE `+usable+`)::int,
		(SELECT count(*) FROM nodes n WHERE `+usable+` AND NOT n.isolated)::int,
		COALESCE((SELECT min(price) FROM nodes n WHERE `+usable+`), 0)::bigint,
		COALESCE((SELECT max(price) FROM nodes n WHERE `+usable+`), 0)::bigint,
		(SELECT count(*) FROM usage g JOIN leases l ON l.id=g.lease_id JOIN nodes n ON n.id=l.node_id
			WHERE n.account_id = a.id AND g.status='succeeded')::int,
		COALESCE(CASE WHEN p.accepted THEN 'partner' WHEN NOT p.accepted THEN 'requested' END, '')
		FROM accounts a JOIN listings v ON v.account_id=a.id
		LEFT JOIN partners p ON p.owner=a.id AND p.company=$2
		WHERE ((v.listed AND v.approved) OR p.owner IS NOT NULL) AND a.id IS DISTINCT FROM $1
		ORDER BY a.name`, u.ID, u.Account, s.Pricing != nil)
	if err != nil {
		return m, err
	}
	if m.Companies, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Company]); err != nil {
		return m, err
	}
	err = s.DB.QueryRow(ctx, `SELECT about, listed, approved FROM listings WHERE account_id=$1`, u.ID).
		Scan(&m.Mine.About, &m.Mine.Listed, &m.Mine.Approved)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return m, err
	}
	rows, err = s.DB.Query(ctx, `SELECT company, accepted FROM partners WHERE owner=$1 ORDER BY accepted, company`, u.ID)
	if err != nil {
		return m, err
	}
	if m.Incoming, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Request]); err != nil || !u.Admin() {
		return m, err
	}
	rows, err = s.DB.Query(ctx, `SELECT a.id, a.name, v.about, v.approved FROM listings v
		JOIN accounts a ON a.id=v.account_id WHERE v.listed ORDER BY v.approved, a.name`)
	if err != nil {
		return m, err
	}
	m.Reviews, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Review])
	return m, err
}

// SetListing shows or hides the company. Changing the description needs a new approval.
func (s *Store) SetListing(ctx context.Context, account int64, about string, listed bool) error {
	_, err := s.DB.Exec(ctx, `INSERT INTO listings (account_id, about, listed) VALUES ($1,$2,$3)
		ON CONFLICT (account_id) DO UPDATE SET about=$2, listed=$3,
		approved = listings.approved AND listings.about = $2`, account, about, listed)
	return err
}

func (s *Store) Approve(ctx context.Context, account int64, approved bool) error {
	return s.changed(ctx, `UPDATE listings SET approved=$2 WHERE account_id=$1`, account, approved)
}

// RequestPartner asks a listed company to take the caller's jobs.
func (s *Store) RequestPartner(ctx context.Context, owner int64, company string) error {
	return s.changed(ctx, `INSERT INTO partners (owner, company, accepted)
		SELECT account_id, $2, false FROM listings WHERE account_id=$1 AND listed AND approved
		ON CONFLICT (owner, company) DO UPDATE SET company=excluded.company`, owner, company)
}

// AcceptPartner is the owner's yes to a request.
func (s *Store) AcceptPartner(ctx context.Context, owner int64, company string) error {
	return s.changed(ctx, `UPDATE partners SET accepted=true WHERE owner=$1 AND company=$2`, owner, company)
}

// EndPartner declines, withdraws or ends a partnership.
func (s *Store) EndPartner(ctx context.Context, owner int64, company string) error {
	return s.changed(ctx, `DELETE FROM partners WHERE owner=$1 AND company=$2`, owner, company)
}

// changed reports ErrNotFound when a statement touched nothing.
func (s *Store) changed(ctx context.Context, sql string, args ...any) error {
	tag, err := s.DB.Exec(ctx, sql, args...)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// AccountName is the name an account is known by.
func (s *Store) AccountName(ctx context.Context, id int64) (name string, err error) {
	err = s.DB.QueryRow(ctx, `SELECT name FROM accounts WHERE id=$1`, id).Scan(&name)
	return name, err
}
