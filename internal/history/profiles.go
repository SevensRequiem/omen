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

// ApplyProfile replaces v's profile parameter with the saved values, for the
// parameters o declares and v doesn't already give. It does nothing unless v
// asks for a profile and o takes one, which leaves a stray profile parameter
// for Run to reject. An unknown name is ErrNoProfile.
func (s *Store) ApplyProfile(ctx context.Context, o oracle.Oracle, v url.Values) error {
	if !v.Has("profile") || !slices.ContainsFunc(o.Params, func(p oracle.Param) bool { return p.Name == "profile" }) {
		return nil
	}
	var params string
	err := s.db.QueryRowContext(ctx, `SELECT params FROM profiles WHERE name = ?`, v.Get("profile")).Scan(&params)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNoProfile
	}
	if err != nil {
		return fmt.Errorf("profile read: %w", err)
	}
	saved := url.Values{}
	if err := json.Unmarshal([]byte(params), &saved); err != nil {
		return fmt.Errorf("profile read: %w", err)
	}
	v.Del("profile")
	for _, p := range o.Params {
		if saved.Has(p.Name) && !v.Has(p.Name) {
			v[p.Name] = saved[p.Name]
		}
	}
	return nil
}
