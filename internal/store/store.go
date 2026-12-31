// Package store holds all database access.
package store

import (
	"context"
	"errors"
	"time"

	"computemesh/migrations"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	MaxAttempts = 3
	MaxTimeout  = 86400 // seconds
)

var (
	ErrNotFound  = errors.New("not found")
	ErrNoJob     = errors.New("no job available")
	ErrLeaseGone = errors.New("lease expired, cancelled or not yours")
	ErrRoom      = errors.New("you have as many jobs waiting or running as you may: wait for some to finish")
)

// BadValue reports whether the database refused a value a caller sent: text it
// cannot hold, such as a zero byte, or a number out of range.
func BadValue(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && (pg.Code == "22021" || pg.Code == "22P05" || pg.Code == "22003")
}

type Node struct {
	ID        int64  `json:"id"`
	Owner     string `json:"owner"`
	Arch      string `json:"arch"`
	CPU       int    `json:"cpu"`
	MemMB     int    `json:"mem_mb"`
	DiskMB    int    `json:"disk_mb"`
	Schedule  string `json:"schedule"`
	GPUs      int    `json:"gpus"`
	Isolated  bool   `json:"isolated"`  // runs each job in a VM
	Sandboxed bool   `json:"sandboxed"` // runs each job under gVisor
	// BatchOnly machines (microVMs and Kubernetes clusters) take no job that needs a network or a connection.
	BatchOnly bool `json:"batch_only"`
	// Confidential machines run sealed jobs only, in encrypted virtual machines.
	Confidential bool `json:"confidential"`
	Green        bool `json:"green"` // on renewable power, as the owner says
	// JoinCode is set by the server alone: the machine then waits for approval.
	JoinCode string `json:"-"`
	JoinFrom string `json:"-"` // the address it joined from
}

type Job struct {
	// KeepLogs stores what the job prints, even on a signal-only server.
	KeepLogs bool `json:"keep_logs,omitempty"`
	// Confidential jobs arrive sealed; only the virtual machine that proves
	// itself to the customer can open them.
	Confidential bool     `json:"confidential,omitempty"`
	ID           int64    `json:"id"`
	Name         string   `json:"name"`
	Image        string   `json:"image"`
	Command      []string `json:"command"`
	CPU          int      `json:"cpu"`
	MemMB        int      `json:"mem_mb"`
	DiskMB       int      `json:"disk_mb"`
	TimeoutS     int      `json:"timeout_s"`
	Arch         string   `json:"arch"`
	InputKey     string   `json:"-"`
	OutputKey    string   `json:"-"`
	Logs         string   `json:"-"`
	State        string   `json:"state"`
	Attempts     int      `json:"attempts"`
	GPUs         int      `json:"gpus"`
	Env          []string `json:"env,omitempty"` // KEY=VALUE; visible to the node's owner
	AccountID    *int64   `json:"-"`
	Booking      int64    `json:"booking_id,omitempty"`   // the job is part of it, runs only on its machine and costs nothing
	Spread       bool     `json:"any_in_group,omitempty"` // booked with others: may run on any of them
	Nodes        int      `json:"nodes,omitempty"`        // runs on so many machines together, one job each
	TeamNode     int      `json:"team_node,omitempty"`    // which of them this is; the first is 1
	Room         int      `json:"-"`                      // most unfinished jobs the account may have, this one included; 0: any
	Target       int64    `json:"node_id,omitempty"`      // 0 picks any machine that fits
	Public       bool     `json:"public"`                 // public data: community machines may run it, when they are on
	// Interruptible jobs cost less where the owner offers it, and give way when
	// the owner of another company's machine reclaims it.
	Interruptible bool `json:"interruptible,omitempty"`
	// GPUMemMB is the least memory each GPU needs; 0 is any.
	GPUMemMB int `json:"gpu_mem_mb,omitempty"`
	// Volume names files kept at /data between runs, in the customer's storage.
	Volume string `json:"volume,omitempty"`
	// Trial is a free test of the target. Only the server sets it: see trial.go.
	Trial bool `json:"-"`
	// SSHKey makes the job a pod: the holder of its private key may open a shell.
	SSHKey string `json:"ssh_key,omitempty"`
	// WebPort makes the job a pod with a web app listening on this port.
	WebPort  int  `json:"web_port,omitempty"`
	WebReady bool `json:"web_ready,omitempty"` // the app's address works
	// AllowIPs are the only addresses that may connect to the pod; empty is anyone.
	AllowIPs []string `json:"allow_ips,omitempty"`
	// Where a running pod is reached, and the key that proves it is that one.
	SSHHost        string `json:"ssh_host,omitempty"`
	SSHPort        int    `json:"ssh_port,omitempty"`
	SSHFingerprint string `json:"ssh_fingerprint,omitempty"`
	// AllowStandard lets the job use other companies' gVisor machines.
	AllowStandard bool  `json:"allow_standard"`
	MaxPrice      int64 `json:"max_price,omitempty"` // highest hourly price wanted; 0: any
	// Network gives the job network access, on the owner's own machines only.
	Network bool `json:"network,omitempty"`
	Cluster bool `json:"cluster,omitempty"` // a Kubernetes cluster rented until released
	// Always starts the job again whenever it ends, until it is cancelled.
	Always   bool   `json:"always,omitempty"`
	Restarts int    `json:"restarts,omitempty"`
	Waiting  string `json:"waiting,omitempty"` // why it is still pending
	// EndsAt is when the machine is taken away from it; nil if it is not.
	EndsAt *time.Time `json:"ends_at,omitempty"`
	// Signed links into the customer's own storage, used instead of uploads.
	InputURL  string `json:"input_url,omitempty"`
	OutputURL string `json:"output_url,omitempty"`
	BatchID   int64  `json:"batch_id,omitempty"` // the first part of a split job
	CheckOf   int64  `json:"check_of,omitempty"` // the job this one double-checks
	// Files in the account's connected storage.
	InputObject  string `json:"input_object,omitempty"`
	OutputObject string `json:"output_object,omitempty"`
	ModelObject  string `json:"model_object,omitempty"` // mounted at /model
	ModelID      string `json:"model_id,omitempty"`
	// KeepModel leaves the model file on the machine for the next run.
	KeepModel bool   `json:"keep_model,omitempty"`
	Endpoint  int    `json:"endpoint,omitempty"` // the port it answers on
	Country   string `json:"country,omitempty"`  // only machines there; "" is anywhere
	Green     bool   `json:"green,omitempty"`    // wait a little for renewable power
	// Only machines at most MaxLatency ms from the target, or from this server
	// when the target is 0.
	LatencyTarget int64 `json:"latency_target,omitempty"`
	MaxLatency    int   `json:"max_latency,omitempty"`
}

// Pod says the job runs until its time is up and accepts connections.
func (j Job) Pod() bool { return j.SSHKey != "" || j.WebPort > 0 }

type Lease struct {
	ID  int64 `json:"id"`
	Job Job   `json:"job"`
}

type Store struct {
	DB      *pgxpool.Pool
	TTL     time.Duration // lease lifetime
	Pricing *Pricing      // nil turns billing off
	Secret  []byte        // 32 bytes; encrypts job variables, links and logs
	// SpotOnly makes every job give way when another company takes its machine back.
	// Without it, a consumer may choose On demand.
	SpotOnly bool
}

func Open(ctx context.Context, url string, ttl time.Duration) (*Store, error) {
	db, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec(ctx, migrations.Schema); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{DB: db, TTL: ttl}, nil
}

func (s *Store) Enroll(ctx context.Context, n Node, tokenHash string) (int64, error) {
	var id int64
	err := s.DB.QueryRow(ctx, `INSERT INTO nodes (owner, token_hash, arch, cpu, mem_mb, disk_mb, schedule, gpus)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id`,
		n.Owner, tokenHash, n.Arch, n.CPU, n.MemMB, n.DiskMB, n.Schedule, n.GPUs).Scan(&id)
	return id, err
}

func (s *Store) NodeByToken(ctx context.Context, tokenHash string) (int64, error) {
	var id int64
	err := s.DB.QueryRow(ctx, `SELECT id FROM nodes WHERE token_hash=$1 AND NOT removed`, tokenHash).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNotFound
	}
	return id, err
}

// Heartbeat records that a machine is alive. images is nil if it does not say.
func (s *Store) Heartbeat(ctx context.Context, node int64, paused bool, images []string, pingMS int) error {
	// Each minute with a heartbeat counts as online, once the machine is approved.
	_, err := s.DB.Exec(ctx, `WITH seen AS (UPDATE nodes SET last_heartbeat=now(), paused=$2, images=COALESCE($3, images),
		ping_ms=CASE WHEN $4 > 0 THEN $4 ELSE ping_ms END, up_since=CASE WHEN join_code='' THEN COALESCE(up_since, date_trunc('minute', now())) END WHERE id=$1 RETURNING id, up_since)
		INSERT INTO node_days (node_id, day, minutes, last_at) SELECT id, (now() AT TIME ZONE 'UTC')::date, 1, date_trunc('minute', now()) FROM seen WHERE up_since IS NOT NULL
		ON CONFLICT (node_id, day) DO UPDATE SET minutes=node_days.minutes+1, last_at=excluded.last_at WHERE node_days.last_at IS NULL OR node_days.last_at < excluded.last_at`, node, paused, images, pingMS)
	return err
}

func (s *Store) CreateJob(ctx context.Context, j Job) (int64, error) {
	if j.Command == nil {
		j.Command = []string{}
	}
	if j.Env == nil {
		j.Env = []string{}
	}
	j.Interruptible = j.Interruptible || s.SpotOnly
	if j.AllowIPs == nil {
		j.AllowIPs = []string{}
	}
	kept, err := s.sealJob(j)
	if err != nil {
		return 0, err
	}
	var id int64
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if j.Target > 0 {
			// A job for a removed machine would wait forever. The lock keeps it
			// from being removed before the job is stored.
			var found bool
			err := tx.QueryRow(ctx, `SELECT true FROM nodes WHERE id=$1 AND NOT removed AND remove_at IS NULL FOR SHARE`, j.Target).Scan(&found)
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrGone
			} else if err != nil {
				return err
			}
			if j.Trial {
				if err := mayTry(ctx, tx, j); err != nil {
					return err
				}
			} else if err := bookedJob(ctx, tx, &j); err != nil {
				return err
			}
		}
		if j.Room > 0 && j.AccountID != nil {
			// The lock makes jobs sent at the same moment count each other.
			var n int
			if _, err := tx.Exec(ctx, `SELECT 1 FROM accounts WHERE id=$1 FOR UPDATE`, j.AccountID); err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE account_id=$1
				AND state IN ('pending','assigned','running')`, j.AccountID).Scan(&n); err != nil {
				return err
			}
			if n >= j.Room {
				return ErrRoom
			}
		}
		rules, err := s.Rules(ctx, tx)
		if err != nil {
			return err
		}
		rate, limit, err := s.reserve(ctx, tx, j, rules)
		if err != nil {
			return err
		}
		return tx.QueryRow(ctx, `INSERT INTO jobs (image, command, cpu, mem_mb, disk_mb, timeout_s, arch, input_key, account_id, gpus, env, target_node, name, rate, public, allow_standard, price_cap, network, cluster, input_url, output_url, check_of, input_object, output_object, model_object, model_id, endpoint, country, green, latency_target, max_latency, always, keep_logs, interruptible, gpu_mem_mb, volume, ssh_key, confidential, web_port, max_price, allow_ips, keep_model, booking_id, trial_node, spread, team_size, team_node, fee_percent, bill_unit, bill_least)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,NULLIF($12::bigint,0),$13,$14,$15,$16,$17,$18,$19,$20,$21,NULLIF($22::bigint,0),$23,$24,$25,$26,$27,$28,$29,$30,$31,$32,$33,$34,$35,$36,$37,$38,$39,$40,$41,$42,NULLIF($43::bigint,0),CASE WHEN $44::boolean THEN NULLIF($12::bigint,0) END,$45,$46,$47,$48,$49,$50) RETURNING id`,
			j.Image, j.Command, j.CPU, j.MemMB, j.DiskMB, j.TimeoutS, j.Arch, j.InputKey, j.AccountID, j.GPUs, kept.Env, j.Target, j.Name, rate, j.Public, j.AllowStandard, limit, j.Network, j.Cluster, kept.InputURL, kept.OutputURL, j.CheckOf, j.InputObject, j.OutputObject, j.ModelObject, j.ModelID, j.Endpoint, j.Country, j.Green, j.LatencyTarget, j.MaxLatency, j.Always, j.KeepLogs, j.Interruptible, j.GPUMemMB, j.Volume, j.SSHKey, j.Confidential, j.WebPort, j.MaxPrice, j.AllowIPs, j.KeepModel, j.Booking, j.Trial, j.Spread && j.Booking != 0, j.Nodes, j.TeamNode, rules.FeePercent, rules.Unit, rules.Least).Scan(&id)
	})
	return id, err
}

const jobCols = `id, image, command, cpu, mem_mb, disk_mb, timeout_s, arch, input_key, output_key, logs, state, attempts, gpus, env, name, account_id, COALESCE(target_node, 0), public, allow_standard, network, cluster, input_url, output_url, COALESCE(batch_id, 0), COALESCE(check_of, 0), input_object, output_object, model_object, model_id, endpoint, country, green, latency_target, max_latency, always, restarts, keep_logs, interruptible, gpu_mem_mb, volume, ssh_key, ssh_host, ssh_port, ssh_fingerprint, confidential, web_port, web_ready, max_price, allow_ips, keep_model, COALESCE(booking_id, 0), spread, team_size, team_node`

func (s *Store) scanJob(row pgx.Row) (Job, error) {
	var j Job
	err := row.Scan(&j.ID, &j.Image, &j.Command, &j.CPU, &j.MemMB, &j.DiskMB, &j.TimeoutS,
		&j.Arch, &j.InputKey, &j.OutputKey, &j.Logs, &j.State, &j.Attempts, &j.GPUs, &j.Env, &j.Name, &j.AccountID, &j.Target, &j.Public, &j.AllowStandard, &j.Network, &j.Cluster,
		&j.InputURL, &j.OutputURL, &j.BatchID, &j.CheckOf, &j.InputObject, &j.OutputObject, &j.ModelObject, &j.ModelID, &j.Endpoint, &j.Country, &j.Green, &j.LatencyTarget, &j.MaxLatency, &j.Always, &j.Restarts, &j.KeepLogs, &j.Interruptible, &j.GPUMemMB, &j.Volume, &j.SSHKey, &j.SSHHost, &j.SSHPort, &j.SSHFingerprint, &j.Confidential, &j.WebPort, &j.WebReady, &j.MaxPrice, &j.AllowIPs, &j.KeepModel, &j.Booking, &j.Spread, &j.Nodes, &j.TeamNode)
	if errors.Is(err, pgx.ErrNoRows) {
		return j, ErrNotFound
	}
	if err != nil {
		return j, err
	}
	return j, s.OpenJob(&j)
}

func (s *Store) Job(ctx context.Context, id int64) (Job, error) {
	return s.scanJob(s.DB.QueryRow(ctx, `SELECT `+jobCols+` FROM jobs WHERE id=$1`, id))
}

func (s *Store) Cancel(ctx context.Context, id int64) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var was string
		err := tx.QueryRow(ctx, `SELECT state FROM jobs
			WHERE id=$1 AND state IN ('pending','assigned','running') FOR UPDATE`, id).Scan(&was)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE jobs SET state='cancelled' WHERE id=$1`, id); err != nil {
			return err
		}
		var lease int64
		err = tx.QueryRow(ctx, `UPDATE leases SET active=false, ended_at=now(), outcome='cancelled'
			WHERE job_id=$1 AND active RETURNING id`, id).Scan(&lease)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil || was != "running" {
			return err
		}
		return s.Settle(ctx, tx, lease, float64(MaxTimeout))
	})
}
