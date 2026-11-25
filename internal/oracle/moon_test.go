package oracle

import (
	"math"
	"net/url"
	"testing"
	"time"
)

func mustTime(t *testing.T, s string) time.Time {
	t.Helper()
	tm, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	return tm
}

func castMoon(t *testing.T, v url.Values) Moon {
	t.Helper()
	o, ok := Find("moon")
	if !ok {
		t.Fatal("moon is not registered")
	}
	env, err := o.Run(v)
	if err != nil {
		t.Fatalf("Run(%v): %v", v, err)
	}
	return env.Result.(Moon)
}

// Published instants, UT, to the minute. Sources: the USNO phases of the
// moon tables, and for the eclipse dates the Espenak NASA eclipse catalogues
// (a solar eclipse falls on a new moon, a lunar one on a full moon). All are
// figures I am sure of to the minute; rounding to the minute plus the ~1 min
// error of the low-accuracy Sun gives the 2 min tolerance.
func TestMoon_PhaseInstants(t *testing.T) {
	cases := []struct {
		name   string
		target float64
		want   string
	}{
		{"new 2000-01-06", 0, "2000-01-06T18:14:00Z"},
		{"first quarter 2000-01-14", 90, "2000-01-14T13:34:00Z"},
		{"full 2000-01-21 (lunar eclipse)", 180, "2000-01-21T04:40:00Z"},
		{"last quarter 2000-01-28", 270, "2000-01-28T07:57:00Z"},
		{"new 2017-08-21 (solar eclipse)", 0, "2017-08-21T18:30:00Z"},
		{"full 2018-07-27 (lunar eclipse)", 180, "2018-07-27T20:20:00Z"},
		{"full 2019-01-21 (lunar eclipse)", 180, "2019-01-21T05:16:00Z"},
		{"full 2022-11-08 (lunar eclipse)", 180, "2022-11-08T11:02:00Z"},
		{"new 2024-04-08 (solar eclipse)", 0, "2024-04-08T18:21:00Z"},
		{"full 2025-03-14 (lunar eclipse)", 180, "2025-03-14T06:55:00Z"},
		{"full 2025-09-07 (lunar eclipse)", 180, "2025-09-07T18:09:00Z"},
	}
	for _, c := range cases {
		want := mustTime(t, c.want)
		// Start a day off so the search, not the seed, finds the instant.
		got := fromJulianDay(crossing(julianDay(want.Add(-24*time.Hour)), c.target))
		if d := got.Sub(want).Abs(); d > 2*time.Minute {
			t.Errorf("%s: got %s, want %s (off by %s)", c.name, got, want, d)
		}
	}
}

// Meeus examples 49.a and 49.b give instants in TD from his ch. 49 mean-phase
// series, which carries its own error of some tens of seconds, so these get
// the same 2 min tolerance after converting TD to UT with our ΔT.
func TestMoon_MeeusPhaseExamples(t *testing.T) {
	cases := []struct {
		name   string
		target float64
		wantTD string
	}{
		{"49.a new moon 1977 Feb", 0, "1977-02-18T03:37:42Z"},
		{"49.b last quarter 2044 Jan", 270, "2044-01-21T23:48:17Z"},
	}
	for _, c := range cases {
		td := mustTime(t, c.wantTD)
		x := crossing(julianDay(td), c.target)
		got := fromJulianDay(x + deltaT(x)/86400)
		if d := got.Sub(td).Abs(); d > 2*time.Minute {
			t.Errorf("%s: got %s TD, want %s TD (off by %s)", c.name, got, td, d)
		}
	}
}

func TestMoon_MeeusPositionExamples(t *testing.T) {
	// Example 47.a, 1992 April 12 0h TD: geometric λ = 133.162655°. The full
	// ch. 22 nutation gives Δψ = +0.004610° and apparent λ = 133.167265°; the
	// short series used here is good to 0.5", hence the looser tolerance.
	T := (2448724.5 - jdJ2000) / 36525
	if got := moonGeometricLongitude(T); math.Abs(got-133.162655) > 1e-6 {
		t.Errorf("47.a geometric λ = %.6f, want 133.162655", got)
	}
	if got := moonGeometricLongitude(T) + nutationLongitude(T); math.Abs(got-133.167265) > 1e-4 {
		t.Errorf("47.a apparent λ = %.6f, want 133.167265", got)
	}

	// Example 25.a, 1992 October 13 0h TD: low-accuracy apparent λ☉ = 199.90895°.
	if got := sunApparentLongitude((2448908.5 - jdJ2000) / 36525); math.Abs(got-199.90895) > 1e-5 {
		t.Errorf("25.a apparent λ☉ = %.6f, want 199.90895", got)
	}

	// Example 48.a, same instant as 47.a: k = 0.6786 from the full formula with
	// latitude and distances. k = (1 − cos elongation)/2 drops those, which
	// costs about 0.001 here.
	jd := 2448724.5 - deltaT(2448724.5)/86400
	if k := (1 - math.Cos(elongation(jd)*math.Pi/180)) / 2; math.Abs(k-0.6786) > 0.002 {
		t.Errorf("48.a k = %.4f, want 0.6786", k)
	}
}

func TestMoon_PhaseNamingWindow(t *testing.T) {
	full := fromJulianDay(crossing(julianDay(mustTime(t, "2025-03-14T06:55:00Z")), 180))
	newMoon := fromJulianDay(crossing(julianDay(mustTime(t, "2000-01-06T18:14:00Z")), 0))
	quarter := fromJulianDay(crossing(julianDay(mustTime(t, "2000-01-14T13:34:00Z")), 90))
	cases := []struct {
		name string
		at   time.Time
		want string
	}{
		{"full exact", full, "Full Moon"},
		{"full -11h59m", full.Add(-11*time.Hour - 59*time.Minute), "Full Moon"},
		{"full +11h59m", full.Add(11*time.Hour + 59*time.Minute), "Full Moon"},
		{"full -12h01m", full.Add(-12*time.Hour - time.Minute), "Waxing Gibbous"},
		{"full +12h01m", full.Add(12*time.Hour + time.Minute), "Waning Gibbous"},
		{"new -12h01m", newMoon.Add(-12*time.Hour - time.Minute), "Waning Crescent"},
		{"new +11h59m", newMoon.Add(11*time.Hour + 59*time.Minute), "New Moon"},
		{"new +12h01m", newMoon.Add(12*time.Hour + time.Minute), "Waxing Crescent"},
		{"quarter -12h01m", quarter.Add(-12*time.Hour - time.Minute), "Waxing Crescent"},
		{"quarter +11h59m", quarter.Add(11*time.Hour + 59*time.Minute), "First Quarter"},
		{"quarter +12h01m", quarter.Add(12*time.Hour + time.Minute), "Waxing Gibbous"},
	}
	for _, c := range cases {
		if got := readMoon(c.at, false, false).Phase; got != c.want {
			t.Errorf("%s (%s): got %q, want %q", c.name, c.at, got, c.want)
		}
	}
}

func TestMoon_ZodiacBoundaries(t *testing.T) {
	cases := []struct {
		lon     float64
		sign    string
		degree  float64
		comment string
	}{
		{0, "Aries", 0, "vernal point"},
		{29.999, "Aries", 29.999, "just before Taurus"},
		{30, "Taurus", 0, "cusp"},
		{45.5, "Taurus", 15.5, "mid sign"},
		{180, "Libra", 0, "autumnal point"},
		{359.999, "Pisces", 29.999, "last of the wheel"},
		{360, "Aries", 0, "full turn wraps"},
		{-1e-17, "Aries", 0, "tiny negative must not index past Pisces"},
		{-30, "Pisces", 0, "negative wraps"},
	}
	for _, c := range cases {
		sign, deg := zodiac(c.lon)
		if sign != c.sign || math.Abs(deg-c.degree) > 1e-9 {
			t.Errorf("%s: zodiac(%v) = %s %v, want %s %v", c.comment, c.lon, sign, deg, c.sign, c.degree)
		}
	}
}

func TestMoon_SouthMirrorsEmoji(t *testing.T) {
	cases := []struct {
		date, north, south string
	}{
		{"2000-01-06T18:14:00Z", "🌑", "🌑"},
		{"2000-01-10T00:00:00Z", "🌒", "🌘"},
		{"2000-01-14T13:34:00Z", "🌓", "🌗"},
		{"2000-01-18T00:00:00Z", "🌔", "🌖"},
		{"2000-01-21T04:40:00Z", "🌕", "🌕"},
		{"2000-01-25T00:00:00Z", "🌖", "🌔"},
		{"2000-01-28T07:57:00Z", "🌗", "🌓"},
		{"2000-02-01T00:00:00Z", "🌘", "🌒"},
	}
	for _, c := range cases {
		n := castMoon(t, url.Values{"date": {c.date}})
		s := castMoon(t, url.Values{"date": {c.date}, "south": {"true"}})
		if n.Emoji != c.north || s.Emoji != c.south || n.Phase != s.Phase {
			t.Errorf("%s: north %s %s, south %s %s; want %s / %s", c.date, n.Emoji, n.Phase, s.Emoji, s.Phase, c.north, c.south)
		}
	}
}

func TestMoon_DateInput(t *testing.T) {
	if got := castMoon(t, url.Values{"date": {"2000-01-06"}}).Time; !got.Equal(mustTime(t, "2000-01-06T00:00:00Z")) {
		t.Errorf("bare date: got %s, want 2000-01-06 00:00 UTC", got)
	}
	if got := castMoon(t, url.Values{"date": {"2000-01-07T03:14:00+09:00"}}).Time; got.Location() != time.UTC || got.Hour() != 18 {
		t.Errorf("offset date: got %s, want 2000-01-06 18:14 UTC", got)
	}
	m := castMoon(t, url.Values{"date": {"2000-01-06T18:14:00Z"}})
	if m.Phase != "New Moon" || m.Illumination > 0.1 {
		t.Errorf("2000-01-06 18:14: got %s %.3f%%, want New Moon near 0%%", m.Phase, m.Illumination)
	}

	o, _ := Find("moon")
	bad := []url.Values{
		{"date": {"yesterday"}},
		{"date": {"2000-13-01"}},
		{"date": {"2000-01-06 18:14"}},
		{"date": {"1899-12-31"}},
		{"date": {"2101-01-01"}},
		{"date": {"2100-12-31T23:00:00-05:00"}}, // 2101 in UTC
		{"south": {"maybe"}},
		{"north": {"true"}},
	}
	for _, v := range bad {
		if _, err := o.Run(v); err == nil {
			t.Errorf("Run(%v): want an error", v)
		}
	}
	for _, d := range []string{"1900-01-01", "2100-12-31T23:59:59Z"} {
		castMoon(t, url.Values{"date": {d}})
	}
}

// Every week from 1990 to 2040: the next new and full moons lie ahead within
// one cycle and sit on their elongation, and the age points back to a new moon.
func TestMoon_NextAndAgeInvariants(t *testing.T) {
	const maxCycle = 29*24*time.Hour + 22*time.Hour // just above the longest lunation is about 29.83 days
	start, end := mustTime(t, "1990-01-01T00:00:00Z"), mustTime(t, "2040-01-01T00:00:00Z")
	for at := start; at.Before(end); at = at.Add(7*24*time.Hour + 3*time.Hour) {
		m := readMoon(at, false, false)
		for name, next := range map[string]time.Time{"next_new": m.NextNew, "next_full": m.NextFull} {
			if !next.After(at) || next.Sub(at) > maxCycle {
				t.Fatalf("%s: %s = %s, want within one cycle after", at, name, next)
			}
		}
		if e := wrap180(elongation(julianDay(m.NextNew))); math.Abs(e) > 1e-3 {
			t.Fatalf("%s: elongation at next_new = %v", at, e)
		}
		if e := wrap180(elongation(julianDay(m.NextFull)) - 180); math.Abs(e) > 1e-3 {
			t.Fatalf("%s: elongation at next_full = %v", at, e)
		}
		if m.AgeDays < 0 || m.AgeDays > 29.9 {
			t.Fatalf("%s: age %v days", at, m.AgeDays)
		}
		prev := julianDay(at) - m.AgeDays
		if e := wrap180(elongation(prev)); math.Abs(e) > 1e-3 {
			t.Fatalf("%s: elongation at age origin = %v", at, e)
		}
	}

	// Asked at the exact instant of a new moon, the next one is a month away.
	x := crossing(julianDay(mustTime(t, "2024-04-08T18:21:00Z")), 0)
	if next := nextCrossing(x, 0); next-x < 29 {
		t.Errorf("at new moon %s: next new %s is not the following lunation", fromJulianDay(x), fromJulianDay(next))
	}
	if prev := prevCrossing(x+1e-7, 0); math.Abs(prev-x) > 1e-5 {
		t.Errorf("just after new moon %s: previous new %s", fromJulianDay(x), fromJulianDay(prev))
	}
}
