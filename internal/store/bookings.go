package store

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The rules of a booking. The documentation (bookings.md) explains them.
const (
	BookingMaxDays   = 365
	BookingNotice    = 7 * 24 * time.Hour   // to end a booking early
	bookingWeek      = 7                    // days paid at a time, and the shortest booking with a notice
	bookingAnswer    = 48 * time.Hour       // to answer an offer
	bookingTry       = 24 * time.Hour       // until the next own price for the same kind of machine
	BookingMaxGroup  = 50                   // machines booked together
	bookingRequests  = 5                    // new ones a day, from one company for one machine
	bookingOffline   = 24 * time.Hour       // then the consumer may leave at once
	bookingAhead     = 365 * 24 * time.Hour // how far away the start may be
	bookingWarnFirst = 3 * 24 * time.Hour   // before a part that cannot be paid
	bookingBlink     = 2 * time.Minute      // offline for less does not count
)

// Euro is one euro in the unit prices are kept in.
const Euro = 1_000_000

var (
	ErrNotBookable  = errors.New("this machine cannot be booked: its owner does not take bookings for it, or it is not shared with you")
	ErrBookHours    = errors.New("this machine is only available at certain hours, so it cannot be booked")
	ErrBookedThen   = errors.New("the machine is already booked for some of these days: choose others")
	ErrBookingOver  = errors.New("the booking this job belongs to is over: clone the job and choose a machine")
	ErrBookedOut    = errors.New("another company has booked this machine: choose another")
	ErrBookingShort = errors.New("the booking ends in a few minutes")
	ErrOfferOld     = errors.New("there is a newer offer, or this one has ended: look at it again")
	ErrOneTry       = errors.New("you may name your own price for this type of machine once in 24 hours: book at the start price, or try again tomorrow")
	ErrNotTogether  = errors.New("not so many machines of this group are free for these days and can run one job together: choose fewer, or other days")
	ErrFewFree      = errors.New("the provider does not have so many machines of this type free for these days: choose fewer, or other days")
	ErrRequests     = errors.New("you have asked for this machine often today: try again tomorrow")
	ErrOneRequest   = errors.New("you already have an open request for this machine: change that one")
	ErrBuyerFunds   = errors.New("the other company does not have enough credit for the first payment right now. We told them")
	ErrBookFunds    = errors.New("not enough credit for the first payment of this booking: ask your operator to add credit")
	ErrOnDemandRuns = errors.New("an On demand job runs on this machine beyond the start: accept when it is done")
	ErrPaidInFull   = errors.New("a booking of less than 7 days is paid in full and ends by itself")
	ErrEndsSooner   = errors.New("this booking ends by itself before the 7 days' notice would be over")
	ErrNoticeGiven  = errors.New("this booking already ends early")
	ErrHasBooking   = errors.New("there is a booking between your companies: end it first")
	ErrBreaks       = errors.New("this machine is booked. Doing this ends the booking at once, and your profile shows that you broke it")
)

// BookPrice is what a day costs in a booking of at least so many days.
type BookPrice struct {
	Days  int   `json:"days"`
	Start int64 `json:"start"`           // the price partners see; 0: none
	Least int64 `json:"least,omitempty"` // only the owner sees it; 0: the start price, or no limit
}

// CheckBookPrices says what is wrong with a machine's price list; "" if nothing.
func CheckBookPrices(list []BookPrice, auto bool) string {
	const cent, most = Euro / 100, int64(MaxPrice * 24)
	if len(list) > 5 {
		return "a price list has at most 5 steps"
	}
	if auto && len(list) == 0 {
		return "accepting automatically needs a start price"
	}
	for i, p := range list {
		switch {
		case i == 0 && p.Days != 1:
			return "the first step is for 1 day or more"
		case p.Days < 1 || p.Days > BookingMaxDays || i > 0 && p.Days <= list[i-1].Days:
			return "each step is for more days than the one before"
		case p.Start < 0 || p.Least < 0 || p.Start > most || p.Least > most:
			return "a price is out of range"
		case p.Start%cent != 0 || p.Least%cent != 0:
			return "a price has at most two decimals"
		case p.Start > 0 && p.Least > p.Start:
			return "the lowest price cannot be more than the start price"
		case auto && p.Start == 0:
			return "accepting automatically needs a start price for each step"
		case p.Start == 0 && p.Least == 0:
			return "each step needs a price"
		}
	}
	return ""
}

// step is the price for a booking of so many days.
func step(list []BookPrice, days int) (p BookPrice) {
	for _, x := range list {
		if x.Days <= days {
			p = x
		}
	}
	return p
}

// BookTerms are what a machine's owner asks for it.
type BookTerms struct {
	Auto   bool        `json:"auto"` // yes or no at once, by the lowest price
	Prices []BookPrice `json:"prices"`
	// Whoever books at least GroupFrom machines together pays GroupOff percent
	// less, and the lowest price falls with it. 0 is no such offer.
	GroupFrom int `json:"group_from"`
	GroupOff  int `json:"group_off"`
}

// CheckTerms says what is wrong with them; "" if nothing.
func CheckTerms(t BookTerms) string {
	if t.GroupFrom == 0 && t.GroupOff == 0 {
		return CheckBookPrices(t.Prices, t.Auto)
	}
	if t.GroupFrom < 2 || t.GroupFrom > BookingMaxGroup || t.GroupOff < 1 || t.GroupOff > 90 {
		return fmt.Sprintf("a group price is for 2 to %d machines and 1 to 90 percent less", BookingMaxGroup)
	}
	return CheckBookPrices(t.Prices, t.Auto)
}

// total is what so many machines cost together at a price a day, in whole cents.
func (t BookTerms) total(day int64, days, count int) int64 {
	const cent = Euro / 100
	all := day * int64(days) * int64(count)
	if t.GroupFrom > 0 && count >= t.GroupFrom {
		all = all / 100 * int64(100-t.GroupOff) / cent * cent
	}
	return all
}

// BookingOffer is a consumer's price. Before there was only one round, both
// sides could make several.
type BookingOffer struct {
	ID      int64      `json:"id"`
	Side    string     `json:"side"`            // provider or consumer
	Actor   string     `json:"actor,omitempty"` // only for that side's own company
	Price   int64      `json:"price"`
	Days    int        `json:"days"`
	Starts  *time.Time `json:"starts_at"` // nil: as soon as it is accepted
	Message string     `json:"message"`
	Refused bool       `json:"refused"` // below the provider's lowest price
	Created time.Time  `json:"created_at"`
}

// Booking is one company keeping another's machine, or asking to.
type Booking struct {
	ID       int64          `json:"id"`
	Node     int64          `json:"node_id"`
	Machine  string         `json:"machine"` // its name, for its owner only
	Side     string         `json:"side"`    // the caller's
	Company  string         `json:"company"` // the other one
	State    string         `json:"state"`
	MyTurn   bool           `json:"my_turn"`
	AnswerBy time.Time      `json:"answer_by"`
	Created  time.Time      `json:"created_at"`
	Days     int            `json:"days"`
	Price    int64          `json:"price"`
	Agreed   *time.Time     `json:"agreed_at"`
	Starts   *time.Time     `json:"starts_at"`
	Ends     *time.Time     `json:"ends_at"`
	Active   bool           `json:"active"` // it is under way
	EndedBy  string         `json:"ended_by"`
	Broken   bool           `json:"broken"`
	Paid     int64          `json:"paid"`      // by the consumer so far, less what came back
	NextPart int64          `json:"next_part"` // due then
	NextAt   *time.Time     `json:"next_at"`
	Down     *time.Time     `json:"down_since"`
	CPU      int            `json:"cpu"`
	MemMB    int            `json:"mem_mb"`
	GPUs     int            `json:"gpus"`
	GPUModel string         `json:"gpu_model"`
	Hourly   int64          `json:"hourly"`   // the machine's normal price for the consumer
	Group    int64          `json:"group_id"` // booked together with the others that have it; 0: alone
	Fee      int64          `json:"fee_percent"`
	Offers   []BookingOffer `json:"offers"`
}

// BookingAsk is a price for a machine, or several of its kind, and a time.
type BookingAsk struct {
	Starts  *time.Time
	Days    int
	Price   int64 // for all of them
	Message string
	Count   int // machines; 0 is one
	// Together takes only machines that one job can run on together.
	Together bool
}

// Period is a time a machine is booked.
type Period struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
}

// CheckAsk says what is wrong with an offer; "" if nothing.
func CheckAsk(a BookingAsk) string {
	switch {
	case a.Days < 1 || a.Days > BookingMaxDays:
		return fmt.Sprintf("a booking is for 1 to %d days", BookingMaxDays)
	case a.Count < 0 || a.Count > BookingMaxGroup:
		return fmt.Sprintf("a booking is for 1 to %d machines", BookingMaxGroup)
	case a.Price < Euro/100*int64(max(a.Count, 1)) || a.Price > MaxPrice*24*int64(a.Days)*int64(max(a.Count, 1)):
		return "the price is out of range"
	case a.Price%(Euro/100) != 0:
		return "the price has at most two decimals"
	case a.Starts != nil && time.Now().After(*a.Starts):
		return "the start is in the past"
	case a.Starts != nil && time.Until(*a.Starts) > bookingAhead:
		return "a booking starts within a year"
	case len([]rune(a.Message)) > 300:
		return "the message is longer than 300 characters"
	}
	return ""
}

// deal is a booking as the rules need it.
type deal struct {
	id, node, provider, consumer int64
	state, turn                  string
	days                         int
	price                        int64
	starts, ends                 *time.Time
	started                      bool
	endedBy                      string
	paid, settled, warned        int
	down                         *time.Time
	downS                        float64
	answerBy, now                time.Time
	group                        int64
	feePercent                   int64
	// For notices about a group: the machines it names, and whether another
	// booking of the group tells it already.
	named []int64
	quiet bool
}

// what names the machine, or the machines of a group.
func (d deal) what() string {
	if len(d.named) < 2 {
		return fmt.Sprintf("machine #%d", d.node)
	}
	list := make([]string, 0, 6)
	for i, n := range d.named {
		if i == 5 && len(d.named) > 6 {
			list = append(list, fmt.Sprintf("%d more", len(d.named)-i))
			break
		}
		list = append(list, fmt.Sprintf("#%d", n))
	}
	return fmt.Sprintf("%d machines (%s)", len(d.named), strings.Join(list, ", "))
}

// What is what at the start of a sentence, with its verb.
func (d deal) isAre() string {
	if len(d.named) < 2 {
		return fmt.Sprintf("Machine #%d is", d.node)
	}
	return d.what() + " are"
}

// together makes the first of these bookings speak for all of them.
func together(ds []deal) {
	for i := range ds {
		ds[0].named = append(ds[0].named, ds[i].node)
		ds[i].quiet = i > 0
	}
}

// nextPaid is the day up to which the next part pays; booking_next in the schema agrees.
func (d deal) nextPaid() int {
	last := int(math.Ceil(d.ends.Sub(*d.starts).Hours() / 24))
	return min(d.paid+bookingWeek, last, d.days)
}

func lockDeal(ctx context.Context, tx pgx.Tx, id int64) (d deal, err error) {
	err = tx.QueryRow(ctx, `SELECT id, node_id, provider, consumer, state, turn, days, price, starts_at, ends_at, started, ended_by,
		paid_days, settled_days, warned_days, down_since, down_s, answer_by, now(), COALESCE(group_id, 0), fee_percent FROM bookings WHERE id=$1 FOR UPDATE`, id).
		Scan(&d.id, &d.node, &d.provider, &d.consumer, &d.state, &d.turn, &d.days, &d.price, &d.starts, &d.ends, &d.started, &d.endedBy,
			&d.paid, &d.settled, &d.warned, &d.down, &d.downS, &d.answerBy, &d.now, &d.group, &d.feePercent)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNotFound
	}
	return d, err
}

// lockGroup locks a booking and those of its group in the same state.
func lockGroup(ctx context.Context, tx pgx.Tx, id int64) ([]deal, error) {
	rows, err := tx.Query(ctx, `SELECT x.id FROM bookings b JOIN bookings x ON x.id=b.id OR (x.group_id=b.group_id AND x.state=b.state)
		WHERE b.id=$1 ORDER BY x.id`, id)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, ErrNotFound
	}
	ds := make([]deal, len(ids))
	for i, id := range ids {
		if ds[i], err = lockDeal(ctx, tx, id); err != nil {
			return nil, err
		}
	}
	return ds, nil
}

// spokenFor returns d as its notices need it: machines booked together, for the
// same time, are told about once.
func spokenFor(ctx context.Context, tx pgx.Tx, d deal) (deal, error) {
	if d.group == 0 {
		return d, nil
	}
	var first *int64
	err := tx.QueryRow(ctx, `SELECT min(id), array_agg(node_id ORDER BY id) FROM bookings
		WHERE group_id=$1 AND state IN ('booked','ended') AND starts_at=$2 AND ends_at=$3`, d.group, d.starts, d.ends).Scan(&first, &d.named)
	d.quiet = first != nil && *first != d.id
	return d, err
}

// sideOf says which side of a booking a user may act for. A booking commits a
// company's money or machine, so that takes someone who manages it.
func sideOf(u User, d deal) string {
	switch {
	case u.ID == nil || !manages(u):
	case *u.ID == d.consumer && u.Consumer:
		return "consumer"
	case *u.ID == d.provider && u.Provider:
		return "provider"
	}
	return ""
}

func other(side string) string {
	if side == "consumer" {
		return "provider"
	}
	return "consumer"
}

// tellSide leaves a notice for one company of a booking. It is emailed too.
func tellSide(ctx context.Context, tx pgx.Tx, d deal, side, title, text string) error {
	if d.quiet {
		return nil
	}
	to := d.consumer
	if side == "provider" {
		to = d.provider
	}
	_, err := tx.Exec(ctx, `INSERT INTO notices (account_id, node_id, kind, title, text, mailed) VALUES ($1,$2,'booking',$3,$4,false)`, to, d.node, title, text)
	return err
}

func labelOf(ctx context.Context, tx pgx.Tx, account int64) (string, error) {
	var name string
	err := tx.QueryRow(ctx, `SELECT name FROM accounts WHERE id=$1`, account).Scan(&name)
	return CompanyLabel(name), err
}

func money(v int64) string { return fmt.Sprintf("€%d.%02d", v/Euro, v%Euro/(Euro/100)) }

func dayCount(n int) string {
	if n == 1 {
		return "1 day"
	}
	return fmt.Sprintf("%d days", n)
}

func onTime(t time.Time) string { return t.UTC().Format("2 January 2006, 15:04 UTC") }

// lockBookable locks a machine that this company may book.
func lockBookable(ctx context.Context, tx pgx.Tx, node, consumer int64) (provider int64, t BookTerms, err error) {
	var schedule string
	err = tx.QueryRow(ctx, `SELECT n.account_id, n.book_prices, n.book_auto, n.book_many, n.book_off, n.schedule FROM nodes n JOIN accounts o ON o.id=n.account_id
		WHERE n.id=$1 AND n.account_id <> $2 AND NOT n.removed AND n.remove_at IS NULL AND NOT n.private AND n.bookable AND n.blocked=''
		  AND (n.isolated OR n.sandboxed) AND NOT o.suspended
		  AND EXISTS (SELECT 1 FROM partners p JOIN accounts c ON c.external_id = 'company:' || p.company
			WHERE p.accepted AND NOT p.paused AND p.owner=n.account_id AND c.id=$2 AND NOT c.suspended)
		FOR UPDATE OF n`, node, consumer).Scan(&provider, &t.Prices, &t.Auto, &t.GroupFrom, &t.GroupOff, &schedule)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNotBookable
	} else if err == nil && schedule != "" {
		err = ErrBookHours
	}
	return provider, t, err
}

// aKind is what makes two machines, n and m, one type. They differ by a few MB
// in the memory they report.
const aKind = `(n.cpu, n.arch, n.gpus, n.gpu_model, round(n.mem_mb/1024.0)) = (m.cpu, m.arch, m.gpus, m.gpu_model, round(m.mem_mb/1024.0))`

// choose locks the machines for a request: the one asked for, and others of its
// owner that are the same in everything that matters to a consumer, are online
// and are free for these days. It finds all of them or fails.
func choose(ctx context.Context, tx pgx.Tx, node, consumer int64, a BookingAsk) (nodes []int64, provider int64, t BookTerms, err error) {
	// In the order of their numbers, so that two requests cannot block each other.
	// Those the consumer has until then come first: more days are for the same
	// machines. Then those in the same private network, or no others.
	rows, err := tx.Query(ctx, `SELECT n.id, EXISTS (SELECT 1 FROM bookings b WHERE b.node_id=n.id AND b.consumer=$3 AND b.state='booked' AND b.ends_at=$4), n.pool<>'' AND n.pool=m.pool
		FROM nodes n, nodes m WHERE m.id=$1 AND (NOT $5 OR (n.pool<>'' AND n.pool=m.pool AND n.wires AND `+connected+` IS NOT NULL)) AND (n.id=m.id OR ($2 AND n.account_id=m.account_id AND NOT n.removed AND `+aKind+`
		AND (n.isolated, n.sandboxed, n.confidential, n.country, n.green, round(n.gpu_mem_mb/1024.0)) = (m.isolated, m.sandboxed, m.confidential, m.country, m.green, round(m.gpu_mem_mb/1024.0))
		AND (n.book_auto, n.book_prices, n.book_many, n.book_off) = (m.book_auto, m.book_prices, m.book_many, m.book_off)
		AND NOT n.paused AND NOT `+InMaintenance+` AND n.last_heartbeat > now() - interval '30 seconds'
		AND NOT EXISTS (SELECT 1 FROM bookings b WHERE b.node_id=n.id AND b.consumer=$3 AND b.state='open')))
		ORDER BY n.id FOR UPDATE OF n`, node, a.Count > 1, consumer, a.Starts, a.Together)
	if err != nil {
		return nil, 0, t, err
	}
	var list, near, others []int64
	var id int64
	var had, close bool
	if _, err = pgx.ForEachRow(rows, []any{&id, &had, &close}, func() error {
		switch {
		case had:
			list = append(list, id)
		case close:
			near = append(near, id)
		default:
			others = append(others, id)
		}
		return nil
	}); err != nil {
		return nil, 0, t, err
	}
	list = append(append(list, near...), others...)
	if a.Together && !slices.Contains(list, node) {
		return nil, 0, t, ErrNotTogether
	}
	if provider, t, err = lockBookable(ctx, tx, node, consumer); err != nil {
		return nil, 0, t, err
	}
	from := time.Now()
	if a.Starts != nil {
		from = *a.Starts
	}
	if err := free(ctx, tx, node, from, a.Days); err != nil {
		return nil, 0, t, err
	}
	nodes = []int64{node}
	for _, n := range list {
		if n == node || len(nodes) == a.Count {
			continue
		}
		if _, _, err := lockBookable(ctx, tx, n, consumer); errors.Is(err, ErrNotBookable) || errors.Is(err, ErrBookHours) {
			continue
		} else if err != nil {
			return nil, 0, t, err
		}
		// Jobs on it may take two more minutes, which must be free as well.
		if err := free(ctx, tx, n, from.Add(TakeBackNotice), a.Days); errors.Is(err, ErrBookedThen) {
			continue
		} else if err != nil {
			return nil, 0, t, err
		}
		nodes = append(nodes, n)
	}
	if len(nodes) < a.Count {
		if a.Together {
			return nil, 0, t, ErrNotTogether
		}
		return nil, 0, t, ErrFewFree
	}
	return nodes, provider, t, nil
}

// share is the part of a price for machine i of so many. Parts are whole cents
// and add up to the price.
func share(price int64, count, i int) int64 {
	const cent = Euro / 100
	n, c := price/cent, int64(count)
	part := n / c
	if int64(i) < n%c {
		part++
	}
	return part * cent
}

// free reports whether nobody has the machine for any of that time.
func free(ctx context.Context, tx pgx.Tx, node int64, from time.Time, days int) error {
	var taken bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM bookings WHERE node_id=$1 AND state='booked'
		AND starts_at < $2::timestamptz + $3 * interval '24 hours' AND ends_at > $2)`, node, from, days).Scan(&taken)
	if err == nil && taken {
		err = ErrBookedThen
	}
	return err
}

// canPay checks the consumer's credit for the first part of a booking. With
// lock, two bookings or jobs cannot count on the same money.
func (s *Store) canPay(ctx context.Context, tx pgx.Tx, consumer, price int64, days int, lock bool) error {
	if s.Pricing == nil {
		return nil
	}
	if lock {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM accounts WHERE id=$1 FOR UPDATE`, consumer); err != nil {
			return err
		}
	}
	balance, reserved, err := funds(ctx, tx, &consumer)
	if err == nil && balance-reserved < price*int64(min(bookingWeek, days))/int64(days) {
		err = ErrBookFunds
	}
	return err
}

// Asked is what became of a consumer's price.
type Asked struct {
	ID      int64   `json:"id"` // of the first machine's booking
	Booked  bool    `json:"booked"`
	Refused bool    `json:"refused"` // automatically; otherwise the provider answers
	Nodes   []int64 `json:"node_ids"`
}

// AskBooking is a consumer's one offer for a machine, or for several of its
// kind: then all of them are booked or none. Where the owner accepts
// automatically, the answer comes at once; otherwise they say yes or no.
func (s *Store) AskBooking(ctx context.Context, u User, by string, node int64, a BookingAsk) (out Asked, err error) {
	if u.ID == nil || !manages(u) || !u.Consumer {
		return out, ErrNotFound
	}
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		a.Count = max(a.Count, 1)
		nodes, provider, terms, err := choose(ctx, tx, node, *u.ID, a)
		if err != nil {
			return err
		}
		var open, tried bool
		var today int
		if err := tx.QueryRow(ctx, `SELECT COALESCE(bool_or(b.state='open' AND n.id=m.id), false), count(*) FILTER (WHERE n.id=m.id AND b.created_at > now() - interval '1 day'),
			COALESCE(bool_or(b.state='declined' AND b.created_at > now() - $3::interval), false)
			FROM nodes m JOIN nodes n ON n.account_id=m.account_id AND `+aKind+` JOIN bookings b ON b.node_id=n.id
			WHERE m.id=$1 AND b.consumer=$2`, node, u.ID, bookingTry.String()).Scan(&open, &today, &tried); err != nil {
			return err
		}
		if open {
			return ErrOneRequest
		}
		if today >= bookingRequests {
			return ErrRequests
		}
		p := step(terms.Prices, a.Days)
		start, least := terms.total(p.Start, a.Days, a.Count), terms.total(p.Least, a.Days, a.Count)
		full := start > 0 && a.Price >= start
		if full {
			a.Price = start // nobody pays more than the start price
		}
		// Trying price after price, or machine after machine, would find the owner's lowest one.
		if tried && !full {
			return ErrOneTry
		}
		if terms.Auto && least == 0 {
			least = start
		}
		out.Refused = a.Price < least
		out.Booked = terms.Auto && !out.Refused
		out.Nodes = nodes
		if err := s.canPay(ctx, tx, *u.ID, a.Price, a.Days, false); err != nil {
			return err
		}
		ds, asks := make([]deal, len(nodes)), make([]BookingAsk, len(nodes))
		for i, node := range nodes {
			var id int64
			if err := tx.QueryRow(ctx, `INSERT INTO bookings (node_id, provider, consumer, turn, answer_by, state) VALUES ($1,$2,$3,'provider',
				LEAST(now() + $4::interval, $5), CASE WHEN $6 THEN 'declined' ELSE 'open' END) RETURNING id`,
				node, provider, u.ID, bookingAnswer.String(), a.Starts, out.Refused).Scan(&id); err != nil {
				return err
			}
			if i == 0 {
				out.ID = id
			}
			if len(nodes) > 1 {
				if _, err := tx.Exec(ctx, `UPDATE bookings SET group_id=$2 WHERE id=$1`, id, out.ID); err != nil {
					return err
				}
			}
			if ds[i], err = lockDeal(ctx, tx, id); err != nil {
				return err
			}
			asks[i] = a
			asks[i].Price = share(a.Price, a.Count, i)
			if _, err := tx.Exec(ctx, `INSERT INTO booking_offers (booking_id, side, actor, price, days, starts_at, message, refused) VALUES ($1,'consumer',$2,$3,$4,$5,$6,$7)`,
				id, by, asks[i].Price, a.Days, a.Starts, a.Message, out.Refused); err != nil {
				return err
			}
		}
		if out.Booked {
			return s.agree(ctx, tx, ds, "automatically", asks)
		}
		if out.Refused {
			return nil // the owner hears nothing of it
		}
		together(ds)
		name, err := labelOf(ctx, tx, *u.ID)
		if err != nil {
			return err
		}
		when := "as soon as you accept"
		if a.Starts != nil {
			when = "from " + onTime(*a.Starts)
		}
		return tellSide(ctx, tx, ds[0], "provider", fmt.Sprintf("%s wants to book %s", name, ds[0].what()),
			fmt.Sprintf("%s offers %s for %s of %s, %s. Accept or decline.", name, money(a.Price), dayCount(a.Days), ds[0].what(), when))
	})
	return out, err
}

// negotiate locks the machines and then the open bookings of a request, in the
// order everything else does.
func (s *Store) negotiate(ctx context.Context, u User, id int64, do func(pgx.Tx, []deal, string) error) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM nodes WHERE id IN (SELECT x.node_id FROM bookings b JOIN bookings x ON x.id=b.id OR x.group_id=b.group_id WHERE b.id=$1)
			ORDER BY id FOR UPDATE`, id); err != nil {
			return err
		}
		ds, err := lockGroup(ctx, tx, id)
		if err != nil {
			return err
		}
		side := sideOf(u, ds[0])
		if side == "" {
			return ErrNotFound
		}
		for _, d := range ds {
			if d.state != "open" || !d.answerBy.After(d.now) {
				return ErrOfferOld
			}
		}
		return do(tx, ds, side)
	})
}

func newest(ctx context.Context, tx pgx.Tx, booking int64) (o BookingOffer, made map[string]int, err error) {
	rows, err := tx.Query(ctx, `SELECT id, side, actor, price, days, starts_at, message, refused, created_at FROM booking_offers WHERE booking_id=$1 ORDER BY id`, booking)
	if err != nil {
		return o, nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[BookingOffer])
	made = map[string]int{}
	for _, o = range list {
		made[o.Side]++
	}
	return o, made, err
}

// AcceptBooking agrees to the other side's latest offer, which must be the one
// the user saw. Machines asked for together are booked together or not at all.
func (s *Store) AcceptBooking(ctx context.Context, u User, by string, id, offer int64) error {
	var poor deal
	err := s.negotiate(ctx, u, id, func(tx pgx.Tx, ds []deal, side string) error {
		asks := make([]BookingAsk, len(ds))
		for i, d := range ds {
			o, _, err := newest(ctx, tx, d.id)
			if err != nil {
				return err
			}
			if d.turn != side || (d.id == id && o.ID != offer) || o.Side == side || o.Refused {
				return ErrOfferOld
			}
			if _, _, err := lockBookable(ctx, tx, d.node, d.consumer); err != nil {
				return err
			}
			asks[i] = BookingAsk{Starts: o.Starts, Days: o.Days, Price: o.Price}
		}
		err := s.agree(ctx, tx, ds, by, asks)
		if errors.Is(err, ErrBookFunds) && side == "provider" {
			together(ds)
			poor, err = ds[0], ErrBuyerFunds
		}
		return err
	})
	if poor.id != 0 {
		// The failed agreement was undone, so this is on its own.
		err = errors.Join(err, pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
			return tellSide(ctx, tx, poor, "consumer", "Add credit to book "+poor.what(),
				fmt.Sprintf("The provider tried to accept your offer for %s, but your credit does not cover the first payment. Ask your operator to add credit.", poor.what()))
		}))
	}
	return err
}

// agree books machines, which are locked, all for the same time, and closes
// other requests for the same days.
func (s *Store) agree(ctx context.Context, tx pgx.Tx, ds []deal, by string, asks []BookingAsk) error {
	nodes, all, days := make([]int64, len(ds)), int64(0), asks[0].Days
	for i, d := range ds {
		nodes[i] = d.node
		all += asks[i].Price
	}
	from := ds[0].now
	if asks[0].Starts != nil {
		from = *asks[0].Starts
	}
	// Jobs on them get the usual notice.
	var busy bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM leases WHERE node_id=ANY($1) AND active)`, nodes).Scan(&busy); err != nil {
		return err
	}
	if soon := ds[0].now.Add(TakeBackNotice); busy && from.Before(soon) {
		from = soon
	}
	from = from.Truncate(time.Millisecond) // what a browser can repeat, to book the days after it
	to := from.Add(time.Duration(days) * 24 * time.Hour)
	if err := s.canPay(ctx, tx, ds[0].consumer, all, days, true); err != nil {
		return err
	}
	rules, err := s.Rules(ctx, tx)
	if err != nil {
		return err
	}
	var losers []deal
	for i, d := range ds {
		if err := free(ctx, tx, d.node, from, days); err != nil {
			return err
		}
		var guaranteed bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM leases l JOIN jobs j ON j.id=l.job_id WHERE l.node_id=$1 AND l.active
			AND NOT j.interruptible AND j.booking_id IS NULL AND j.account_id IS DISTINCT FROM $2
			AND l.started_at + j.timeout_s * interval '1 second' > $3)`, d.node, d.provider, from).Scan(&guaranteed); err != nil {
			return err
		}
		if guaranteed {
			return ErrOnDemandRuns
		}
		if _, err := tx.Exec(ctx, `UPDATE bookings SET state='booked', days=$2, price=$3, agreed_at=now(), agreed_by=$4, starts_at=$5, ends_at=$6, fee_percent=$7 WHERE id=$1`,
			d.id, days, asks[i].Price, by, from, to, rules.FeePercent); err != nil {
			return err
		}
	}
	for _, d := range ds {
		// Whoever else asked for these days is told now, not when they try to accept.
		// A request for several machines ends if one of them is gone.
		rows, err := tx.Query(ctx, `UPDATE bookings b SET state='taken' WHERE b.state='open' AND EXISTS (
			SELECT 1 FROM bookings t, LATERAL (SELECT days, starts_at FROM booking_offers WHERE booking_id=t.id ORDER BY id DESC LIMIT 1) o
			WHERE t.node_id=$1 AND t.state='open' AND (t.id=b.id OR t.group_id=b.group_id)
			AND COALESCE(o.starts_at, now()) < $3 AND COALESCE(o.starts_at, now()) + o.days * interval '24 hours' > $2) RETURNING b.id`, d.node, from, to)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		told := map[int64]bool{}
		for _, id := range ids {
			o, err := lockDeal(ctx, tx, id)
			if err != nil {
				return err
			}
			if o.group != 0 && told[o.group] {
				continue
			}
			told[o.group] = true
			o.node = d.node
			losers = append(losers, o)
		}
	}
	together(ds)
	text := fmt.Sprintf("%s booked for %s, from %s to %s, for %s.", ds[0].isAre(), dayCount(days), onTime(from), onTime(to), money(all))
	title := ds[0].isAre() + " booked"
	err = errors.Join(tellSide(ctx, tx, ds[0], "consumer", title, text), tellSide(ctx, tx, ds[0], "provider", title, text))
	for _, o := range losers {
		err = errors.Join(err, tellSide(ctx, tx, o, "consumer", fmt.Sprintf("Machine #%d is no longer free", o.node),
			fmt.Sprintf("Another company booked machine #%d for days you asked for. Your request has ended and costs nothing. Ask for other days, or choose another machine.", o.node)))
	}
	return err
}

// DeclineBooking ends a request, by whoever's turn it is or not.
func (s *Store) DeclineBooking(ctx context.Context, u User, id int64) error {
	return s.negotiate(ctx, u, id, func(tx pgx.Tx, ds []deal, side string) error {
		d, state, words := ds[0], "declined", "declined your offer"
		if d.turn != side {
			state, words = "withdrawn", "took back their offer"
		}
		o, made, err := newest(ctx, tx, d.id)
		if err != nil {
			return err
		}
		for _, d := range ds {
			if _, err := tx.Exec(ctx, `UPDATE bookings SET state=$2 WHERE id=$1`, d.id, state); err != nil {
				return err
			}
		}
		if o.Refused && o.Side == side && made[other(side)] == 0 {
			return nil // the other side has never heard of it
		}
		me := d.consumer
		if side == "provider" {
			me = d.provider
		}
		name, err := labelOf(ctx, tx, me)
		if err != nil {
			return err
		}
		together(ds)
		return tellSide(ctx, tx, ds[0], other(side), "No booking for "+ds[0].what(),
			fmt.Sprintf("%s %s for %s. Nothing is booked and nothing is paid.", name, words, ds[0].what()))
	})
}

// EndBooking ends an agreed booking early: with the notice, or at once if now
// is set, which only a provider may do, and which breaks the booking. With all,
// it ends the other machines booked with it too, those that still can be.
func (s *Store) EndBooking(ctx context.Context, u User, id int64, now, all bool) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		ds := make([]deal, 1)
		var err error
		if all {
			ds, err = lockGroup(ctx, tx, id)
		} else {
			ds[0], err = lockDeal(ctx, tx, id)
		}
		if err != nil {
			return err
		}
		type how struct {
			by     string
			at     time.Time
			broken bool
		}
		var kinds []how
		var first error
		alike := map[how][]deal{}
		for _, d := range ds {
			h := how{}
			h.by, h.at, h.broken, err = ending(d, sideOf(u, d), now)
			if err != nil {
				if first == nil {
					first = err
				}
				continue
			}
			if alike[h] == nil {
				kinds = append(kinds, h)
			}
			alike[h] = append(alike[h], d)
		}
		if len(kinds) == 0 {
			return first
		}
		for _, h := range kinds {
			if h.by == "" {
				continue // over before the notice is
			}
			together(alike[h])
			for _, d := range alike[h] {
				if err := s.endAt(ctx, tx, d, h.by, h.at, h.broken); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// ending says when a booking that one side wants to end does so, and by whom.
// by is empty if there is nothing left to end.
func ending(d deal, side string, now bool) (by string, at time.Time, broken bool, err error) {
	if side == "" || d.state != "booked" || !d.ends.After(d.now) {
		return "", at, false, ErrNotFound
	}
	notice := d.now.Add(BookingNotice)
	switch {
	case d.starts.After(notice):
		return side, *d.starts, false, nil
	case side == "provider" && (now || d.days < bookingWeek):
		// Taken back without the notice. Jobs still get two minutes to save their files.
		at = d.now.Add(TakeBackNotice)
		if d.starts.After(d.now) {
			at = *d.starts // it never begins
		}
		if at.After(*d.ends) {
			return "", at, false, nil
		}
		return side, at, true, nil
	case side == "consumer" && d.down != nil && d.now.Sub(*d.down) >= bookingOffline:
		return "offline", d.now, false, nil
	case side == "consumer" && d.days < bookingWeek:
		return "", at, false, ErrPaidInFull
	case d.endedBy != "":
		return "", at, false, ErrNoticeGiven
	case !notice.Before(*d.ends):
		return "", at, false, ErrEndsSooner
	}
	return side, notice, false, nil
}

// endAt moves the end of a booking. One that ends at its start never happens.
func (s *Store) endAt(ctx context.Context, tx pgx.Tx, d deal, by string, at time.Time, broken bool) error {
	state := "booked"
	if !at.After(*d.starts) {
		at, state = *d.starts, "cancelled"
	}
	if _, err := tx.Exec(ctx, `UPDATE bookings SET ends_at=$2, state=$3, ended_by=$4, broken=broken OR $5 WHERE id=$1`, d.id, at, state, by, broken); err != nil {
		return err
	}
	if state == "cancelled" {
		why := map[string]string{"consumer": "The consumer cancelled it.", "provider": "The provider cancelled it.", "unpaid": "The consumer's credit did not cover the first payment.",
			"offline": "The machine was offline."}[by]
		text := fmt.Sprintf("The booking of %s from %s does not take place. %s Nothing is paid for it.", d.what(), onTime(*d.starts), why)
		title := fmt.Sprintf("The booking of %s was cancelled", d.what())
		return errors.Join(tellSide(ctx, tx, d, "consumer", title, text), tellSide(ctx, tx, d, "provider", title, text))
	}
	who := map[string]string{"consumer": "The consumer ended it early.", "provider": "The provider ended it early.",
		"offline": "The machine was offline for more than 24 hours, so the consumer left.",
		"unpaid":  "The consumer's credit did not cover the next payment."}[by]
	title := fmt.Sprintf("The booking of %s ends early", d.what())
	text := fmt.Sprintf("The booking of %s ends on %s. %s", d.what(), onTime(at), who)
	return errors.Join(tellSide(ctx, tx, d, "consumer", title, text+" Days you paid for and do not get are paid back."),
		tellSide(ctx, tx, d, "provider", title, text+" You are paid up to then."))
}

// Booked says whether a machine is booked now, or, with later, at any time from now on.
func (s *Store) Booked(ctx context.Context, node int64, later bool) (on bool, err error) {
	err = s.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM bookings WHERE node_id=$1 AND state='booked' AND ends_at > now() AND ($2 OR starts_at <= now()))`, node, later).Scan(&on)
	return on, err
}

// BreakBookings ends the bookings a machine has now, and with later the coming
// ones, because its owner takes it back or removes it.
func (s *Store) BreakBookings(ctx context.Context, u User, node int64, later bool) error {
	rows, err := s.DB.Query(ctx, `SELECT b.id FROM bookings b WHERE b.node_id=$1 AND b.state='booked' AND b.ends_at > now()
		AND ($2 OR b.starts_at <= now()) ORDER BY b.id`, node, later)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := s.EndBooking(ctx, u, id, true, false); err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
	}
	return nil
}

// SetBooking is how a machine's owner says whether and for how much it can be
// booked: this machine, or with same all of its kind.
func (s *Store) SetBooking(ctx context.Context, u User, node int64, bookable bool, t BookTerms, same bool) error {
	if !manages(u) || u.ID == nil {
		return ErrNotFound
	}
	if t.Prices == nil {
		t.Prices = []BookPrice{}
	}
	return s.changed(ctx, `UPDATE nodes n SET bookable=$3, book_auto=$4, book_prices=$5, book_many=$7, book_off=$8 FROM nodes m
		WHERE m.id=$1 AND NOT m.removed AND m.account_id=$2 AND NOT n.removed AND n.account_id=$2 AND (n.id=m.id OR $6 AND `+aKind+`)`,
		node, u.ID, bookable, t.Auto, t.Prices, same, t.GroupFrom, t.GroupOff)
}

// leavePartner stops a partnership from ending under a booking, and ends the
// negotiations between the two.
func leavePartner(ctx context.Context, tx pgx.Tx, owner int64, company string) error {
	var booked bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM bookings b JOIN accounts c ON c.id=b.consumer
		WHERE b.provider=$1 AND c.external_id='company:'||$2 AND b.state='booked' AND b.ends_at > now())`, owner, company).Scan(&booked); err != nil {
		return err
	}
	if booked {
		return ErrHasBooking
	}
	_, err := tx.Exec(ctx, `UPDATE bookings b SET state='declined' FROM accounts c WHERE c.id=b.consumer
		AND b.provider=$1 AND c.external_id='company:'||$2 AND b.state='open'`, owner, company)
	return err
}

// Bookings lists a company's bookings and requests on both sides, those that
// need an answer first.
func (s *Store) Bookings(ctx context.Context, u User) ([]Booking, error) {
	if u.ID == nil {
		return []Booking{}, nil
	}
	// The provider hears nothing of a price below its own lowest one.
	const seen = `(b.consumer=$1 OR NOT o.refused)`
	rows, err := s.DB.Query(ctx, `SELECT b.id, b.node_id, CASE WHEN b.provider=$1 THEN n.owner ELSE '' END,
		CASE WHEN b.provider=$1 THEN 'provider' ELSE 'consumer' END, c.name, b.state,
		b.state='open' AND b.turn = CASE WHEN b.provider=$1 THEN 'provider' ELSE 'consumer' END, b.answer_by, b.created_at,
		b.days, b.price, b.agreed_at, b.starts_at, b.ends_at, b.state='booked' AND b.starts_at <= now() AND b.ends_at > now(), b.ended_by, b.broken,
		COALESCE((SELECT -sum(amount) FROM ledger l WHERE l.booking_id=b.id AND l.kind='charge'), 0)::bigint,
		booking_next(b), CASE WHEN booking_next(b) > 0 THEN b.starts_at + b.paid_days * interval '24 hours' END, b.down_since,
		n.cpu, n.mem_mb, n.gpus, n.gpu_model, price_for(n.id, b.consumer, true), COALESCE(b.group_id, 0), b.fee_percent,
		(SELECT jsonb_agg(jsonb_build_object('id', o.id, 'side', o.side, 'actor', CASE WHEN (o.side='provider') = (b.provider=$1) THEN o.actor ELSE '' END,
			'price', o.price, 'days', o.days, 'starts_at', o.starts_at, 'message', o.message, 'refused', o.refused, 'created_at', o.created_at) ORDER BY o.id)
			FROM booking_offers o WHERE o.booking_id=b.id AND `+seen+`)
		FROM bookings b JOIN nodes n ON n.id=b.node_id JOIN accounts c ON c.id = CASE WHEN b.provider=$1 THEN b.consumer ELSE b.provider END
		WHERE (b.provider=$1 OR b.consumer=$1) AND EXISTS (SELECT 1 FROM booking_offers o WHERE o.booking_id=b.id AND `+seen+`)
		ORDER BY 7 DESC, b.state='open' DESC, b.state='booked' DESC, b.id DESC LIMIT 500`, u.ID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Booking])
}

// Mail is a notice to send to a company's admins.
type Mail struct {
	Account              int64
	Company, Title, Text string
	Kind                 string
}

// NoticeMails returns the notices that were not emailed yet, each once.
func (s *Store) NoticeMails(ctx context.Context) ([]Mail, error) {
	rows, err := s.DB.Query(ctx, `UPDATE notices n SET mailed=true FROM accounts a WHERE NOT n.mailed AND a.id=n.account_id
		RETURNING a.id, CASE WHEN a.suspended THEN '' ELSE COALESCE(substr(a.external_id, 9), '') END, n.title, n.text, n.kind`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Mail])
}

// RunBookings does what is due: it ends requests nobody answered, watches
// whether booked machines can be used, takes each payment and ends what is over.
func (s *Store) RunBookings(ctx context.Context) error {
	if _, err := s.DB.Exec(ctx, `WITH late AS (UPDATE bookings SET state='expired' WHERE state='open' AND answer_by <= now()
			RETURNING id, node_id, consumer, group_id),
		named AS (SELECT min(id) AS id, consumer, CASE WHEN count(*) = 1 THEN format('machine #%s', min(node_id)) ELSE format('%s machines', count(*)) END AS what
			FROM late GROUP BY COALESCE(group_id, id), consumer)
		INSERT INTO notices (account_id, node_id, kind, title, text, mailed)
		SELECT n.consumer, l.node_id, 'booking', format('Your request for %s has ended', what),
			format('Nobody accepted in time, so the request for %s has ended. It costs nothing. You can ask again.', what), false FROM named n JOIN late l ON l.id=n.id`); err != nil {
		return err
	}
	// Its agent paused, blocked, in maintenance, or its owner suspended: the consumer cannot use it either.
	const down = `(n.paused OR n.blocked<>'' OR ` + InMaintenance + ` OR n.last_heartbeat IS NULL OR n.last_heartbeat < now() - $1::interval
		OR EXISTS (SELECT 1 FROM accounts a WHERE a.id=b.provider AND a.suspended))`
	if _, err := s.DB.Exec(ctx, `UPDATE bookings b SET
			down_s = down_s + CASE WHEN NOT `+down+` THEN GREATEST(0, extract(epoch FROM now() - down_since)) ELSE 0 END,
			down_since = CASE WHEN `+down+` THEN GREATEST(b.starts_at, LEAST(now(), CASE WHEN n.paused OR n.blocked<>'' THEN now() ELSE COALESCE(n.last_heartbeat, b.starts_at) END)) END
		FROM nodes n WHERE n.id=b.node_id AND b.state='booked' AND b.starts_at <= now() AND b.ends_at > now()
			AND (b.down_since IS NULL) = `+down, bookingBlink.String()); err != nil {
		return err
	}
	rows, err := s.DB.Query(ctx, `SELECT b.id FROM bookings b JOIN nodes n ON n.id=b.node_id WHERE b.state='booked' AND (
		b.ends_at <= now() OR b.starts_at + b.paid_days * interval '24 hours' <= now() OR n.removed OR n.remove_at <= now()
		OR (b.warned_days < b.paid_days AND b.starts_at + b.paid_days * interval '24 hours' < now() + $1::interval)) ORDER BY b.starts_at, b.id`, bookingWarnFirst.String())
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	for _, id := range ids {
		err = errors.Join(err, pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error { return s.runBooking(ctx, tx, id) }))
	}
	return err
}

func (s *Store) runBooking(ctx context.Context, tx pgx.Tx, id int64) error {
	d, err := lockDeal(ctx, tx, id)
	if err != nil || d.state != "booked" {
		return err
	}
	var gone bool
	if err := tx.QueryRow(ctx, `SELECT removed OR COALESCE(remove_at <= now(), false) FROM nodes WHERE id=$1`, d.node).Scan(&gone); err != nil {
		return err
	}
	if gone && d.ends.After(d.now) {
		return s.endAt(ctx, tx, d, "provider", maxTime(d.now, *d.starts), true)
	}
	day := func(n int) time.Time { return d.starts.Add(time.Duration(n) * 24 * time.Hour) }
	if !d.started && !d.starts.After(d.now) {
		// A machine its owner had taken back belongs to the booking now.
		if _, err := tx.Exec(ctx, `UPDATE nodes SET reclaim_at=NULL WHERE id=$1`, d.node); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE bookings SET started=true WHERE id=$1`, id); err != nil {
			return err
		}
		g, err := spokenFor(ctx, tx, d)
		if err != nil {
			return err
		}
		if err := tellSide(ctx, tx, g, "consumer", fmt.Sprintf("Your booking of %s has started", g.what()),
			fmt.Sprintf("%s yours until %s. Choose what you booked when you deploy a job: such jobs cost nothing more.", g.isAre(), onTime(*d.ends))); err != nil {
			return err
		}
	}
	for !day(d.paid).After(d.now) && day(d.paid).Before(*d.ends) { // the next part is due
		if err := s.settleBooking(ctx, tx, &d); err != nil {
			return err
		}
		next := d.nextPaid()
		part := partCost(d, d.paid, next)
		if s.Pricing != nil && part > 0 {
			if _, err := tx.Exec(ctx, `SELECT 1 FROM accounts WHERE id=$1 FOR UPDATE`, d.consumer); err != nil {
				return err
			}
			var balance int64
			if err := tx.QueryRow(ctx, `SELECT COALESCE(sum(amount), 0)::bigint FROM ledger WHERE account_id=$1`, d.consumer).Scan(&balance); err != nil {
				return err
			}
			if balance < part {
				at := maxTime(day(d.paid), *d.starts)
				if err := s.endAt(ctx, tx, d, "unpaid", at, false); err != nil {
					return err
				}
				return s.closeJobs(ctx, tx, d)
			}
			if err := bookingEntry(ctx, tx, d.id, &d.consumer, "charge", -part); err != nil {
				return err
			}
		}
		d.paid = next
		if _, err := tx.Exec(ctx, `UPDATE bookings SET paid_days=$2 WHERE id=$1`, id, next); err != nil {
			return err
		}
	}
	if !d.ends.After(d.now) {
		if err := s.settleBooking(ctx, tx, &d); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE bookings SET state='ended', down_since=NULL WHERE id=$1`, id); err != nil {
			return err
		}
		if err := s.closeJobs(ctx, tx, d); err != nil {
			return err
		}
		g, err := spokenFor(ctx, tx, d)
		if err != nil {
			return err
		}
		title := fmt.Sprintf("The booking of %s is over", g.what())
		return errors.Join(tellSide(ctx, tx, g, "consumer", title, fmt.Sprintf("Your booking of %s is over. Volumes stay in your storage.", g.what())),
			tellSide(ctx, tx, g, "provider", title, fmt.Sprintf("%s yours again, for other jobs as you set it.", g.isAre())))
	}
	if d.warned < d.paid && day(d.paid).Before(*d.ends) && day(d.paid).Before(d.now.Add(bookingWarnFirst)) {
		if _, err := tx.Exec(ctx, `UPDATE bookings SET warned_days=$2 WHERE id=$1`, id, d.paid); err != nil {
			return err
		}
		if s.Pricing == nil {
			return nil
		}
		balance, reserved, err := funds(ctx, tx, &d.consumer)
		if err != nil || balance >= reserved {
			return err // the next part is among what is reserved
		}
		g, err := spokenFor(ctx, tx, d)
		if err != nil {
			return err
		}
		due := partCost(d, d.paid, d.nextPaid())
		if len(g.named) > 1 {
			if err := tx.QueryRow(ctx, `SELECT sum(booking_next(b))::bigint FROM bookings b WHERE group_id=$1 AND state='booked' AND ends_at=$2`, d.group, d.ends).Scan(&due); err != nil {
				return err
			}
		}
		return tellSide(ctx, tx, g, "consumer", "Add credit to keep "+g.what(),
			fmt.Sprintf("%s for %s is due on %s, and your credit may not cover it. Machines it does not cover end then.", money(due), g.what(), onTime(day(d.paid))))
	}
	return nil
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// partCost is what the days from one to another cost. Parts add up to the price.
func partCost(d deal, from, to int) int64 {
	return d.price*int64(to)/int64(d.days) - d.price*int64(from)/int64(d.days)
}

// closeJobs ends the jobs of a booking that is over, or hands them to the
// consumer's next booking of the machine if that follows at once.
func (s *Store) closeJobs(ctx context.Context, tx pgx.Tx, d deal) error {
	if _, err := tx.Exec(ctx, `UPDATE jobs j SET booking_id=x.id FROM bookings b JOIN bookings x
		ON x.node_id=b.node_id AND x.consumer=b.consumer AND x.state='booked' AND x.starts_at=b.ends_at AND x.id<>b.id
		WHERE b.id=$1 AND j.booking_id=b.id AND j.state IN ('pending','assigned','running')`, d.id); err != nil {
		return err
	}
	// Running ones are taken off by the scheduler. Jobs for any machine of a group
	// wait for the others, and end with the last one.
	_, err := tx.Exec(ctx, `UPDATE jobs SET state='cancelled' WHERE state='pending' AND NOT `+GroupGoesOn+`
		AND (booking_id=$1 OR (spread AND booking_id IN (SELECT id FROM bookings WHERE group_id=NULLIF($2::bigint, 0))))`, d.id, d.group)
	return err
}

// GroupGoesOn: this row of jobs may run on any machine of a group booking, and
// one of them is booked for longer still.
const GroupGoesOn = `(spread AND EXISTS (SELECT 1 FROM bookings b JOIN bookings x ON x.group_id=b.group_id
	WHERE b.id=booking_id AND x.state='booked' AND x.ends_at > now() + interval '2 minutes'))`

// settleBooking pays the provider for the part that is over, and pays the
// consumer back for time the machine was offline or no longer theirs.
func (s *Store) settleBooking(ctx context.Context, tx pgx.Tx, d *deal) error {
	if d.settled == d.paid {
		return nil
	}
	from, to := d.starts.Add(time.Duration(d.settled)*24*time.Hour), d.starts.Add(time.Duration(d.paid)*24*time.Hour)
	whole := to.Sub(from).Seconds()
	end := to
	if d.ends.Before(end) {
		end = *d.ends
	}
	if d.down != nil && d.down.Before(end) {
		d.downS += end.Sub(maxTime(*d.down, from)).Seconds()
		d.down = &end
	}
	used := min(max(end.Sub(from).Seconds()-d.downS, 0), whole)
	held := partCost(*d, d.settled, d.paid)
	earned := min(held, int64(math.Round(float64(held)*(used/whole))))
	if s.Pricing != nil {
		fee := earned * d.feePercent / 100
		var err error
		if back := held - earned; back > 0 {
			err = bookingEntry(ctx, tx, d.id, &d.consumer, "charge", back)
		}
		if earned > 0 {
			err = errors.Join(err, bookingEntry(ctx, tx, d.id, &d.provider, "earning", earned-fee), bookingEntry(ctx, tx, d.id, nil, "fee", fee))
		}
		if err != nil {
			return err
		}
	}
	d.settled, d.downS = d.paid, 0
	_, err := tx.Exec(ctx, `UPDATE bookings SET settled_days=$2, down_s=0, down_since=$3 WHERE id=$1`, d.id, d.settled, d.down)
	return err
}

func bookingEntry(ctx context.Context, tx pgx.Tx, booking int64, account *int64, kind string, amount int64) error {
	_, err := tx.Exec(ctx, `INSERT INTO ledger (account_id, booking_id, kind, amount) VALUES ($1,$2,$3,$4)`, account, booking, kind, amount)
	return err
}

// ParseStart reads the start of a booking; "" is as soon as it is accepted.
func ParseStart(v string) (*time.Time, error) {
	if v = strings.TrimSpace(v); v == "" {
		return nil, nil
	}
	if day, err := time.Parse(time.DateOnly, v); err == nil {
		return &day, nil
	}
	t, err := time.Parse(time.RFC3339, v)
	return &t, err
}

// bookedJob makes a job for a booked machine part of the consumer's booking.
// Nobody else's job, the owner's included, can choose the machine meanwhile.
func bookedJob(ctx context.Context, tx pgx.Tx, j *Job) error {
	was := j.Booking
	var consumer int64
	var ends float64
	err := tx.QueryRow(ctx, `SELECT id, consumer, extract(epoch FROM ends_at - now())::float8 FROM bookings
		WHERE node_id=$1 AND state='booked' AND starts_at <= now() AND ends_at > now() FOR SHARE`, j.Target).Scan(&j.Booking, &consumer, &ends)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		if j.Booking = 0; was != 0 {
			return ErrBookingOver // running it again would now cost money
		}
		return nil
	case err != nil:
		return err
	case j.AccountID == nil || *j.AccountID != consumer:
		return ErrBookedOut
	}
	// The job stops a little before the booking does, with time to save its files.
	left := int(ends) - int(TakeBackNotice.Seconds())
	if left < 60 {
		return ErrBookingShort
	}
	j.TimeoutS, j.Interruptible, j.Public = min(j.TimeoutS, left), false, false
	return nil
}

// LongJob says whether a job may run for more than a day, so that links given to
// its machine at the start could run out before it ends.
func (s *Store) LongJob(ctx context.Context, job int64) (long bool, err error) {
	err = s.DB.QueryRow(ctx, `SELECT timeout_s > $2 FROM jobs WHERE id=$1`, job, MaxTimeout).Scan(&long)
	return long, err
}
