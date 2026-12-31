package store

import (
	"context"
	"encoding/json"
	"io"

	"github.com/jackc/pgx/v5"
)

// exported lists what an account takes with it, by section. Every query gets the
// account's id and name. Columns are named one by one, so that a new secret
// column never ends up in a file by itself.
var exported = []struct{ name, sql string }{
	{"account", `SELECT name, profile, profile_new, consumer, provider, low_credit, certificate, certificate_new, encode(COALESCE(logo_new, logo), 'base64') AS logo_png FROM accounts WHERE id=$1 AND $2::text IS NOT NULL`},
	{"offer", `SELECT about, listed, approved, terms, terms_version, restricted, allowed AS visible_to FROM listings WHERE account_id=$1 AND $2::text IS NOT NULL`},
	{"providers", `SELECT a.name AS company, p.accepted, p.agreement, p.requested_by, p.requested_at, p.accepted_at
		FROM partners p JOIN accounts a ON a.id=p.owner WHERE p.company=$2 AND p.owner<>$1 ORDER BY a.name`},
	{"consumers", `SELECT company, accepted, agreement, requested_at, accepted_by, accepted_at, paused
		FROM partners WHERE owner=$1 AND $2::text IS NOT NULL ORDER BY company`},
	{"invitations", `SELECT company, first_name, last_name, email, invited_by, expires_at FROM company_invites WHERE owner=$1 AND $2::text IS NOT NULL ORDER BY id`},
	{"machines", `SELECT id, owner AS name, added_by, removed, arch, cpu, mem_mb, disk_mb, gpus, gpu_model, gpu_mem_mb, isolated, sandboxed, spot_only, trials, public_ip,
		private, price, spot_price, bookable, book_auto, book_prices, book_many, book_off, pool AS group_name, schedule, country, green, verified, ssh_host, ssh_port, checked, checked_at, maint_from, maint_to, maint_note
		FROM nodes WHERE account_id=$1 AND $2::text IS NOT NULL ORDER BY id`},
	{"jobs", `SELECT id, name, image, command, state, attempts, created_at, cpu, mem_mb, disk_mb, gpus, gpu_mem_mb, timeout_s, arch,
		country, max_latency, allow_standard, interruptible, network, input_object, output_object, model_object, volume,
		(SELECT COALESCE(sum(seconds), 0) FROM usage u WHERE u.job_id=j.id) AS seconds
		FROM jobs j WHERE account_id=$1 AND $2::text IS NOT NULL ORDER BY id`},
	{"bookings", `SELECT b.id, b.group_id, b.node_id, CASE WHEN b.provider=$1 THEN 'provider' ELSE 'consumer' END AS side, a.name AS company, b.state, b.days, b.price,
		b.created_at, b.agreed_at, b.starts_at, b.ends_at, b.ended_by, b.broken,
		(SELECT jsonb_agg(jsonb_build_object('side', o.side, 'price', o.price, 'days', o.days, 'starts_at', o.starts_at, 'message', o.message, 'created_at', o.created_at) ORDER BY o.id)
			FROM booking_offers o WHERE o.booking_id=b.id AND (b.consumer=$1 OR NOT o.refused)) AS offers
		FROM bookings b JOIN accounts a ON a.id = CASE WHEN b.provider=$1 THEN b.consumer ELSE b.provider END
		WHERE (b.provider=$1 OR b.consumer=$1) AND $2::text IS NOT NULL AND EXISTS (SELECT 1 FROM booking_offers o WHERE o.booking_id=b.id AND (b.consumer=$1 OR NOT o.refused)) ORDER BY b.id`},
	{"billing", `SELECT id, job_id, booking_id, kind, amount, created_at FROM ledger WHERE account_id=$1 AND $2::text IS NOT NULL ORDER BY id`},
	{"storage", `SELECT endpoint, region, bucket FROM storage WHERE account_id=$1 AND $2::text IS NOT NULL`},
	{"repositories", `SELECT provider, url, repo, cpu, mem_mb, arch, builds FROM ci_connections WHERE account_id=$1 AND $2::text IS NOT NULL ORDER BY id`},
	{"access_keys", `SELECT name, role, created_by, created_at, used_at, expires_at FROM access_keys WHERE account_id=$1 AND $2::text IS NOT NULL ORDER BY id`},
	{"places", `SELECT name, host FROM latency_targets WHERE account_id=$1 AND $2::text IS NOT NULL ORDER BY id`},
	{"watches", `SELECT gpu_model, gpu_mem_mb, gpus, cpu, mem_mb, max_price, created_at FROM watches WHERE account_id=$1 AND $2::text IS NOT NULL ORDER BY id`},
	{"notifications", `SELECT kind, text, created_at, read_at FROM notices WHERE account_id=$1 AND $2::text IS NOT NULL ORDER BY id`},
	{"email_subscriptions", `SELECT username, email, kinds, muted FROM email_subs WHERE account_id=$1 AND $2::text IS NOT NULL ORDER BY username`},
	{"activity", `SELECT at, actor, action FROM audit WHERE account_id=$1 AND $2::text IS NOT NULL ORDER BY id`},
}

// Export writes everything ComputeMesh holds about one account as members of a
// JSON object, all from the same moment. It writes row by row, so a long history
// does not have to fit in memory.
func (s *Store) Export(ctx context.Context, account int64, name string, w io.Writer) error {
	return pgx.BeginTxFunc(ctx, s.DB, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		for _, part := range exported {
			if _, err := io.WriteString(w, ",\n\""+part.name+"\": ["); err != nil {
				return err
			}
			rows, err := tx.Query(ctx, `SELECT to_jsonb(t) FROM (`+part.sql+`) t`, account, name)
			if err != nil {
				return err
			}
			var row json.RawMessage
			before := "\n"
			_, err = pgx.ForEachRow(rows, []any{&row}, func() error {
				_, err := w.Write(append([]byte(before), row...))
				before = ",\n"
				return err
			})
			if err != nil {
				return err
			}
			if _, err := io.WriteString(w, "]"); err != nil {
				return err
			}
		}
		return nil
	})
}
