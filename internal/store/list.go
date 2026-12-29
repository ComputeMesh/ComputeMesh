package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

type JobSummary struct {
	ID       int64     `json:"id"`
	Name     string    `json:"name"`
	Command  []string  `json:"command"`
	Image    string    `json:"image"`
	State    string    `json:"state"`
	Attempts int       `json:"attempts"`
	Created  time.Time `json:"created_at"`
	Seconds  float64   `json:"seconds"`
	Machine  string    `json:"machine"`           // where it last ran, or the chosen one
	Waiting  string    `json:"waiting,omitempty"` // why it is still pending
}

type NodeSummary struct {
	Node
	Shared   bool     `json:"shared"`  // takes other accounts' jobs
	Private  bool     `json:"private"` // the owner's choice
	AddedBy  string   `json:"added_by"`
	Operator bool     `json:"operator"` // the platform's own machine
	Partners []string `json:"partners"` // companies the owner shares with
	Online   bool     `json:"online"`
	Paused   bool     `json:"paused"`
	Price    int64    `json:"price"`    // per hour; 0 is not set
	Clusters bool     `json:"clusters"` // clusters can be rented on it
	Finished int      `json:"finished"` // jobs it reported back on
	Lost     int      `json:"lost"`     // jobs it disappeared during
	Blocked  string   `json:"blocked"`  // why the operator stopped it
	Country  string   `json:"country"`  // as the owner says
	Green    bool     `json:"green"`    // on renewable power, as the owner says
	PingMS   int      `json:"ping_ms"`  // round trip to this server; 0 unknown
	Probes   bool     `json:"probes"`   // measures latency to customers' places
	Cloud    string   `json:"cloud"`    // region as the cloud reports it, or ""
	Verified bool     `json:"verified"` // the operator checked the location
	// What the hardware could do; jobs do not use it yet.
	ConfidentialHW string `json:"confidential_hw"`
}

// JobFilter narrows and pages the job list.
type JobFilter struct {
	State  string // "" means all; "running" includes assigned
	Query  string // part of the job's number, name, command or machine
	Offset int
	Limit  int
}

// Jobs returns one page of jobs, newest first, with their total metered time,
// and how many jobs match the query in each state.
func (s *Store) Jobs(ctx context.Context, u User, f JobFilter) ([]JobSummary, map[string]int, error) {
	const matching = `WITH matching AS (
		SELECT j.*, COALESCE((SELECT n.owner || ' #' || n.id FROM nodes n WHERE n.id = COALESCE(
			(SELECT node_id FROM leases l WHERE l.job_id=j.id ORDER BY l.id DESC LIMIT 1), j.target_node)), '') AS machine
		FROM jobs j WHERE j.account_id IS NOT DISTINCT FROM $1::bigint),
		found AS (SELECT *, CASE state WHEN 'assigned' THEN 'running' ELSE state END AS grp FROM matching
			WHERE strpos(lower('#' || id || ' ' || name || ' ' || array_to_string(command, ' ') || ' ' || machine), lower($2)) > 0) `
	rows, err := s.DB.Query(ctx, matching+`SELECT grp, count(*) FROM found GROUP BY grp`, u.ID, f.Query)
	if err != nil {
		return nil, nil, err
	}
	counts := map[string]int{}
	var state string
	var n int
	if _, err := pgx.ForEachRow(rows, []any{&state, &n}, func() error { counts[state] = n; return nil }); err != nil {
		return nil, nil, err
	}
	rows, err = s.DB.Query(ctx, matching+`SELECT id, name, command, image, state, attempts, created_at,
		COALESCE((SELECT sum(seconds) FROM usage u WHERE u.job_id=found.id), 0), machine
		FROM found WHERE $3 = '' OR grp = $3 ORDER BY id DESC LIMIT $4 OFFSET $5`, u.ID, f.Query, f.State, f.Limit, f.Offset)
	if err != nil {
		return nil, nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (j JobSummary, err error) {
		err = r.Scan(&j.ID, &j.Name, &j.Command, &j.Image, &j.State, &j.Attempts, &j.Created, &j.Seconds, &j.Machine)
		return j, err
	})
	return list, counts, err
}

func (s *Store) Nodes(ctx context.Context, u User) ([]NodeSummary, error) {
	rows, err := s.DB.Query(ctx, `SELECT id, owner, arch, cpu, mem_mb, disk_mb, schedule, gpus, isolated, sandboxed, batch_only, private, ARRAY(SELECT company FROM partners p WHERE p.accepted AND p.owner = n.account_id ORDER BY company), account_id IS NULL, added_by, paused, price, clusters,
		COALESCE(last_heartbeat > now() - interval '30 seconds', false),
		(SELECT count(*) FROM usage u JOIN leases l ON l.id = u.lease_id WHERE l.node_id = n.id),
		(SELECT count(*) FROM leases l WHERE l.node_id = n.id AND l.outcome = 'lost'), n.blocked, country, green, ping_ms, probes, cloud, verified, confidential_hw FROM nodes n
		WHERE NOT removed AND ($1::bigint IS NULL OR account_id = $1) ORDER BY id`, u.ID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (n NodeSummary, err error) {
		err = r.Scan(&n.ID, &n.Owner, &n.Arch, &n.CPU, &n.MemMB, &n.DiskMB, &n.Schedule, &n.GPUs, &n.Isolated, &n.Sandboxed, &n.BatchOnly, &n.Private, &n.Partners, &n.Operator, &n.AddedBy, &n.Paused, &n.Price, &n.Clusters, &n.Online, &n.Finished, &n.Lost, &n.Blocked, &n.Country, &n.Green, &n.PingMS, &n.Probes, &n.Cloud, &n.Verified, &n.ConfidentialHW)
		return n, err
	})
}

// Offer is a shared machine. Only partners learn which company and machine it is.
type Offer struct {
	CPU       int    `json:"cpu"`
	MemMB     int    `json:"mem_mb"`
	DiskMB    int    `json:"disk_mb"`
	GPUs      int    `json:"gpus"`
	Arch      string `json:"arch"`
	Busy      bool   `json:"busy"`
	Partner   bool   `json:"partner"`           // shared with the caller by agreement
	Standard  bool   `json:"standard"`          // gVisor, not a VM
	ID        int64  `json:"id,omitempty"`      // partners only; lets them choose it
	Company   string `json:"company,omitempty"` // partners only
	Price     int64  `json:"price"`             // per hour; 0 is not set
	Clusters  bool   `json:"clusters"`          // partners only; clusters can be rented
	Finished  int    `json:"finished"`
	Lost      int    `json:"lost"`
	Country   string `json:"country"`
	Green     bool   `json:"green"`
	PingMS    int    `json:"ping_ms"` // its round trip to this server; 0 unknown
	Cloud     string `json:"cloud"`
	Verified  bool   `json:"verified"`
	BatchOnly bool   `json:"batch_only"` // a microVM: batch jobs only
	// What the agent found; jobs do not use it yet.
	ConfidentialHW string `json:"confidential_hw"`
}

// Offers lists online shareable machines that belong to someone else. With
// billing on, only those with a price.
func (s *Store) Offers(ctx context.Context, u User) ([]Offer, error) {
	rows, err := s.DB.Query(ctx, `SELECT cpu, mem_mb, disk_mb, gpus, arch,
		EXISTS (SELECT 1 FROM leases l WHERE l.node_id=n.id AND l.active),
		(n.account_id IS NULL OR EXISTS (SELECT 1 FROM partners p JOIN accounts c ON c.external_id = 'company:' || p.company WHERE p.accepted AND p.owner = n.account_id AND c.id = $1)),
		NOT isolated,
		CASE WHEN n.account_id IS NULL OR EXISTS (SELECT 1 FROM partners p JOIN accounts c ON c.external_id = 'company:' || p.company WHERE p.accepted AND p.owner = n.account_id AND c.id = $1) THEN n.id ELSE 0 END,
		CASE WHEN n.account_id IS NULL THEN 'ComputeMesh' WHEN EXISTS (SELECT 1 FROM partners p JOIN accounts c ON c.external_id = 'company:' || p.company WHERE p.accepted AND p.owner = n.account_id AND c.id = $1) THEN (SELECT name FROM accounts o WHERE o.id = n.account_id) ELSE '' END,
		price,
		clusters AND (n.account_id IS NULL OR EXISTS (SELECT 1 FROM partners p JOIN accounts c ON c.external_id = 'company:' || p.company WHERE p.accepted AND p.owner = n.account_id AND c.id = $1)),
		(SELECT count(*) FROM usage u JOIN leases l ON l.id = u.lease_id WHERE l.node_id = n.id),
		(SELECT count(*) FROM leases l WHERE l.node_id = n.id AND l.outcome = 'lost'),
		country, green, ping_ms, cloud, verified, batch_only, confidential_hw
		FROM nodes n WHERE NOT removed AND NOT EXISTS (SELECT 1 FROM accounts x WHERE x.id = n.account_id AND x.suspended) AND (isolated OR sandboxed) AND NOT private AND NOT paused AND blocked='' AND last_heartbeat > now() - interval '30 seconds'
		AND account_id IS DISTINCT FROM $1 AND (NOT $2 OR price > 0) ORDER BY cpu DESC, mem_mb DESC`, u.ID, s.Pricing != nil)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Offer])
}

// SetConfidentialHardware records what a machine's agent found. It names the
// hardware only: jobs do not run confidentially.
func (s *Store) SetConfidentialHardware(ctx context.Context, node int64, kind string) error {
	_, err := s.DB.Exec(ctx, `UPDATE nodes SET confidential_hw=$2 WHERE id=$1 AND confidential_hw<>$2`, node, kind)
	return err
}

// SetPlace records where a machine is and what powers it. Only its owner can.
func (s *Store) SetPlace(ctx context.Context, u User, node int64, country string, green, probes bool) error {
	tag, err := s.DB.Exec(ctx, `UPDATE nodes SET green=$4, probes=$5,
		-- what the cloud provider says is not the owner's to change
		country=CASE WHEN cloud='' THEN $3 ELSE country END,
		verified=verified AND (cloud<>'' OR country=$3) WHERE id=$1 AND NOT removed
		AND account_id IS NOT DISTINCT FROM $2::bigint`, node, u.ID, country, green, probes)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// SetCloud records where the cloud provider says a machine is.
func (s *Store) SetCloud(ctx context.Context, node int64, cloud, country string) error {
	_, err := s.DB.Exec(ctx, `UPDATE nodes SET cloud=$2, country=$3, verified=verified AND country=$3
		WHERE id=$1 AND (cloud<>$2 OR country<>$3)`, node, cloud, country)
	return err
}

// VerifyPlace is the operator's word that a machine is where it says.
func (s *Store) VerifyPlace(ctx context.Context, node int64, verified bool) error {
	return s.changed(ctx, `UPDATE nodes SET verified=$2 WHERE id=$1 AND NOT removed AND (country<>'' OR NOT $2)`, node, verified)
}

// SetPrivate changes who may use a machine. Only its owner or the operator can.
func (s *Store) SetPrivate(ctx context.Context, u User, node int64, private bool) error {
	tag, err := s.DB.Exec(ctx, `UPDATE nodes SET private=$3 WHERE id=$1 AND account_id IS NOT DISTINCT FROM $2::bigint`,
		node, u.ID, private)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// RemovePartner stops sharing with a company. It applies to all of the owner's
// machines. Partnerships start only when the owner accepts a request, so nobody
// else, the operator included, can give a company access to them.
func (s *Store) RemovePartner(ctx context.Context, u User, node int64, company string) error {
	if u.Company && !u.CompanyAdmin {
		return ErrNotFound
	}
	return s.changed(ctx, `DELETE FROM partners WHERE company=$2 AND owner=(SELECT account_id FROM nodes WHERE id=$1
		AND account_id = $3)`, node, company, u.ID)
}

// BlockNode stops a machine from taking jobs, for the reason given, or lets it
// back with an empty one. Jobs it was running go back to the queue.
func (s *Store) BlockNode(ctx context.Context, node int64, reason string) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE nodes SET blocked=$2 WHERE id=$1 AND NOT removed`, node, reason)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		if reason == "" {
			return nil
		}
		// It is not the job's fault, so this does not count as an attempt.
		_, err = tx.Exec(ctx, `WITH stopped AS (
			UPDATE leases SET active=false, ended_at=now(), outcome='released' WHERE node_id=$1 AND active RETURNING job_id)
			UPDATE jobs SET state='pending', attempts=attempts-1
			WHERE id IN (SELECT job_id FROM stopped) AND state IN ('assigned','running')`, node)
		return err
	})
}

// manages is true for the operator, a company's admin, or a person's own machine.
func manages(u User) bool { return u.Admin() || !u.Company || u.CompanyAdmin }

// RemoveNode cuts a machine off for good: its token stops working, and jobs it
// was running go back to the queue. History is kept.
func (s *Store) RemoveNode(ctx context.Context, u User, node int64) error {
	if !manages(u) {
		return ErrNotFound
	}
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE nodes SET removed=true WHERE id=$1 AND NOT removed
			AND ($2::bigint IS NULL OR account_id = $2)`, node, u.ID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		if _, err := tx.Exec(ctx, `WITH dead AS (
			UPDATE leases SET active=false, ended_at=now(), outcome='lost' WHERE node_id=$1 AND active RETURNING job_id)
			UPDATE jobs SET state = CASE WHEN attempts >= $2 THEN 'failed' ELSE 'pending' END
			WHERE id IN (SELECT job_id FROM dead) AND state IN ('assigned','running')`, node, MaxAttempts); err != nil {
			return err
		}
		// Jobs waiting for this machine may now run elsewhere.
		_, err = tx.Exec(ctx, `UPDATE jobs SET target_node=NULL WHERE target_node=$1 AND state='pending'`, node)
		return err
	})
}
