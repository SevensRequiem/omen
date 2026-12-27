package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SevensRequiem/omen/internal/history"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// run executes the root command with fresh flag state, since rootCmd is global.
func run(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	var reset func(c *cobra.Command)
	reset = func(c *cobra.Command) {
		for _, fs := range []*pflag.FlagSet{c.Flags(), c.PersistentFlags()} {
			fs.VisitAll(func(f *pflag.Flag) { _ = f.Value.Set(f.DefValue); f.Changed = false })
		}
		for _, sub := range c.Commands() {
			reset(sub)
		}
	}
	reset(rootCmd)
	var o, e bytes.Buffer
	rootCmd.SetOut(&o)
	rootCmd.SetErr(&e)
	rootCmd.SetArgs(args)
	err = rootCmd.ExecuteContext(context.Background())
	return o.String(), e.String(), err
}

func openStore(t *testing.T, path string) *history.Store {
	t.Helper()
	s, err := history.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

// brokenDB is a path history.Open cannot create: its parent is a regular file.
func brokenDB(t *testing.T) string {
	t.Helper()
	f := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(f, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(f, "h.db")
}

func TestJournalFailureDoesNotFailCasting(t *testing.T) {
	out, errOut, err := run(t, "flip", "--db", brokenDB(t))
	if err != nil {
		t.Fatal(err)
	}
	if out != "Heads\n" && out != "Tails\n" {
		t.Errorf("stdout = %q", out)
	}
	if strings.Count(errOut, "\n") != 1 || !strings.Contains(errOut, "warning") {
		t.Errorf("stderr = %q", errOut)
	}
}

func TestUnrecordedOracleNeverWarns(t *testing.T) {
	out, errOut, err := run(t, "hex", "--db", brokenDB(t))
	if err != nil || out == "" || errOut != "" {
		t.Errorf("out=%q err=%q %v", out, errOut, err)
	}
}

func TestNoHistoryFlag(t *testing.T) {
	db := filepath.Join(t.TempDir(), "h.db")
	out, errOut, err := run(t, "flip", "--no-history", "--db", db)
	if err != nil || out == "" || errOut != "" {
		t.Errorf("out=%q err=%q %v", out, errOut, err)
	}
	if _, err := os.Stat(db); err == nil {
		t.Error("database created despite --no-history")
	}
	if _, _, err := run(t, "history", "--no-history", "--db", db); err == nil {
		t.Error("history accepted --no-history")
	}
}

func TestServeFailsWithoutHistory(t *testing.T) {
	if _, _, err := run(t, "serve", "--db", brokenDB(t)); err == nil || !strings.Contains(err.Error(), "--no-history") {
		t.Errorf("err = %v", err)
	}
}

func TestHistoryCountRange(t *testing.T) {
	for _, n := range []string{"0", "1001"} {
		if _, _, err := run(t, "history", "-n", n, "--db", brokenDB(t)); err == nil || !strings.Contains(err.Error(), "count") {
			t.Errorf("-n %s: %v", n, err)
		}
	}
}

func TestRecordedLandsInDB(t *testing.T) {
	db := filepath.Join(t.TempDir(), "h.db")
	for _, name := range []string{"flip", "hex", "flip"} {
		if _, errOut, err := run(t, name, "--db", db); err != nil || errOut != "" {
			t.Fatalf("%s: %q %v", name, errOut, err)
		}
	}
	entries, err := openStore(t, db).List(context.Background(), history.Query{Limit: 10})
	if err != nil || len(entries) != 2 {
		t.Fatalf("entries = %v, %v", entries, err)
	}
	for _, e := range entries {
		if e.Oracle != "flip" {
			t.Errorf("stored %q", e.Oracle)
		}
	}
}

func TestHistoryCommand(t *testing.T) {
	db := filepath.Join(t.TempDir(), "h.db")
	for range 3 {
		if _, _, err := run(t, "flip", "--db", db); err != nil {
			t.Fatal(err)
		}
	}
	out, _, err := run(t, "history", "-n", "2", "--db", db)
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if err != nil || len(lines) != 2 || !strings.HasPrefix(lines[0], "3  ") || !strings.Contains(lines[0], "  flip  ") {
		t.Errorf("out=%q err=%v", out, err)
	}
	out, _, err = run(t, "history", "flip", "--json", "--db", db)
	var entries []history.Entry
	if err != nil || json.Unmarshal([]byte(out), &entries) != nil || len(entries) != 3 {
		t.Errorf("json=%q err=%v", out, err)
	}
	out, _, err = run(t, "history", "tarot", "--json", "--db", db)
	if err != nil || strings.TrimSpace(out) != "[]" {
		t.Errorf("empty = %q, %v", out, err)
	}
}

func TestHistoryAliasAndUnknown(t *testing.T) {
	db := filepath.Join(t.TempDir(), "h.db")
	if _, _, err := run(t, "flip", "--db", db); err != nil {
		t.Fatal(err)
	}
	out, _, err := run(t, "history", "coinflip", "--db", db)
	if err != nil || !strings.Contains(out, "  flip  ") {
		t.Errorf("alias: %q, %v", out, err)
	}
	if _, _, err := run(t, "history", "nope", "--db", db); err == nil || !strings.Contains(err.Error(), "unknown oracle") {
		t.Errorf("unknown: %v", err)
	}
}

func TestHistoryRemove(t *testing.T) {
	db := filepath.Join(t.TempDir(), "h.db")
	for range 3 {
		if _, _, err := run(t, "flip", "--db", db); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := run(t, "history", "rm", "2", "--db", db); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"rm", "2"}, {"rm", "x"}, {"rm"}, {"--before", "0"}, {"clear"}, {"clear", "--yes", "--no-history"}} {
		if _, _, err := run(t, append([]string{"history", "--db", db}, args...)...); err == nil {
			t.Errorf("%v: no error", args)
		}
	}
	if out, _, err := run(t, "history", "--db", db, "--before", "3"); err != nil || strings.Count(out, "\n") != 1 || !strings.HasPrefix(out, "1  ") {
		t.Errorf("before 3: %q, %v", out, err)
	}
	if out, _, err := run(t, "history", "clear", "--yes", "--db", db); err != nil || out != "removed 2\n" {
		t.Errorf("clear: %q, %v", out, err)
	}
	if out, _, err := run(t, "history", "--db", db); err != nil || out != "" {
		t.Errorf("after clearing: %q, %v", out, err)
	}
}

func TestProfilePlace(t *testing.T) {
	cases := []struct {
		name string
		args []string
		// want holds place, tz, lat and lon; empty means the command must fail.
		want    []string
		message string
	}{
		{"fills all three", []string{"--place", "chicago, il"}, []string{"Chicago, IL, US", "America/Chicago", "41.8500", "-87.6500"}, ""},
		{"a given zone stays", []string{"--place", "chicago, il", "--tz", "UTC"}, []string{"Chicago, IL, US", "UTC", "41.8500", "-87.6500"}, ""},
		{"with coordinates it is only text", []string{"--place", "the farm", "--lat", "1", "--lon", "2"}, []string{"the farm", "", "1", "2"}, ""},
		{"namesakes", []string{"--place", "Springfield"}, nil, "Springfield, MO, US"},
		{"nowhere", []string{"--place", "qqqq"}, nil, "no city"},
		{"half a coordinate", []string{"--place", "chicago, il", "--lat", "1"}, nil, "both lat and lon"},
	}
	for _, c := range cases {
		db := filepath.Join(t.TempDir(), "h.db")
		_, _, err := run(t, append([]string{"--db", db, "profile", "set", "me", "1990-05-17 14:30"}, c.args...)...)
		if c.want == nil {
			if err == nil || !strings.Contains(err.Error(), c.message) {
				t.Errorf("%s: %v", c.name, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		p, err := openStore(t, db).Profile(context.Background(), "me")
		if got := []string{p.Place, p.Params.Get("tz"), p.Params.Get("lat"), p.Params.Get("lon")}; err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, %v", c.name, got, err)
		}
	}
}

func TestProfileExportImport(t *testing.T) {
	dir := t.TempDir()
	from, to, file := filepath.Join(dir, "a.db"), filepath.Join(dir, "b.db"), filepath.Join(dir, "p.json")
	for _, args := range [][]string{
		{"set", "me", "1990-05-17 14:30", "--place", "chicago, il", "--label", "Me", "--note", "two\nlines"},
		{"copy", "me", "twin"},
		{"rename", "twin", "other"},
		{"default", "other"},
	} {
		if _, _, err := run(t, append([]string{"--db", from, "profile"}, args...)...); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	exported, _, err := run(t, "--db", from, "profile", "export")
	if err != nil {
		t.Fatal(err)
	}
	write := func(s string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for name, s := range map[string]string{
		"empty":         "",
		"unknown field": strings.Replace(exported, `"label"`, `"lable"`, 1),
		"trailing data": exported + "[]",
		"too big":       exported + strings.Repeat(" ", maxImportBytes),
	} {
		write(s)
		if _, _, err := run(t, "--db", to, "profile", "import", file); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	write(exported)
	if _, _, err := run(t, "--db", to, "profile", "import", file); err != nil {
		t.Fatal(err)
	}
	if got, _, err := run(t, "--db", to, "profile", "export"); err != nil || got != exported {
		t.Errorf("round trip: %v\n%s\nwant\n%s", err, got, exported)
	}
	if _, _, err := run(t, "--db", to, "profile", "import", file); err == nil || !strings.Contains(err.Error(), "--replace") {
		t.Errorf("importing twice: %v", err)
	}
	if _, _, err := run(t, "--db", to, "profile", "import", "--replace", file); err != nil {
		t.Errorf("replacing: %v", err)
	}
	if got, _, err := run(t, "--db", to, "profile", "show", "other"); err != nil || !strings.Contains(got, "default yes\n") || !strings.HasSuffix(got, "note    two\n        lines\n") {
		t.Errorf("show: %v\n%s", err, got)
	}
}

func TestSummary(t *testing.T) {
	cases := []struct{ in, want string }{
		{"Heads", "Heads"},
		{"── Past ──\nThe Fool (Upright)\nMajor Arcana", "The Fool (Upright)"},
		{"── Only ──", "── Only ──"},
		{"bad\x1b[31m\nsecond", "bad�[31m"},
	}
	for _, c := range cases {
		if got := summary(c.in); got != c.want {
			t.Errorf("summary(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestHexNoSwatchOnBuffer(t *testing.T) {
	out, _, err := run(t, "hex", "--no-history")
	if err != nil || strings.Contains(out, "\x1b") {
		t.Errorf("out = %q, %v", out, err)
	}
}

func TestProfile(t *testing.T) {
	db := filepath.Join(t.TempDir(), "h.db")
	birth := []string{"1955-02-24 19:15", "--tz", "America/Los_Angeles", "--lat", "37.7833", "--lon", "-122.4167"}
	if _, _, err := run(t, append([]string{"--db", db, "profile", "set", "me"}, birth...)...); err != nil {
		t.Fatal(err)
	}
	direct, _, err := run(t, append([]string{"--no-history", "natal"}, birth...)...)
	if err != nil {
		t.Fatal(err)
	}
	if got, _, err := run(t, "--db", db, "natal", "--profile", "me"); err != nil || got != direct {
		t.Errorf("natal --profile: %v\n%s", err, got)
	}
	if got, _, err := run(t, "--db", db, "natal", "--profile", "me", "--houses", "whole"); err != nil || !strings.Contains(got, "whole sign houses") {
		t.Errorf("a flag beside the profile: %v\n%s", err, got)
	}
	if got, _, err := run(t, "--db", db, "transits", "--profile", "me", "--at", "2027-01-01"); err != nil || !strings.Contains(got, "to the chart of 1955-02-25 03:15 UTC") {
		t.Errorf("transits --profile: %v\n%s", err, got)
	}
	if got, _, err := run(t, "--db", db, "profile", "list"); err != nil || !strings.HasPrefix(got, "me (default)  date=1955-02-24 19:15  tz=America/Los_Angeles  lat=37.7833  lon=-122.4167\n") {
		t.Errorf("list: %v %q", err, got)
	}
	var listed []history.Profile
	if got, _, err := run(t, "--db", db, "profile", "list", "--json"); err != nil || json.Unmarshal([]byte(got), &listed) != nil || len(listed) != 1 || listed[0].Name != "me" {
		t.Errorf("list --json: %v %q", err, got)
	}
	rejected := [][]string{
		{"--db", db, "natal", "--profile", "nobody"},
		{"--no-history", "natal", "--profile", "me"},
		{"--no-history", "profile", "list"},
		{"--db", db, "profile", "set", "Me", "1990-01-01"},
		{"--db", db, "profile", "set", "", "1990-01-01"},
		{"--db", db, "profile", "set", strings.Repeat("a", 33), "1990-01-01"},
		{"--db", db, "profile", "set", "a b", "1990-01-01"},
		{"--db", db, "profile", "set", "x", "not a date"},
		{"--db", db, "profile", "set", "x", "1990-01-01", "--lat", "95", "--lon", "0"},
		{"--db", db, "profile", "set", "x", "1990-01-01", "--tz", "Mars/Olympus"},
		{"--db", db, "profile", "set", "x"},
		{"--db", db, "profile", "rm", "nobody"},
	}
	for _, args := range rejected {
		if _, _, err := run(t, args...); err == nil {
			t.Errorf("%v: no error", args)
		}
	}
	if got, _, err := run(t, "--db", db, "natal"); err != nil || got != direct {
		t.Errorf("natal with a lone profile: %v\n%s", err, got)
	}
	if got, _, err := run(t, "--db", db, "natal", "2000-01-01"); err != nil || strings.Contains(got, "rising") {
		t.Errorf("a typed date picked up the profile: %v\n%s", err, got)
	}
	if _, _, err := run(t, "--no-history", "natal"); err == nil {
		t.Error("natal with no date and no history: no error")
	}
	if _, _, err := run(t, "--db", db, "profile", "set", strings.Repeat("a", 32), "1990-01-01"); err != nil {
		t.Errorf("32 character name: %v", err)
	}
	if _, _, err := run(t, "--db", db, "natal"); err == nil {
		t.Error("two profiles and no default: natal cast anyway")
	}
	if _, _, err := run(t, "--db", db, "profile", "default", "nobody"); err == nil {
		t.Error("default to a missing profile: no error")
	}
	if _, _, err := run(t, "--db", db, "profile", "default", "me"); err != nil {
		t.Error(err)
	}
	if got, _, err := run(t, "--db", db, "natal"); err != nil || got != direct {
		t.Errorf("natal with a chosen default: %v\n%s", err, got)
	}
	if got, _, _ := run(t, "--db", db, "profile", "list"); !strings.Contains(got, "me (default)  date=") {
		t.Errorf("list does not mark the default: %q", got)
	}
	if _, _, err := run(t, "--db", db, "profile", "rm", "me"); err != nil {
		t.Error(err)
	}
	if _, _, err := run(t, "--db", db, "natal", "--profile", "me"); err == nil {
		t.Error("the removed profile still casts")
	}
}
