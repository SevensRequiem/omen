package oracle

import (
	"strings"
	"testing"
	"time"
)

func TestVoc_PublishedSequence(t *testing.T) {
	// Published starts and ingresses; tolerances as in TestMoonVoid_PublishedPeriods.
	want := []struct{ sign, start, end, enters string }{
		{"Gemini", "2026-01-02T12:23:00Z", "2026-01-02T13:09:00Z", "Cancer"},
		{"Cancer", "2026-01-04T12:59:00Z", "2026-01-04T13:43:00Z", "Leo"},
		{"Leo", "2026-01-06T13:04:00Z", "2026-01-06T16:56:00Z", "Virgo"},
		{"Virgo", "2026-01-08T23:22:00Z", "2026-01-09T00:05:00Z", "Libra"},
		{"Libra", "2026-01-10T17:54:00Z", "2026-01-11T10:55:00Z", "Scorpio"},
	}
	env, err := cast(t, "voc", "date", "2026-01-02T12:30:00Z")
	if err != nil {
		t.Fatal(err)
	}
	v := env.Result.(Voc)
	if !v.Void || len(v.Periods) != len(want) {
		t.Fatalf("void=%v with %d periods, want void with %d", v.Void, len(v.Periods), len(want))
	}
	for i, w := range want {
		p := v.Periods[i]
		if p.Sign != w.sign || p.Enters != w.enters ||
			p.Start.Sub(mustTime(t, w.start)).Abs() > 3*time.Minute || p.End.Sub(mustTime(t, w.end)).Abs() > 90*time.Second {
			t.Errorf("period %d = %+v, want %+v", i, p, w)
		}
	}
	if !strings.HasPrefix(v.Text(), "Moon in Gemini, void of course until 2026-01-02 13:09 UTC\n") {
		t.Errorf("text = %q", v.Text())
	}
	before, err := cast(t, "voc", "date", "2026-01-02T10:00:00Z", "count", "1")
	if err != nil {
		t.Fatal(err)
	}
	if b := before.Result.(Voc); b.Void || len(b.Periods) != 1 || !strings.HasPrefix(b.Text(), "Moon in Gemini, not void until 2026-01-02 12:2") {
		t.Errorf("before the void: %+v %q", b, b.Text())
	}
}

func TestVoc_LongRunVisitsEverySign(t *testing.T) {
	for _, date := range []string{"1900-01-01", "2026-12-27", "2100-12-31"} {
		env, err := cast(t, "voc", "date", date, "count", "100")
		if err != nil {
			t.Fatal(err)
		}
		ps := env.Result.(Voc).Periods
		for i := 1; i < len(ps); i++ {
			if ps[i].Sign != ps[i-1].Enters || ps[i].Start.Before(ps[i-1].End) {
				t.Fatalf("%s: %+v follows %+v", date, ps[i], ps[i-1])
			}
		}
	}
	for _, n := range []string{"0", "101", "x"} {
		if _, err := cast(t, "voc", "count", n); err == nil {
			t.Errorf("count %s accepted", n)
		}
	}
}

func TestVoidNote(t *testing.T) {
	if p := voidAt(mustTime(t, "2026-01-02T10:00:00Z")); p != nil {
		t.Errorf("not void, got %+v", p)
	}
	p := voidAt(mustTime(t, "2026-01-02T12:30:00Z"))
	if p == nil {
		t.Fatal("void, got nil")
	}
	env := Envelope{Result: Eightball{Answer: "Yes"}, MoonVoid: p}
	if got, want := env.Text(), "Yes\n\nMoon void of course until 2026-01-02 13:09 UTC, then enters Cancer"; got != want {
		t.Errorf("text = %q, want %q", got, want)
	}
	env.MoonVoid = nil
	if env.Text() != "Yes" {
		t.Errorf("text without a void = %q", env.Text())
	}

	for name, divination := range map[string]bool{
		"tarot": true, "iching": true, "runes": true, "geomancy": true, "8ball": true,
		"flip": false, "roll": false, "fortune": false, "moon": false, "voc": false,
	} {
		env, err := cast(t, name)
		if err != nil {
			t.Fatal(err)
		}
		if want := divination && voidAt(env.At) != nil; (env.MoonVoid != nil) != want {
			t.Errorf("%s at %s: moon void %+v, want one: %v", name, env.At, env.MoonVoid, want)
		}
		if o, _ := Find(name); o.Divination != divination {
			t.Errorf("%s: Divination = %v", name, o.Divination)
		}
	}
}
