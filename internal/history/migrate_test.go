package history

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/SevensRequiem/omen/internal/oracle"
)

// v0 copies a database written by the last omen before versioned schemas.
func v0(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "v0.db"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "h.db")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func checkV0(t *testing.T, s *Store) {
	t.Helper()
	ctx := context.Background()
	profiles, err := s.Profiles(ctx)
	want := []Profile{
		{Name: "me", Params: url.Values{"date": {"1990-05-17 14:30"}, "tz": {"America/Chicago"}, "lat": {"41.88"}, "lon": {"-87.63"}}},
		{Name: "mum", Params: url.Values{"date": {"1960-03-03"}}, Default: true},
	}
	for i := range profiles {
		if profiles[i].Rev == "" {
			t.Errorf("%s has no rev", profiles[i].Name)
		}
		profiles[i].Rev = ""
	}
	if err != nil || !reflect.DeepEqual(profiles, want) {
		t.Errorf("profiles = %+v, %v", profiles, err)
	}
	entries, err := s.List(ctx, Query{Limit: 10})
	if err != nil || len(entries) != 2 || entries[0].Text != "Tails" || entries[1].Oracle != "8ball" {
		t.Errorf("entries = %+v, %v", entries, err)
	}
	var version int
	if err := s.db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil || version != 1 {
		t.Errorf("user_version = %d, %v", version, err)
	}
}

func TestMigrateV0(t *testing.T) {
	path := v0(t)
	for range 2 {
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		checkV0(t, s)
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func rawDB(t *testing.T, path, query string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(query); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestMigrateDropsDanglingDefault(t *testing.T) {
	path := v0(t)
	rawDB(t, path, `DELETE FROM profiles WHERE name = 'mum'; INSERT INTO profiles VALUES ('zoe', '{"date":["1970-01-01"]}')`)
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.CreateProfile(context.Background(), Profile{Name: "mum", Params: url.Values{"date": {"1960-03-03"}}}); err != nil {
		t.Fatal(err)
	}
	if p, err := s.Profile(context.Background(), "mum"); err != nil || p.Default {
		t.Errorf("a new mum inherited the default: %+v, %v", p, err)
	}
}

func TestOpenAtOnce(t *testing.T) {
	for name, path := range map[string]func(*testing.T) string{
		"version 0": v0,
		"no file":   func(t *testing.T) string { return filepath.Join(t.TempDir(), "h.db") },
	} {
		t.Run(name, func(t *testing.T) {
			for range 10 {
				p := path(t)
				start := make(chan struct{})
				var wg sync.WaitGroup
				for range 6 {
					wg.Go(func() {
						<-start
						s, err := Open(p)
						if err != nil {
							t.Errorf("open: %v", err)
							return
						}
						defer s.Close()
						if _, err := s.Add(context.Background(), env("roll", "7")); err != nil {
							t.Errorf("add: %v", err)
						}
					})
				}
				close(start)
				wg.Wait()
				s, err := Open(p)
				if err != nil {
					t.Fatal(err)
				}
				if got, err := s.List(context.Background(), Query{Oracle: "roll", Limit: 10}); err != nil || len(got) != 6 {
					t.Errorf("%d entries, %v", len(got), err)
				}
				var ok string
				if err := s.db.QueryRow(`PRAGMA integrity_check`).Scan(&ok); err != nil || ok != "ok" {
					t.Errorf("integrity: %s, %v", ok, err)
				}
				_ = s.Close()
			}
		})
	}
}

func TestNewerVersionRefused(t *testing.T) {
	path := v0(t)
	rawDB(t, path, `PRAGMA user_version = 2`)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if s, err := Open(path); err == nil {
		_ = s.Close()
		t.Fatal("opened")
	} else if !strings.Contains(err.Error(), "upgrade omen") {
		t.Errorf("err = %v", err)
	}
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(before, after) {
		t.Errorf("the file changed, %v", err)
	}
}

func TestDeletedDataIsGoneFromDisk(t *testing.T) {
	path := filepath.Join(t.TempDir(), "h.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	for _, side := range []string{"SECRETONE", "SECRETTWO"} {
		if _, err := s.Add(ctx, env("flip", side)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.CreateProfile(ctx, Profile{Name: "me", Note: "SECRETNOTE", Params: url.Values{"date": {"1990-01-01"}}}); err != nil {
		t.Fatal(err)
	}
	if found, err := s.DeleteReading(ctx, 1); !found || err != nil {
		t.Errorf("delete: %v, %v", found, err)
	}
	if found, err := s.DeleteReading(ctx, 1); found || err != nil {
		t.Errorf("delete again: %v, %v", found, err)
	}
	if _, err := s.DeleteProfile(ctx, "me"); err != nil {
		t.Fatal(err)
	}
	one, note, two := onDisk(t, path, "SECRETONE"), onDisk(t, path, "SECRETNOTE"), onDisk(t, path, "SECRETTWO")
	if one || note || !two {
		t.Errorf("on disk: deleted reading %v, deleted profile %v, kept reading %v", one, note, two)
	}
	if n, err := s.ClearReadings(ctx); n != 1 || err != nil || onDisk(t, path, "SECRETTWO") {
		t.Errorf("clear: %d, %v, still on disk %v", n, err, onDisk(t, path, "SECRETTWO"))
	}
}

// onDisk looks in the database and its write-ahead log.
func onDisk(t *testing.T, path, secret string) bool {
	t.Helper()
	found := false
	for _, p := range []string{path, path + "-wal"} {
		raw, err := os.ReadFile(p)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		found = found || bytes.Contains(raw, []byte(secret))
	}
	return found
}

func TestUpgradePurgesDeletedData(t *testing.T) {
	path := v0(t)
	rawDB(t, path, `PRAGMA secure_delete = 0;
		INSERT INTO readings (at, oracle, params, result, text) VALUES ('2020-01-01T00:00:00Z', 'flip', '{}', '{}', 'SECRETOLD');
		DELETE FROM readings WHERE text = 'SECRETOLD'`)
	if !onDisk(t, path, "SECRETOLD") {
		t.Fatal("the fixture kept nothing to purge")
	}
	// A reader blocks the rebuild, so the first Open must leave it due.
	reader, err := sql.Open("sqlite", path+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	tx, err := reader.Begin()
	if err != nil {
		t.Fatal(err)
	}
	var n int
	if err := tx.QueryRow(`SELECT count(*) FROM readings`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	for _, blocked := range []bool{true, false} {
		if !blocked {
			if err := tx.Rollback(); err != nil {
				t.Fatal(err)
			}
		}
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		var pending bool
		if err := s.db.QueryRow(`SELECT EXISTS (SELECT 1 FROM settings WHERE key = 'vacuum')`).Scan(&pending); err != nil || pending != blocked {
			t.Errorf("pending = %v with blocked = %v, %v", pending, blocked, err)
		}
		if !blocked && onDisk(t, path, "SECRETOLD") {
			t.Error("deleted text survived the upgrade")
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

// A second Store stands in for the daemon: with it open the log outlives a CLI command.
func TestReplacedDataLeavesTheLog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "h.db")
	var s *Store
	for range 2 {
		st, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		s = st
	}
	ctx := context.Background()
	old := maxRows
	maxRows = 1
	defer func() { maxRows = old }()
	birth := func(name, note string) Profile {
		return Profile{Name: name, Note: note, Params: url.Values{"date": {"1990-05-17"}}}
	}
	set := func(name, note string) error { return s.SetProfile(ctx, birth(name, note)) }
	add := func(text string) error {
		_, err := s.Add(ctx, env("flip", text))
		return err
	}
	for _, c := range []struct {
		secret        string
		seed, discard func() error
	}{
		{"SECRETSET", func() error { return set("a", "SECRETSET") }, func() error { return set("a", "") }},
		{"SECRETUPDATE", func() error { return set("b", "SECRETUPDATE") },
			func() error { return s.UpdateProfile(ctx, "b", birth("b", "")) }},
		{"SECRETIMPORT", func() error { return set("c", "SECRETIMPORT") },
			func() error { return s.ImportProfiles(ctx, []Profile{birth("c", "")}, true) }},
		{"SECRETTRIM", func() error { return add("SECRETTRIM") }, func() error { return add("heads") }},
	} {
		if err := c.seed(); err != nil {
			t.Fatal(err)
		}
		if err := c.discard(); err != nil {
			t.Fatal(err)
		}
		if onDisk(t, path, c.secret) {
			t.Errorf("%s is still on disk", c.secret)
		}
	}
}

func TestListText(t *testing.T) {
	s := openStore(t)
	for _, r := range []struct {
		params url.Values
		text   string
	}{
		{url.Values{"question": {"will", "it", "Rain"}}, "50% chance"},
		{url.Values{"question": {`Élan & "verve"`}}, "505 chances"},
		{nil, `a_b \ c`},
	} {
		if _, err := s.Add(context.Background(), oracle.Envelope{Oracle: "8ball", Params: r.params, Result: reading{r.text}}); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		text string
		want []int64
	}{
		{"CHANCE", []int64{2, 1}},
		{"50%", []int64{1}},
		{"%", []int64{1}},
		{"_", []int64{3}},
		{`\`, []int64{3}},
		{"will it rain", []int64{1}},
		{`élan & "VERVE"`, []int64{2}},
		{"question", nil},
		{"' OR 1=1 --", nil},
	}
	for _, c := range cases {
		entries, err := s.List(context.Background(), Query{Text: c.text, Limit: 10})
		var got []int64
		for _, e := range entries {
			got = append(got, e.ID)
		}
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q: %v, %v, want %v", c.text, got, err, c.want)
		}
	}
}

func TestValidate(t *testing.T) {
	good := func() Profile {
		return Profile{Name: "me", Params: url.Values{"date": {"1990-05-17 14:30"}, "tz": {"America/Chicago"}}}
	}
	cases := []struct {
		name string
		edit func(*Profile)
		ok   bool
	}{
		{"plain", func(*Profile) {}, true},
		{"name of 32", func(p *Profile) { p.Name = strings.Repeat("a", 32) }, true},
		{"name of 33", func(p *Profile) { p.Name = strings.Repeat("a", 33) }, false},
		{"no name", func(p *Profile) { p.Name = "" }, false},
		{"name with a line after it", func(p *Profile) { p.Name = "me\n" }, false},
		{"label of 64", func(p *Profile) { p.Label = strings.Repeat("a", 64) }, true},
		{"label of 65", func(p *Profile) { p.Label = strings.Repeat("a", 65) }, false},
		{"escape in the label", func(p *Profile) { p.Label = "\x1b[31m" }, false},
		{"newline in the label", func(p *Profile) { p.Label = "a\nb" }, false},
		{"place of 128", func(p *Profile) { p.Place = strings.Repeat("a", 128) }, true},
		{"place of 129", func(p *Profile) { p.Place = strings.Repeat("a", 129) }, false},
		{"newline in the note", func(p *Profile) { p.Note = "a\nb" }, true},
		{"escape in the note", func(p *Profile) { p.Note = "\u009b31m" }, false},
		{"note of 1024", func(p *Profile) { p.Note = strings.Repeat("a", 1024) }, true},
		{"note of 1025", func(p *Profile) { p.Note = strings.Repeat("a", 1025) }, false},
		{"invalid UTF-8", func(p *Profile) { p.Note = "\xff" }, false},
		{"no parameters", func(p *Profile) { p.Params = nil }, false},
		{"empty date", func(p *Profile) { p.Params.Set("date", "") }, false},
		{"impossible date", func(p *Profile) { p.Params.Set("date", "1990-02-31") }, false},
		{"two dates", func(p *Profile) { p.Params.Add("date", "1991-01-01") }, false},
		{"empty list", func(p *Profile) { p.Params["tz"] = nil }, false},
		{"unknown parameter", func(p *Profile) { p.Params.Set("at", "now") }, false},
		{"profile in a profile", func(p *Profile) { p.Params.Set("profile", "") }, false},
	}
	s := openStore(t)
	for _, c := range cases {
		p := good()
		c.edit(&p)
		err := s.SetProfile(context.Background(), p)
		if c.ok && err != nil || !c.ok && !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

func TestRenameCopyDelete(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	birth := func(name string) Profile { return Profile{Name: name, Params: url.Values{"date": {"1990-05-17"}}} }
	for _, n := range []string{"me", "mum"} {
		if err := s.CreateProfile(ctx, birth(n)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.CreateProfile(ctx, birth("me")); !errors.Is(err, ErrProfileExists) {
		t.Errorf("create over one: %v", err)
	}
	if err := s.SetDefaultProfile(ctx, "me"); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateProfile(ctx, "me", birth("mum")); !errors.Is(err, ErrProfileExists) {
		t.Errorf("rename onto another: %v", err)
	}
	if err := s.UpdateProfile(ctx, "me", birth("Bad")); !errors.Is(err, ErrInvalid) {
		t.Errorf("rename to a bad name: %v", err)
	}
	if err := s.UpdateProfile(ctx, "nobody", birth("mum")); !errors.Is(err, ErrNoProfile) {
		t.Errorf("rename nobody: %v", err)
	}
	if p, err := s.Profile(ctx, "me"); err != nil || !p.Default {
		t.Fatalf("a failed rename left %+v, %v", p, err)
	}
	renamed := birth("self")
	renamed.Label = "Self"
	if err := s.UpdateProfile(ctx, "me", renamed); err != nil {
		t.Fatal(err)
	}
	if p, err := s.Profile(ctx, "self"); err != nil || !p.Default || p.Label != "Self" {
		t.Errorf("renamed = %+v, %v", p, err)
	}
	if _, err := s.Profile(ctx, "me"); !errors.Is(err, ErrNoProfile) {
		t.Errorf("the old name: %v", err)
	}
	opened, err := s.Profile(ctx, "self")
	if err != nil || opened.Rev == "" {
		t.Fatalf("no rev: %+v, %v", opened, err)
	}
	if err := s.SetDefaultProfile(ctx, "mum"); err != nil {
		t.Fatal(err)
	}
	if p, err := s.Profile(ctx, "self"); err != nil || p.Rev != opened.Rev {
		t.Errorf("the default is not part of the rev: %+v, %v", p, err)
	}
	opened.Note = "mine"
	if err := s.UpdateProfile(ctx, "self", opened); err != nil {
		t.Fatalf("with the current rev: %v", err)
	}
	opened.Note = "stale"
	if err := s.UpdateProfile(ctx, "self", opened); !errors.Is(err, ErrProfileChanged) {
		t.Errorf("with an old rev: %v", err)
	}
	if p, err := s.Profile(ctx, "self"); err != nil || p.Note != "mine" || p.Rev == opened.Rev {
		t.Errorf("a refused update left %+v, %v", p, err)
	}
	// Every other write ignores it.
	if err := s.SetProfile(ctx, opened); err != nil {
		t.Errorf("set with an old rev: %v", err)
	}
	if err := s.ImportProfiles(ctx, []Profile{opened}, true); err != nil {
		t.Errorf("import with an old rev: %v", err)
	}
	if err := s.SetDefaultProfile(ctx, "self"); err != nil {
		t.Fatal(err)
	}
	if err := s.CopyProfile(ctx, "self", "twin"); err != nil {
		t.Fatal(err)
	}
	if p, err := s.Profile(ctx, "twin"); err != nil || p.Default || p.Label != "Self" {
		t.Errorf("copy = %+v, %v", p, err)
	}
	if err := s.CopyProfile(ctx, "self", "mum"); !errors.Is(err, ErrProfileExists) {
		t.Errorf("copy onto another: %v", err)
	}
	if err := s.CopyProfile(ctx, "nobody", "new"); !errors.Is(err, ErrNoProfile) {
		t.Errorf("copy nobody: %v", err)
	}
	if found, err := s.DeleteProfile(ctx, "self"); !found || err != nil {
		t.Fatalf("delete: %v, %v", found, err)
	}
	if err := s.CreateProfile(ctx, birth("self")); err != nil {
		t.Fatal(err)
	}
	if p, err := s.Profile(ctx, "self"); err != nil || p.Default {
		t.Errorf("a new profile inherited the default: %+v, %v", p, err)
	}
}

func TestImportProfiles(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	p := func(name, date string, def bool) Profile {
		return Profile{Name: name, Params: url.Values{"date": {date}}, Default: def}
	}
	if err := s.CreateProfile(ctx, p("me", "1990-01-01", false)); err != nil {
		t.Fatal(err)
	}
	many := make([]Profile, maxProfiles)
	for i := range many {
		many[i] = p("p"+strings.Repeat("x", i%30)+string(rune('a'+i/30)), "1990-01-01", false)
	}
	for _, c := range []struct {
		name    string
		in      []Profile
		replace bool
		want    error
	}{
		{"a taken name last", []Profile{p("a", "1990-01-01", true), p("me", "1991-01-01", false)}, false, ErrProfileExists},
		{"an invalid one last", []Profile{p("a", "1990-01-01", true), p("b", "no", false)}, true, ErrInvalid},
		{"two defaults", []Profile{p("a", "1990-01-01", true), p("b", "1990-01-01", true)}, true, ErrInvalid},
		{"one name twice", []Profile{p("a", "1990-01-01", false), p("a", "1990-01-01", false)}, true, ErrInvalid},
		{"no room for the last", many, true, ErrTooManyProfiles},
		{"more than there can be", append(many, p("zz", "1990-01-01", false)), true, ErrTooManyProfiles},
	} {
		if err := s.ImportProfiles(ctx, c.in, c.replace); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
		if got, err := s.Profiles(ctx); err != nil || len(got) != 1 || got[0].Params.Get("date") != "1990-01-01" {
			t.Errorf("%s left %+v, %v", c.name, got, err)
		}
	}
	if err := s.ImportProfiles(ctx, []Profile{p("a", "1990-01-01", true), p("me", "1991-01-01", false)}, true); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Profiles(ctx); err != nil || len(got) != 2 || !got[0].Default || got[1].Default || got[1].Params.Get("date") != "1991-01-01" {
		t.Errorf("imported %+v, %v", got, err)
	}
}
