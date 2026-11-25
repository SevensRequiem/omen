package oracle

import (
	"math"
	"testing"
)

func arcsec(a, b float64) float64 { return math.Abs(wrap180(a-b)) * 3600 }

// Heliocentric l, b, r of date at 2018-10-27 0h TT from full VSOP87; Pluto's
// J2000 position at 1992-10-13 0h TT. Tolerances are four times each method's
// stated RMS (JPL Table 1: Mercury 15", Mars 40", Pluto 5"; Schlyter's
// elements for Jupiter and Saturn about 1–2').
func TestPlanets_Heliocentric(t *testing.T) {
	const jd2018 = 2458418.5
	T := (jd2018 - jdJ2000) / 36525
	jup, sat := jupiterSaturn(jd2018 - 2451543.5)
	cases := []struct {
		name    string
		v       vec
		l, b, r float64
		tol     float64 // arcseconds
	}{
		{"Mercury", jplMercury.heliocentric(T), 287.4887, -6.0086, 0.45113, 60},
		{"Mars", jplMars.heliocentric(T), 2.0015, -1.3683, 1.39306, 160},
		{"Jupiter", jup, 241.5873, 0.8216, 5.36848, 120},
		{"Saturn", sat, 279.5108, 0.6141, 10.06266, 120},
		{"Pluto J2000 1992", jplPluto.heliocentricJ2000((2448908.5 - jdJ2000) / 36525), 232.74071, 14.58782, 29.711111, 20},
	}
	for _, c := range cases {
		l, b, r := spherical(c.v)
		// Schlyter leaves r unperturbed, which costs Saturn about 0.02 au.
		if arcsec(l, c.l) > c.tol || arcsec(b, c.b) > c.tol || math.Abs(r-c.r) > 0.025 {
			t.Errorf("%s: got %.4f %.4f %.5f, want %.4f %.4f %.5f (Δl %.1f\")", c.name, l, b, r, c.l, c.b, c.r, arcsec(l, c.l))
		}
	}
}

// Schlyter's worked check at 1990-04-19 0h (d = −3543): his own printed
// results to his four decimals, and the almanac to his stated accuracy.
func TestPlanets_SchlyterCheck(t *testing.T) {
	jup, sat := jupiterSaturn(-3543)
	jl, _, _ := spherical(jup)
	sl, sb, _ := spherical(sat)
	cases := []struct {
		name          string
		got, own, alm float64
	}{
		{"Jupiter lon", jl, 105.2423, 105.2603},
		{"Saturn lon", sl, 289.3824, 289.3864},
		{"Saturn lat", sb, 0.1845, 0.1816},
	}
	for _, c := range cases {
		if math.Abs(wrap180(c.got-c.own)) > 1.5e-4 || math.Abs(wrap180(c.got-c.alm)) > 0.03 {
			t.Errorf("%s = %.4f, want %.4f (almanac %.4f)", c.name, c.got, c.own, c.alm)
		}
	}
}

// The Earth from the EMB row, turned around, must agree with the Meeus ch. 25
// Sun (stated 0.01°) after taking off its aberration and nutation terms.
func TestPlanets_EarthAgreesWithSun(t *testing.T) {
	for y := 1900.0; y <= 2100; y += 2.7 {
		T := (y - 2000) / 100
		lon, _, _ := spherical(earth(T))
		sun := sunApparentLongitude(T) + 0.00569 + 0.00478*sind(125.04-1934.136*T)
		if d := arcsec(lon+180, sun); d > 36 {
			t.Errorf("%.1f: Earth+180° is %.1f\" from the Sun", y, d)
		}
	}
}

// Apparent geocentric longitudes read off published aspect tables (±0.03°,
// i.e. 108"); each tolerance adds the method's stated accuracy.
func TestPlanets_ApparentGeocentric(t *testing.T) {
	dm := func(d, m float64) float64 { return d + m/60 }
	byName := map[string]body{}
	for _, b := range bodies {
		byName[b.name] = b
	}
	cases := []struct {
		body, at string
		want     float64
		method   float64 // arcseconds
	}{
		{"Neptune", "2026-01-02T12:23:00Z", dm(359, 31), 10},
		{"Neptune", "2026-01-23T13:17:00Z", dm(359, 55), 10},
		{"Uranus", "2026-01-06T13:04:00Z", dm(57, 48), 50},
		{"Uranus", "2026-01-21T02:16:00Z", dm(57, 32), 50},
		{"Saturn", "2026-01-27T17:57:00Z", dm(358, 13), 120},
		{"Saturn", "2026-01-29T19:56:00Z", dm(358, 25), 120},
		{"Venus", "2026-02-07T11:59:00Z", dm(326, 19), 20},
		{"Venus", "2026-02-10T07:00:00Z", dm(329, 49), 20},
		{"Mars", "2026-02-25T23:00:00Z", dm(326, 20), 40},
		{"Mars", "2026-03-02T12:27:00Z", dm(329, 56), 40},
		{"Mars", "2026-04-08T09:51:00Z", dm(358, 54), 40},
		{"Jupiter", "2026-04-27T11:11:00Z", dm(108, 26), 120},
		{"Jupiter", "2026-05-25T00:54:00Z", dm(112, 47), 120},
		{"Jupiter", "2026-06-24T04:11:00Z", dm(118, 42), 120},
		{"Mercury", "2026-05-17T01:02:00Z", dm(59, 8), 15},
	}
	for _, c := range cases {
		got := byName[c.body].lon(centuries(julianDay(mustTime(t, c.at))))
		if d := arcsec(got, c.want); d > 108+c.method {
			t.Errorf("%s at %s: got %.4f, want %.4f (%.0f\" off)", c.body, c.at, got, c.want, d)
		}
	}
}

func TestPlanets_KeplerSolves(t *testing.T) {
	for _, e := range []float64{0, 0.0068, 0.2056, 0.2488, 0.9} {
		for M := -720.0; M <= 720; M += 7.3 {
			E := kepler(M, e)
			if d := wrap180(E - e*180/math.Pi*sind(E) - M); math.Abs(d) > 1e-9 {
				t.Fatalf("kepler(%v, %v) = %v leaves %v°", M, e, E, d)
			}
		}
	}
}
