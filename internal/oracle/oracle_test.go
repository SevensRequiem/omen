package oracle

import (
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

func cast(t *testing.T, name string, kv ...string) (Envelope, error) {
	t.Helper()
	o, ok := Find(name)
	if !ok {
		t.Fatalf("oracle %q not registered", name)
	}
	v := url.Values{}
	for i := 0; i < len(kv); i += 2 {
		v.Add(kv[i], kv[i+1])
	}
	return o.Run(v)
}

func TestParseDice(t *testing.T) {
	tests := []struct {
		in           string
		n, sides, md int
	}{
		{"", 1, 20, 0},
		{"2d6", 2, 6, 0},
		{"d100", 1, 100, 0},
		{"4d8+3", 4, 8, 3},
		{"1d20-5", 1, 20, -5},
		{" 2D6 ", 2, 6, 0},
		{"1000d1000000+1000000", 1000, 1000000, 1000000},
	}
	for _, tt := range tests {
		n, s, m, err := parseDice(tt.in)
		if err != nil || n != tt.n || s != tt.sides || m != tt.md {
			t.Errorf("parseDice(%q) = %d,%d,%d,%v; want %d,%d,%d", tt.in, n, s, m, err, tt.n, tt.sides, tt.md)
		}
	}
	for _, in := range []string{"banana", "0d6", "d0", "1001d6", "1d1000001", "1d6+1000001", "1d6-1000001",
		"1000000000000000d6", "1d6+9223372036854775807", "1d6+99999999999999999999"} {
		if _, _, _, err := parseDice(in); err == nil {
			t.Errorf("parseDice(%q) succeeded, want error", in)
		}
	}
}

func TestRoll(t *testing.T) {
	e, err := cast(t, "roll")
	if err != nil {
		t.Fatal(err)
	}
	if r := e.Result.(Roll); len(r.Rolls) != 1 || r.Rolls[0] < 1 || r.Rolls[0] > 20 || r.Total != r.Rolls[0] || r.Notation != "d20" {
		t.Errorf("default roll = %+v", r)
	}
	e, err = cast(t, "roll", "dice", "3d6+2")
	if err != nil {
		t.Fatal(err)
	}
	r := e.Result.(Roll)
	sum := 2
	for _, v := range r.Rolls {
		sum += v
	}
	if len(r.Rolls) != 3 || r.Modifier != 2 || r.Total != sum {
		t.Errorf("3d6+2 = %+v", r)
	}
	text := []struct {
		r    Roll
		want string
	}{
		{Roll{Rolls: []int{4}, Total: 4}, "4"},
		{Roll{Rolls: []int{3, 5}, Total: 8}, "[3 5] → 8"},
		{Roll{Rolls: []int{3, 5}, Modifier: 2, Total: 10}, "[3 5] +2 → 10"},
		{Roll{Rolls: []int{3}, Modifier: -2, Total: 1}, "[3] -2 → 1"},
	}
	for _, tt := range text {
		if got := tt.r.Text(); got != tt.want {
			t.Errorf("Text(%+v) = %q, want %q", tt.r, got, tt.want)
		}
	}
	for _, kv := range [][]string{{"dice", "1000000000000000d6"}, {"dice", "1d6+9223372036854775807"}, {"sides", "6"}} {
		if _, err := cast(t, "roll", kv...); err == nil {
			t.Errorf("roll %v succeeded, want error", kv)
		}
	}
}

func TestBounds(t *testing.T) {
	bad := []struct {
		name string
		kv   []string
	}{
		{"lotto", []string{"count", "-1"}},
		{"lotto", []string{"count", "0"}},
		{"lotto", []string{"count", "50"}},
		{"lotto", []string{"count", "x"}},
		{"lotto", []string{"max", "1001"}},
		{"lotto", []string{"max", "0"}},
		{"godword", []string{"count", "1000000000000000"}},
		{"godword", []string{"count", "0"}},
		{"godword", []string{"count", "1001"}},
		{"uuid", []string{"count", "1001"}},
		{"uuid", []string{"count", "-3"}},
		{"pick", []string{"choice", "solo"}},
		{"8ball", []string{"question", strings.Repeat("x", 501)}},
		{"epoch", []string{"time", "1", "unit", "hours"}},
		{"flip", []string{"nope", "1"}},
	}
	for _, tt := range bad {
		if _, err := cast(t, tt.name, tt.kv...); err == nil {
			t.Errorf("%s %v succeeded, want error", tt.name, tt.kv)
		}
	}
	if _, err := cast(t, "pick", "choice", "a", "choice", strings.Repeat("b", 1)); err != nil {
		t.Errorf("pick of two: %v", err)
	}
	many := url.Values{"choice": make([]string, 1001)}
	o, _ := Find("pick")
	if _, err := o.Run(many); err == nil {
		t.Error("pick of 1001 succeeded, want error")
	}
	e, err := cast(t, "godword", "count", "1000")
	if err != nil || len(e.Result.(Godword).Words) != 1000 {
		t.Errorf("godword 1000: %v", err)
	}
}

func TestLotto(t *testing.T) {
	e, err := cast(t, "lotto")
	if err != nil {
		t.Fatal(err)
	}
	l := e.Result.(Lotto)
	if len(l.Numbers) != 6 {
		t.Fatalf("default lotto drew %d numbers, want 6", len(l.Numbers))
	}
	for i, n := range l.Numbers {
		if n < 1 || n > 49 || (i > 0 && n <= l.Numbers[i-1]) {
			t.Fatalf("lotto numbers %v not distinct, sorted and in 1..49", l.Numbers)
		}
	}
	e, err = cast(t, "lotto", "count", "49")
	if err != nil || len(e.Result.(Lotto).Numbers) != 49 {
		t.Fatalf("lotto count=49: %v", err)
	}
	if got := (Lotto{[]int{1, 7, 100}, 100}).Text(); got != "001  007  100" {
		t.Errorf("Text = %q", got)
	}
	if got := (Lotto{[]int{1, 7}, 49}).Text(); got != "01  07" {
		t.Errorf("Text = %q", got)
	}
}

func TestEightball(t *testing.T) {
	seen := map[string]int{}
	for range 400 {
		e, err := cast(t, "8ball", "question", "will", "question", "it")
		if err != nil {
			t.Fatal(err)
		}
		r := e.Result.(Eightball)
		if r.Question != "will it" || r.Answer == "" {
			t.Fatalf("reading = %+v", r)
		}
		seen[r.Leaning]++
	}
	if len(seen) != 3 || seen["yes"] < 140 || seen["maybe"] < 50 || seen["no"] < 50 {
		t.Errorf("leanings over 400 casts = %v, want roughly 200/100/100", seen)
	}
}

func TestUUID(t *testing.T) {
	e, err := cast(t, "uuid", "count", "3")
	if err != nil {
		t.Fatal(err)
	}
	u := e.Result.(UUID)
	if len(u.IDs) != 3 || strings.Count(u.Text(), "\n") != 2 {
		t.Fatalf("uuids = %v", u.IDs)
	}
	for _, id := range u.IDs {
		if len(id) != 36 || id[14] != '4' || !strings.Contains("89ab", id[19:20]) {
			t.Errorf("%q is not a v4 uuid", id)
		}
	}
}

func TestEpoch(t *testing.T) {
	tests := []struct {
		name, time, unit string
		unix, ms         int64
		utc, wantUnit    string
		text             string
	}{
		{"seconds", "1700000000", "", 1700000000, 1700000000000, "2023-11-14T22:13:20Z", "s", ""},
		{"millis auto", "1700000000000", "", 1700000000, 1700000000000, "2023-11-14T22:13:20Z", "ms", ""},
		{"micros auto", "1700000000000000", "", 1700000000, 1700000000000, "2023-11-14T22:13:20Z", "us", ""},
		{"nanos auto", "1700000000000000000", "", 1700000000, 1700000000000, "2023-11-14T22:13:20Z", "ns", ""},
		{"99999999999 auto", "99999999999", "auto", 99999999, 99999999999, "1973-03-03T09:46:39Z", "ms", ""},
		{"99999999999 as s", "99999999999", "s", 99999999999, 99999999999000, "5138-11-16T09:46:39Z", "s", ""},
		{"negative", "-1", "", -1, -1000, "1969-12-31T23:59:59Z", "s", ""},
		{"date", "2023-11-14", "", 1699920000, 1699920000000, "2023-11-14T00:00:00Z", "", "1699920000"},
		{"rfc3339 offset", "2023-11-14T23:13:20+01:00", "", 1700000000, 1700000000000, "2023-11-14T22:13:20Z", "", "1700000000"},
	}
	for _, tt := range tests {
		kv := []string{"time", tt.time}
		if tt.unit != "" {
			kv = append(kv, "unit", tt.unit)
		}
		e, err := cast(t, "epoch", kv...)
		if err != nil {
			t.Errorf("%s: %v", tt.name, err)
			continue
		}
		r := e.Result.(Epoch)
		if r.Unix != tt.unix || r.UnixMillis != tt.ms || r.UTC != tt.utc || r.Unit != tt.wantUnit {
			t.Errorf("%s: got %+v", tt.name, r)
		}
		if _, err := time.Parse(time.RFC3339, r.Local); err != nil {
			t.Errorf("%s: local %q: %v", tt.name, r.Local, err)
		}
		want := tt.text
		if want == "" {
			want = r.Local
		}
		if r.Text() != want {
			t.Errorf("%s: Text = %q, want %q", tt.name, r.Text(), want)
		}
	}
	e, err := cast(t, "epoch")
	if err != nil {
		t.Fatal(err)
	}
	r := e.Result.(Epoch)
	if d := time.Now().Unix() - r.Unix; d < 0 || d > 5 || r.Text() != strconv.FormatInt(r.Unix, 10) || r.Unit != "" {
		t.Errorf("now: %+v", r)
	}
	for _, in := range []string{"banana", "2023-13-45", "9223372036854775807", "-9223372036854775808", "1e9"} {
		if _, err := cast(t, "epoch", "time", in, "unit", "s"); err == nil {
			t.Errorf("epoch %q succeeded, want error", in)
		}
	}
}

func TestSimple(t *testing.T) {
	for _, name := range []string{"fortune", "void"} {
		e, err := cast(t, name)
		if err != nil || e.Result.Text() == "" {
			t.Errorf("%s: %v %v", name, e.Result, err)
		}
	}
	e, err := cast(t, "pick", "choice", "a", "choice", "b", "choice", "c")
	if err != nil || !strings.Contains("abc", e.Result.Text()) {
		t.Errorf("pick: %v", err)
	}
}
