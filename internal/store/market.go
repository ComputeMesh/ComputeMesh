package store

import (
	"context"
	"errors"
	"time"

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

	Terms       Terms        `json:"terms"` // what it asks today
	Version     int          `json:"terms_version"`
	Agreement   *Terms       `json:"agreement"` // what the caller agreed to
	AcceptedAt  *time.Time   `json:"accepted_at"`
	Profile     Profile      `json:"profile"`
	Cards       []Card       `json:"cards"`           // graphics cards in those machines
	Countries   []string     `json:"countries"`       // where those machines are
	Bookings    int          `json:"bookings"`        // of its machines that ran to their agreed end
	Broken      int          `json:"bookings_broken"` // that it ended without the notice
	Logo        string       `json:"logo"`            // its hash; "" is none
	Certificate *Certificate `json:"certificate"`     // of its data centre, checked by the operator; nil: none
	Invited     bool         `json:"invited"`         // it invited the caller, who has not answered
	Paused      bool         `json:"paused"`          // it takes no new jobs from the caller for now
	AgreedAt    *time.Time   `json:"agreed_at"`       // when the agreement got its present terms
	NewTerms    bool         `json:"new_terms"`       // the caller, a partner, may move to what it asks today
}

// Card counts one kind of graphics card. The model is empty when unknown.
type Card struct {
	Model string `json:"model"`
	MemMB int    `json:"mem_mb"`
	Count int    `json:"count"`
}

type Listing struct {
	About    string `json:"about"`
	Listed   bool   `json:"listed"`
	Approved bool   `json:"approved"`
	Terms    *Terms `json:"terms,omitempty"` // left as they are when not sent
	Version  int    `json:"terms_version"`
	// Who may find the company. Left as it is when not sent; shown to its admins only.
	Audience *Audience `json:"audience,omitempty"`
}

// Audience names the companies a provider invites. They become its partners when
// they accept its terms. If it is restricted, no others see the provider:
// hidden_from in the schema decides that. The names are never checked, or a
// provider could find out which companies are here.
type Audience struct {
	Restricted bool     `json:"restricted"`
	Companies  []string `json:"companies"`
}

// Terms are what a provider asks of its partners. A zero value sets no limit.
// terms_breach in the schema enforces them.
type Terms struct {
	From       int      `json:"from"` // jobs start from this hour (UTC) until To
	To         int      `json:"to"`
	Days       []int    `json:"days"`        // 0 is Sunday
	MaxMinutes int      `json:"max_minutes"` // longest time limit of a job
	MaxPrice   int64    `json:"max_price"`   // per hour, millionths of a euro
	Countries  []string `json:"countries"`
	VMOnly     bool     `json:"vm_only"`
	Notes      string   `json:"notes"` // shown and accepted, not enforced
}

type Request struct {
	Company     string     `json:"company"`
	Accepted    bool       `json:"accepted"`
	Agreement   *Terms     `json:"agreement"`
	RequestedAt *time.Time `json:"requested_at"`
	AcceptedAt  *time.Time `json:"accepted_at"`
	Profile     Profile    `json:"profile"`
	Logo        string     `json:"logo"`
	Paused      bool       `json:"paused"`  // it starts no new jobs here for now
	Running     int        `json:"running"` // its jobs on the owner's machines now, without those of bookings
	Booked      int        `json:"booked"`  // its bookings that go on or are agreed
	Earned      int64      `json:"earned"`  // from it in the last 30 days, after the fee
}

// ErrTermsChanged means the provider changed its terms after they were read.
var ErrTermsChanged = errors.New("the terms have changed, read them again")

type Review struct {
	ID       int64   `json:"id"`
	Name     string  `json:"name"`
	About    string  `json:"about"`
	Approved bool    `json:"approved"`
	Notes    string  `json:"notes"`
	Profile  Profile `json:"profile"`
}

type Market struct {
	Profile Profile `json:"profile"` // the caller's own
	// A change to it that waits for the operator, or for the caller.
	ProfileNew *ProfileChange   `json:"profile_new"`
	Profiles   []CompanyProfile `json:"profiles,omitempty"` // operator only
	Mine       Listing          `json:"mine"`
	Companies  []Company        `json:"companies"`
	Incoming   []Request        `json:"incoming"`
	Reviews    []Review         `json:"reviews,omitempty"` // operator only
	Logo       string           `json:"logo"`              // the caller's own
	LogoNew    string           `json:"logo_new"`          // waits for the operator

	Logos []LogoReview `json:"logos,omitempty"` // operator only

	Certificate    *Certificate        `json:"certificate"`            // the caller's own, once checked
	CertificateNew *Certificate        `json:"certificate_new"`        // waits for the operator
	Certificates   []CertificateReview `json:"certificates,omitempty"` // operator only
}

const usable = `n.account_id = a.id AND NOT n.removed AND (n.isolated OR n.sandboxed) AND NOT n.private AND NOT n.paused AND n.blocked='' AND n.reclaim_at IS NULL AND n.remove_at IS NULL AND NOT ` + InMaintenance + ` AND NOT EXISTS (SELECT 1 FROM bookings b WHERE b.node_id=n.id AND b.state='booked' AND b.starts_at <= now() AND b.ends_at > now() AND b.consumer IS DISTINCT FROM $1) AND n.last_heartbeat > now() - interval '30 seconds' AND (NOT $3 OR n.price > 0)`

func (s *Store) Market(ctx context.Context, u User) (m Market, err error) {
	// The caller sees listed companies, and any it already has a partnership or request with.
	rows, err := s.DB.Query(ctx, `SELECT a.id, a.name, v.about,
		COALESCE((SELECT sum(cpu) FROM nodes n WHERE `+usable+`), 0)::int,
		COALESCE((SELECT sum(mem_mb) FROM nodes n WHERE `+usable+`), 0)::int,
		(SELECT count(*) FROM nodes n WHERE `+usable+`)::int,
		(SELECT count(*) FROM nodes n WHERE `+usable+` AND NOT n.isolated)::int,
		COALESCE((SELECT min(price_for(n.id, $1, false)) FROM nodes n WHERE `+usable+`), 0)::bigint,
		COALESCE((SELECT max(price_for(n.id, $1, false)) FROM nodes n WHERE `+usable+`), 0)::bigint,
		(SELECT count(*) FROM usage g JOIN leases l ON l.id=g.lease_id JOIN nodes n ON n.id=l.node_id
			WHERE n.account_id = a.id AND g.status='succeeded')::int,
		COALESCE(CASE WHEN p.accepted THEN 'partner' WHEN NOT p.accepted THEN 'requested' END, ''),
		v.terms, v.terms_version, p.agreement, p.accepted_at, a.profile,
		COALESCE((SELECT jsonb_agg(jsonb_build_object('model', c.gpu_model, 'mem_mb', c.gpu_mem_mb, 'count', c.cards) ORDER BY c.gpu_mem_mb DESC, c.gpu_model)
			FROM (SELECT gpu_model, gpu_mem_mb, sum(gpus) AS cards FROM nodes n WHERE `+usable+` AND gpus > 0 GROUP BY 1, 2) c), '[]'),
		ARRAY(SELECT DISTINCT country FROM nodes n WHERE `+usable+` AND country <> '' ORDER BY 1),
		(SELECT count(*) FROM bookings b WHERE b.provider=a.id AND b.state='ended' AND NOT b.broken)::int,
		(SELECT count(*) FROM bookings b WHERE b.provider=a.id AND b.broken)::int, `+logoHash("a.logo")+`, `+validCert+`,
		lower($2) = ANY(v.allowed) AND p.accepted IS NOT TRUE, COALESCE(p.paused, false),
		GREATEST(p.accepted_at, p.requested_at),
		COALESCE(p.accepted AND v.listed AND v.approved AND p.agreement IS DISTINCT FROM v.terms, false)
		FROM accounts a JOIN listings v ON v.account_id=a.id
		LEFT JOIN partners p ON p.owner=a.id AND p.company=$2
		WHERE ((v.listed AND v.approved AND NOT hidden_from(a.id, $1)) OR p.owner IS NOT NULL) AND a.id IS DISTINCT FROM $1
		ORDER BY a.name`, u.ID, u.Account, s.Pricing != nil)
	if err != nil {
		return m, err
	}
	if m.Companies, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Company]); err != nil {
		return m, err
	}
	err = s.DB.QueryRow(ctx, `SELECT `+profileNow+`, `+profileChange+`, `+logoHash("logo")+`, `+logoHash("logo_new")+` FROM accounts a WHERE id=$1`, u.ID).Scan(&m.Profile, &m.ProfileNew, &m.Logo, &m.LogoNew)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return m, err
	}
	if m.Certificate, m.CertificateNew, err = s.ownCertificate(ctx, u.ID); err != nil {
		return m, err
	}
	var who Audience
	err = s.DB.QueryRow(ctx, `SELECT about, listed, approved, terms, terms_version, restricted, allowed FROM listings WHERE account_id=$1`, u.ID).
		Scan(&m.Mine.About, &m.Mine.Listed, &m.Mine.Approved, &m.Mine.Terms, &m.Mine.Version, &who.Restricted, &who.Companies)
	if u.CompanyAdmin && err == nil {
		m.Mine.Audience = &who
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return m, err
	}
	rows, err = s.DB.Query(ctx, `SELECT company, accepted, agreement, requested_at, accepted_at,
		COALESCE((SELECT profile FROM accounts a WHERE a.external_id = 'company:' || p.company), '{}'),
		COALESCE((SELECT encode(sha256(logo), 'hex') FROM accounts a WHERE a.external_id = 'company:' || p.company), ''), paused,
		(SELECT count(*) FROM leases l JOIN jobs j ON j.id=l.job_id JOIN nodes n ON n.id=l.node_id JOIN accounts c ON c.id=j.account_id
			WHERE l.active AND n.account_id=p.owner AND c.external_id = 'company:' || p.company AND j.booking_id IS NULL)::int,
		(SELECT count(*) FROM bookings b JOIN accounts c ON c.id=b.consumer
			WHERE b.provider=p.owner AND c.external_id = 'company:' || p.company AND b.state='booked' AND b.ends_at > now())::int,
		(SELECT COALESCE(sum(e.amount), 0) FROM ledger e LEFT JOIN jobs j ON j.id=e.job_id LEFT JOIN bookings b ON b.id=e.booking_id
			JOIN accounts c ON c.id=COALESCE(j.account_id, b.consumer)
			WHERE e.account_id=p.owner AND e.kind='earning' AND e.created_at > now() - interval '30 days' AND c.external_id = 'company:' || p.company)::bigint
		FROM partners p WHERE owner=$1 ORDER BY accepted, company`, u.ID)
	if err != nil {
		return m, err
	}
	if m.Incoming, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Request]); err != nil || !u.Admin() {
		return m, err
	}
	rows, err = s.DB.Query(ctx, `SELECT a.id, a.name, v.about, v.approved, COALESCE(v.terms->>'notes', ''), a.profile FROM listings v
		JOIN accounts a ON a.id=v.account_id WHERE v.listed ORDER BY v.approved, a.name`)
	if err != nil {
		return m, err
	}
	if m.Reviews, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Review]); err != nil {
		return m, err
	}
	rows, err = s.DB.Query(ctx, `SELECT id, name, encode(sha256(logo_new), 'hex') FROM accounts WHERE logo_new IS NOT NULL ORDER BY name`)
	if err != nil {
		return m, err
	}
	if m.Logos, err = pgx.CollectRows(rows, pgx.RowToStructByPos[LogoReview]); err != nil {
		return m, err
	}
	if m.Profiles, err = s.Profiles(ctx); err != nil {
		return m, err
	}
	m.Certificates, err = s.certificates(ctx)
	return m, err
}

// SetListing shows or hides the company. Changing the description needs a new
// approval. Who may see it changes in the same step, so nobody else ever does;
// nil leaves that as it is.
func (s *Store) SetListing(ctx context.Context, account int64, about string, listed bool, who *Audience) error {
	var restricted *bool
	var allowed []string
	if who != nil {
		restricted, allowed = &who.Restricted, append([]string{}, who.Companies...)
	}
	_, err := s.DB.Exec(ctx, `INSERT INTO listings (account_id, about, listed, restricted, allowed) VALUES ($1,$2,$3, COALESCE($4, false), COALESCE($5::text[], '{}'))
		ON CONFLICT (account_id) DO UPDATE SET about=$2, listed=$3,
		restricted = COALESCE($4, listings.restricted), allowed = COALESCE($5::text[], listings.allowed),
		approved = listings.approved AND listings.about = $2`, account, about, listed, restricted, allowed)
	return err
}

func (s *Store) Approve(ctx context.Context, account int64, approved bool) error {
	return s.changed(ctx, `UPDATE listings SET approved=$2 WHERE account_id=$1`, account, approved)
}

// SetTerms changes what new partners must accept. Agreements already made stay
// as they are until the partner accepts the new terms (RequestPartner). New notes need a new approval, as a new description does.
func (s *Store) SetTerms(ctx context.Context, account int64, t Terms) error {
	_, err := s.DB.Exec(ctx, `UPDATE listings SET terms=$2,
		terms_version = terms_version + (terms <> $2::jsonb)::int,
		approved = approved AND COALESCE(terms->>'notes', '') = COALESCE($2::jsonb->>'notes', '')
		WHERE account_id=$1`, account, t)
	return err
}

// open is a listed company that the company named $2 may ask. One that hides from
// it must look as if it did not exist.
const open = `account_id=$1 AND listed AND approved AND NOT hidden_from(account_id, (SELECT id FROM accounts WHERE external_id='company:' || $2::text))`

// RequestPartner asks a listed company to take the caller's jobs, accepting the
// given version of its terms. If that company invited the caller, they are
// partners at once. A partner moves its agreement to those terms this way; its
// partnership and its jobs go on.
func (s *Store) RequestPartner(ctx context.Context, owner int64, company, by string, version int) error {
	var asked int
	err := s.DB.QueryRow(ctx, `WITH old AS (SELECT accepted, agreement FROM partners WHERE owner=$1 AND company=$2),
		put AS (INSERT INTO partners (owner, company, accepted, agreement, requested_by, requested_at, accepted_by, accepted_at)
		SELECT account_id, $2, invited, terms, $3, now(), CASE WHEN invited THEN 'invitation' END, CASE WHEN invited THEN now() END
		FROM listings CROSS JOIN LATERAL (SELECT lower($2) = ANY(allowed) AS invited) i
		WHERE `+open+` AND terms_version=$4
		ON CONFLICT (owner, company) DO UPDATE SET
			agreement    = excluded.agreement,
			requested_by = CASE WHEN partners.accepted AND partners.agreement = excluded.agreement THEN partners.requested_by ELSE excluded.requested_by END,
			requested_at = CASE WHEN partners.accepted AND partners.agreement = excluded.agreement THEN partners.requested_at ELSE excluded.requested_at END,
			accepted     = partners.accepted OR excluded.accepted,
			accepted_by  = COALESCE(partners.accepted_by, excluded.accepted_by),
			accepted_at  = COALESCE(partners.accepted_at, excluded.accepted_at)
		RETURNING accepted, agreement),
		told AS (INSERT INTO notices (account_id, node_id, kind, title, text, mailed)
			SELECT $1, 0, 'partner', $5 || ' accepted your invitation', $5 || ' can now run jobs on the machines you offer.', false
			FROM put WHERE accepted AND NOT EXISTS (SELECT 1 FROM old WHERE accepted)
			UNION ALL SELECT $1, 0, 'partner', $5 || ' accepted your new conditions', 'They hold for its new jobs from now on.', false
			FROM put, old WHERE old.accepted AND old.agreement IS DISTINCT FROM put.agreement)
		SELECT count(*) FROM put`,
		owner, company, by, version, CompanyLabel(company)).Scan(&asked)
	if err != nil || asked > 0 {
		return err
	}
	var listed bool
	if err := s.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM listings WHERE `+open+`)`, owner, company).Scan(&listed); err != nil {
		return err
	}
	if listed {
		return ErrTermsChanged
	}
	return ErrNotFound
}

// Partnered says whether a company may use another one's machines.
func (s *Store) Partnered(ctx context.Context, owner int64, company string) (yes bool, err error) {
	err = s.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM partners WHERE owner=$1 AND company=$2 AND accepted)`, owner, company).Scan(&yes)
	return yes, err
}

// uninvite takes a company off a provider's list.
const uninvite = `UPDATE listings SET allowed = array_remove(allowed, lower($2)) WHERE account_id=$1 AND lower($2) = ANY(allowed)`

// DeclineInvite is an invited company's no. The provider is told.
func (s *Store) DeclineInvite(ctx context.Context, owner int64, company string) error {
	return s.changed(ctx, `WITH gone AS (`+uninvite+` RETURNING account_id)
		INSERT INTO notices (account_id, node_id, kind, title, text, mailed)
		SELECT account_id, 0, 'partner', $3 || ' declined your invitation', $3 || ' is no longer on your list.', false FROM gone`, owner, company, CompanyLabel(company))
}

// tellInvited tells companies that a provider invited them, once it is approved.
func (s *Store) tellInvited(ctx context.Context) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `WITH told AS (INSERT INTO invites (owner, invited)
			SELECT a.id, c.id FROM listings v JOIN accounts a ON a.id=v.account_id AND NOT a.suspended
			JOIN accounts c ON c.external_id LIKE 'company:%' AND lower(substr(c.external_id, 9)) = ANY(v.allowed) AND NOT c.suspended AND c.id <> a.id
			WHERE v.listed AND v.approved AND NOT EXISTS (SELECT 1 FROM partners p WHERE p.owner=a.id AND 'company:' || p.company = c.external_id)
			ON CONFLICT DO NOTHING RETURNING owner, invited)
			SELECT a.name AS provider, t.invited FROM told t JOIN accounts a ON a.id=t.owner`)
		if err != nil {
			return err
		}
		type invite struct {
			Provider string
			Invited  int64
		}
		list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[invite])
		if err != nil {
			return err
		}
		for _, i := range list {
			if _, err := tx.Exec(ctx, `INSERT INTO notices (account_id, node_id, kind, title, text, mailed) VALUES ($1, 0, 'invite', $2,
				'Read their conditions in the marketplace, then accept or decline. Nothing starts and nothing is paid until you run a job.', false)`,
				i.Invited, CompanyLabel(i.Provider)+" invites you to use their machines"); err != nil {
				return err
			}
		}
		return nil
	})
}

// AcceptPartner is the owner's yes to a request.
func (s *Store) AcceptPartner(ctx context.Context, owner int64, company, by string) error {
	return s.changed(ctx, `UPDATE partners SET accepted=true,
		accepted_by = COALESCE(accepted_by, $3), accepted_at = COALESCE(accepted_at, now())
		WHERE owner=$1 AND company=$2`, owner, company, by)
}

// EndPartner declines, withdraws or ends a partnership. An invitation ends with
// it, or the company could come back by itself. Its running jobs finish, unless
// stop is set: then they get the usual notice.
func (s *Store) EndPartner(ctx context.Context, owner int64, company string, stop bool) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if err := leavePartner(ctx, tx, owner, company); err != nil {
			return err
		}
		if stop {
			if err := stopRuns(ctx, tx, owner, company); err != nil {
				return err
			}
		}
		tag, err := tx.Exec(ctx, `DELETE FROM partners WHERE owner=$1 AND company=$2`, owner, company)
		if err == nil && tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		if err == nil {
			_, err = tx.Exec(ctx, uninvite, owner, company)
		}
		return err
	})
}

// PausePartner lets no new jobs of a partner start on the owner's machines, or
// lets them start again. Bookings are agreed, so they go on. stop also ends the
// partner's running jobs after the usual notice; going on in time takes that back.
func (s *Store) PausePartner(ctx context.Context, owner int64, company string, paused, stop bool) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var was bool
		var name string
		err := tx.QueryRow(ctx, `SELECT p.paused, a.name FROM partners p JOIN accounts a ON a.id=p.owner
			WHERE p.owner=$1 AND p.company=$2 AND p.accepted FOR UPDATE OF p`, owner, company).Scan(&was, &name)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if was != paused {
			title, text := " paused sharing with you", "New jobs do not start on their machines for now. Bookings go on, and you stay partners."
			if !paused {
				title, text = " shares with you again", "Your jobs can run on their machines as before."
			}
			if _, err := tx.Exec(ctx, `WITH p AS (UPDATE partners SET paused=$3 WHERE owner=$1 AND company=$2)
				INSERT INTO notices (account_id, node_id, kind, title, text, mailed)
				SELECT id, 0, 'partner', $4, $5, false FROM accounts WHERE external_id='company:' || $2`, owner, company, paused, CompanyLabel(name)+title, text); err != nil {
				return err
			}
		}
		if paused && stop {
			return stopRuns(ctx, tx, owner, company)
		}
		if !paused {
			_, err = tx.Exec(ctx, `UPDATE leases l SET stop_at=NULL FROM jobs j, nodes n, accounts c
				WHERE l.active AND l.stop_at > now() AND j.id=l.job_id AND n.id=l.node_id AND n.account_id=$1
				  AND c.id=j.account_id AND c.external_id='company:' || $2`, owner, company)
		}
		return err
	})
}

// stopRuns ends a company's running jobs on the owner's machines after the usual
// notice, and says so. Those of a booking are paid for and stay.
func stopRuns(ctx context.Context, tx pgx.Tx, owner int64, company string) error {
	_, err := tx.Exec(ctx, `WITH hit AS (
		UPDATE leases l SET stop_at=now() + $3::interval FROM jobs j, nodes n, accounts c
		WHERE l.active AND l.stop_at IS NULL AND j.id=l.job_id AND n.id=l.node_id AND n.account_id=$1
		  AND c.id=j.account_id AND c.external_id='company:' || $2 AND j.booking_id IS NULL AND j.trial_node IS NULL
		RETURNING j.id AS job, j.account_id, l.node_id, l.stop_at)
		INSERT INTO notices (account_id, node_id, kind, text)
		SELECT account_id, node_id, 'ending', format('The owner of machine #%s stops sharing with you. Job #%s stops at %s UTC and moves to another machine.',
			node_id, job, to_char(stop_at AT TIME ZONE 'UTC', 'HH24:MI:SS')) FROM hit`, owner, company, TakeBackNotice)
	return err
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
