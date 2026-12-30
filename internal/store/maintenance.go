package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// Maintenance is a time a machine's owner needs it for work on it.
type Maintenance struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
	Note string    `json:"note"`
}

const (
	MaintenanceNotice = 24 * time.Hour      // partners know at least this long before
	MaintenanceAhead  = 90 * 24 * time.Hour // how far ahead it can be planned
	MaintenanceMost   = 72 * time.Hour
)

const (
	// planned is the maintenance of a machine (n) that is not over, or NULL.
	planned = `CASE WHEN n.maint_to > now() THEN jsonb_build_object('from', n.maint_from, 'to', n.maint_to, 'note', n.maint_note) END`
	// InMaintenance: work on the machine (n) is going on now.
	InMaintenance = `COALESCE(n.maint_from <= now() AND n.maint_to > now(), false)`
)

// SetMaintenance plans work on a machine, or cancels it with nil, and tells the
// companies that share it.
func (s *Store) SetMaintenance(ctx context.Context, u User, node int64, m *Maintenance) error {
	if !manages(u) {
		return ErrNotFound
	}
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var had bool
		var from *time.Time
		err := tx.QueryRow(ctx, `SELECT COALESCE(maint_to > now(), false), maint_from FROM nodes WHERE id=$1 AND NOT removed
			AND account_id IS NOT DISTINCT FROM $2::bigint FOR UPDATE`, node, u.ID).Scan(&had, &from)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && m == nil && !had) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		title, text := "", ""
		const clock = "2 January 2006 15:04"
		if m == nil {
			title, text = "Maintenance cancelled", "The maintenance planned for "+from.UTC().Format(clock)+" UTC is cancelled. The machine stays available."
			_, err = tx.Exec(ctx, `UPDATE nodes SET maint_from=NULL, maint_to=NULL, maint_note='' WHERE id=$1`, node)
		} else {
			title = "Maintenance planned"
			if had {
				title = "Maintenance changed"
			}
			text = "Its owner works on it from " + m.From.UTC().Format(clock) + " to " + m.To.UTC().Format(clock) + " UTC. Jobs that still run stop when it starts, and new ones wait or use another machine."
			if m.Note != "" {
				text += " The owner says: " + m.Note
			}
			_, err = tx.Exec(ctx, `UPDATE nodes SET maint_from=$2, maint_to=$3, maint_note=$4 WHERE id=$1`, node, m.From, m.To, m.Note)
		}
		if err != nil {
			return err
		}
		// Those who may use the machine, and whoever booked it.
		_, err = tx.Exec(ctx, `INSERT INTO notices (account_id, node_id, kind, title, text, mailed)
			SELECT c.id, n.id, 'maintenance', $2 || ': machine #' || n.id, 'Machine #' || n.id || ' of ' || COALESCE(o.name, 'ComputeMesh') || ': ' || $3, false
			FROM nodes n LEFT JOIN accounts o ON o.id=n.account_id JOIN accounts c ON c.id IS DISTINCT FROM n.account_id
			WHERE n.id=$1 AND ((NOT n.private AND EXISTS (SELECT 1 FROM partners p WHERE p.accepted AND p.owner=n.account_id AND c.external_id='company:' || p.company))
				OR EXISTS (SELECT 1 FROM bookings b WHERE b.node_id=n.id AND b.consumer=c.id AND b.state='booked' AND b.ends_at > now()))`, node, title, text)
		return err
	})
}
