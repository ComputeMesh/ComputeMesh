package store

import "context"

// SetNetwork records how the internet sees a machine: its public address, "" if
// it has none, whether that address is the machine's own, and whether an SSH
// server runs on it.
func (s *Store) SetNetwork(ctx context.Context, node int64, ip string, direct, ssh bool) error {
	_, err := s.DB.Exec(ctx, `UPDATE nodes SET public_ip=$2, public_direct=$3, host_ssh=$4
		WHERE id=$1 AND (public_ip<>$2 OR public_direct<>$3 OR host_ssh<>$4)`, node, ip, direct, ssh)
	return err
}

// AskReach asks for a check of whether a port on the owner's machine can be
// reached from outside. The machine sees it with its next heartbeat.
func (s *Store) AskReach(ctx context.Context, u User, node int64, port int) error {
	if !manages(u) {
		return ErrNotFound
	}
	return s.changed(ctx, `UPDATE nodes SET reach_ask=$3, reach_asked=now(), reach_result='', reach_ssh=false, reach_open='{}', reach_at=NULL
		WHERE id=$1 AND NOT removed AND account_id IS NOT DISTINCT FROM $2::bigint`, node, u.ID, port)
}

// ReachAsked is the port the owner wants checked now; 0 is none.
func (s *Store) ReachAsked(ctx context.Context, node int64) (port int, err error) {
	err = s.DB.QueryRow(ctx, `SELECT CASE WHEN reach_asked > now() - interval '1 minute' THEN reach_ask ELSE 0 END FROM nodes WHERE id=$1`, node).Scan(&port)
	return port, err
}

// TakeReach uses up the owner's request, so each one leads to one check only.
func (s *Store) TakeReach(ctx context.Context, node int64, port int) error {
	return s.changed(ctx, `UPDATE nodes SET reach_ask=0 WHERE id=$1 AND reach_ask=$2 AND $2 > 0
		AND reach_asked > now() - interval '1 minute'`, node, port)
}

// SetReach records what a check found.
func (s *Store) SetReach(ctx context.Context, node int64, port int, result string, ssh bool, open []int) error {
	_, err := s.DB.Exec(ctx, `UPDATE nodes SET reach_port=$2, reach_result=$3, reach_ssh=$4, reach_open=$5, reach_at=now() WHERE id=$1`, node, port, result, ssh, open)
	return err
}
