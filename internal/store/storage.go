package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// Storage is an account's own bucket. Secret is stored encrypted.
type Storage struct {
	Endpoint  string `json:"endpoint"`
	Region    string `json:"region"`
	Bucket    string `json:"bucket"`
	AccessKey string `json:"access_key"`
	Secret    []byte `json:"-"`
}

// StorageOf returns the bucket connected to an account; nil is the operator.
func (s *Store) StorageOf(ctx context.Context, account *int64) (Storage, error) {
	var c Storage
	err := s.DB.QueryRow(ctx, `SELECT endpoint, region, bucket, access_key, secret FROM storage
		WHERE COALESCE(account_id, 0) = COALESCE($1::bigint, 0)`, account).Scan(&c.Endpoint, &c.Region, &c.Bucket, &c.AccessKey, &c.Secret)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, ErrNotFound
	}
	return c, err
}

func (s *Store) SaveStorage(ctx context.Context, account *int64, c Storage) error {
	_, err := s.DB.Exec(ctx, `INSERT INTO storage (account_id, endpoint, region, bucket, access_key, secret)
		VALUES ($1,$2,$3,$4,$5,$6) ON CONFLICT ((COALESCE(account_id, 0))) DO UPDATE
		SET endpoint=$2, region=$3, bucket=$4, access_key=$5, secret=$6`, account, c.Endpoint, c.Region, c.Bucket, c.AccessKey, c.Secret)
	return err
}

// ErrStorageInUse means unfinished jobs still read or write the bucket.
var ErrStorageInUse = errors.New("wait for, or cancel, the jobs that use your storage before disconnecting it")

// RemoveStorage forgets the bucket, unless a job still needs it.
func (s *Store) RemoveStorage(ctx context.Context, account *int64) error {
	var used bool
	err := s.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM jobs WHERE COALESCE(account_id, 0) = COALESCE($1::bigint, 0)
		AND state IN ('pending','assigned','running') AND (input_object <> '' OR output_object <> ''))`, account).Scan(&used)
	if err != nil {
		return err
	}
	if used {
		return ErrStorageInUse
	}
	_, err = s.DB.Exec(ctx, `DELETE FROM storage WHERE COALESCE(account_id, 0) = COALESCE($1::bigint, 0)`, account)
	return err
}
