// Package scheduler moves jobs through their lifecycle using leases.
package scheduler

import (
	"context"
	"errors"
	"time"

	"computemesh/internal/store"

	"github.com/jackc/pgx/v5"
)

type Scheduler struct {
	*store.Store
	// Share lets nodes run other accounts' jobs. Leave off until jobs run in VMs.
	Share bool
	// Community lets any machine take other accounts' public jobs, without a partnership.
	Community bool
}

// Expire returns jobs with expired leases to pending, or fails them after MaxAttempts.
func (s Scheduler) Expire(ctx context.Context) error {
	if err := s.RunBookings(ctx); err != nil {
		return err
	}
	_, err := s.DB.Exec(ctx, `WITH dead AS (
		UPDATE leases SET active=false, ended_at=now(), outcome='lost' WHERE active AND expiry < now() RETURNING job_id, node_id)
		UPDATE jobs j SET state = CASE WHEN j.attempts >= $1 THEN 'failed' ELSE 'pending' END,
			target_node = CASE WHEN j.interruptible AND j.booking_id IS NULL AND j.account_id IS DISTINCT FROM n.account_id THEN NULL ELSE j.target_node END
		FROM dead d JOIN nodes n ON n.id=d.node_id
		WHERE j.id=d.job_id AND j.state IN ('assigned','running')`, store.MaxAttempts)
	if err != nil {
		return err
	}
	if _, err := s.DB.Exec(ctx, takeBack, 0); err != nil {
		return err
	}
	if err := s.EndTrials(ctx); err != nil {
		return err
	}
	if err := s.FinishRemovals(ctx); err != nil {
		return err
	}
	if err := s.EndTeams(ctx); err != nil {
		return err
	}
	// There is nothing to compare with if the first run never finished.
	_, err = s.DB.Exec(ctx, `UPDATE jobs c SET state='cancelled' FROM jobs o
		WHERE c.check_of=o.id AND c.state='pending' AND o.state IN ('failed','cancelled')`)
	return err
}

// takeBack ends the runs whose machine's notice is over: other companies'
// interruptible jobs on a reclaimed machine, and every job on one being removed.
// It ends all of them, or the lease $1. Nothing is charged, no attempt is used
// up, and the job may go to another machine.
// A job whose booking is over ends with it. After maintenance it goes on.
const (
	goesOn = `state = CASE WHEN booking_id IS NULL OR EXISTS (SELECT 1 FROM bookings b WHERE b.id=booking_id AND b.state='booked'
		AND b.ends_at > now() + interval '2 minutes') OR ` + store.GroupGoesOn + ` THEN 'pending' ELSE 'cancelled' END, attempts=attempts-1,
		target_node = CASE WHEN booking_id IS NULL THEN NULL ELSE target_node END`
	takenBy = `CASE WHEN n.maint_to > now() AND n.maint_from <= now() + interval '2 minutes' THEN 'maintenance' WHEN j.booking_id IS NOT NULL THEN 'ended' WHEN EXISTS (SELECT 1 FROM bookings b WHERE b.node_id=n.id AND b.state='booked'
		AND b.starts_at <= now() + interval '2 minutes' AND b.ends_at > now()) THEN 'booked' ELSE 'reclaimed' END`
	// inBooking: the job belongs to the booking the machine is in now.
	inBooking = `EXISTS (SELECT 1 FROM bookings b WHERE b.id=j.booking_id AND b.node_id=n.id AND b.state='booked' AND b.starts_at <= now() AND b.ends_at > now())`
	// bookedOut: the machine is booked now, or before the job could be done. A
	// job that may be stopped needs ten minutes only.
	bookedOut = `(j.booking_id IS NULL AND EXISTS (SELECT 1 FROM bookings b WHERE b.node_id=n.id AND b.state='booked' AND b.ends_at > now()
		AND b.starts_at <= now() + CASE WHEN j.interruptible OR j.account_id IS NOT DISTINCT FROM n.account_id THEN interval '10 minutes' ELSE j.timeout_s * interval '1 second' END))`
	// underWork: maintenance goes on, or starts before the job could be done.
	underWork = `COALESCE(n.maint_to > now() AND n.maint_from <= now() + CASE WHEN j.interruptible OR j.booking_id IS NOT NULL OR j.account_id IS NOT DISTINCT FROM n.account_id
		THEN interval '10 minutes' ELSE j.timeout_s * interval '1 second' END, false)`
	// unpaid: a job for its company's own machines, which nobody else is paid for.
	// A free test of a partner's machine is not one: its owner allowed it.
	unpaid = `(j.trial_node IS NULL AND j.rate IS NULL AND j.booking_id IS NULL AND j.account_id IS NOT NULL AND j.account_id IS DISTINCT FROM n.account_id)`
)

const takeBack = `WITH taken AS (
	UPDATE leases l SET active=false, ended_at=now(), outcome=` + takenBy + ` FROM jobs j, nodes n
	WHERE l.active AND ($1::bigint = 0 OR l.id = $1) AND j.id=l.job_id AND n.id=l.node_id
	  AND ` + store.EndsAt + ` <= now()
	RETURNING l.job_id)
	UPDATE jobs SET ` + goesOn + `
	WHERE id IN (SELECT job_id FROM taken) AND state IN ('assigned','running')`

// fromGroup gives an idle machine of a group booking the oldest job that waits
// for another machine of the group and may run on any of them.
const fromGroup = `UPDATE jobs SET target_node=$1, booking_id=x.mine FROM (
	SELECT j.id, m.id AS mine FROM bookings m JOIN bookings o ON o.group_id=m.group_id AND o.id<>m.id JOIN jobs j ON j.booking_id=o.id
	WHERE m.node_id=$1 AND m.state='booked' AND m.starts_at <= now() AND m.ends_at > now() + interval '3 minutes'
	  AND j.spread AND j.state='pending' AND (j.restart_at IS NULL OR j.restart_at <= now())
	  -- not to one that ends sooner, unless the other is gone
	  AND (o.state<>'booked' OR o.ends_at <= now() OR m.ends_at >= o.ends_at - interval '1 minute')
	  AND NOT EXISTS (SELECT 1 FROM leases WHERE node_id=$1 AND active)
	  AND NOT EXISTS (SELECT 1 FROM jobs w WHERE w.booking_id=m.id AND w.state='pending')
	ORDER BY j.created_at, j.id LIMIT 1 FOR UPDATE OF j SKIP LOCKED) x WHERE jobs.id=x.id`

// ReclaimAt says when a lease's machine will be taken back from its job; nil if it will not.
func (s Scheduler) ReclaimAt(ctx context.Context, lease int64) (*time.Time, error) {
	var at *time.Time
	err := s.DB.QueryRow(ctx, `SELECT `+store.EndsAt+` FROM leases l JOIN jobs j ON j.id=l.job_id JOIN nodes n ON n.id=l.node_id
		WHERE l.id=$1 AND l.active`, lease).Scan(&at)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return at, err
}

// Claim gives the oldest fitting job to the node. Capacity comes from enrollment.
func (s Scheduler) Claim(ctx context.Context, node int64) (store.Lease, error) {
	var l store.Lease
	if err := s.Expire(ctx); err != nil {
		return l, err
	}
	if _, err := s.DB.Exec(ctx, fromGroup, node); err != nil {
		return l, err
	}
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var jobID int64
		// One job per node at a time.
		err := tx.QueryRow(ctx, `SELECT j.id FROM jobs j, nodes n
			WHERE n.id=$1 AND NOT n.removed AND NOT n.paused AND n.blocked='' AND j.state='pending'
			  AND (j.restart_at IS NULL OR j.restart_at <= now())
			  AND j.cpu <= n.cpu AND j.mem_mb <= n.mem_mb AND j.disk_mb <= n.disk_mb AND j.arch = n.arch AND j.gpus <= n.gpus AND (j.gpus = 0 OR j.gpu_mem_mb <= n.gpu_mem_mb)
			  AND (j.target_node IS NULL OR j.target_node = n.id)
			  AND (j.trial_node IS NULL OR (j.trial_node = n.id AND n.trials))
			  AND (NOT j.cluster OR (n.isolated AND (n.clusters OR j.account_id IS NOT DISTINCT FROM n.account_id)))
			  AND (NOT j.network OR j.account_id IS NOT DISTINCT FROM n.account_id)
			  -- sealed jobs go to confidential machines, and those take nothing else
			  AND j.confidential = n.confidential
			  AND (NOT n.batch_only OR (NOT j.cluster AND NOT j.network AND j.endpoint = 0 AND j.image <> 'mesh.local/notebook:v1'))
			  AND NOT `+bookedOut+` AND NOT `+underWork+` AND (j.booking_id IS NULL OR `+inBooking+`) AND NOT ($4 AND `+unpaid+`)
			  AND ((j.booking_id IS NOT NULL AND (n.isolated OR (n.sandboxed AND j.allow_standard))) OR ($2 AND (n.isolated OR (n.sandboxed AND j.allow_standard)) AND NOT n.private AND ((j.public AND $3 AND NOT hidden_from(n.account_id, j.account_id)) OR (n.account_id IS NULL OR EXISTS (SELECT 1 FROM partners p JOIN accounts c ON c.external_id = 'company:' || p.company WHERE p.accepted AND p.owner = n.account_id AND c.id = j.account_id
				AND terms_breach(p.agreement, now(), j.timeout_s, price_for(n.id, j.account_id, false), n.country, n.isolated) = '')))) OR j.account_id IS NOT DISTINCT FROM n.account_id)
			  AND (j.booking_id IS NOT NULL OR NOT paused_for(n.account_id, j.account_id))
			  -- with billing on, a machine without a price takes its owner's jobs only
			  AND (NOT $4 OR j.account_id IS NULL OR j.account_id IS NOT DISTINCT FROM n.account_id OR n.price > 0 OR j.booking_id IS NOT NULL)
			  AND (j.rate IS NULL OR j.target_node = n.id OR j.account_id IS NOT DISTINCT FROM n.account_id
				OR COALESCE(NULLIF(price_for(n.id, j.account_id, j.interruptible), 0), j.rate) <= COALESCE(j.price_cap, j.rate))
			  AND NOT EXISTS (SELECT 1 FROM leases WHERE node_id=n.id AND active)
			  -- a volume needs a machine that can mount it, and one job at a time uses it
			  AND (j.volume = '' OR (n.volumes AND NOT EXISTS (SELECT 1 FROM leases l JOIN jobs o ON o.id=l.job_id
				WHERE l.active AND o.volume=j.volume AND o.account_id IS NOT DISTINCT FROM j.account_id)))
			  -- a pod needs a machine that can serve one, and its owner's yes for others
			  AND ((j.ssh_key = '' AND j.web_port = 0) OR (n.pods AND (j.web_port = 0 OR n.web) AND n.ssh_host <> '' AND (n.partner_pods OR j.account_id IS NOT DISTINCT FROM n.account_id)))
			  -- a list of allowed addresses needs an agent that enforces it, and the owner may ask for one
			  AND (j.allow_ips = '{}' OR n.firewall) AND (NOT n.require_allow OR j.allow_ips <> '{}' OR (j.ssh_key = '' AND j.web_port = 0))
			  -- a reclaimed machine runs only its owner's jobs, and one being removed runs none
			  AND (n.reclaim_at IS NULL OR j.booking_id IS NOT NULL OR j.account_id IS NOT DISTINCT FROM n.account_id) AND n.remove_at IS NULL
			  AND (NOT n.spot_only OR j.booking_id IS NOT NULL OR j.interruptible OR j.account_id IS NOT DISTINCT FROM n.account_id)
			  -- a suspended company neither runs jobs nor lends its machines
			  AND NOT EXISTS (SELECT 1 FROM accounts a WHERE a.suspended AND (a.id = j.account_id OR a.id = n.account_id))
			  -- a ready-made job needs its image, if the machine says what it has
			  AND (j.image NOT LIKE 'mesh.local/%' OR j.image = ANY(n.images) OR (n.images IS NULL AND j.image IN ('mesh.local/tools:v2','mesh.local/gpu:v1')))
			  AND (j.country = '' OR n.country = j.country OR (j.country = 'EU' AND n.country = ANY('{AT,BE,BG,HR,CY,CZ,DK,EE,FI,FR,DE,GR,HU,IE,IT,LV,LT,LU,MT,NL,PL,PT,RO,SK,SI,ES,SE}'::text[])))
			  -- a job preferring renewable power leaves other machines alone for a while
			  AND (NOT j.green OR n.green OR j.created_at < now() - interval '2 minutes')
			  AND (j.max_latency = 0 OR (j.latency_target = 0 AND n.ping_ms BETWEEN 1 AND j.max_latency)
				OR (SELECT l.ms FROM latency l WHERE l.node_id=n.id AND l.target_id=j.latency_target ORDER BY l.at DESC LIMIT 1) BETWEEN 0 AND j.max_latency)
			  -- a check waits for the first run, then goes to a different machine
			  AND (j.check_of IS NULL OR (EXISTS (SELECT 1 FROM jobs o WHERE o.id=j.check_of AND o.state='succeeded')
				AND NOT EXISTS (SELECT 1 FROM leases l WHERE l.job_id=j.check_of AND l.node_id=n.id)))
			-- a group that runs on machines already lets others go first
			ORDER BY CASE WHEN j.batch_id IS NULL THEN 0 ELSE (SELECT count(*) FROM jobs o JOIN leases l ON l.job_id=o.id AND l.active WHERE o.batch_id=j.batch_id) END, j.created_at, j.id
			FOR UPDATE OF j SKIP LOCKED
			LIMIT 1`, node, s.Share, s.Community, s.Pricing != nil).Scan(&jobID)
		if errors.Is(err, pgx.ErrNoRows) {
			return store.ErrNoJob
		}
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO leases (job_id, node_id, expiry, rate)
			SELECT j.id, n.id, now() + $3::interval, LEAST(COALESCE(NULLIF(price_for(n.id, j.account_id, j.interruptible), 0), j.rate), COALESCE(j.price_cap, j.rate))
			FROM jobs j, nodes n WHERE j.id=$1 AND n.id=$2 RETURNING id`,
			jobID, node, s.TTL.String()).Scan(&l.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE jobs SET state='assigned', attempts=attempts+1, ssh_host='', ssh_port=0, ssh_fingerprint='', web_ready=false WHERE id=$1`, jobID); err != nil {
			return err
		}
		l.Job, err = s.jobIn(ctx, tx, jobID)
		return err
	})
	return l, err
}

func (s Scheduler) jobIn(ctx context.Context, tx pgx.Tx, id int64) (j store.Job, err error) {
	err = tx.QueryRow(ctx, `SELECT id, image, command, cpu, mem_mb, disk_mb, timeout_s, arch, input_key, state, attempts, gpus, env, network, cluster, input_url, output_url, account_id, input_object, output_object, model_object, model_id, endpoint, volume, ssh_key, confidential, web_port, allow_ips, keep_model, team_size, team_node
		FROM jobs WHERE id=$1`, id).Scan(&j.ID, &j.Image, &j.Command, &j.CPU, &j.MemMB, &j.DiskMB,
		&j.TimeoutS, &j.Arch, &j.InputKey, &j.State, &j.Attempts, &j.GPUs, &j.Env, &j.Network, &j.Cluster, &j.InputURL, &j.OutputURL, &j.AccountID, &j.InputObject, &j.OutputObject, &j.ModelObject, &j.ModelID, &j.Endpoint, &j.Volume, &j.SSHKey, &j.Confidential, &j.WebPort, &j.AllowIPs, &j.KeepModel, &j.Nodes, &j.TeamNode)
	if err != nil {
		return j, err
	}
	return j, s.OpenJob(&j)
}

// held locks a live lease owned by node and returns its job.
func held(ctx context.Context, tx pgx.Tx, lease, node int64) (job int64, err error) {
	// Lock the job first so this cannot deadlock with Cancel.
	err = tx.QueryRow(ctx, `SELECT j.id FROM jobs j JOIN leases l ON l.job_id=j.id
		WHERE l.id=$1 AND l.node_id=$2 FOR UPDATE OF j`, lease, node).Scan(&job)
	if err == nil {
		err = tx.QueryRow(ctx, `SELECT job_id FROM leases
			WHERE id=$1 AND active AND expiry > now() FOR UPDATE`, lease).Scan(&job)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		err = store.ErrLeaseGone
	}
	return job, err
}

// Renew extends a lease and marks the job running.
func (s Scheduler) Renew(ctx context.Context, lease, node int64) error {
	taken := false
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		job, err := held(ctx, tx, lease, node)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, takeBack, lease)
		if err != nil || tag.RowsAffected() > 0 {
			taken = true
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE leases SET expiry = now() + $2::interval WHERE id=$1`, lease, s.TTL.String()); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE jobs SET state='running' WHERE id=$1`, job)
		return err
	})
	if err == nil && taken {
		err = store.ErrLeaseGone // the agent stops the job
	}
	return err
}

// PodListening records where the pod of a live lease can be reached.
func (s Scheduler) PodListening(ctx context.Context, lease, node int64, fingerprint string) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		job, err := held(ctx, tx, lease, node)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE jobs j SET ssh_host=n.ssh_host, ssh_port=n.ssh_port, ssh_fingerprint=$3
			FROM nodes n WHERE j.id=$1 AND n.id=$2 AND (j.ssh_key <> '' OR j.web_port > 0)`, job, node, fingerprint)
		return err
	})
}

// WebReady records that the app of a live lease can be opened.
func (s Scheduler) WebReady(ctx context.Context, lease, node int64) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		job, err := held(ctx, tx, lease, node)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE jobs SET web_ready=true WHERE id=$1 AND web_port > 0`, job)
		return err
	})
}

type Result struct {
	Success bool    `json:"success"`
	Seconds float64 `json:"seconds"`
	Logs    string  `json:"logs"`
	// Ran says the job's program started and then failed by itself or ran out of
	// time. That is paid for, and not tried again. Older agents never say so.
	Ran bool `json:"ran"`
	// Quiet drops the logs unless the job asked to keep them; set by the server.
	Quiet bool `json:"-"`
}

// Complete records the result once. An expired lease is rejected so no job is paid twice.
func (s Scheduler) Complete(ctx context.Context, lease, node int64, r Result, outputKey string) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		job, err := held(ctx, tx, lease, node)
		if err != nil {
			return err
		}
		if !r.Success {
			tag, err := tx.Exec(ctx, `WITH taken AS (
				UPDATE leases l SET active=false, ended_at=now(), outcome=`+takenBy+` FROM jobs j, nodes n
				WHERE l.id=$1 AND j.id=l.job_id AND n.id=l.node_id AND `+store.EndsAt+` IS NOT NULL
				RETURNING l.job_id)
				UPDATE jobs SET `+goesOn+` WHERE id IN (SELECT job_id FROM taken)`, lease)
			if err != nil || tag.RowsAffected() > 0 {
				return err
			}
		}
		status := "succeeded"
		if !r.Success {
			status, outputKey = "failed", ""
		}
		if _, err := tx.Exec(ctx, `INSERT INTO usage (lease_id, job_id, seconds, cpu, mem_mb, status)
			SELECT $1, id, $3, cpu, mem_mb, $4 FROM jobs WHERE id=$2`, lease, job, r.Seconds, status); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE leases SET active=false, ended_at=now() WHERE id=$1`, lease); err != nil {
			return err
		}
		if r.Success || r.Ran {
			if err := s.Settle(ctx, tx, lease, r.Seconds); err != nil {
				return err
			}
		}
		logs, err := s.Seal(r.Logs)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE jobs SET logs=CASE WHEN $6 AND NOT keep_logs THEN '' ELSE $2 END, output_key=CASE WHEN output_url='' AND output_object='' THEN $3 ELSE '' END, state = CASE
			WHEN $4 THEN 'succeeded' WHEN $7 OR attempts >= $5 THEN 'failed' ELSE 'pending' END
			WHERE id=$1`, job, logs, outputKey, r.Success, store.MaxAttempts, r.Quiet, r.Ran)
		return err
	})
}

// Release hands a job back when the owner stops the node. It does not use up an attempt.
func (s Scheduler) Release(ctx context.Context, lease, node int64) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		job, err := held(ctx, tx, lease, node)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE leases SET active=false, ended_at=now(), outcome='released' WHERE id=$1`, lease); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE jobs j SET state='pending', attempts=j.attempts-1,
			target_node = CASE WHEN j.interruptible AND j.booking_id IS NULL AND j.account_id IS DISTINCT FROM n.account_id THEN NULL ELSE j.target_node END
			FROM nodes n WHERE j.id=$1 AND n.id=$2`, job, node)
		return err
	})
}

// RunsOn returns the machine that holds a job now; 0 if none does.
func (s Scheduler) RunsOn(ctx context.Context, job int64) (node int64, err error) {
	err = s.DB.QueryRow(ctx, `SELECT node_id FROM leases WHERE job_id=$1 AND active AND expiry > now()`, job).Scan(&node)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return node, err
}

// LeaseJob returns the job behind a live lease that node holds.
func (s Scheduler) LeaseJob(ctx context.Context, lease, node int64) (int64, error) {
	var job int64
	err := s.DB.QueryRow(ctx, `SELECT job_id FROM leases WHERE id=$1 AND node_id=$2 AND active AND expiry > now()`, lease, node).Scan(&job)
	if errors.Is(err, pgx.ErrNoRows) {
		err = store.ErrLeaseGone
	}
	return job, err
}
