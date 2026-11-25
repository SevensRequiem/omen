package oracle

import (
	"encoding/json"
	"math"
	"net/url"
	"strings"
	"testing"
	"time"
)

// Published void-of-course periods, UTC: Cafe Astrology, cross-checked with
// Prokerala (they agree to the minute except 2026-01-13, where the other
// gives 22:58 / 23:33). Tolerances: planets here are within 52" of the
// published aspect tables, which at the Moon's relative speed (≥0.4"/s) is
// about 2 minutes, plus 30 s of rounding, so starts get 3 minutes; ingresses
// depend only on the Moon (10", about 20 s) plus rounding and ΔT, so 90 s.
// Measured worst cases: start 96 s (trine Pluto 2024-01-02), ingress 47 s.
func TestMoonVoid_PublishedPeriods(t *testing.T) {
	cases := []struct {
		start, aspect, body, end, enters string
	}{
		{"2026-01-02T12:23:00Z", "square", "Neptune", "2026-01-02T13:09:00Z", "Cancer"},
		{"2026-01-04T12:59:00Z", "trine", "Neptune", "2026-01-04T13:43:00Z", "Leo"},
		{"2026-01-06T13:04:00Z", "square", "Uranus", "2026-01-06T16:56:00Z", "Virgo"},
		{"2026-01-08T23:22:00Z", "opposition", "Neptune", "2026-01-09T00:05:00Z", "Libra"},
		{"2026-01-10T17:54:00Z", "square", "Venus", "2026-01-11T10:55:00Z", "Scorpio"},
		{"2026-01-13T22:59:00Z", "trine", "Neptune", "2026-01-13T23:34:00Z", "Sagittarius"},
		{"2026-01-16T11:19:00Z", "square", "Neptune", "2026-01-16T11:47:00Z", "Capricorn"},
		{"2026-01-18T21:56:00Z", "sextile", "Neptune", "2026-01-18T22:18:00Z", "Aquarius"},
		{"2026-01-21T02:16:00Z", "square", "Uranus", "2026-01-21T06:49:00Z", "Pisces"},
		{"2026-01-23T13:17:00Z", "conjunction", "Neptune", "2026-01-23T13:25:00Z", "Aries"},
		{"2026-01-24T21:36:00Z", "square", "Jupiter", "2026-01-25T18:05:00Z", "Taurus"},
		{"2026-01-27T17:57:00Z", "sextile", "Saturn", "2026-01-27T20:55:00Z", "Gemini"},
		{"2026-01-29T19:56:00Z", "square", "Saturn", "2026-01-29T22:31:00Z", "Cancer"},
		{"2026-02-25T23:00:00Z", "trine", "Mars", "2026-02-26T05:11:00Z", "Cancer"},
		{"2025-06-23T08:26:00Z", "square", "Mars", "2025-06-25T03:44:00Z", "Cancer"},
		{"2024-01-02T23:36:00Z", "trine", "Pluto", "2024-01-03T00:47:00Z", "Libra"},
		{"2024-01-09T18:24:00Z", "conjunction", "Mercury", "2024-01-10T01:33:00Z", "Capricorn"},
		{"2024-01-12T02:33:00Z", "conjunction", "Pluto", "2024-01-12T03:01:00Z", "Aquarius"},
	}
	for _, c := range cases {
		start, end := mustTime(t, c.start), mustTime(t, c.end)
		m := readMoon(start, false, false)
		if m.LastAspect == nil || m.LastAspect.Aspect != c.aspect || m.LastAspect.Body != c.body || m.Enters != c.enters {
			t.Errorf("%s: got %+v entering %s, want %s %s entering %s", c.start, m.LastAspect, m.Enters, c.aspect, c.body, c.enters)
			continue
		}
		if d := m.VoidStart.Sub(start).Abs(); d > 3*time.Minute {
			t.Errorf("%s: void starts %s, off by %s", c.start, m.VoidStart, d)
		}
		if d := m.VoidEnd.Sub(end).Abs(); d > 90*time.Second {
			t.Errorf("%s: void ends %s, want %s, off by %s", c.start, m.VoidEnd, end, d)
		}
	}
}

func TestMoonVoid_Classical(t *testing.T) {
	at := mustTime(t, "2026-01-02T12:30:00Z")
	modern := castMoon(t, url.Values{"date": {at.Format(time.RFC3339)}})
	classical := castMoon(t, url.Values{"date": {at.Format(time.RFC3339)}, "classical": {"true"}})
	if modern.LastAspect.Body != "Neptune" {
		t.Fatalf("modern: last aspect %+v, want Neptune", modern.LastAspect)
	}
	if b := classical.LastAspect.Body; b == "Uranus" || b == "Neptune" || b == "Pluto" || !classical.VoidStart.Before(modern.VoidStart) {
		t.Errorf("classical: last aspect %+v from %s, want an earlier aspect to Sun through Saturn", classical.LastAspect, classical.VoidStart)
	}
	if !classical.VoidEnd.Equal(modern.VoidEnd) || classical.Enters != modern.Enters {
		t.Errorf("classical changed the ingress: %s %s vs %s %s", classical.VoidEnd, classical.Enters, modern.VoidEnd, modern.Enters)
	}
	o, _ := Find("moon")
	if _, err := o.Run(url.Values{"classical": {"maybe"}}); err == nil {
		t.Error("classical=maybe: want an error")
	}
}

func TestMoonVoid_QueryTimes(t *testing.T) {
	// Published: square Neptune 12:23, Cancer ingress 13:09.
	before := readMoon(mustTime(t, "2026-01-02T10:00:00Z"), false, false)
	if before.Void || !before.VoidStart.After(before.Time) {
		t.Errorf("before: void=%v from %s, want an upcoming void", before.Void, before.VoidStart)
	}
	if want := "Void of course from 12:23 to 13:09 UTC (after square Neptune), then enters Cancer"; !strings.HasSuffix(before.Text(), want) {
		t.Errorf("before: text %q, want suffix %q", before.Text(), want)
	}

	inside := readMoon(mustTime(t, "2026-01-02T12:30:00Z"), false, false)
	if want := "Void of course now until 13:09 UTC (since 12:23, after square Neptune), then enters Cancer"; !inside.Void || !strings.HasSuffix(inside.Text(), want) {
		t.Errorf("inside: void=%v text %q, want suffix %q", inside.Void, inside.Text(), want)
	}

	at := readMoon(before.VoidStart, false, false)
	justBefore := readMoon(before.VoidStart.Add(-time.Second), false, false)
	if !at.Void || justBefore.Void || !at.VoidStart.Equal(before.VoidStart) || !justBefore.VoidStart.Equal(before.VoidStart) {
		t.Errorf("at void_start: void=%v, a second earlier void=%v", at.Void, justBefore.Void)
	}

	// The void runs past midnight, so the end carries its date.
	overnight := readMoon(mustTime(t, "2026-01-10T18:00:00Z"), false, false)
	if want := "now until 2026-01-11 10:55 UTC (since 17:54, after square Venus)"; !strings.Contains(overnight.Text(), want) {
		t.Errorf("overnight: text %q, want %q", overnight.Text(), want)
	}

	o, _ := Find("moon")
	env, err := o.Run(url.Values{"date": {"2026-01-02T12:30:00Z"}})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(env.Result)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"void", "void_start", "void_end", "enters", "last_aspect"} {
		if _, ok := fields[k]; !ok {
			t.Errorf("JSON has no %q: %s", k, raw)
		}
	}
	if !strings.Contains(string(fields["last_aspect"]), `"aspect":"square","body":"Neptune"`) {
		t.Errorf("last_aspect = %s", fields["last_aspect"])
	}
}

// One reading per sign span (every 2 days 7 hours) from 2024 to 2027, plus a
// stretch past 2050, each checked against the definition independently: the
// void ends at the next ingress, the last aspect is exact and in the current
// sign, and a 10-minute scan finds no aspect perfecting after it.
func TestMoonVoid_SweepInvariants(t *testing.T) {
	byName := map[string]body{}
	for _, b := range bodies {
		byName[b.name] = b
	}
	signAt := func(tm time.Time) string { s, _ := zodiac(moonLongitudeAt(julianDay(tm))); return s }
	check := func(at time.Time, classical bool) {
		m := readMoon(at, false, classical)
		if m.VoidStart.After(m.VoidEnd) || !m.VoidEnd.After(at) || m.Void != !at.Before(m.VoidStart) {
			t.Fatalf("%s: void %v from %s to %s", at, m.Void, m.VoidStart, m.VoidEnd)
		}
		if signAt(at) != m.Sign || signAt(m.VoidEnd.Add(-time.Minute)) != m.Sign || signAt(m.VoidEnd.Add(time.Minute)) != m.Enters {
			t.Fatalf("%s: in %s, enters %s at %s", at, m.Sign, m.Enters, m.VoidEnd)
		}
		if m.LastAspect != nil {
			if !m.LastAspect.Time.Equal(m.VoidStart) || signAt(m.LastAspect.Time) != m.Sign {
				t.Fatalf("%s: last aspect %+v outside %s", at, m.LastAspect, m.Sign)
			}
			b := byName[m.LastAspect.Body]
			jd := julianDay(m.LastAspect.Time)
			r := mod360(moonLongitudeAt(jd) - b.lon(centuries(jd)))
			off := 360.0
			for _, a := range aspectAngles {
				off = min(off, math.Abs(wrap180(r-a.angle)))
			}
			if off > 1e-3 || (classical && !b.classical) {
				t.Fatalf("%s: last aspect %+v is %v° from exact", at, m.LastAspect, off)
			}
		} else if signAt(m.VoidStart.Add(-time.Minute)) == m.Sign {
			t.Fatalf("%s: aspect-free void starts at %s, not at the ingress", at, m.VoidStart)
		}
		// Brute force: from just after the void starts to the ingress, no body
		// may cross an aspect angle: the count of angles at or below r changes.
		for _, b := range bodies {
			if classical && !b.classical {
				continue
			}
			sector := func(tm time.Time) int {
				jd := julianDay(tm)
				r := mod360(moonLongitudeAt(jd) - b.lon(centuries(jd)))
				n := 0
				for _, a := range aspectAngles {
					if a.angle <= r {
						n++
					}
				}
				return n
			}
			from := m.VoidStart.Add(time.Minute)
			s0 := sector(from)
			for tm := from; tm.Before(m.VoidEnd); tm = tm.Add(10 * time.Minute) {
				next := tm.Add(10 * time.Minute)
				if next.After(m.VoidEnd) {
					next = m.VoidEnd
				}
				if s := sector(next); s != s0 {
					t.Fatalf("%s: %s aspect near %s, after the reported void start %s", at, b.name, tm, m.VoidStart)
				}
			}
		}
	}
	for at := mustTime(t, "2024-01-01T00:00:00Z"); at.Before(mustTime(t, "2027-01-01T00:00:00Z")); at = at.Add(55 * time.Hour) {
		check(at, at.Day()%2 == 0)
	}
	for at := mustTime(t, "2099-01-01T00:00:00Z"); at.Before(mustTime(t, "2099-03-01T00:00:00Z")); at = at.Add(55 * time.Hour) {
		check(at, false)
	}
}
