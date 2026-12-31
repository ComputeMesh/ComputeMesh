package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// Incident is a problem the operator tells everybody about.
type Incident struct {
	ID       int64      `json:"id"`
	Title    string     `json:"title"`
	Text     string     `json:"text"`
	Started  time.Time  `json:"started_at"`
	Resolved *time.Time `json:"resolved_at"`
}

// UptimeDay is how much of a day (UTC) this server was working. There is none for days
// before the first one recorded.
type UptimeDay struct {
	Day string  `json:"day"`
	Up  float64 `json:"up"` // percent
}

// Status is what the public status page shows. It says nothing about customers,
// machines or jobs.
type Status struct {
	Days      []UptimeDay `json:"days"`      // oldest first, at most 90
	Incidents []Incident  `json:"incidents"` // newest first
}

// beat counts the minutes this server works. It runs every few seconds.
func (s *Store) beat(ctx context.Context) error {
	tag, err := s.DB.Exec(ctx, `INSERT INTO uptime (day, minutes, last_at, since) VALUES ((now() AT TIME ZONE 'UTC')::date, 1, date_trunc('minute', now()), date_trunc('minute', now()))
		ON CONFLICT (day) DO UPDATE SET minutes=uptime.minutes+1, last_at=excluded.last_at WHERE uptime.last_at < excluded.last_at`)
	if err == nil && tag.RowsAffected() > 0 { // a new minute
		err = s.countUp(ctx)
	}
	return err
}

func (s *Store) Status(ctx context.Context) (st Status, err error) {
	// A day counts from its first minute only if it is the first day of all. A day
	// without any minute was down from beginning to end.
	rows, err := s.DB.Query(ctx, `WITH began AS (SELECT min(since) AS at FROM uptime),
		days AS (SELECT d::date AS day FROM began, generate_series(GREATEST((at AT TIME ZONE 'UTC')::date, (now() AT TIME ZONE 'UTC')::date - 89)::timestamp, (now() AT TIME ZONE 'UTC')::date::timestamp, interval '1 day') d)
		SELECT to_char(d.day, 'YYYY-MM-DD'), LEAST(100, 100.0 * COALESCE(u.minutes, 0) / GREATEST(1, ceil(extract(epoch FROM
			LEAST(now(), (d.day + 1)::timestamp AT TIME ZONE 'UTC') - GREATEST(b.at, d.day::timestamp AT TIME ZONE 'UTC')) / 60)))::float8
		FROM days d CROSS JOIN began b LEFT JOIN uptime u ON u.day=d.day ORDER BY d.day`)
	if err != nil {
		return st, err
	}
	if st.Days, err = pgx.CollectRows(rows, pgx.RowToStructByPos[UptimeDay]); err != nil {
		return st, err
	}
	rows, err = s.DB.Query(ctx, `SELECT id, title, text, started_at, resolved_at FROM incidents
		WHERE resolved_at IS NULL OR resolved_at > now() - interval '90 days' ORDER BY resolved_at IS NULL DESC, started_at DESC LIMIT 50`)
	if err != nil {
		return st, err
	}
	st.Incidents, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Incident])
	return st, err
}

// SaveIncident adds a problem, or changes the one with this id.
func (s *Store) SaveIncident(ctx context.Context, id int64, title, text string, resolved bool) error {
	if id == 0 {
		_, err := s.DB.Exec(ctx, `INSERT INTO incidents (title, text, resolved_at) VALUES ($1,$2,CASE WHEN $3 THEN now() END)`, title, text, resolved)
		return err
	}
	return s.changed(ctx, `UPDATE incidents SET title=$2, text=$3, resolved_at=CASE WHEN $4 THEN COALESCE(resolved_at, now()) END WHERE id=$1`, id, title, text, resolved)
}

func (s *Store) DeleteIncident(ctx context.Context, id int64) error {
	return s.changed(ctx, `DELETE FROM incidents WHERE id=$1`, id)
}

// lowCredit tells a company once that its credit falls below what it chose, and
// again only after it was above that in between.
func (s *Store) lowCredit(ctx context.Context) error {
	if s.Pricing == nil {
		return nil
	}
	_, err := s.DB.Exec(ctx, `WITH cur AS (SELECT a.id, a.low_credit, a.told_low, sum(l.amount)::bigint AS balance,
				sum(l.amount) < a.low_credit AS low FROM accounts a JOIN ledger l ON l.account_id=a.id
			WHERE EXISTS (SELECT 1 FROM ledger c WHERE c.account_id=a.id AND c.kind='credit') GROUP BY a.id),
		said AS (UPDATE accounts a SET told_low=n.low FROM cur n WHERE a.id=n.id AND n.low <> n.told_low RETURNING a.id, n.low, n.balance, n.low_credit)
		INSERT INTO notices (account_id, node_id, kind, title, text, mailed)
		SELECT id, 0, 'credit', 'Your credit is low', format('Your balance is %s, below the %s you chose for this message. New jobs on partners'' machines need enough credit for their whole time limit. Ask the operator for more credit.',
			CASE WHEN balance < 0 THEN '-' ELSE '' END || euros(abs(balance)), euros(low_credit)), false FROM said WHERE low`)
	return err
}

// SetLowCredit chooses when that message comes; 0 is never.
func (s *Store) SetLowCredit(ctx context.Context, account, amount int64) error {
	return s.changed(ctx, `UPDATE accounts SET low_credit=$2, told_low=false WHERE id=$1`, account, amount)
}

// Tick does what is due besides jobs and bookings: it counts this server's
// minutes, reads the companies' names and writes notices about low credit,
// machines that are free and invitations.
func (s *Store) Tick(ctx context.Context) error {
	return errors.Join(s.beat(ctx), s.loadNames(ctx), s.lowCredit(ctx), s.watched(ctx), s.tellInvited(ctx), s.ForgetLinks(ctx), s.forgetInvites(ctx))
}
