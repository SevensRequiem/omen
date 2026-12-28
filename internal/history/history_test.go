package history

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/SevensRequiem/omen/internal/oracle"
)

type reading struct {
	Side string `json:"side"`
}

func (r reading) Text() string { return r.Side + "\nsecond line" }

// openStore needs the sqlite driver registered (blank import in this package).
func openStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "sub", "history.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func env(name, side string) oracle.Envelope {
	return oracle.Envelope{Oracle: name, At: time.Now().UTC(), Params: url.Values{"q": {"will it"}}, Result: reading{side}}
}

func TestRoundTrip(t *testing.T) {
	s := openStore(t)
	in := env("flip", "Heads")
	id, err := s.Add(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.List(context.Background(), Query{Limit: 10})
	if err != nil || len(got) != 1 {
		t.Fatalf("List = %v, %v", got, err)
	}
	e := got[0]
	if e.ID != id || e.Oracle != "flip" || !e.At.Equal(in.At) || e.Params.Get("q") != "will it" || e.Text != "Heads\nsecond line" {
		t.Errorf("entry = %+v", e)
	}
	var r reading
	if err := json.Unmarshal(e.Result, &r); err != nil || r.Side != "Heads" {
		t.Errorf("result = %s, %v", e.Result, err)
	}
}

func TestKeepsMoonVoidNote(t *testing.T) {
	s := openStore(t)
	in := env("tarot", "The Tower")
	in.MoonVoid = &oracle.VoidPeriod{End: time.Date(2026, 1, 2, 13, 9, 0, 0, time.UTC), Enters: "Cancer"}
	if _, err := s.Add(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Add(context.Background(), env("tarot", "The Sun")); err != nil {
		t.Fatal(err)
	}
	got, err := s.List(context.Background(), Query{Text: "void of course", Limit: 10})
	if err != nil || len(got) != 1 || got[0].Text != in.Text() {
		t.Errorf("List = %+v, %v; want only %q", got, err, in.Text())
	}
}

func TestOpenPermissions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a", "h.db")
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	for p, want := range map[string]os.FileMode{filepath.Dir(path): 0o700, path: 0o600} {
		fi, err := os.Stat(p)
		if err != nil || fi.Mode().Perm() != want {
			t.Errorf("%s: %v, %v want %v", p, fi, err, want)
		}
	}
}

func TestListOrderFilterLimit(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	for _, n := range []string{"flip", "roll", "flip", "roll", "flip"} {
		if _, err := s.Add(ctx, env(n, n)); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		name   string
		oracle string
		before int64
		limit  int
		want   []int64
	}{
		{"all newest first", "", 0, 10, []int64{5, 4, 3, 2, 1}},
		{"limit", "", 0, 2, []int64{5, 4}},
		{"filter", "flip", 0, 10, []int64{5, 3, 1}},
		{"filter and limit", "roll", 0, 1, []int64{4}},
		{"no match", "tarot", 0, 10, nil},
		{"before is exclusive", "", 3, 10, []int64{2, 1}},
		{"before and filter", "flip", 5, 1, []int64{3}},
		{"before the first", "", 1, 10, nil},
	}
	for _, c := range cases {
		got, err := s.List(ctx, Query{Oracle: c.oracle, Before: c.before, Limit: c.limit})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if len(got) != len(c.want) {
			t.Fatalf("%s: got %d entries, want %d", c.name, len(got), len(c.want))
		}
		for i, e := range got {
			if e.ID != c.want[i] {
				t.Errorf("%s: entry %d id = %d, want %d", c.name, i, e.ID, c.want[i])
			}
		}
	}
	if _, err := s.List(ctx, Query{}); err == nil {
		t.Error("limit 0 accepted")
	}
}

func TestDefaultPath(t *testing.T) {
	t.Setenv("OMEN_DB", "/x/db")
	if p, _ := DefaultPath(); p != "/x/db" {
		t.Errorf("OMEN_DB: %q", p)
	}
	t.Setenv("OMEN_DB", "")
	t.Setenv("XDG_DATA_HOME", "/xdg")
	if p, _ := DefaultPath(); p != "/xdg/omen/history.db" {
		t.Errorf("XDG: %q", p)
	}
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("HOME", "/home/u")
	if p, _ := DefaultPath(); p != "/home/u/.local/share/omen/history.db" {
		t.Errorf("home: %q", p)
	}
}

func TestTrimKeepsNewest(t *testing.T) {
	old := maxRows
	maxRows = 5
	t.Cleanup(func() { maxRows = old })
	s := openStore(t)
	ctx := context.Background()
	for range 9 {
		if _, err := s.Add(ctx, env("flip", "Heads")); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.List(ctx, Query{Limit: 100})
	if err != nil || len(got) != 5 || got[0].ID != 9 || got[4].ID != 5 {
		t.Fatalf("got %d entries, %v", len(got), err)
	}
}

func TestOpenTightensPermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "h.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Add(context.Background(), env("flip", "Heads")); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		if err := os.Chmod(p, 0o666); err != nil {
			t.Fatal(err)
		}
	}
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	_ = s.Close()
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		if fi, err := os.Stat(p); err == nil && fi.Mode().Perm()&0o077 != 0 {
			t.Errorf("%s is %v", p, fi.Mode().Perm())
		}
	}
}

func TestProfiles(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	o := oracle.Oracle{Positional: "date", Params: []oracle.Param{{Name: "date"}, {Name: "tz"}, {Name: "profile"}}}
	if err := s.ApplyProfile(ctx, o, url.Values{"profile": {"me"}}); !errors.Is(err, ErrNoProfile) {
		t.Fatalf("missing profile: %v", err)
	}
	saved := url.Values{"date": {"1990-05-17 14:30"}, "tz": {"America/Chicago"}, "lat": {"41.88"}, "lon": {"-87.63"}}
	for range 2 {
		if err := s.SetProfile(ctx, Profile{Name: "me", Params: saved}); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		name     string
		in, want url.Values
	}{
		{"fills what the oracle declares", url.Values{"profile": {"me"}}, url.Values{"date": {"1990-05-17 14:30"}, "tz": {"America/Chicago"}}},
		{"given values win", url.Values{"profile": {"me"}, "tz": {"UTC"}}, url.Values{"date": {"1990-05-17 14:30"}, "tz": {"UTC"}}},
		{"no profile asked for", url.Values{"date": {"x"}}, url.Values{"date": {"x"}}},
	}
	plain := oracle.Oracle{Params: []oracle.Param{{Name: "date"}}}
	if v := (url.Values{"profile": {"me"}}); s.ApplyProfile(ctx, plain, v) != nil || !v.Has("profile") || v.Has("date") {
		t.Errorf("an oracle without a profile parameter: %v", v)
	}
	for _, c := range cases {
		if err := s.ApplyProfile(ctx, o, c.in); err != nil || !reflect.DeepEqual(c.in, c.want) {
			t.Errorf("%s: %v, %v", c.name, c.in, err)
		}
	}
	// A name is data, never SQL.
	if err := s.ApplyProfile(ctx, o, url.Values{"profile": {"me' OR '1'='1"}}); !errors.Is(err, ErrNoProfile) {
		t.Errorf("injection: %v", err)
	}
	for i := 1; i < maxProfiles; i++ {
		if err := s.SetProfile(ctx, Profile{Name: fmt.Sprint("p", i), Params: saved}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetProfile(ctx, Profile{Name: "one-too-many", Params: saved}); !errors.Is(err, ErrTooManyProfiles) {
		t.Error("the profile cap did not hold")
	}
	if err := s.SetProfile(ctx, Profile{Name: "me", Params: url.Values{"date": {"2000-01-01"}}}); err != nil {
		t.Errorf("replacing at the cap: %v", err)
	}
	list, err := s.Profiles(ctx)
	if err != nil || len(list) != maxProfiles || list[0].Name != "me" || list[0].Params.Get("date") != "2000-01-01" {
		t.Errorf("list: %d profiles, first %+v, %v", len(list), list[0], err)
	}
	if found, err := s.DeleteProfile(ctx, "me"); !found || err != nil {
		t.Errorf("delete: %v, %v", found, err)
	}
	if found, _ := s.DeleteProfile(ctx, "me"); found {
		t.Error("deleted twice")
	}
}

func TestDefaultProfile(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	o := oracle.Oracle{Positional: "date", Params: []oracle.Param{{Name: "date"}, {Name: "tz"}, {Name: "houses"}, {Name: "profile"}}}
	apply := func(v url.Values) url.Values {
		t.Helper()
		if err := s.ApplyProfile(ctx, o, v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	isDefault := func() string {
		t.Helper()
		list, err := s.Profiles(ctx)
		if err != nil {
			t.Fatal(err)
		}
		out := ""
		for _, p := range list {
			if p.Default {
				out += p.Name
			}
		}
		return out
	}
	if v := apply(url.Values{}); len(v) != 0 || isDefault() != "" {
		t.Errorf("no profiles: %v, default %q", v, isDefault())
	}
	if err := s.SetDefaultProfile(ctx, "me"); !errors.Is(err, ErrNoProfile) {
		t.Errorf("default to a missing profile: %v", err)
	}
	me := url.Values{"date": {"1990-05-17 14:30"}, "tz": {"America/Chicago"}}
	if err := s.SetProfile(ctx, Profile{Name: "me", Params: me}); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name     string
		in, want url.Values
	}{
		{"a lone profile is the default", url.Values{}, me},
		{"other values ride along", url.Values{"houses": {"whole"}}, url.Values{"date": me["date"], "tz": me["tz"], "houses": {"whole"}}},
		{"a given value wins", url.Values{"tz": {"UTC"}}, url.Values{"date": me["date"], "tz": {"UTC"}}},
		{"a typed date is another chart", url.Values{"date": {"2000-01-01"}}, url.Values{"date": {"2000-01-01"}}},
	}
	for _, c := range cases {
		if got := apply(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v", c.name, got)
		}
	}
	plain := oracle.Oracle{Positional: "date", Params: []oracle.Param{{Name: "date"}}}
	if v := (url.Values{}); s.ApplyProfile(ctx, plain, v) != nil || len(v) != 0 {
		t.Errorf("an oracle without a profile parameter got the default: %v", v)
	}
	if err := s.SetProfile(ctx, Profile{Name: "mum", Params: url.Values{"date": {"1960-03-03"}}}); err != nil {
		t.Fatal(err)
	}
	if v := apply(url.Values{}); len(v) != 0 || isDefault() != "" {
		t.Errorf("two profiles and none chosen: %v, default %q", v, isDefault())
	}
	if err := s.SetDefaultProfile(ctx, "mum"); err != nil {
		t.Fatal(err)
	}
	if v := apply(url.Values{}); v.Get("date") != "1960-03-03" || isDefault() != "mum" {
		t.Errorf("chosen default: %v, default %q", v, isDefault())
	}
	if err := s.SetDefaultProfile(ctx, "me"); err != nil || isDefault() != "me" {
		t.Errorf("changing the default: %v, default %q", err, isDefault())
	}
	// Removing the chosen default leaves the survivor as the lone profile.
	if _, err := s.DeleteProfile(ctx, "me"); err != nil {
		t.Fatal(err)
	}
	if v := apply(url.Values{}); v.Get("date") != "1960-03-03" || isDefault() != "mum" {
		t.Errorf("after removing the default: %v, default %q", v, isDefault())
	}
}
