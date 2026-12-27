package history

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/SevensRequiem/omen/internal/oracle"
)

// maxProfiles bounds the table like maxRows bounds the journal.
const maxProfiles = 100

var (
	ErrNoProfile = errors.New("no such profile; list them with omen profile list")
	// ErrInvalid is wrapped with what is wrong, in words meant for whoever
	// typed it. Any other unlisted error is the database's.
	ErrInvalid         = errors.New("invalid profile")
	ErrProfileExists   = errors.New("a profile with that name already exists")
	ErrTooManyProfiles = fmt.Errorf("there is room for %d profiles; remove one first", maxProfiles)
	ErrProfileChanged  = errors.New("this profile was changed somewhere else since it was opened")
)

var profileName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// Profile is a named set of parameter values, such as one person's birth
// time and place, that fills in an oracle's parameters.
type Profile struct {
	Name   string     `json:"name"`
	Label  string     `json:"label"`
	Place  string     `json:"place"`
	Note   string     `json:"note"`
	Params url.Values `json:"params"`
	// Default marks the profile used when a cast names none. Only
	// SetDefaultProfile and ImportProfiles write it; the other writes ignore it.
	Default bool `json:"default"`
	// Rev names the stored fields as they were read, Default aside. Only
	// UpdateProfile looks at it: given one, it refuses to replace other content.
	Rev string `json:"rev,omitempty"`
}

// The default profile is the one chosen with SetDefaultProfile, or failing
// that the only profile there is.
const selectProfiles = `SELECT name, label, place, note, params, coalesce(
		name = (SELECT p.name FROM settings JOIN profiles AS p ON p.name = value WHERE key = 'default_profile'),
		(SELECT count(*) FROM profiles) = 1) AS is_default FROM profiles `

// TakesProfile reports whether o can be filled in from a profile.
func TakesProfile(o oracle.Oracle) bool {
	return slices.ContainsFunc(o.Params, func(p oracle.Param) bool { return p.Name == "profile" })
}

// Validate is the only check on a profile, and every write runs it. The values
// are the natal oracle's, so that oracle judges them.
func (p Profile) Validate() error {
	if !profileName.MatchString(p.Name) {
		return fmt.Errorf("%w: a name is 1 to 32 lowercase letters, digits, - or _, starting with a letter or digit", ErrInvalid)
	}
	for _, f := range []struct {
		name, value string
		limit       int
	}{{"label", p.Label, 64}, {"place", p.Place, 128}, {"note", p.Note, 1024}} {
		if len(f.value) > f.limit || !utf8.ValidString(f.value) || strings.ContainsFunc(f.value, func(r rune) bool {
			return unicode.IsControl(r) && (r != '\n' || f.name != "note")
		}) {
			return fmt.Errorf("%w: %s must be at most %d bytes of text without control characters", ErrInvalid, f.name, f.limit)
		}
	}
	for name, values := range p.Params {
		if name == "profile" {
			return fmt.Errorf("%w: a profile can't name another profile", ErrInvalid)
		}
		if len(values) != 1 {
			return fmt.Errorf("%w: give one value for %.40q", ErrInvalid, name)
		}
	}
	if p.Params.Get("date") == "" {
		return fmt.Errorf("%w: a birth date is required", ErrInvalid)
	}
	natal, _ := oracle.Find("natal")
	if _, err := natal.Run(p.Params); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	return nil
}

func scanProfile(row interface{ Scan(...any) error }) (Profile, error) {
	var p Profile
	var params string
	if err := row.Scan(&p.Name, &p.Label, &p.Place, &p.Note, &params, &p.Default); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			err = ErrNoProfile
		}
		return Profile{}, err
	}
	// JSON keeps the fields apart, so text can't move from one into the next.
	fields, err := json.Marshal([]string{p.Name, p.Label, p.Place, p.Note, params})
	if err != nil {
		return Profile{}, err
	}
	sum := sha256.Sum256(fields)
	p.Rev = hex.EncodeToString(sum[:16])
	return p, json.Unmarshal([]byte(params), &p.Params)
}

// Profile returns ErrNoProfile for an unknown name.
func (s *Store) Profile(ctx context.Context, name string) (Profile, error) {
	p, err := scanProfile(s.db.QueryRowContext(ctx, selectProfiles+`WHERE name = ?`, name))
	if errors.Is(err, ErrNoProfile) {
		return Profile{}, ErrNoProfile
	}
	if err != nil {
		return Profile{}, fmt.Errorf("profile read: %w", err)
	}
	return p, nil
}

// Profiles lists every profile by name.
func (s *Store) Profiles(ctx context.Context) ([]Profile, error) {
	rows, err := s.db.QueryContext(ctx, selectProfiles+`ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("profile list: %w", err)
	}
	defer rows.Close()
	out := []Profile{}
	for rows.Next() {
		p, err := scanProfile(rows)
		if err != nil {
			return nil, fmt.Errorf("profile list: %w", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("profile list: %w", err)
	}
	return out, nil
}

// write runs fn in one transaction, which holds the write lock from the start.
func (s *Store) write(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("profile write: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		for _, plain := range []error{ErrInvalid, ErrNoProfile, ErrProfileExists, ErrTooManyProfiles, ErrProfileChanged} {
			if errors.Is(err, plain) {
				return err
			}
		}
		return fmt.Errorf("profile write: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("profile write: %w", err)
	}
	return nil
}

func putProfile(ctx context.Context, tx *sql.Tx, p Profile, replace bool) error {
	if err := p.Validate(); err != nil {
		return err
	}
	var found bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM profiles WHERE name = ?)`, p.Name).Scan(&found); err != nil {
		return err
	}
	if found && !replace {
		return fmt.Errorf("%s: %w", p.Name, ErrProfileExists)
	}
	params, err := json.Marshal(p.Params)
	if err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx,
		`INSERT INTO profiles (name, label, place, note, params) SELECT ?1, ?2, ?3, ?4, ?5
		 WHERE ?6 OR (SELECT count(*) FROM profiles) < ?7
		 ON CONFLICT (name) DO UPDATE SET label = excluded.label, place = excluded.place, note = excluded.note, params = excluded.params`,
		p.Name, p.Label, p.Place, p.Note, string(params), found, maxProfiles)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrTooManyProfiles
	}
	return nil
}

func setDefault(ctx context.Context, tx *sql.Tx, name string) error {
	res, err := tx.ExecContext(ctx,
		`INSERT INTO settings (key, value) SELECT 'default_profile', name FROM profiles WHERE name = ?
		 ON CONFLICT (key) DO UPDATE SET value = excluded.value`, name)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrNoProfile
	}
	return nil
}

// CreateProfile saves a new profile, or fails with ErrProfileExists.
func (s *Store) CreateProfile(ctx context.Context, p Profile) error {
	return s.write(ctx, func(tx *sql.Tx) error { return putProfile(ctx, tx, p, false) })
}

// SetProfile saves a profile, replacing any there under its name.
func (s *Store) SetProfile(ctx context.Context, p Profile) error {
	if err := s.write(ctx, func(tx *sql.Tx) error { return putProfile(ctx, tx, p, true) }); err != nil {
		return err
	}
	s.scrub(ctx)
	return nil
}

// UpdateProfile replaces the profile oldName with p, which may have another
// name. A renamed default stays the default. With p.Rev set, a stored copy that
// no longer has that revision is ErrProfileChanged and stays as it is.
func (s *Store) UpdateProfile(ctx context.Context, oldName string, p Profile) error {
	if err := s.write(ctx, func(tx *sql.Tx) error {
		if p.Rev != "" {
			stored, err := scanProfile(tx.QueryRowContext(ctx, selectProfiles+`WHERE name = ?`, oldName))
			if err != nil {
				return err
			}
			if stored.Rev != p.Rev {
				return ErrProfileChanged
			}
		}
		return replaceProfile(ctx, tx, oldName, p)
	}); err != nil {
		return err
	}
	s.scrub(ctx)
	return nil
}

// RenameProfile reads and writes in one transaction, so an edit made meanwhile
// is not undone. A renamed default stays the default.
func (s *Store) RenameProfile(ctx context.Context, from, to string) error {
	if err := s.write(ctx, func(tx *sql.Tx) error {
		p, err := scanProfile(tx.QueryRowContext(ctx, selectProfiles+`WHERE name = ?`, from))
		if err != nil {
			return err
		}
		p.Name = to
		return replaceProfile(ctx, tx, from, p)
	}); err != nil {
		return err
	}
	s.scrub(ctx)
	return nil
}

func replaceProfile(ctx context.Context, tx *sql.Tx, oldName string, p Profile) error {
	res, err := tx.ExecContext(ctx, `DELETE FROM profiles WHERE name = ?`, oldName)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrNoProfile
	}
	if err := putProfile(ctx, tx, p, false); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE settings SET value = ? WHERE key = 'default_profile' AND value = ?`, p.Name, oldName)
	return err
}

// CopyProfile saves a new profile named to with everything from holds. The
// copy is never the default.
func (s *Store) CopyProfile(ctx context.Context, from, to string) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		p, err := scanProfile(tx.QueryRowContext(ctx, selectProfiles+`WHERE name = ?`, from))
		if err != nil {
			return err
		}
		p.Name = to
		return putProfile(ctx, tx, p, false)
	})
}

// DeleteProfile reports whether the profile existed. Removing the default
// forgets the choice too, or a later profile of that name would inherit it.
func (s *Store) DeleteProfile(ctx context.Context, name string) (bool, error) {
	var n int64
	err := s.write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM profiles WHERE name = ?`, name)
		if err != nil {
			return err
		}
		if n, err = res.RowsAffected(); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM settings WHERE key = 'default_profile' AND value = ?`, name)
		return err
	})
	if err != nil {
		return false, err
	}
	s.scrub(ctx)
	return n > 0, nil
}

// SetDefaultProfile picks the profile used when a cast names none.
func (s *Store) SetDefaultProfile(ctx context.Context, name string) error {
	return s.write(ctx, func(tx *sql.Tx) error { return setDefault(ctx, tx, name) })
}

// ImportProfiles saves all of ps or none. Without replace, a name already
// taken is ErrProfileExists. One entry may be marked as the default and
// becomes it.
func (s *Store) ImportProfiles(ctx context.Context, ps []Profile, replace bool) error {
	// Checked before anything is validated, since that casts a chart for each.
	if len(ps) > maxProfiles {
		return ErrTooManyProfiles
	}
	def, seen := "", map[string]bool{}
	for _, p := range ps {
		if seen[p.Name] {
			return fmt.Errorf("%w: %.40q is listed twice", ErrInvalid, p.Name)
		}
		seen[p.Name] = true
		if p.Default {
			if def != "" {
				return fmt.Errorf("%w: only one profile can be the default", ErrInvalid)
			}
			def = p.Name
		}
		if err := p.Validate(); err != nil {
			return fmt.Errorf("%.40q: %w", p.Name, err)
		}
	}
	err := s.write(ctx, func(tx *sql.Tx) error {
		for _, p := range ps {
			if err := putProfile(ctx, tx, p, replace); err != nil {
				return err
			}
		}
		if def == "" {
			return nil
		}
		return setDefault(ctx, tx, def)
	})
	if err == nil && replace {
		s.scrub(ctx)
	}
	return err
}

// ApplyProfile fills v from a saved profile, for the parameters o declares
// and v doesn't already give. A profile parameter in v names the profile, and
// an unknown name is ErrNoProfile. Without one the default profile is used,
// but only when v leaves out o's positional parameter: a birth date typed
// out is someone else's chart and must not pick up the default's birthplace. It
// does nothing for an oracle that takes no profile, which leaves a stray
// profile parameter for Run to reject.
func (s *Store) ApplyProfile(ctx context.Context, o oracle.Oracle, v url.Values) error {
	named := v.Has("profile")
	if !TakesProfile(o) || !named && v.Has(o.Positional) {
		return nil
	}
	where, args := `WHERE is_default`, []any(nil)
	if named {
		where, args = `WHERE name = ?`, []any{v.Get("profile")}
	}
	saved, err := scanProfile(s.db.QueryRowContext(ctx, selectProfiles+where, args...))
	if errors.Is(err, ErrNoProfile) {
		if named {
			return ErrNoProfile
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("profile read: %w", err)
	}
	v.Del("profile")
	for _, p := range o.Params {
		if saved.Params.Has(p.Name) && !v.Has(p.Name) {
			v[p.Name] = saved.Params[p.Name]
		}
	}
	return nil
}
