package store

import (
	"context"
	"errors"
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
	// EndsAt is when its machine is taken away from it; nil if it is not.
	EndsAt *time.Time `json:"ends_at,omitempty"`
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
	Price    int64    `json:"price"`     // per hour; 0 is not set
	Clusters bool     `json:"clusters"`  // clusters can be rented on it
	Finished int      `json:"finished"`  // jobs it reported back on
	Lost     int      `json:"lost"`      // jobs it disappeared during
	Blocked  string   `json:"blocked"`   // why the operator stopped it
	JoinCode string   `json:"join_code"` // not approved yet: its screen shows the same
	JoinFrom string   `json:"join_from"` // the address it came from then
	Country  string   `json:"country"`   // as the owner says
	PingMS   int      `json:"ping_ms"`   // round trip to this server; 0 unknown
	Probes   bool     `json:"probes"`    // measures latency to customers' places
	Cloud    string   `json:"cloud"`     // region as the cloud reports it, or ""
	Verified bool     `json:"verified"`  // the operator checked the location
	// What the hardware could do; jobs do not use it yet.
	ConfidentialHW string     `json:"confidential_hw"`
	SpotPrice      int64      `json:"spot_price"` // per hour for interruptible jobs; 0: same as price
	ReclaimAt      *time.Time `json:"reclaim_at"` // the owner takes it back then
	RemoveAt       *time.Time `json:"remove_at"`  // it leaves for good then
	SpotOnly       bool       `json:"spot_only"`  // others' interruptible jobs only
	GPUModel       string     `json:"gpu_model"`
	GPUMemMB       int        `json:"gpu_mem_mb"` // of one card
	PartnerPods    bool       `json:"partner_pods"`
	Pods           bool       `json:"pods"`     // its agent can serve one
	SSHHost        string     `json:"ssh_host"` // "": SSH not offered
	SSHPort        int        `json:"ssh_port"`
	Web            bool       `json:"web"` // its agent can serve web apps
	// What a machine of the same name cost before, offered when it is added again.
	LastPrice int64 `json:"last_price"`
	LastSpot  int64 `json:"last_spot_price"`
	// How the internet sees it. Reach is about the last check its owner asked for.
	PublicIP     string       `json:"public_ip"`     // "": none found
	PublicDirect bool         `json:"public_direct"` // its own, not a router's
	HostSSH      bool         `json:"host_ssh"`      // an SSH server runs on it
	ReachAsked   bool         `json:"reach_asked"`   // a check is under way
	ReachPort    int          `json:"reach_port"`
	Reach        string       `json:"reach"` // open, closed, busy, private; "" is not checked
	ReachSSH     bool         `json:"reach_ssh"`
	ReachOpen    []int        `json:"reach_open"` // well-known services that answered from outside
	ReachAt      *time.Time   `json:"reach_at"`
	ReachReport  *NetReport   `json:"reach_report"`  // nil: not checked, or by an older agent
	RequireAllow bool         `json:"require_allow"` // SSH and web jobs must say who may connect
	Firewall     bool         `json:"firewall"`      // its agent can enforce that
	Run          *Run         `json:"run"`           // the job on it now, if any
	EarnedDay    int64        `json:"earned_day"`    // in the last 24 hours
	Bookable     bool         `json:"bookable"`      // the owner takes bookings
	BookAuto     bool         `json:"book_auto"`     // offers are answered at once, by the lowest price
	BookPrices   []BookPrice  `json:"book_prices"`
	GroupFrom    int          `json:"group_from"` // so many booked together cost
	GroupOff     int          `json:"group_off"`  // so many percent less
	Booked       []Period     `json:"booked"`     // from now on
	BookedBy     string       `json:"booked_by"`  // who has it now; "" if nobody
	Check        *Check       `json:"check"`      // the last one; nil: none yet
	CheckedAt    *time.Time   `json:"checked_at"`
	CheckAsked   bool         `json:"check_asked"` // the owner waits for a new one
	Maintenance  *Maintenance `json:"maintenance"` // planned or going on
	Trials       bool         `json:"trials"`      // partners may test it for free
	Group        string       `json:"group"`       // of machines in one private network; "": none
	LinkAsked    *time.Time   `json:"link_asked"`  // when that was last checked
	Links        []Link       `json:"links"`       // what it found about the others then
	Connected    *Connected   `json:"connected"`   // nil unless all reach each other
	NodeType     string       `json:"node_type"`   // its owner's tags, separated by commas
	Up           *Up          `json:"up"`          // how much of the time it was online
}

// Run is what a machine's owner may know about the job on it: who and how big,
// never its name, command or files.
type Run struct {
	Own     bool      `json:"own"`     // of the machine's own company
	Company string    `json:"company"` // a partner; "" is somebody else
	Spot    bool      `json:"spot"`
	Trial   bool      `json:"trial"` // a free test, which earns nothing
	Started time.Time `json:"started_at"`
	EndsBy  time.Time `json:"ends_by"` // its time limit
	CPU     int       `json:"cpu"`
	MemMB   int       `json:"mem_mb"`
	GPUs    int       `json:"gpus"`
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
			(SELECT node_id FROM leases l WHERE l.job_id=j.id ORDER BY l.id DESC LIMIT 1), j.target_node)), '') AS machine,
		(SELECT ` + EndsAt + ` FROM leases l JOIN nodes n ON n.id = l.node_id WHERE l.job_id = j.id AND l.active) AS ends_at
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
		COALESCE((SELECT sum(seconds) FROM usage u WHERE u.job_id=found.id), 0), machine, ends_at
		FROM found WHERE $3 = '' OR grp = $3 ORDER BY id DESC LIMIT $4 OFFSET $5`, u.ID, f.Query, f.State, f.Limit, f.Offset)
	if err != nil {
		return nil, nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (j JobSummary, err error) {
		err = r.Scan(&j.ID, &j.Name, &j.Command, &j.Image, &j.State, &j.Attempts, &j.Created, &j.Seconds, &j.Machine, &j.EndsAt)
		return j, err
	})
	return list, counts, err
}

func (s *Store) Nodes(ctx context.Context, u User) ([]NodeSummary, error) {
	rows, err := s.DB.Query(ctx, `SELECT id, owner, arch, cpu, mem_mb, disk_mb, schedule, gpus, isolated, sandboxed, batch_only, private, ARRAY(SELECT company FROM partners p WHERE p.accepted AND p.owner = n.account_id ORDER BY company), account_id IS NULL, added_by, paused, price, clusters,
		COALESCE(last_heartbeat > now() - interval '30 seconds', false),
		(SELECT count(*) FROM usage u JOIN leases l ON l.id = u.lease_id WHERE l.node_id = n.id),
		(SELECT count(*) FROM leases l WHERE l.node_id = n.id AND l.outcome = 'lost'), n.blocked, n.join_code, n.join_from, country, green, ping_ms, probes, cloud, verified, confidential_hw, spot_price, reclaim_at, gpu_model, gpu_mem_mb, partner_pods, pods, ssh_host, ssh_port, web, confidential,
		COALESCE((SELECT o.price FROM nodes o WHERE o.account_id = n.account_id AND o.owner = n.owner AND o.id <> n.id AND o.price > 0 ORDER BY o.id DESC LIMIT 1), 0),
		COALESCE((SELECT o.spot_price FROM nodes o WHERE o.account_id = n.account_id AND o.owner = n.owner AND o.id <> n.id AND o.price > 0 ORDER BY o.id DESC LIMIT 1), 0),
		remove_at, spot_only, public_ip, public_direct, host_ssh, reach_ask > 0 AND reach_asked > now() - interval '1 minute', reach_port, reach_result, reach_ssh, reach_open, reach_at, reach_report, require_allow, firewall,
		(SELECT json_build_object('own', j.account_id IS NOT DISTINCT FROM n.account_id,
			-- the operator sees every machine, but not who uses other companies' machines
			'company', CASE WHEN n.account_id IS NOT DISTINCT FROM $1::bigint AND (n.account_id IS NULL OR EXISTS (SELECT 1 FROM partners p
				WHERE p.accepted AND p.owner = n.account_id AND c.external_id = 'company:' || p.company)) THEN COALESCE(c.name, '') ELSE '' END,
			'spot', j.interruptible, 'trial', j.trial_node IS NOT NULL, 'started_at', l.started_at, 'ends_by', l.started_at + j.timeout_s * interval '1 second',
			'cpu', j.cpu, 'mem_mb', j.mem_mb, 'gpus', j.gpus)
			FROM leases l JOIN jobs j ON j.id = l.job_id LEFT JOIN accounts c ON c.id = j.account_id WHERE l.node_id = n.id AND l.active LIMIT 1),
		COALESCE((SELECT sum(e.amount) FROM leases l JOIN ledger e ON e.lease_id = l.id AND e.kind = 'earning'
			WHERE l.node_id = n.id AND e.account_id = n.account_id AND e.created_at > now() - interval '1 day'), 0)::bigint
		+ COALESCE((SELECT sum(e.amount) FROM bookings b JOIN ledger e ON e.booking_id = b.id AND e.kind = 'earning'
			WHERE b.node_id = n.id AND e.created_at > now() - interval '1 day'), 0)::bigint,
		bookable, book_auto, CASE WHEN account_id=$1 THEN book_prices ELSE `+shownPrices+` END, book_many, book_off, `+BookedPeriods+`,
		COALESCE((SELECT CASE WHEN n.account_id=$1 THEN c.name ELSE 'another company' END FROM bookings b JOIN accounts c ON c.id=b.consumer
			WHERE b.node_id=n.id AND b.state='booked' AND b.starts_at <= now() AND b.ends_at > now() LIMIT 1), ''),
		checked, checked_at, check_asked, `+planned+`, trials, pool, link_asked, COALESCE(links, '[]'), `+connected+`, node_type, up
		FROM nodes n
		WHERE NOT removed AND (remove_at IS NULL OR remove_at > now()) AND ($1::bigint IS NULL OR account_id = $1) ORDER BY id`, u.ID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (n NodeSummary, err error) {
		err = r.Scan(&n.ID, &n.Owner, &n.Arch, &n.CPU, &n.MemMB, &n.DiskMB, &n.Schedule, &n.GPUs, &n.Isolated, &n.Sandboxed, &n.BatchOnly, &n.Private, &n.Partners, &n.Operator, &n.AddedBy, &n.Paused, &n.Price, &n.Clusters, &n.Online, &n.Finished, &n.Lost, &n.Blocked, &n.JoinCode, &n.JoinFrom, &n.Country, &n.Green, &n.PingMS, &n.Probes, &n.Cloud, &n.Verified, &n.ConfidentialHW, &n.SpotPrice, &n.ReclaimAt, &n.GPUModel, &n.GPUMemMB, &n.PartnerPods, &n.Pods, &n.SSHHost, &n.SSHPort, &n.Web, &n.Confidential, &n.LastPrice, &n.LastSpot,
			&n.RemoveAt, &n.SpotOnly, &n.PublicIP, &n.PublicDirect, &n.HostSSH, &n.ReachAsked, &n.ReachPort, &n.Reach, &n.ReachSSH, &n.ReachOpen, &n.ReachAt, &n.ReachReport, &n.RequireAllow, &n.Firewall, &n.Run, &n.EarnedDay, &n.Bookable, &n.BookAuto, &n.BookPrices, &n.GroupFrom, &n.GroupOff, &n.Booked, &n.BookedBy, &n.Check, &n.CheckedAt, &n.CheckAsked, &n.Maintenance, &n.Trials, &n.Group, &n.LinkAsked, &n.Links, &n.Connected, &n.NodeType, &n.Up)
		return n, err
	})
}

// shownPrices is a machine's price list as partners see it.
const shownPrices = `COALESCE((SELECT jsonb_agg(p - 'least' ORDER BY (p->>'days')::int) FROM jsonb_array_elements(n.book_prices) p WHERE (p->>'start')::bigint > 0), '[]')`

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
	BatchOnly bool   `json:"batch_only"` // a microVM or a Kubernetes cluster: batch jobs only
	// What the agent found. Confidential says whether jobs use it.
	ConfidentialHW string `json:"confidential_hw"`
	SpotPrice      int64  `json:"spot_price"` // for interruptible jobs; 0: same as price
	GPUModel       string `json:"gpu_model"`
	GPUMemMB       int    `json:"gpu_mem_mb"`
	SSH            bool   `json:"ssh"`          // the caller could open a shell in a pod here
	Confidential   bool   `json:"confidential"` // runs sealed jobs only
	Web            bool   `json:"web"`          // the caller could open a web app here
	SpotOnly       bool   `json:"spot_only"`    // interruptible jobs only
	// EndsAt is when its owner takes it back or removes it. It takes no new jobs.
	EndsAt *time.Time `json:"ends_at"`
	// RequireAllow: SSH and web jobs must say which addresses may connect.
	RequireAllow bool        `json:"require_allow"`
	Firewall     bool        `json:"firewall"`    // it can enforce that
	Bookable     bool        `json:"bookable"`    // partners only
	BookAuto     bool        `json:"book_auto"`   // an offer is answered at once
	BookPrices   []BookPrice `json:"book_prices"` // without the lowest ones
	GroupFrom    int         `json:"group_from"`
	GroupOff     int         `json:"group_off"`
	Booked       []Period    `json:"booked"`     // partners only: when it is taken, not by whom
	Mine         int64       `json:"booking_id"` // the caller's own booking of it now; 0: none
	// Check is what the machine's agent measured on it, without what went wrong.
	Check       *Check       `json:"check"`
	CheckedAt   *time.Time   `json:"checked_at"`
	Maintenance *Maintenance `json:"maintenance"` // the note for partners only
	Trials      bool         `json:"trials"`      // partners only: the caller may test it for free
	Connected   *Connected   `json:"connected"`   // partners only: to others over a private network
	NodeType    string       `json:"node_type"`   // partners only
	// Owner is the company, as the marketplace shows it; 0 if it is not listed there.
	Owner int64 `json:"owner"`
	Up    *Up   `json:"up"` // how much of the time it was online
}

// partnered says whether a machine's owner (n) shares with the company $1.
const partnered = `EXISTS (SELECT 1 FROM partners p JOIN accounts c ON c.external_id = 'company:' || p.company WHERE p.accepted AND p.owner = n.account_id AND c.id = $1)`

// Offers lists online shareable machines that belong to someone else. With
// billing on, only those with a price. One its owner takes back stays until the
// notice is over, and longer while it still runs a job of the caller's.
func (s *Store) Offers(ctx context.Context, u User) ([]Offer, error) {
	rows, err := s.DB.Query(ctx, `SELECT cpu, mem_mb, disk_mb, gpus, arch,
		EXISTS (SELECT 1 FROM leases l WHERE l.node_id=n.id AND l.active),
		(n.account_id IS NULL OR w.partner),
		NOT isolated,
		CASE WHEN n.account_id IS NULL OR w.partner THEN n.id ELSE 0 END,
		CASE WHEN n.account_id IS NULL THEN 'ComputeMesh' WHEN w.partner THEN (SELECT name FROM accounts o WHERE o.id = n.account_id) ELSE '' END,
		price_for(n.id, $1, false),
		clusters AND NOT spot_only AND (n.account_id IS NULL OR w.partner),
		(SELECT count(*) FROM usage u JOIN leases l ON l.id = u.lease_id WHERE l.node_id = n.id),
		(SELECT count(*) FROM leases l WHERE l.node_id = n.id AND l.outcome = 'lost'),
		country, green, ping_ms, cloud, verified, batch_only, confidential_hw, CASE WHEN spot_price > 0 THEN price_for(n.id, $1, true) ELSE 0 END, gpu_model, gpu_mem_mb,
		pods AND ssh_host <> '' AND partner_pods, confidential, web AND ssh_host <> '' AND partner_pods, spot_only, LEAST(reclaim_at, remove_at), require_allow, firewall,
		bookable AND schedule='' AND w.partner, book_auto AND w.partner, CASE WHEN w.partner THEN `+shownPrices+` ELSE '[]' END, CASE WHEN w.partner THEN book_many ELSE 0 END, CASE WHEN w.partner THEN book_off ELSE 0 END, CASE WHEN w.partner THEN `+BookedPeriods+` ELSE '[]' END,
		COALESCE((SELECT b.id FROM bookings b WHERE b.node_id=n.id AND b.consumer=$1 AND b.state='booked' AND b.starts_at <= now() AND b.ends_at > now() LIMIT 1), 0),
		checked - 'error', checked_at, CASE WHEN w.partner THEN `+planned+` ELSE `+planned+` - 'note' END,
		trials AND NOT confidential AND $1::bigint IS NOT NULL AND (n.account_id IS NULL OR w.partner), CASE WHEN w.partner THEN `+connected+` END,
		CASE WHEN n.account_id IS NULL OR w.partner THEN node_type ELSE '' END,
		CASE WHEN w.partner OR n.account_id = ANY(ARRAY(SELECT v.account_id FROM listings v WHERE v.listed AND v.approved)) THEN n.account_id ELSE 0 END, n.up
		FROM nodes n CROSS JOIN LATERAL (SELECT `+partnered+` AS partner OFFSET 0) w -- once for each machine
		WHERE NOT removed AND (remove_at IS NULL OR remove_at > now())
		AND (reclaim_at IS NULL OR reclaim_at > now() OR EXISTS (SELECT 1 FROM leases l JOIN jobs j ON j.id=l.job_id WHERE l.node_id=n.id AND l.active AND j.account_id=$1)) AND NOT EXISTS (SELECT 1 FROM accounts x WHERE x.id = n.account_id AND x.suspended) AND (isolated OR sandboxed) AND (NOT private OR EXISTS (SELECT 1 FROM bookings b WHERE b.node_id=n.id AND b.consumer=$1 AND b.state='booked' AND b.starts_at <= now() AND b.ends_at > now())) AND NOT paused AND blocked='' AND last_heartbeat > now() - interval '30 seconds'
		AND account_id IS DISTINCT FROM $1 AND (NOT $2 OR price > 0)
		-- paused or hidden owners are looked up once, not for each of their machines
		AND ((n.account_id = ANY(ARRAY(SELECT p.owner FROM partners p WHERE p.paused AND paused_for(p.owner, $1)))) IS NOT TRUE OR EXISTS (SELECT 1 FROM bookings b WHERE b.node_id=n.id AND b.consumer=$1 AND b.state='booked' AND b.starts_at <= now() AND b.ends_at > now()))
		AND ((n.account_id = ANY(ARRAY(SELECT v.account_id FROM listings v WHERE v.restricted AND hidden_from(v.account_id, $1)))) IS NOT TRUE OR EXISTS (SELECT 1 FROM bookings b WHERE b.node_id=n.id AND b.consumer=$1 AND b.state='booked' AND b.ends_at > now())) ORDER BY cpu DESC, mem_mb DESC`, u.ID, s.Pricing != nil)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Offer])
	for _, o := range list {
		if o.Connected != nil {
			o.Connected.Size = 0 // would count machines that are not shared
		}
	}
	return list, err
}

// SetConfidentialHardware records what a machine's agent found. It names the
// hardware only: jobs do not run confidentially.
func (s *Store) SetConfidentialHardware(ctx context.Context, node int64, kind string) error {
	_, err := s.DB.Exec(ctx, `UPDATE nodes SET confidential_hw=$2 WHERE id=$1 AND confidential_hw<>$2`, node, kind)
	return err
}

// SetGPU records the cards a machine's agent found.
func (s *Store) SetGPU(ctx context.Context, node int64, model string, memMB int) error {
	_, err := s.DB.Exec(ctx, `UPDATE nodes SET gpu_model=$2, gpu_mem_mb=$3 WHERE id=$1 AND (gpu_model<>$2 OR gpu_mem_mb<>$3)`, node, model, memMB)
	return err
}

// SetVolumes records whether a machine's agent can mount volumes.
func (s *Store) SetVolumes(ctx context.Context, node int64, can bool) error {
	_, err := s.DB.Exec(ctx, `UPDATE nodes SET volumes=$2 WHERE id=$1 AND volumes<>$2`, node, can)
	return err
}

// SetPods records whether a machine's agent can serve pods, and web apps in them.
func (s *Store) SetPods(ctx context.Context, node int64, can, web bool) error {
	_, err := s.DB.Exec(ctx, `UPDATE nodes SET pods=$2, web=$3 WHERE id=$1 AND (pods<>$2 OR web<>$3)`, node, can, web)
	return err
}

// SetSSH records where the owner says a pod on a machine is reached, and
// whether partners may open shells in their jobs there.
func (s *Store) SetSSH(ctx context.Context, u User, node int64, host string, port int, partners bool, requireAllow *bool) error {
	if !manages(u) {
		return ErrNotFound
	}
	return s.changed(ctx, `UPDATE nodes SET ssh_host=$3, ssh_port=$4, partner_pods=$5, require_allow=COALESCE($6, require_allow) WHERE id=$1 AND NOT removed
		AND account_id IS NOT DISTINCT FROM $2::bigint`, node, u.ID, host, port, partners, requireAllow)
}

// SSHPort is where a machine is to listen for a pod; 0 if it offers no SSH.
func (s *Store) SSHPort(ctx context.Context, node int64) (port int, err error) {
	err = s.DB.QueryRow(ctx, `SELECT ssh_port FROM nodes WHERE id=$1`, node).Scan(&port)
	return port, err
}

// SetPlace records where a machine is and what powers it. Only its owner can.
func (s *Store) SetPlace(ctx context.Context, u User, node int64, country string, green, probes bool, nodeType *string) error {
	if !manages(u) {
		return ErrNotFound
	}
	tag, err := s.DB.Exec(ctx, `UPDATE nodes SET green=$4, probes=$5, node_type=COALESCE($6, node_type),
		-- what the cloud provider says is not the owner's to change
		country=CASE WHEN cloud='' THEN $3 ELSE country END,
		verified=verified AND (cloud<>'' OR country=$3) WHERE id=$1 AND NOT removed
		AND account_id IS NOT DISTINCT FROM $2::bigint`, node, u.ID, country, green, probes, nodeType)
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
	if !manages(u) {
		return ErrNotFound
	}
	if !private && u.ID != nil {
		var unpriced, failed, shared bool
		err := s.DB.QueryRow(ctx, `SELECT price = 0, COALESCE(NOT (checked->>'ok')::boolean, false), NOT private FROM nodes WHERE id=$1 AND account_id=$2`, node, u.ID).Scan(&unpriced, &failed, &shared)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if unpriced && s.Pricing != nil {
			return ErrSetPrice
		}
		if failed && !shared {
			return ErrCheckFailed
		}
	}
	tag, err := s.DB.Exec(ctx, `UPDATE nodes SET private=$3 WHERE id=$1 AND account_id IS NOT DISTINCT FROM $2::bigint`,
		node, u.ID, private)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// ErrSetPrice stops a machine being shared before it has a price.
var ErrSetPrice = errors.New("set a price before sharing this machine")

// ErrCheckFailed stops a machine being shared while jobs do not work on it.
var ErrCheckFailed = errors.New("this machine did not pass its last check: fix the problem and check it again, then share it")

// RemovePartner stops sharing with a company. It applies to all of the owner's
// machines. Partnerships start only when the owner accepts a request, so nobody
// else, the operator included, can give a company access to them.
func (s *Store) RemovePartner(ctx context.Context, u User, node int64, company string) error {
	if u.Company && !u.CompanyAdmin {
		return ErrNotFound
	}
	var owner int64
	err := s.DB.QueryRow(ctx, `SELECT account_id FROM nodes WHERE id=$1 AND account_id=$2`, node, u.ID).Scan(&owner)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	return s.EndPartner(ctx, owner, company, false)
}

// BlockNode stops a machine from taking jobs, for the reason given, or lets it
// back with an empty one. Jobs it was running go back to the queue.
func (s *Store) BlockNode(ctx context.Context, node int64, reason string) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE nodes SET blocked=CASE WHEN $2='' AND join_code<>'' THEN $3 ELSE $2 END WHERE id=$1 AND NOT removed`, node, reason, notApproved)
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

// EndsAt is when a job (j) loses the machine (n) it runs on, or NULL. Removing a
// machine stops every job; taking it back, only other companies' interruptible ones.
// A job of a booking ends with it, and any other gives way when a booking starts;
// both are known two minutes before. So is maintenance, which stops every job.
// The owner can also stop one company's runs (l).
const EndsAt = `LEAST(n.remove_at, l.stop_at, CASE WHEN n.maint_to > now() AND n.maint_from <= now() + interval '2 minutes' THEN n.maint_from END, CASE WHEN j.interruptible AND j.account_id IS DISTINCT FROM n.account_id THEN n.reclaim_at END,
	CASE WHEN j.booking_id IS NOT NULL THEN (SELECT b.ends_at FROM bookings b WHERE b.id=j.booking_id AND b.ends_at <= now() + interval '2 minutes'
		-- unless the consumer has booked the days that follow
		AND NOT EXISTS (SELECT 1 FROM bookings x WHERE x.node_id=b.node_id AND x.consumer=b.consumer AND x.state='booked' AND x.starts_at=b.ends_at AND x.id<>b.id))
	ELSE (SELECT min(b.starts_at) FROM bookings b WHERE b.node_id=n.id AND b.state='booked' AND b.ends_at > now() AND b.starts_at <= now() + interval '2 minutes') END)`

// BookedPeriods are the times a machine (n) is booked from now on.
const BookedPeriods = `COALESCE((SELECT jsonb_agg(jsonb_build_object('from', b.starts_at, 'to', b.ends_at) ORDER BY b.starts_at) FROM bookings b
	WHERE b.node_id=n.id AND b.state='booked' AND b.ends_at > now()), '[]')`

// TakeBackNotice is how long jobs keep a machine that its owner takes back or removes.
const TakeBackNotice = 2 * time.Minute

// JobEnds is when a running job loses its machine; nil if it does not.
func (s *Store) JobEnds(ctx context.Context, job int64) (at *time.Time, err error) {
	err = s.DB.QueryRow(ctx, `SELECT (SELECT `+EndsAt+` FROM leases l JOIN nodes n ON n.id = l.node_id WHERE l.job_id = j.id AND l.active)
		FROM jobs j WHERE j.id=$1`, job).Scan(&at)
	return at, err
}

// RemoveNode takes a machine out for good after the notice. Until then its jobs
// run on and it takes no new ones. A negative notice keeps the machine after all.
func (s *Store) RemoveNode(ctx context.Context, u User, node int64, notice time.Duration) error {
	if !manages(u) {
		return ErrNotFound
	}
	if notice < 0 {
		return s.changed(ctx, `UPDATE nodes SET remove_at=NULL WHERE id=$1 AND NOT removed AND remove_at > now()
			AND ($2::bigint IS NULL OR account_id = $2)`, node, u.ID)
	}
	// Asking again never puts the deadline off.
	return s.changed(ctx, `UPDATE nodes SET remove_at=LEAST(remove_at, now() + CASE WHEN join_code='' THEN $3::interval ELSE '0' END) WHERE id=$1 AND NOT removed
		AND ($2::bigint IS NULL OR account_id = $2)`, node, u.ID, notice.String())
}

// FinishRemovals cuts off the machines whose notice is over and whose jobs have
// been taken off: their tokens stop working. History is kept.
func (s *Store) FinishRemovals(ctx context.Context) error {
	_, err := s.DB.Exec(ctx, `WITH gone AS (
		UPDATE nodes n SET removed=true, public_ip='' WHERE NOT removed AND remove_at <= now()
			AND NOT EXISTS (SELECT 1 FROM leases l WHERE l.node_id=n.id AND l.active) RETURNING id)
		-- jobs waiting for such a machine may now run elsewhere
		UPDATE jobs SET target_node=NULL WHERE state='pending' AND target_node IN (SELECT id FROM gone)`)
	return err
}
