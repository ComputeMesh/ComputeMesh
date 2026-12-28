package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// CIConnection is a repository ComputeMesh watches for one account.
type CIConnection struct {
	ID       int64      `json:"id"`
	Account  *int64     `json:"-"` // nil is the operator
	Repo     string     `json:"repo"`
	Token    []byte     `json:"-"` // encrypted
	CPU      int        `json:"cpu"`
	MemMB    int        `json:"mem_mb"`
	Arch     string     `json:"arch"`
	Builds   int        `json:"builds"`
	Error    string     `json:"error"`
	Checked  *time.Time `json:"checked_at"`
	Provider string     `json:"provider"` // "github" or "gitlab"
	Runner   []byte     `json:"-"`        // GitLab runner token, encrypted
	URL      string     `json:"url"`      // self-hosted GitLab; empty is gitlab.com
}

const ciCols = `id, account_id, repo, token, cpu, mem_mb, arch, builds, error, checked_at, provider, runner, url`

func (s *Store) ciQuery(ctx context.Context, where string, args ...any) ([]CIConnection, error) {
	rows, err := s.DB.Query(ctx, `SELECT `+ciCols+` FROM ci_connections `+where+` ORDER BY id`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[CIConnection])
}

// CIConnections lists one account's repositories.
func (s *Store) CIConnections(ctx context.Context, u User) ([]CIConnection, error) {
	return s.ciQuery(ctx, `WHERE account_id IS NOT DISTINCT FROM $1`, u.ID)
}

func (s *Store) AllCIConnections(ctx context.Context) ([]CIConnection, error) {
	return s.ciQuery(ctx, "")
}

// SaveCI adds a repository, or replaces its token and size.
func (s *Store) SaveCI(ctx context.Context, c CIConnection) error {
	_, err := s.DB.Exec(ctx, `INSERT INTO ci_connections (account_id, repo, token, cpu, mem_mb, arch, provider, runner, url)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT ((COALESCE(account_id, 0)), provider, url, repo)
		DO UPDATE SET token=$3, cpu=$4, mem_mb=$5, arch=$6, runner=$8, error=''`,
		c.Account, c.Repo, c.Token, c.CPU, c.MemMB, c.Arch, c.Provider, c.Runner, c.URL)
	return err
}

// DeleteCI forgets a repository and its token.
func (s *Store) DeleteCI(ctx context.Context, u User, id int64) error {
	return s.changed(ctx, `DELETE FROM ci_connections WHERE id=$1 AND account_id IS NOT DISTINCT FROM $2`, id, u.ID)
}

// CIChecked records the outcome of a look at GitHub.
func (s *Store) CIChecked(ctx context.Context, id int64, started int, problem string) error {
	_, err := s.DB.Exec(ctx, `UPDATE ci_connections SET builds=builds+$2, error=$3, checked_at=now() WHERE id=$1`, id, started, problem)
	return err
}
