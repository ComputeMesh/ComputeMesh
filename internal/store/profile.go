package store

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"

	"github.com/jackc/pgx/v5"
)

// Profile is what a company states about itself. Others see a change only after
// the company and the operator both agreed to it.
type Profile struct {
	Name      string `json:"name"` // shown instead of the short name; "" shows that
	LegalName string `json:"legal_name"`
	Website   string `json:"website"`
	Location  string `json:"location"` // the city
	Country   string `json:"country"`  // two letters
	Contact   string `json:"contact"`
	About     string `json:"about"`
}

// ProfileChange waits for the side that did not suggest it.
type ProfileChange struct {
	Profile  Profile `json:"profile"`
	Operator bool    `json:"operator"` // suggested by the operator; otherwise by the company
	Note     string  `json:"note"`     // why, from the operator
	Hash     string  `json:"hash,omitempty"`
}

// CompanyProfile is a company as the operator sees it.
type CompanyProfile struct {
	ID      int64          `json:"id"`
	Name    string         `json:"name"`
	Profile Profile        `json:"profile"`
	Change  *ProfileChange `json:"change"`
}

var (
	ErrNameTaken = errors.New("another company already has this name, or one that looks the same")
	ErrStale     = errors.New("this has changed in the meantime: read it again")
)

// profileChange is the change that waits for an account (a), or NULL.
const profileChange = `a.profile_new || jsonb_build_object('hash', md5(a.profile_new::text))`

// profileNow is the public profile of an account (a). The description in the
// marketplace counts, where there is one.
const profileNow = `a.profile || COALESCE((SELECT jsonb_build_object('about', v.about) FROM listings v WHERE v.account_id=a.id AND v.about <> ''), '{}')`

// SuggestProfile keeps a change until the other side has answered. Suggesting
// what is public already takes one's own suggestion back.
func (s *Store) SuggestProfile(ctx context.Context, account int64, c ProfileChange) error {
	c.Hash = ""
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var now Profile
		var waits *ProfileChange
		err := tx.QueryRow(ctx, `SELECT `+profileNow+`, a.profile_new FROM accounts a WHERE id=$1 AND external_id LIKE 'company:%' FOR UPDATE`, account).Scan(&now, &waits)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		switch {
		case waits != nil && waits.Profile == c.Profile:
			return nil
		case now == c.Profile:
			// Saving a form without changes does not answer the other side.
			if waits != nil && waits.Operator == c.Operator {
				_, err = tx.Exec(ctx, `UPDATE accounts SET profile_new=NULL WHERE id=$1`, account)
			}
			return err
		}
		if err := nameFree(ctx, tx, account, c.Profile.Name); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE accounts SET profile_new=$2 WHERE id=$1`, account, c); err != nil || !c.Operator {
			return err
		}
		return tellProfile(ctx, tx, account, "The operator suggests a change to your company profile", "Nothing changes until you accept it.", c.Note)
	})
}

// AnswerProfile publishes a change the other side suggested, or drops it. The
// hash makes sure it is still the one that was read.
func (s *Store) AnswerProfile(ctx context.Context, account int64, operator bool, hash string, accept bool, note string) error {
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var c ProfileChange
		err := tx.QueryRow(ctx, `SELECT profile_new FROM accounts WHERE id=$1 AND md5(profile_new::text)=$2 AND (profile_new->>'operator')::boolean <> $3 FOR UPDATE`, account, hash, operator).Scan(&c)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrStale
		}
		if err != nil {
			return err
		}
		if accept {
			if err := nameFree(ctx, tx, account, c.Profile.Name); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE accounts SET profile=$2 WHERE id=$1`, account, c.Profile); err != nil {
				return err
			}
			// The marketplace shows the listing's own copy of the description.
			if _, err := tx.Exec(ctx, `UPDATE listings SET about=$2 WHERE account_id=$1`, account, c.Profile.About); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE accounts SET profile_new=NULL WHERE id=$1`, account); err != nil || !operator {
			return err
		}
		if accept {
			return tellProfile(ctx, tx, account, "Your new company profile is published", "The operator accepted your changes.", note)
		}
		return tellProfile(ctx, tx, account, "Your company profile was not changed", "The operator did not accept your changes. Others still see the old details.", note)
	})
	if err != nil || !accept {
		return err
	}
	return s.loadNames(ctx)
}

func tellProfile(ctx context.Context, tx pgx.Tx, account int64, title, text, note string) error {
	if note != "" {
		text += " The operator says: " + note
	}
	_, err := tx.Exec(ctx, `INSERT INTO notices (account_id, node_id, kind, title, text, mailed) VALUES ($1, 0, 'profile', $2, $3, false)`, account, title, text)
	return err
}

// Profiles are all companies, for the operator; those with a change come first.
func (s *Store) Profiles(ctx context.Context) ([]CompanyProfile, error) {
	rows, err := s.DB.Query(ctx, `SELECT a.id, a.name, `+profileNow+`, `+profileChange+` FROM accounts a WHERE a.external_id LIKE 'company:%' ORDER BY a.profile_new IS NULL, a.name`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[CompanyProfile])
}

// NameFree refuses a name that would make a new company look like another one.
func (s *Store) NameFree(ctx context.Context, name string) error {
	return nameFree(ctx, s.DB, 0, name)
}

func nameFree(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, account int64, name string) error {
	if name == "" {
		return nil
	}
	rows, err := q.Query(ctx, `SELECT name, COALESCE(profile->>'name', '') FROM accounts WHERE id<>$1 AND external_id LIKE 'company:%'`, account)
	if err != nil {
		return err
	}
	var short, shown string
	_, err = pgx.ForEachRow(rows, []any{&short, &shown}, func() error {
		for _, other := range []string{short, plainLabel(short), shown} {
			if alike(other) == alike(name) {
				return ErrNameTaken
			}
		}
		return nil
	})
	return err
}

// alike ignores what people overlook in a name: case, spaces, dots and hyphens.
func alike(name string) string {
	return strings.NewReplacer(" ", "", ".", "", "-", "", ",", "").Replace(strings.ToLower(name))
}

// shown holds the names companies chose, by short name, for emails and notices.
var shown atomic.Pointer[map[string]string]

func (s *Store) loadNames(ctx context.Context) error {
	rows, err := s.DB.Query(ctx, `SELECT name, profile->>'name' FROM accounts WHERE external_id LIKE 'company:%' AND profile->>'name' <> ''`)
	if err != nil {
		return err
	}
	names := map[string]string{}
	var short, name string
	if _, err := pgx.ForEachRow(rows, []any{&short, &name}, func() error { names[short] = name; return nil }); err != nil {
		return err
	}
	shown.Store(&names)
	return nil
}
