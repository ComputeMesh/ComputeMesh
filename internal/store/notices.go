package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// Alert is something a customer should know about a machine they use.
type Alert struct {
	ID      int64     `json:"id"`
	NodeID  int64     `json:"node_id"`
	Kind    string    `json:"kind"`
	Title   string    `json:"title"` // "": the kind says it
	Text    string    `json:"text"`
	Created time.Time `json:"created_at"`
	Read    bool      `json:"read"`
}

// PriceChange is a raised price waiting for the customer's yes. Until then they
// pay Price, not NewPrice.
type PriceChange struct {
	NodeID   int64 `json:"node_id"`
	Price    int64 `json:"price"`
	Spot     int64 `json:"spot_price"`
	NewPrice int64 `json:"new_price"`
	NewSpot  int64 `json:"new_spot_price"`
}

// Alerts returns the account's latest notices and the prices waiting for it.
func (s *Store) Alerts(ctx context.Context, u User) ([]Alert, []PriceChange, error) {
	rows, err := s.DB.Query(ctx, `SELECT id, node_id, kind, title, text, created_at, read_at IS NOT NULL
		FROM notices WHERE account_id=$1 ORDER BY id DESC LIMIT 50`, u.ID)
	if err != nil {
		return nil, nil, err
	}
	notices, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Alert])
	if err != nil {
		return nil, nil, err
	}
	rows, err = s.DB.Query(ctx, `SELECT a.node_id, a.price, a.spot, n.price, COALESCE(NULLIF(n.spot_price, 0), n.price)
		FROM agreed_prices a JOIN nodes n ON n.id=a.node_id
		JOIN accounts c ON c.id=a.account_id
		JOIN partners p ON p.owner=n.account_id AND p.accepted AND c.external_id = 'company:' || p.company
		WHERE a.account_id=$1 AND NOT n.removed ORDER BY a.node_id`, u.ID)
	if err != nil {
		return nil, nil, err
	}
	changes, err := pgx.CollectRows(rows, pgx.RowToStructByPos[PriceChange])
	return notices, changes, err
}

// ReadAlerts marks one of the account's notices as seen, or all of them with id 0.
func (s *Store) ReadAlerts(ctx context.Context, u User, id int64) error {
	_, err := s.DB.Exec(ctx, `UPDATE notices SET read_at=now() WHERE account_id=$1 AND read_at IS NULL AND (id=$2 OR $2=0)`, u.ID, id)
	return err
}

// AcceptPrice agrees to a machine's new price. It commits the company's money,
// so it takes someone who manages it. The price must still be the one shown.
func (s *Store) AcceptPrice(ctx context.Context, u User, node, price, spot int64) error {
	if !manages(u) {
		return ErrNotFound
	}
	return s.changed(ctx, `DELETE FROM agreed_prices a USING nodes n WHERE a.account_id=$1 AND a.node_id=$2 AND n.id=a.node_id
		AND n.price=$3 AND COALESCE(NULLIF(n.spot_price, 0), n.price)=$4`, u.ID, node, price, spot)
}
