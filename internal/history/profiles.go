package history

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"

	"github.com/SevensRequiem/omen/internal/oracle"
)

// maxProfiles bounds the table like maxRows bounds the journal.
const maxProfiles = 100

var ErrNoProfile = errors.New("no such profile; list them with omen profile list")

// Profile is a named set of parameter values, such as one person's birth
// time and place, that fills in an oracle's parameters.
type Profile struct {
	Name   string     `json:"name"`
	Params url.Values `json:"params"`
	// Default marks the profile used when a cast names none.
	Default bool `json:"default"`
}

// The default profile is the one chosen with SetDefaultProfile, or failing
// that the only profile there is.
const defaultProfile = `SELECT name, params FROM profiles WHERE name = (SELECT value FROM settings WHERE key = 'default_profile')
	UNION ALL SELECT name, params FROM profiles WHERE (SELECT count(*) FROM profiles) = 1 LIMIT 1`

// TakesProfile reports whether o can be filled in from a profile.
func TakesProfile(o oracle.Oracle) bool {
	return slices.ContainsFunc(o.Params, func(p oracle.Param) bool { return p.Name == "profile" })
}

// SetDefaultProfile picks the profile used when a cast names none.
func (s *Store) SetDefaultProfile(ctx context.Context, name string) error {
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO settings (key, value) SELECT 'default_profile', name FROM profiles WHERE name = ?
		 ON CONFLICT (key) DO UPDATE SET value = excluded.value`, name)
	if err != nil {
		return fmt.Errorf("profile default: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("profile default: %w", err)
	} else if n == 0 {
		return ErrNoProfile
	}
	return nil
}

// SetProfile saves or replaces a profile. The caller has validated the name
// and the values.
func (s *Store) SetProfile(ctx context.Context, p Profile) error {
	params, err := json.Marshal(p.Params)
	if err != nil {
		return fmt.Errorf("profile params: %w", err)
	}
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO profiles (name, params) SELECT ?1, ?2
		 WHERE (SELECT count(*) FROM profiles) < ?3 OR EXISTS (SELECT 1 FROM profiles WHERE name = ?1)
		 ON CONFLICT (name) DO UPDATE SET params = excluded.params`,
		p.Name, string(params), maxProfiles)
	if err != nil {
		return fmt.Errorf("profile set: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("profile set: %w", err)
	} else if n == 0 {
		return fmt.Errorf("there are already %d profiles; remove one first", maxProfiles)
	}
	return nil
}

func (s *Store) Profiles(ctx context.Context) ([]Profile, error) {
	var def, unused string
	if err := s.db.QueryRowContext(ctx, defaultProfile).Scan(&def, &unused); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("profile list: %w", err)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT name, params FROM profiles ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("profile list: %w", err)
	}
	defer rows.Close()
	out := []Profile{}
	for rows.Next() {
		var p Profile
		var params string
		if err := rows.Scan(&p.Name, &params); err != nil {
			return nil, fmt.Errorf("profile list: %w", err)
		}
		if err := json.Unmarshal([]byte(params), &p.Params); err != nil {
			return nil, fmt.Errorf("profile %s: %w", p.Name, err)
		}
		p.Default = p.Name == def
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("profile list: %w", err)
	}
	return out, nil
}

// DeleteProfile reports whether the profile existed.
func (s *Store) DeleteProfile(ctx context.Context, name string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM profiles WHERE name = ?`, name)
	if err != nil {
		return false, fmt.Errorf("profile delete: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("profile delete: %w", err)
	}
	return n > 0, nil
}

// ApplyProfile fills v from a saved profile, for the parameters o declares
// and v doesn't already give. A profile parameter in v names the profile, and
// an unknown name is ErrNoProfile. Without one the default profile is used,
// but only when v leaves out o's positional parameter: a birth date typed
// out is someone else's chart and must not pick up the default's birthplace. It
// does nothing for an oracle that takes no profile, which leaves a stray
// profile parameter for Run to reject.
func (s *Store) ApplyProfile(ctx context.Context, o oracle.Oracle, v url.Values) error {
	if !TakesProfile(o) {
		return nil
	}
	named := v.Has("profile")
	var name, params string
	var err error
	if named {
		err = s.db.QueryRowContext(ctx, `SELECT params FROM profiles WHERE name = ?`, v.Get("profile")).Scan(&params)
	} else {
		err = s.db.QueryRowContext(ctx, defaultProfile).Scan(&name, &params)
	}
	if errors.Is(err, sql.ErrNoRows) {
		if named {
			return ErrNoProfile
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("profile read: %w", err)
	}
	saved := url.Values{}
	if err := json.Unmarshal([]byte(params), &saved); err != nil {
		return fmt.Errorf("profile read: %w", err)
	}
	if !named && v.Has(o.Positional) {
		return nil
	}
	v.Del("profile")
	for _, p := range o.Params {
		if saved.Has(p.Name) && !v.Has(p.Name) {
			v[p.Name] = saved[p.Name]
		}
	}
	return nil
}
