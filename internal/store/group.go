package store

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	mathrand "math/rand/v2"
	"time"

	"github.com/jackc/pgx/v5"
)

// A provider names a group of machines that stand in one private network. Their
// agents then check that they really reach each other there. The check never
// involves a job, and private addresses are deleted when it is over.

const (
	MaxGroup  = 50 // machines
	linkCheck = `interval '2 minutes'`
)

var (
	ErrGroupSmall = errors.New("a check needs at least two machines in the group")
	ErrGroupBusy  = errors.New("a check of this group is going on")
)

// Link is what one machine found when it connected to another.
type Link struct {
	ID   int64   `json:"id"` // the other
	OK   bool    `json:"ok"`
	MS   float64 `json:"ms"`
	Mbps float64 `json:"mbps"` // 0: not measured
}

// GroupPeer is another machine of the group that waits to be reached.
type GroupPeer struct {
	ID        int64
	Addresses []string
	Speed     bool // measure it: one machine to the next, not all at once
}

// SetGroup puts exactly these of the company's machines in the group of that
// name. A machine is in one group at most; no machines ends the group.
func (s *Store) SetGroup(ctx context.Context, u User, name string, nodes []int64) error {
	if !manages(u) {
		return ErrNotFound
	}
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var found int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM (SELECT id FROM nodes WHERE id=ANY($1) AND NOT removed AND account_id IS NOT DISTINCT FROM $2::bigint ORDER BY id FOR UPDATE) n`,
			nodes, u.ID).Scan(&found); err != nil {
			return err
		}
		if found != len(nodes) {
			return ErrNotFound
		}
		// What was found out holds for the machines as they were together.
		_, err := tx.Exec(ctx, `WITH old AS (SELECT DISTINCT pool FROM nodes WHERE pool<>'' AND account_id IS NOT DISTINCT FROM $2::bigint AND (pool=$3 OR id=ANY($1)))
			UPDATE nodes SET pool = CASE WHEN id=ANY($1) THEN $3 WHEN pool=$3 THEN '' ELSE pool END,
				links=NULL, link_asked=NULL, link_word='', link_addresses=NULL, link_group=0
			WHERE account_id IS NOT DISTINCT FROM $2::bigint AND NOT removed AND (id=ANY($1) OR pool IN (SELECT pool FROM old))`, nodes, u.ID, name)
		return err
	})
}

// CheckGroup asks the machines of a group to find out whether they reach each other.
func (s *Store) CheckGroup(ctx context.Context, u User, name string) error {
	if !manages(u) || name == "" {
		return ErrNotFound
	}
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT COALESCE(link_asked > now() - interval '15 seconds', false) FROM nodes
			WHERE pool=$1 AND account_id IS NOT DISTINCT FROM $2::bigint AND NOT removed ORDER BY id FOR UPDATE`, name, u.ID)
		if err != nil {
			return err
		}
		busy, err := pgx.CollectRows(rows, pgx.RowTo[bool])
		switch {
		case err != nil:
			return err
		case len(busy) == 0:
			return ErrNotFound
		case len(busy) < 2:
			return ErrGroupSmall
		case busy[0]:
			return ErrGroupBusy
		}
		// The number stays the same when a group is checked again.
		_, err = tx.Exec(ctx, `UPDATE nodes SET link_asked=now(), link_word=$3, link_addresses=NULL, links='[]',
				link_group=COALESCE((SELECT max(link_group) FROM nodes WHERE pool=$1 AND account_id IS NOT DISTINCT FROM $2::bigint AND NOT removed AND link_group>0), $4)
			WHERE pool=$1 AND account_id IS NOT DISTINCT FROM $2::bigint AND NOT removed`, name, u.ID, rand.Text(), 10000+mathrand.IntN(90000))
		return err
	})
}

// GroupOrder is what a machine has to do for a check of its group; "" is nothing.
func (s *Store) GroupOrder(ctx context.Context, node int64) (word string, peers []GroupPeer, err error) {
	var account *int64
	var pool string
	err = s.DB.QueryRow(ctx, `SELECT CASE WHEN link_asked > now() - `+linkCheck+` THEN link_word ELSE '' END, account_id, pool FROM nodes WHERE id=$1`, node).Scan(&word, &account, &pool)
	if err != nil || word == "" {
		return "", nil, err
	}
	rows, err := s.DB.Query(ctx, `SELECT id, link_addresses FROM nodes WHERE pool=$1 AND account_id IS NOT DISTINCT FROM $2::bigint AND NOT removed AND link_word=$3 AND id<>$4 ORDER BY id`, pool, account, word, node)
	if err != nil {
		return "", nil, err
	}
	next := -1
	var p GroupPeer
	_, err = pgx.ForEachRow(rows, []any{&p.ID, &p.Addresses}, func() error {
		if next < 0 && p.ID > node {
			next = len(peers)
		}
		peers = append(peers, p)
		return nil
	})
	if len(peers) > 0 {
		peers[max(next, 0)].Speed = true // the last measures to the first
	}
	return word, peers, err
}

// SetLinkAddresses is a machine saying where the others can reach it for this check.
func (s *Store) SetLinkAddresses(ctx context.Context, node int64, word string, addresses []string) error {
	return s.changed(ctx, `UPDATE nodes SET link_addresses=$3 WHERE id=$1 AND link_word=$2 AND $2<>'' AND link_asked > now() - `+linkCheck, node, word, addresses)
}

// AddLinks records what a machine found about others of its group.
func (s *Store) AddLinks(ctx context.Context, node int64, word string, found []Link) error {
	for i := range found { // JSON has no such numbers, and nobody such a network
		found[i].MS, found[i].Mbps = min(max(found[i].MS, 0), 60000), min(max(found[i].Mbps, 0), 10_000_000)
	}
	text, err := json.Marshal(found)
	if err != nil {
		return err
	}
	return s.changed(ctx, `UPDATE nodes n SET links = (SELECT COALESCE(jsonb_agg(l), '[]') FROM jsonb_array_elements(n.links) l
				WHERE NOT EXISTS (SELECT 1 FROM jsonb_array_elements($3::jsonb) f WHERE f->'id' = l->'id'))
			|| (SELECT COALESCE(jsonb_agg(f), '[]') FROM jsonb_array_elements($3::jsonb) f
				WHERE EXISTS (SELECT 1 FROM nodes m WHERE m.id=(f->>'id')::bigint AND m.id<>n.id AND m.link_word=$2))
		WHERE id=$1 AND link_word=$2 AND $2<>'' AND link_asked > now() - `+linkCheck, node, word, string(text))
}

// ForgetLinks deletes the private addresses of checks that are over.
func (s *Store) ForgetLinks(ctx context.Context) error {
	_, err := s.DB.Exec(ctx, `UPDATE nodes SET link_word='', link_addresses=NULL WHERE link_word<>'' AND link_asked < now() - `+linkCheck)
	return err
}

// Connected is what consumers learn about a machine's private network.
type Connected struct {
	Group int64     `json:"group"`          // the same number for machines that all reach each other; no machine's own
	Size  int       `json:"size,omitempty"` // for the owner only: it counts machines that are not shared
	MS    float64   `json:"ms"`             // the slowest
	Mbps  float64   `json:"mbps"`           // the slowest measured, each to one other; 0 if one was not measured
	At    time.Time `json:"at"`
	Jobs  bool      `json:"jobs"` // this machine can connect jobs with others over it
}

// connected is that for a machine n: every machine of its group reached every
// other one in the last check. NULL otherwise. No name and no address is told.
const connected = `(SELECT jsonb_build_object('group', max(m.link_group), 'size', count(*), 'ms', max(x.ms), 'mbps', min(COALESCE(x.mbps, 0)), 'at', max(m.link_asked), 'jobs', n.wires)
	FROM nodes m, LATERAL (SELECT count(*) FILTER (WHERE (l->>'ok')::boolean AND EXISTS (SELECT 1 FROM nodes o WHERE o.id=(l->>'id')::bigint AND o.pool=n.pool AND NOT o.removed)) AS good, max((l->>'ms')::float8) AS ms, min(NULLIF((l->>'mbps')::float8, 0)) AS mbps
		FROM jsonb_array_elements(COALESCE(m.links, '[]')) l) x
	WHERE n.pool<>'' AND m.pool=n.pool AND m.account_id IS NOT DISTINCT FROM n.account_id AND NOT m.removed
	HAVING count(*) > 1 AND bool_and(x.good = (SELECT count(*) - 1 FROM nodes o WHERE o.pool=n.pool AND o.account_id IS NOT DISTINCT FROM n.account_id AND NOT o.removed)))`
