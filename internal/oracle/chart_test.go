package oracle

import (
	"math"
	"net/url"
	"strings"
	"testing"
)

func castAs[R Reading](t *testing.T, name string, v url.Values) R {
	t.Helper()
	o, ok := Find(name)
	if !ok {
		t.Fatalf("%s is not registered", name)
	}
	env, err := o.Run(v)
	if err != nil {
		t.Fatalf("Run(%v): %v", v, err)
	}
	return env.Result.(R)
}

// hourAngleAltitude places an ecliptic degree in the local sky by the
// equatorial route, which the house code never takes: it works in right
// ascension only.
func hourAngleAltitude(lon, eps, ramc, lat float64) (hourAngle, altitude, semiArc float64) {
	ra := math.Atan2(sind(lon)*cosd(eps), cosd(lon)) * 180 / math.Pi
	dec := math.Asin(sind(eps)*sind(lon)) * 180 / math.Pi
	hourAngle = wrap180(ramc - ra)
	altitude = math.Asin(sind(lat)*sind(dec)+cosd(lat)*cosd(dec)*cosd(hourAngle)) * 180 / math.Pi
	return hourAngle, altitude, math.Acos(-tand(lat)*tand(dec)) * 180 / math.Pi
}

// The Ascendant must be rising on the eastern horizon, the Midheaven must be
// on the meridian, and each Placidus cusp must stand at its third of the
// semi-arc. East of the meridian the hour angle is negative.
func TestHouses_Geometry(t *testing.T) {
	const tol = 1e-6
	for _, lat := range []float64{-66, -45, -33.87, 0, 10, 41.88, 51.48, 60, 66} {
		for jd := 2415030.3; jd < 2488000; jd += 3331.77 {
			for _, lon := range []float64{-122.4, 0, 151.2} {
				h, err := houses("placidus", jd, lat, lon)
				if err != nil {
					t.Fatalf("lat %v jd %v: %v", lat, jd, err)
				}
				eps := obliquity(centuries(jd))
				ramc := siderealTime(jd, eps) + lon
				at := func(l float64) (float64, float64, float64) { return hourAngleAltitude(l, eps, ramc, lat) }
				if ha, alt, _ := at(h.Ascendant.Longitude); math.Abs(alt) > tol || ha >= 0 {
					t.Errorf("lat %v jd %v: Ascendant altitude %v, hour angle %v", lat, jd, alt, ha)
				}
				if ha, _, _ := at(h.Midheaven.Longitude); math.Abs(ha) > tol {
					t.Errorf("lat %v jd %v: Midheaven hour angle %v", lat, jd, ha)
				}
				for _, c := range []struct {
					house int
					want  func(dsa float64) float64
				}{
					{11, func(d float64) float64 { return -d / 3 }},
					{12, func(d float64) float64 { return -2 * d / 3 }},
					{2, func(d float64) float64 { return -d - (180-d)/3 }},
					{3, func(d float64) float64 { return -d - 2*(180-d)/3 }},
				} {
					ha, _, dsa := at(h.Cusps[c.house-1])
					if d := math.Abs(wrap180(ha - c.want(dsa))); d > tol {
						t.Errorf("lat %v jd %v: cusp %d is %v° from its place", lat, jd, c.house, d)
					}
				}
				total := 0.0
				for i, c := range h.Cusps {
					span := mod360(h.Cusps[(i+1)%12] - c)
					if span <= 0 || span >= 180 {
						t.Errorf("lat %v jd %v: house %d spans %v°", lat, jd, i+1, span)
					}
					total += span
					if got := h.of(c + span/2); got != i+1 {
						t.Errorf("lat %v jd %v: middle of house %d reads as %d", lat, jd, i+1, got)
					}
				}
				if math.Abs(total-360) > tol {
					t.Errorf("lat %v jd %v: houses span %v°", lat, jd, total)
				}
			}
		}
	}
}

func TestHouses_Systems(t *testing.T) {
	jd := julianDay(mustTime(t, "2000-01-01T12:00:00Z"))
	for _, lat := range []float64{-89, -70, 0, 51.48, 70, 89, 90} {
		for _, system := range []string{"whole", "equal"} {
			h, err := houses(system, jd, lat, 0)
			if err != nil {
				t.Fatalf("%s at %v: %v", system, lat, err)
			}
			asc := h.Ascendant.Longitude
			if d := mod360(asc - h.Midheaven.Longitude); d <= 0 || d >= 180 {
				t.Errorf("%s at %v: Ascendant %v° past the Midheaven", system, lat, d)
			}
			want := asc
			if system == "whole" {
				want = math.Floor(asc/30) * 30
			}
			if h.Cusps[0] != want || h.of(asc) != 1 || mod360(h.Cusps[7]-h.Cusps[0]) != 210 {
				t.Errorf("%s at %v: cusps %v for Ascendant %v", system, lat, h.Cusps, asc)
			}
		}
	}
	for _, lat := range []float64{66.6, -66.6, 90} {
		if _, err := houses("placidus", jd, lat, 0); err == nil {
			t.Errorf("placidus at %v: no error", lat)
		}
	}
}

func TestAspectBetween(t *testing.T) {
	cases := []struct {
		name           string
		a, b           Placement
		maxOrb         float64
		aspect         string
		orb            float64
		applying, none bool
	}{
		{name: "exact trine", a: Placement{Longitude: 130, Speed: 1}, b: Placement{Longitude: 10}, maxOrb: 10, aspect: "trine"},
		{name: "applying conjunction from behind", a: Placement{Longitude: 8, Speed: 1}, b: Placement{Longitude: 10}, maxOrb: 10, aspect: "conjunction", orb: 2, applying: true},
		{name: "separating conjunction", a: Placement{Longitude: 12, Speed: 1}, b: Placement{Longitude: 10}, maxOrb: 10, aspect: "conjunction", orb: 2},
		{name: "retrograde closes from ahead", a: Placement{Longitude: 12, Speed: -1}, b: Placement{Longitude: 10}, maxOrb: 10, aspect: "conjunction", orb: 2, applying: true},
		{name: "across 0° Aries", a: Placement{Longitude: 359, Speed: 1}, b: Placement{Longitude: 2}, maxOrb: 10, aspect: "conjunction", orb: 3, applying: true},
		{name: "square the other way round", a: Placement{Longitude: 10}, b: Placement{Longitude: 98, Speed: 1}, maxOrb: 10, aspect: "square", orb: 2, applying: true},
		{name: "opposition past exact", a: Placement{Longitude: 185, Speed: 13}, b: Placement{Longitude: 0, Speed: 1}, maxOrb: 10, aspect: "opposition", orb: 5},
		{name: "sextile at its orb", a: Placement{Longitude: 65}, b: Placement{}, maxOrb: 10, aspect: "sextile", orb: 5},
		{name: "sextile past its orb", a: Placement{Longitude: 65.01}, b: Placement{}, maxOrb: 10, none: true},
		{name: "capped orb", a: Placement{Longitude: 3}, b: Placement{}, maxOrb: 2, none: true},
		{name: "between aspects", a: Placement{Longitude: 45}, b: Placement{}, maxOrb: 10, none: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := aspectBetween(c.a, c.b, c.maxOrb)
			if ok == c.none {
				t.Fatalf("found = %v", ok)
			}
			if ok && (got.Aspect != c.aspect || math.Abs(got.Orb-c.orb) > 1e-9 || got.Applying != c.applying) {
				t.Errorf("got %+v", got)
			}
		})
	}
}

func placement(t *testing.T, ps []Placement, name string) Placement {
	t.Helper()
	for _, p := range ps {
		if p.Body == name {
			return p
		}
	}
	t.Fatalf("no %s in %v", name, ps)
	return Placement{}
}

// Stations are from the almanac as I remember it, not fetched: Saturn turned
// direct on 2000-01-12 and Jupiter on 1999-12-20, and Mercury was retrograde
// from 2026-02-26 to 2026-03-20. Each date sits well inside its period.
func TestSky_Retrograde(t *testing.T) {
	cases := []struct {
		date, body string
		retrograde bool
	}{
		{"2000-01-01T12:00:00Z", "Saturn", true},
		{"2000-01-01T12:00:00Z", "Jupiter", false},
		{"2000-02-01T12:00:00Z", "Saturn", false},
		{"2026-03-08T00:00:00Z", "Mercury", true},
		{"2026-04-15T00:00:00Z", "Mercury", false},
		{"2026-04-15T00:00:00Z", "North Node", true},
	}
	for _, c := range cases {
		s := castAs[Sky](t, "sky", url.Values{"date": {c.date}})
		if p := placement(t, s.Placements, c.body); p.Retrograde != c.retrograde {
			t.Errorf("%s on %s: retrograde = %v (%.4f°/day)", c.body, c.date, p.Retrograde, p.Speed)
		}
		for _, name := range []string{"Sun", "Moon"} {
			if p := placement(t, s.Placements, name); p.Retrograde || p.Speed <= 0 {
				t.Errorf("%s on %s moves %.4f°/day", name, c.date, p.Speed)
			}
		}
	}
}

// The Sun and Moon of the sky oracle are the ones the moon oracle reports.
func TestSky_AgreesWithMoon(t *testing.T) {
	const date = "2026-12-24T01:29:00Z"
	s := castAs[Sky](t, "sky", url.Values{"date": {date}})
	m := castMoon(t, url.Values{"date": {date}})
	moon, sun := placement(t, s.Placements, "Moon"), placement(t, s.Placements, "Sun")
	if moon.Sign != m.Sign || moon.SignDegree != m.SignDegree {
		t.Errorf("Moon at %s %v, moon oracle says %s %v", moon.Sign, moon.SignDegree, m.Sign, m.SignDegree)
	}
	if d := math.Abs(mod360(moon.Longitude-sun.Longitude) - m.Elongation); d > 1e-9 {
		t.Errorf("elongation differs by %v°", d)
	}
	found := false
	for _, a := range s.Aspects {
		found = found || a.A == "Sun" && a.B == "Moon" && a.Aspect == "opposition" && a.Orb < 0.02
	}
	if !found {
		t.Errorf("no Sun-Moon opposition at the full moon: %v", s.Aspects)
	}
}

// Steve Jobs, 1955-02-24 19:15 PST, San Francisco: the chart is printed all
// over with Sun 5°45' Pisces, Moon 7°45' Aries and 22°17' Virgo rising. These
// are from memory, not fetched, so the tolerance is loose; the geometry test
// above is the strict one.
func TestNatal_KnownChart(t *testing.T) {
	n := castAs[Natal](t, "natal", url.Values{"date": {"1955-02-24 19:15"}, "tz": {"America/Los_Angeles"}, "lat": {"37.7833"}, "lon": {"-122.4167"}})
	if !n.Time.Equal(mustTime(t, "1955-02-25T03:15:00Z")) || !n.TimeKnown {
		t.Fatalf("time = %v", n.Time)
	}
	want := []struct {
		name string
		lon  float64
	}{
		{"Sun", 330 + 5 + 45.0/60}, {"Moon", 7 + 45.0/60},
	}
	for _, w := range want {
		if d := arcsec(placement(t, n.Placements, w.name).Longitude, w.lon); d > 120 {
			t.Errorf("%s is %.0f\" off", w.name, d)
		}
	}
	if d := arcsec(n.Houses.Ascendant.Longitude, 150+22+17.0/60); d > 120 {
		t.Errorf("Ascendant %v is %.0f\" off", n.Houses.Ascendant, d)
	}
	if n.Houses.System != "placidus" || placement(t, n.Placements, "Sun").House != 6 {
		t.Errorf("houses = %+v", n.Houses)
	}
	b := n.Balance
	if b.Fire+b.Earth+b.Air+b.Water != planetCount || b.Cardinal+b.Fixed+b.Mutable != planetCount {
		t.Errorf("balance = %+v", b)
	}
	if !strings.Contains(n.Text(), "Virgo rising") || strings.HasSuffix(n.Text(), "\n") {
		t.Errorf("text = %q", n.Text())
	}
}

func TestNatal_Time(t *testing.T) {
	cases := []struct {
		name      string
		v         url.Values
		utc       string
		timeKnown bool
	}{
		{"offset", url.Values{"date": {"1990-05-17T14:30:00-05:00"}}, "1990-05-17T19:30:00Z", true},
		{"offset wins over tz", url.Values{"date": {"1990-05-17T14:30:00-05:00"}, "tz": {"Asia/Tokyo"}}, "1990-05-17T19:30:00Z", true},
		{"zone in summer", url.Values{"date": {"1990-07-01 12:00"}, "tz": {"America/Chicago"}}, "1990-07-01T17:00:00Z", true},
		{"zone in winter", url.Values{"date": {"1990-01-01T12:00:30"}, "tz": {"America/Chicago"}}, "1990-01-01T18:00:30Z", true},
		{"no zone is UTC", url.Values{"date": {"1990-07-01T12:00"}}, "1990-07-01T12:00:00Z", true},
		{"bare date is local noon", url.Values{"date": {"1990-07-01"}, "tz": {"Asia/Tokyo"}}, "1990-07-01T03:00:00Z", false},
		{"first year", url.Values{"date": {"1900-01-01T00:00:00Z"}}, "1900-01-01T00:00:00Z", true},
		{"last year", url.Values{"date": {"2100-12-31T23:59:59Z"}}, "2100-12-31T23:59:59Z", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			n := castAs[Natal](t, "natal", c.v)
			if !n.Time.Equal(mustTime(t, c.utc)) || n.TimeKnown != c.timeKnown || n.Houses != nil {
				t.Errorf("time %v, known %v, houses %v", n.Time, n.TimeKnown, n.Houses)
			}
		})
	}
}

func TestNatal_Rejects(t *testing.T) {
	at := func(more url.Values) url.Values {
		v := url.Values{"date": {"1990-05-17T14:30:00Z"}}
		for k, vals := range more {
			v[k] = vals
		}
		return v
	}
	cases := []struct {
		name string
		v    url.Values
	}{
		{"no date", url.Values{}},
		{"garbage date", url.Values{"date": {"yesterday"}}},
		{"before 1900", url.Values{"date": {"1899-12-31T23:59:59Z"}}},
		{"after 2100", url.Values{"date": {"2101-01-01T00:00:00Z"}}},
		{"year pushed out by the zone", url.Values{"date": {"1900-01-01 00:00"}, "tz": {"Asia/Tokyo"}}},
		{"unknown zone", url.Values{"date": {"1990-05-17 14:30"}, "tz": {"Mars/Olympus"}}},
		{"server zone", url.Values{"date": {"1990-05-17 14:30"}, "tz": {"Local"}}},
		{"zone path", url.Values{"date": {"1990-05-17 14:30"}, "tz": {"../../etc/passwd"}}},
		{"lat alone", at(url.Values{"lat": {"10"}})},
		{"lon alone", at(url.Values{"lon": {"10"}})},
		{"lat over", at(url.Values{"lat": {"90.0001"}, "lon": {"0"}})},
		{"lat under", at(url.Values{"lat": {"-90.0001"}, "lon": {"0"}})},
		{"lon over", at(url.Values{"lat": {"0"}, "lon": {"180.0001"}})},
		{"lat NaN", at(url.Values{"lat": {"NaN"}, "lon": {"0"}})},
		{"lon infinite", at(url.Values{"lat": {"0"}, "lon": {"Inf"}})},
		{"lat text", at(url.Values{"lat": {"north"}, "lon": {"0"}})},
		{"house system", at(url.Values{"houses": {"koch"}})},
		{"placidus at the pole", at(url.Values{"lat": {"80"}, "lon": {"0"}})},
		{"bad place with no time", url.Values{"date": {"1990-05-17"}, "lat": {"95"}, "lon": {"0"}}},
		{"unresolved profile", url.Values{"profile": {"me"}}},
	}
	o, _ := Find("natal")
	for _, c := range cases {
		if _, err := o.Run(c.v); err == nil {
			t.Errorf("%s: no error", c.name)
		}
	}
	for _, v := range []url.Values{
		at(url.Values{"lat": {"90"}, "lon": {"180"}, "houses": {"whole"}}),
		at(url.Values{"lat": {"-90"}, "lon": {"-180"}, "houses": {"equal"}}),
		at(url.Values{"lat": {"0"}, "lon": {"0"}}),
	} {
		if n := castAs[Natal](t, "natal", v); n.Houses == nil {
			t.Errorf("%v: no houses", v)
		}
	}
}

func TestTransits(t *testing.T) {
	birth := url.Values{"date": {"1990-05-17T19:30:00Z"}, "lat": {"41.88"}, "lon": {"-87.63"}}
	// At the birth moment every body sits on its own natal place.
	same := castAs[Transits](t, "transits", url.Values{"date": birth["date"], "lat": birth["lat"], "lon": birth["lon"], "at": birth["date"]})
	for _, p := range same.Placements {
		found := false
		for _, a := range same.Aspects {
			found = found || a.A == p.Body && a.B == p.Body && a.Aspect == "conjunction" && a.Orb < 1e-9
		}
		if !found || p.House == 0 {
			t.Errorf("%s: no conjunction to itself, or no house (%d)", p.Body, p.House)
		}
	}
	later := castAs[Transits](t, "transits", url.Values{"date": birth["date"], "at": {"2027-01-01"}})
	if later.Houses != nil || !later.Time.Equal(mustTime(t, "2027-01-01T00:00:00Z")) {
		t.Errorf("houses %v, time %v", later.Houses, later.Time)
	}
	for _, a := range later.Aspects {
		if a.Orb > transitOrb || a.B == "Ascendant" || a.B == "Midheaven" {
			t.Errorf("aspect %+v", a)
		}
	}
	o, _ := Find("transits")
	if _, err := o.Run(url.Values{"date": birth["date"], "at": {"2101-01-01"}}); err == nil {
		t.Error("at after 2100: no error")
	}
}

func FuzzNatal(f *testing.F) {
	f.Add("1955-02-24 19:15", "America/Los_Angeles", "37.7833", "-122.4167", "placidus")
	f.Add("1990-05-17T14:30:00-05:00", "UTC", "-33.87", "151.21", "whole")
	f.Add("2000-02-29", "Asia/Kolkata", "", "", "equal")
	f.Add("1990-05-17T14:30:00Z", "../../etc/passwd", "66.5", "0", "placidus")
	f.Add("1990-05-17T14:30:00Z", "Local", "NaN", "-Inf", "placidus")
	f.Add("1900-01-01T00:00:00+14:00", "", "1e308", "0x1p-2", "")
	o, _ := Find("natal")
	f.Fuzz(func(t *testing.T, date, tz, lat, lon, system string) {
		env, err := o.Run(url.Values{"date": {date}, "tz": {tz}, "lat": {lat}, "lon": {lon}, "houses": {system}})
		if err != nil {
			return
		}
		n := env.Result.(Natal)
		for _, p := range n.Placements {
			if !(p.Longitude >= 0 && p.Longitude < 360) || math.IsNaN(p.Speed) {
				t.Fatalf("%+v", p)
			}
		}
		if h := n.Houses; h != nil {
			for _, c := range h.Cusps {
				if !(c >= 0 && c < 360) {
					t.Fatalf("cusps %v", h.Cusps)
				}
			}
		}
		_ = n.Text()
	})
}
