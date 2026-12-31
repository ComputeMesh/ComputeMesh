package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

var ErrGone = errors.New("the machine chosen for this job was removed; clone the job and choose another")

var ErrPrice = errors.New("that machine costs more than your highest price")

var ErrNoMachine = errors.New("no machine you can use is large enough for this job: choose a smaller size, allow Standard, or find a bigger machine in Marketplace")
var ErrNoPrice = errors.New("that machine has no price yet: its owner sets one before others can use it")

var ErrFunds = errors.New("not enough credit for this job's time limit; ask your operator to add credit or set a shorter limit")

// Pricing turns billing on. Each machine's owner sets its hourly price, in
// millionths of a euro; FeePercent of each charge is the platform's share.
type Pricing struct {
	FeePercent int64 `json:"fee_percent"`
	Unit       int64 `json:"unit"`  // time is billed in started units of so many seconds; 0: the default, a minute
	Least      int64 `json:"least"` // the shortest time charged, in seconds
}

// Rules are the billing rules for new jobs and bookings: the operator's, or
// else the server's own.
func (s *Store) Rules(ctx context.Context, q querier) (Pricing, error) {
	p := Pricing{}
	if s.Pricing != nil {
		p = *s.Pricing
	}
	if p.Unit == 0 {
		p.Unit, p.Least = 60, 60
	}
	err := q.QueryRow(ctx, `SELECT fee_percent, unit, least FROM billing_rules`).Scan(&p.FeePercent, &p.Unit, &p.Least)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return p, err
}

// SetRules changes the billing rules and tells every company. What was agreed
// before keeps its own.
func (s *Store) SetRules(ctx context.Context, p Pricing, text string) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `INSERT INTO billing_rules AS r (fee_percent, unit, least) VALUES ($1,$2,$3)
			ON CONFLICT (one) DO UPDATE SET fee_percent=$1, unit=$2, least=$3 WHERE (r.fee_percent, r.unit, r.least) <> ($1,$2,$3)`,
			p.FeePercent, p.Unit, p.Least)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO notices (account_id, node_id, kind, title, text, mailed)
			SELECT id, 0, 'credit', 'The billing rules have changed', $1, false FROM accounts WHERE NOT suspended`, text)
		return err
	})
}

// MaxPrice is the highest hourly price a machine may ask: 1000 euros.
const MaxPrice = 1_000_000_000

// reserve prices the job and checks the account can pay for its whole time limit,
// on top of its other unfinished jobs. limit is the most per hour this job will
// pay, 0 if only the account's own machines can take it. rate is the same, and
// both are nil for a job that is never billed.
func (s *Store) reserve(ctx context.Context, tx pgx.Tx, j Job, p Pricing) (rate, limit *int64, err error) {
	// Jobs with network access run only on the account's own machines, which is free.
	// A booking has already paid for its jobs, and a test of a machine is free.
	if s.Pricing == nil || j.AccountID == nil || j.Network || j.Booking != 0 || j.Trial {
		return nil, nil, nil
	}
	var cap int64
	if j.Target != 0 {
		var own bool
		var price int64
		if err := tx.QueryRow(ctx, `SELECT account_id IS NOT DISTINCT FROM $2,
			price_for(id, $2, $3) FROM nodes WHERE id=$1`,
			j.Target, j.AccountID, j.Interruptible).Scan(&own, &price); err != nil || own {
			return nil, nil, err
		}
		if price == 0 {
			return nil, nil, ErrNoPrice
		}
		cap = price
		if j.MaxPrice > 0 && cap > j.MaxPrice {
			return nil, nil, ErrPrice
		}
	} else if cap = j.MaxPrice; cap == 0 {
		// Without a maximum, any machine this account may use can take the job.
		if err := tx.QueryRow(ctx, `SELECT COALESCE(max(price_for(n.id, $5, false)), 0)::bigint FROM nodes n
			WHERE NOT n.removed AND NOT n.private AND n.blocked='' AND (n.isolated OR (n.sandboxed AND $1))
			  AND n.arch=$2 AND n.cpu >= $3 AND n.mem_mb >= $4
			  AND (n.account_id IS NULL OR EXISTS (SELECT 1 FROM partners p JOIN accounts c ON c.external_id = 'company:' || p.company
				WHERE p.accepted AND p.owner = n.account_id AND c.id = $5))`,
			j.AllowStandard, j.Arch, j.CPU, j.MemMB, j.AccountID).Scan(&cap); err != nil {
			return nil, nil, err
		}
	}
	// A limit of nothing means only the account's own machines could ever take
	// the job. Without one that is large enough, it would wait for ever.
	if cap == 0 {
		var own bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM nodes WHERE NOT removed AND account_id=$1
			AND arch=$2 AND cpu >= $3 AND mem_mb >= $4)`, j.AccountID, j.Arch, j.CPU, j.MemMB).Scan(&own); err != nil {
			return nil, nil, err
		}
		if !own {
			return nil, nil, ErrNoMachine
		}
	}
	// The lock stops two deploys from spending the same credit.
	if _, err := tx.Exec(ctx, `SELECT 1 FROM accounts WHERE id=$1 FOR UPDATE`, j.AccountID); err != nil {
		return nil, nil, err
	}
	balance, reserved, err := funds(ctx, tx, j.AccountID)
	if err != nil {
		return nil, nil, err
	}
	var longest int64
	if err := tx.QueryRow(ctx, `SELECT billed_seconds($1, $2, $3)`, float64(j.TimeoutS), p.Unit, p.Least).Scan(&longest); err != nil {
		return nil, nil, err
	}
	if balance-reserved < cap*longest/3600 {
		return nil, nil, ErrFunds
	}
	return &cap, &cap, nil
}

// SetPrice changes a machine's hourly price. It applies to jobs deployed later.
func (s *Store) SetPrice(ctx context.Context, u User, node, price int64) error {
	if !manages(u) {
		return ErrNotFound
	}
	return s.changed(ctx, `UPDATE nodes SET price=$3 WHERE id=$1 AND NOT removed
		AND account_id IS NOT DISTINCT FROM $2::bigint`, node, u.ID, price)
}

// SetSpotPrice changes what a machine costs for interruptible jobs; 0 is the
// normal price. It applies to jobs that start later.
func (s *Store) SetSpotPrice(ctx context.Context, u User, node, price int64) error {
	if !manages(u) {
		return ErrNotFound
	}
	return s.changed(ctx, `UPDATE nodes SET spot_price=$3 WHERE id=$1 AND NOT removed
		AND account_id IS NOT DISTINCT FROM $2::bigint`, node, u.ID, price)
}

// SetSpotOnly says whether a machine takes only other companies' interruptible
// jobs, so its owner can always have it back after the notice.
func (s *Store) SetSpotOnly(ctx context.Context, u User, node int64, only bool) error {
	if !manages(u) {
		return ErrNotFound
	}
	return s.changed(ctx, `UPDATE nodes SET spot_only=$3 WHERE id=$1 AND NOT removed
		AND account_id IS NOT DISTINCT FROM $2::bigint`, node, u.ID, only)
}

// Reclaim takes a machine back after the notice: other companies' interruptible
// jobs stop then, guaranteed ones finish, and no new ones start. A negative
// notice gives the machine back to sharing.
func (s *Store) Reclaim(ctx context.Context, u User, node int64, notice time.Duration) error {
	if !manages(u) {
		return ErrNotFound
	}
	if notice < 0 {
		return s.changed(ctx, `UPDATE nodes SET reclaim_at=NULL WHERE id=$1 AND NOT removed
			AND account_id IS NOT DISTINCT FROM $2::bigint`, node, u.ID)
	}
	// Asking again never puts the deadline off.
	if err := s.changed(ctx, `UPDATE nodes SET reclaim_at=LEAST(reclaim_at, now() + $3::interval) WHERE id=$1 AND NOT removed
		AND account_id IS NOT DISTINCT FROM $2::bigint`, node, u.ID, notice.String()); err != nil {
		return err
	}
	// Waiting interruptible jobs that chose this machine go elsewhere at once.
	_, err := s.DB.Exec(ctx, `UPDATE jobs SET target_node=NULL
		WHERE state='pending' AND interruptible AND target_node=$1 AND account_id IS DISTINCT FROM $2::bigint`, node, u.ID)
	return err
}

type querier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func funds(ctx context.Context, q querier, account *int64) (balance, reserved int64, err error) {
	err = q.QueryRow(ctx, `SELECT
		COALESCE((SELECT sum(amount) FROM ledger WHERE account_id IS NOT DISTINCT FROM $1), 0)::bigint,
		COALESCE((SELECT sum(COALESCE(price_cap, rate) * billed_seconds(timeout_s, bill_unit, bill_least) / 3600) FROM jobs
			WHERE account_id = $1 AND state IN ('pending','assigned','running')), 0)::bigint
		-- the next part of each booking
		+ COALESCE((SELECT sum(booking_next(b)) FROM bookings b WHERE b.consumer = $1 AND b.state='booked'), 0)::bigint`, account).Scan(&balance, &reserved)
	return balance, reserved, err
}

// Settle charges the job's owner and pays the machine's owner for one lease.
// Time is what the server measured, never more than the agent reports or the limit,
// rounded up by the rules the job was deployed with.
func (s *Store) Settle(ctx context.Context, tx pgx.Tx, lease int64, reported float64) error {
	if s.Pricing == nil {
		return nil
	}
	var job, rate, seconds, percent int64
	var buyer, seller *int64
	err := tx.QueryRow(ctx, `SELECT j.id, COALESCE(l.rate, j.rate), j.account_id, n.account_id,
		billed_seconds(LEAST($2, extract(epoch FROM now() - l.started_at), j.timeout_s)::float8, j.bill_unit, j.bill_least), j.fee_percent
		FROM leases l JOIN jobs j ON j.id=l.job_id JOIN nodes n ON n.id=l.node_id
		WHERE l.id=$1 AND j.rate IS NOT NULL AND j.account_id IS DISTINCT FROM n.account_id`, lease, reported).
		Scan(&job, &rate, &buyer, &seller, &seconds, &percent)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	cost := rate * seconds / 3600
	fee := cost * percent / 100
	if seller == nil { // the operator's own machine
		fee = cost
	}
	add := func(account *int64, kind string, amount int64) error {
		_, err := tx.Exec(ctx, `INSERT INTO ledger (account_id, job_id, lease_id, kind, amount) VALUES ($1,$2,$3,$4,$5)`,
			account, job, lease, kind, amount)
		return err
	}
	if err := add(buyer, "charge", -cost); err != nil {
		return err
	}
	if seller != nil {
		if err := add(seller, "earning", cost-fee); err != nil {
			return err
		}
	}
	return add(nil, "fee", fee)
}

type Entry struct {
	Account string    `json:"account"`
	Job     *int64    `json:"job_id"`
	JobName string    `json:"job_name,omitempty"` // only for the company that paid for it
	Kind    string    `json:"kind"`
	Amount  int64     `json:"amount"`
	Created time.Time `json:"created_at"`
	Booking *int64    `json:"booking_id,omitempty"`
}

type Balance struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Balance int64  `json:"balance"`
}

// JobCost is what one job was charged this month.
type JobCost struct {
	Job    int64  `json:"job_id"`
	Name   string `json:"name"`
	Amount int64  `json:"amount"`
	// Booking is set instead of Job for a booking.
	Booking int64 `json:"booking_id,omitempty"`
}

type Billing struct {
	MonthSpent int64     `json:"month_spent"`            // since the 1st of this month
	ByJob      []JobCost `json:"month_by_job,omitempty"` // the 20 that cost most; not for the operator
	Balance    int64     `json:"balance"`                // the platform's fees for the operator
	Reserved   int64     `json:"reserved"`
	Spent      int64     `json:"spent"`
	Earned     int64     `json:"earned"`
	Entries    []Entry   `json:"entries"` // one page, newest first
	Total      int       `json:"total_entries"`
	Accounts   []Balance `json:"accounts,omitempty"` // operator only
	LowCredit  int64     `json:"low_credit"`         // a message comes when the balance falls below this; 0: never
}

// Billing returns the user's account, or the platform's view for the operator.
func (s *Store) Billing(ctx context.Context, u User, limit, offset int) (b Billing, err error) {
	if b.Balance, b.Reserved, err = funds(ctx, s.DB, u.ID); err != nil {
		return b, err
	}
	if err = s.DB.QueryRow(ctx, `SELECT
		COALESCE(-sum(amount) FILTER (WHERE kind='charge'), 0)::bigint,
		COALESCE(sum(amount) FILTER (WHERE kind='earning'), 0)::bigint, count(*)
		FROM ledger WHERE $1::bigint IS NULL OR account_id = $1`, u.ID).Scan(&b.Spent, &b.Earned, &b.Total); err != nil {
		return b, err
	}
	if err = s.DB.QueryRow(ctx, `SELECT COALESCE(-sum(amount), 0)::bigint FROM ledger
		WHERE kind='charge' AND created_at >= date_trunc('month', now()) AND ($1::bigint IS NULL OR account_id = $1)`, u.ID).Scan(&b.MonthSpent); err != nil {
		return b, err
	}
	if !u.Admin() {
		if err := s.DB.QueryRow(ctx, `SELECT low_credit FROM accounts WHERE id=$1`, u.ID).Scan(&b.LowCredit); err != nil {
			return b, err
		}
		costs, err := s.DB.Query(ctx, `SELECT COALESCE(l.job_id, 0), COALESCE(j.name, ''), -sum(l.amount)::bigint, COALESCE(l.booking_id, 0)
			FROM ledger l LEFT JOIN jobs j ON j.id=l.job_id
			WHERE l.kind='charge' AND (l.job_id IS NOT NULL OR l.booking_id IS NOT NULL) AND l.created_at >= date_trunc('month', now()) AND l.account_id = $1
			GROUP BY l.job_id, l.booking_id, j.name ORDER BY 3 DESC, 1 DESC LIMIT 20`, u.ID)
		if err != nil {
			return b, err
		}
		if b.ByJob, err = pgx.CollectRows(costs, pgx.RowToStructByPos[JobCost]); err != nil {
			return b, err
		}
	}
	rows, err := s.DB.Query(ctx, `SELECT COALESCE(a.name, 'ComputeMesh'), l.job_id,
		CASE WHEN l.account_id = $1 AND l.kind = 'charge' THEN COALESCE(j.name, '') ELSE '' END, l.kind, l.amount, l.created_at, l.booking_id
		FROM ledger l LEFT JOIN accounts a ON a.id=l.account_id LEFT JOIN jobs j ON j.id=l.job_id
		WHERE $1::bigint IS NULL OR l.account_id = $1 ORDER BY l.id DESC LIMIT $2 OFFSET $3`, u.ID, limit, offset)
	if err != nil {
		return b, err
	}
	if b.Entries, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Entry]); err != nil || !u.Admin() {
		return b, err
	}
	rows, err = s.DB.Query(ctx, `SELECT a.id, a.name, COALESCE(sum(l.amount), 0)::bigint
		FROM accounts a LEFT JOIN ledger l ON l.account_id=a.id GROUP BY a.id ORDER BY a.name, a.id`)
	if err != nil {
		return b, err
	}
	b.Accounts, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Balance])
	return b, err
}

// Credit adds prepaid money, or removes it when negative.
func (s *Store) Credit(ctx context.Context, account, amount int64) error {
	tag, err := s.DB.Exec(ctx, `INSERT INTO ledger (account_id, kind, amount)
		SELECT id, 'credit', $2 FROM accounts WHERE id=$1`, account, amount)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}
