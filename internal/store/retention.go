package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// Forget deletes what is older than this many days: the details and logs of
// finished jobs, the activity log, and notices. Sizes, machines, times and
// charges stay, because billing records must be kept. It returns the stored
// files that no job needs any more, for the caller to delete.
func (s *Store) Forget(ctx context.Context, days int) (files []string, err error) {
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `WITH old AS (
			UPDATE jobs j SET forgotten=true, name='', command='{}', env='{}', logs='', input_url='', output_url='',
				input_object='', output_object='', model_object='', volume='', ssh_key='', ssh_host='', allow_ips='{}', output_key=''
			FROM (SELECT id, output_key FROM jobs) o
			WHERE o.id=j.id AND NOT j.forgotten AND j.state IN ('succeeded','failed','cancelled')
			  AND j.created_at < now() - $1 * interval '1 day'
			  AND NOT EXISTS (SELECT 1 FROM leases l WHERE l.job_id=j.id AND (l.active OR l.ended_at > now() - $1 * interval '1 day'))
			RETURNING j.id, j.input_key, o.output_key)
			SELECT output_key FROM old WHERE output_key <> ''
			UNION SELECT input_key FROM old WHERE input_key <> '' AND NOT EXISTS (SELECT 1 FROM jobs k
				WHERE k.input_key=old.input_key AND NOT k.forgotten AND k.id NOT IN (SELECT id FROM old))`, days)
		if err != nil {
			return err
		}
		if files, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			return err
		}
		_, err1 := tx.Exec(ctx, `DELETE FROM audit WHERE at < now() - $1 * interval '1 day'`, days)
		_, err2 := tx.Exec(ctx, `DELETE FROM notices WHERE created_at < now() - $1 * interval '1 day'`, days)
		// Requests that came to nothing go; agreed bookings are billing records, but
		// not what was written about them.
		_, err3 := tx.Exec(ctx, `DELETE FROM bookings WHERE state NOT IN ('open','booked') AND agreed_at IS NULL AND created_at < now() - $1 * interval '1 day'`, days)
		_, err4 := tx.Exec(ctx, `UPDATE booking_offers o SET message='', actor='' FROM bookings b WHERE b.id=o.booking_id
			AND b.state IN ('ended','cancelled') AND b.ends_at < now() - $1 * interval '1 day' AND (o.message <> '' OR o.actor <> '')`, days)
		return errors.Join(err1, err2, err3, err4)
	})
	return files, err
}
