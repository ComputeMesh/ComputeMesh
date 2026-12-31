package scheduler

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// candidate is one pending job against one machine that might take it.
type candidate struct {
	job, target, node                          int64
	cpu, mem, disk, gpus                       int
	arch                                       string
	removed, private, partner, isolation, fits bool
	priced                                     bool
	price, online, paused, busy                bool
	first, same, missing                       bool // see reason
	elsewhere, holding, far                    bool
	noSSH                                      bool
	oldAgent, needsList                        bool // about the addresses that may connect
	spotOnly, taken, leaving                   bool // the owner's choice for the machine
	underWork                                  bool
	hold                                       bool   // the owner paused the job's company
	booking, spread, bookedOut                 bool   // the job's own booking; somebody else's
	breach                                     string // of the agreement with the machine's owner
}

// Waiting says, for each of these jobs that is still pending, why no machine
// has taken it. It follows the rules of Claim.
func (s Scheduler) Waiting(ctx context.Context, jobs []int64) (map[int64]string, error) {
	rows, err := s.DB.Query(ctx, `SELECT j.id, COALESCE(j.target_node, 0), COALESCE(n.id, 0), j.cpu, j.mem_mb, j.disk_mb, j.gpus, j.arch,
		COALESCE(n.removed, true),
		-- kept to its owner: by choice, or because a CI build has network access
		COALESCE(n.account_id IS DISTINCT FROM j.account_id AND (n.private OR j.network OR ($4 AND `+unpaid+`)), false),
		COALESCE(n.account_id IS NOT DISTINCT FROM j.account_id OR ($2 AND ((j.public AND $3 AND NOT hidden_from(n.account_id, j.account_id)) OR n.account_id IS NULL OR EXISTS (
			SELECT 1 FROM partners p JOIN accounts c ON c.external_id = 'company:' || p.company
			WHERE p.accepted AND p.owner = n.account_id AND c.id = j.account_id))), false),
		COALESCE(n.account_id IS NOT DISTINCT FROM j.account_id OR n.isolated OR (n.sandboxed AND j.allow_standard), false)
			AND (NOT j.cluster OR COALESCE(n.isolated AND (n.clusters OR n.account_id IS NOT DISTINCT FROM j.account_id), false))
			AND COALESCE(j.confidential = n.confidential, false)
			AND COALESCE((NOT n.batch_only OR (NOT j.cluster AND NOT j.network AND j.endpoint = 0 AND j.image <> 'mesh.local/notebook:v1')), false),
		COALESCE(j.cpu <= n.cpu AND j.mem_mb <= n.mem_mb AND j.disk_mb <= n.disk_mb AND j.arch = n.arch AND j.gpus <= n.gpus, false),
		COALESCE(NOT $4 OR j.account_id IS NULL OR j.account_id IS NOT DISTINCT FROM n.account_id OR n.price > 0, false),
		COALESCE(j.rate IS NULL OR j.target_node = n.id OR j.account_id IS NOT DISTINCT FROM n.account_id
			OR COALESCE(NULLIF(price_for(n.id, j.account_id, j.interruptible), 0), j.rate) <= COALESCE(j.price_cap, j.rate), false),
		COALESCE(n.last_heartbeat > now() - interval '30 seconds', false),
		COALESCE(n.paused OR n.blocked <> '', false),
		EXISTS (SELECT 1 FROM leases l WHERE l.node_id = n.id AND l.active),
		j.check_of IS NOT NULL AND NOT EXISTS (SELECT 1 FROM jobs o WHERE o.id = j.check_of AND o.state = 'succeeded'),
		EXISTS (SELECT 1 FROM leases l WHERE l.job_id = j.check_of AND l.node_id = n.id),
		COALESCE(j.image LIKE 'mesh.local/%' AND NOT j.image = ANY(COALESCE(n.images, CASE WHEN j.image IN ('mesh.local/tools:v2','mesh.local/gpu:v1') THEN ARRAY[j.image] ELSE '{}' END)), false),
		COALESCE(j.country <> '' AND n.country <> j.country AND NOT (j.country = 'EU' AND n.country = ANY('{AT,BE,BG,HR,CY,CZ,DK,EE,FI,FR,DE,GR,HU,IE,IT,LV,LT,LU,MT,NL,PL,PT,RO,SK,SI,ES,SE}'::text[])), false),
		COALESCE(j.green AND NOT n.green AND j.created_at >= now() - interval '2 minutes', false),
		COALESCE(j.max_latency > 0 AND NOT COALESCE((j.latency_target = 0 AND n.ping_ms BETWEEN 1 AND j.max_latency)
			OR (SELECT l.ms FROM latency l WHERE l.node_id=n.id AND l.target_id=j.latency_target ORDER BY l.at DESC LIMIT 1) BETWEEN 0 AND j.max_latency, false), false),
		-- a public job may run anyway, where this server allows that
		CASE WHEN n.account_id IS DISTINCT FROM j.account_id AND NOT (j.public AND $3 AND NOT hidden_from(n.account_id, j.account_id)) THEN COALESCE((
			SELECT terms_breach(p.agreement, now(), j.timeout_s, price_for(n.id, j.account_id, false), n.country, n.isolated)
			FROM partners p JOIN accounts c ON c.external_id = 'company:' || p.company
			WHERE p.accepted AND p.owner = n.account_id AND c.id = j.account_id), '') ELSE '' END,
		COALESCE((j.ssh_key <> '' OR j.web_port > 0) AND NOT (n.pods AND (j.web_port = 0 OR n.web) AND n.ssh_host <> '' AND (n.partner_pods OR j.account_id IS NOT DISTINCT FROM n.account_id)), false),
		COALESCE(n.spot_only AND NOT j.interruptible AND j.account_id IS DISTINCT FROM n.account_id, false),
		COALESCE(n.reclaim_at IS NOT NULL AND j.account_id IS DISTINCT FROM n.account_id, false),
		COALESCE(n.remove_at IS NOT NULL, false),
		COALESCE(j.allow_ips <> '{}' AND NOT n.firewall, false),
		COALESCE(n.require_allow AND j.allow_ips = '{}' AND (j.ssh_key <> '' OR j.web_port > 0), false),
		j.booking_id IS NOT NULL, j.spread, COALESCE(`+bookedOut+`, false), COALESCE(`+underWork+`, false),
		COALESCE(paused_for(n.account_id, j.account_id), false)
		FROM jobs j LEFT JOIN nodes n ON n.id = j.target_node OR (j.target_node IS NULL AND NOT n.removed)
		WHERE j.state = 'pending' AND j.id = ANY($1)`, jobs, s.Share, s.Community, s.Pricing != nil)
	if err != nil {
		return nil, err
	}
	found := map[int64][]candidate{}
	var c candidate
	_, err = pgx.ForEachRow(rows, []any{&c.job, &c.target, &c.node, &c.cpu, &c.mem, &c.disk, &c.gpus, &c.arch,
		&c.removed, &c.private, &c.partner, &c.isolation, &c.fits, &c.priced, &c.price, &c.online, &c.paused, &c.busy, &c.first, &c.same, &c.missing, &c.elsewhere, &c.holding, &c.far, &c.breach, &c.noSSH, &c.spotOnly, &c.taken, &c.leaving, &c.oldAgent, &c.needsList, &c.booking, &c.spread, &c.bookedOut, &c.underWork, &c.hold},
		func() error {
			if c.booking { // agreed with the owner, whatever else they set
				c.partner, c.priced, c.price = true, true, true
				c.private, c.spotOnly, c.taken, c.hold, c.breach = false, false, false, false, ""
			}
			found[c.job] = append(found[c.job], c)
			return nil
		})
	if err != nil {
		return nil, err
	}
	why := map[int64]string{}
	for id, list := range found {
		why[id] = reason(list)
	}
	return why, nil
}

func reason(list []candidate) string {
	c := list[0]
	if c.first {
		return "Waits for the first run to finish, then checks it on another machine."
	}
	need := fmt.Sprintf("%d CPU, %d MB memory, %d MB disk, %s", c.cpu, c.mem, c.disk, c.arch)
	if c.gpus > 0 {
		need += fmt.Sprintf(", %d GPU", c.gpus)
	}
	if c.target > 0 {
		m := fmt.Sprintf("Machine #%d ", c.target)
		const again = " Clone the job to choose another."
		switch {
		case c.spread && (c.removed || c.leaving || c.underWork || c.paused || c.busy || !c.online):
			return "Waits for the next free machine of your booking."
		case c.removed:
			return m + "was removed." + again
		case c.bookedOut:
			return m + "is booked by another company." + again
		case c.underWork:
			return m + "has maintenance now or soon. The job starts when that is over." + again
		case c.leaving:
			return m + "is being removed by its owner. The job then goes to another machine."
		case c.private:
			return m + "is limited to its owner." + again
		case !c.partner:
			return m + "is no longer shared with you. Check Marketplace."
		case c.hold:
			return m + "takes no new jobs from your company for now: its owner paused sharing. The job starts when they go on." + again
		case c.spotOnly:
			return m + "takes Spot jobs only." + again
		case c.taken:
			return m + "was taken back by its owner. The job starts when it is shared again." + again
		case c.breach != "":
			return m + "cannot take this job. The conditions you agreed on with its owner: " + c.breach + "." + again
		case !c.isolation:
			return m + "does not offer the isolation level this job requires." + again
		case c.noSSH:
			return m + "does not offer SSH and web apps." + again
		case c.oldAgent:
			return m + "cannot limit who connects yet: its agent is too old. The job starts when the agent has updated itself."
		case c.needsList:
			return m + "only takes jobs that say which addresses may connect. Add them on this page."
		case !c.priced:
			return m + "has no price yet. The job starts when its owner sets one."
		case !c.fits:
			return m + "is too small for this job (" + need + ")." + again
		case !c.online:
			return m + "is offline. The job starts when it reconnects."
		case c.paused:
			return m + "is paused by its owner or blocked by the operator."
		case c.elsewhere:
			return m + "is not in the country this job requires." + again
		case c.far:
			return m + "is farther than this job's latency limit, or not measured yet." + again
		case c.holding:
			return m + "is not on renewable power. The job waits up to 2 minutes, then runs there."
		case c.missing:
			return m + "does not have the ready-made job types installed." + again
		case c.busy:
			return m + "is busy. The job starts when it is free."
		}
		return "Waiting for machine #" + fmt.Sprint(c.target) + " to pick it up."
	}
	// Any machine will do: narrow them down and report what ran out.
	for _, step := range []struct {
		ok   func(candidate) bool
		none string
	}{
		{func(c candidate) bool { return !c.removed && !c.private && c.partner }, "No machine is available to you. Add your own, or find a partner in Marketplace."},
		{func(c candidate) bool { return !c.hold }, "The partners whose machines you use paused sharing with your company. The job starts when they go on, or on another machine."},
		{func(c candidate) bool { return !c.spotOnly }, "The machines available to you take Spot jobs only. Clone the job and choose Spot."},
		{func(c candidate) bool { return c.isolation }, "No machine available to you offers the isolation level this job requires."},
		{func(c candidate) bool { return !c.noSSH }, "No machine available to you offers SSH and web apps."},
		{func(c candidate) bool { return !c.needsList }, "The machines available to you only take jobs that say which addresses may connect. Add them on this page."},
		{func(c candidate) bool { return !c.oldAgent }, "No machine available to you can limit who connects yet: their agents are too old."},
		{func(c candidate) bool { return c.fits }, "No machine you can use is large enough (" + need + ")."},
		{func(c candidate) bool { return !c.elsewhere }, "No machine you can use is in the country this job requires."},
		{func(c candidate) bool { return !c.far }, "No machine you can use is within this job's latency limit."},
		{func(c candidate) bool { return !c.bookedOut }, "The machines that fit are booked by other companies. The job starts when one is free."},
		{func(c candidate) bool { return !c.underWork }, "The machines that fit have maintenance now or soon. The job starts when that is over, or on another machine."},
		{func(c candidate) bool { return !c.taken && !c.leaving }, "The machines that fit were taken back by their owners. The job starts when one is free."},
		{func(c candidate) bool { return c.online && !c.paused }, "The machines that fit are offline or paused."},
		{func(c candidate) bool { return c.priced }, "The machines that are online have no price yet."},
		{func(c candidate) bool { return c.price }, "The machines that are online cost more than this job's highest price."},
		{func(c candidate) bool { return !c.missing }, "No machine that fits has the ready-made job types installed."},
		{func(c candidate) bool { return !c.same }, "Checking the result needs a second machine, and none is available."},
		{func(c candidate) bool { return !c.holding }, "Waiting up to 2 minutes for a machine on renewable power."},
		{func(c candidate) bool { return c.breach == "" }, ""},
		{func(c candidate) bool { return !c.busy }, "All machines that fit are busy. The job starts when one is free."},
	} {
		var left []candidate
		for _, c := range list {
			if step.ok(c) {
				left = append(left, c)
			}
		}
		if len(left) == 0 {
			if step.none == "" {
				return "The conditions you agreed on with the owners of these machines do not allow it now. For machine #" + fmt.Sprint(list[0].node) + ": " + list[0].breach + "."
			}
			return step.none
		}
		list = left
	}
	return "Waiting for a machine to pick it up."
}
