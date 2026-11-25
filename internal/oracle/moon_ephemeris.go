package oracle

import (
	"math"
	"time"
)

// Geocentric Sun and Moon positions after Meeus, Astronomical Algorithms,
// 2nd ed. The Moon uses all 60 longitude terms of table 47.A (about 10"),
// the Sun the low-accuracy ch. 25 theory (about 0.01°), so the elongation is
// good to about 0.01° and phase instants to about two minutes.

const (
	synodicMonth = 29.530588853
	meanRate     = 360 / synodicMonth // elongation, degrees per day
	jdUnixEpoch  = 2440587.5
	jdJ2000      = 2451545.0
)

func sind(x float64) float64 { return math.Sin(x * math.Pi / 180) }

// mod360 maps x into [0, 360). A tiny negative remainder plus 360 rounds to
// exactly 360 in float64, which would index past the end of a sign table.
func mod360(x float64) float64 {
	r := math.Mod(x, 360)
	if r < 0 {
		r += 360
	}
	if r >= 360 {
		return 0
	}
	return r
}

func wrap180(x float64) float64 { return mod360(x+180) - 180 }

func julianDay(t time.Time) float64 { return float64(t.UnixNano())/86400e9 + jdUnixEpoch }

func fromJulianDay(jd float64) time.Time {
	return time.Unix(0, int64(math.Round((jd-jdUnixEpoch)*86400e9))).UTC().Round(time.Second)
}

// deltaT is TT − UT in seconds, from the Espenak–Meeus polynomials (NASA
// eclipse site, 2006). Dates are limited to 1900–2100 before they get here.
// The 2005–2050 fit runs about 6 s high against the observed ~69 s of 2026,
// which moves the Moon by 3" and a phase instant by 6 s.
func deltaT(jd float64) float64 {
	y := 2000 + (jd-2451544.5)/365.2425
	switch {
	case y < 1920:
		t := y - 1900
		return -2.79 + t*(1.494119+t*(-0.0598939+t*(0.0061966-0.000197*t)))
	case y < 1941:
		t := y - 1920
		return 21.20 + t*(0.84493+t*(-0.076100+0.0020936*t))
	case y < 1961:
		t := y - 1950
		return 29.07 + 0.407*t - t*t/233 + t*t*t/2547
	case y < 1986:
		t := y - 1975
		return 45.45 + 1.067*t - t*t/260 - t*t*t/718
	case y < 2005:
		t := y - 2000
		return 63.86 + t*(0.3345+t*(-0.060374+t*(0.0017275+t*(0.000651814+0.00002373599*t))))
	case y < 2050:
		t := y - 2000
		return 62.92 + 0.32217*t + 0.005589*t*t
	default:
		u := (y - 1820) / 100
		return -20 + 32*u*u - 0.5628*(2150-y)
	}
}

// Table 47.A: multiples of D, M, M', F and the sine coefficient of Σl in 1e-6°.
var lunarLongitudeTerms = [...][5]float64{
	{0, 0, 1, 0, 6288774}, {2, 0, -1, 0, 1274027}, {2, 0, 0, 0, 658314},
	{0, 0, 2, 0, 213618}, {0, 1, 0, 0, -185116}, {0, 0, 0, 2, -114332},
	{2, 0, -2, 0, 58793}, {2, -1, -1, 0, 57066}, {2, 0, 1, 0, 53322},
	{2, -1, 0, 0, 45758}, {0, 1, -1, 0, -40923}, {1, 0, 0, 0, -34720},
	{0, 1, 1, 0, -30383}, {2, 0, 0, -2, 15327}, {0, 0, 1, 2, -12528},
	{0, 0, 1, -2, 10980}, {4, 0, -1, 0, 10675}, {0, 0, 3, 0, 10034},
	{4, 0, -2, 0, 8548}, {2, 1, -1, 0, -7888}, {2, 1, 0, 0, -6766},
	{1, 0, -1, 0, -5163}, {1, 1, 0, 0, 4987}, {2, -1, 1, 0, 4036},
	{2, 0, 2, 0, 3994}, {4, 0, 0, 0, 3861}, {2, 0, -3, 0, 3665},
	{0, 1, -2, 0, -2689}, {2, 0, -1, 2, -2602}, {2, -1, -2, 0, 2390},
	{1, 0, 1, 0, -2348}, {2, -2, 0, 0, 2236}, {0, 1, 2, 0, -2120},
	{0, 2, 0, 0, -2069}, {2, -2, -1, 0, 2048}, {2, 0, 1, -2, -1773},
	{2, 0, 0, 2, -1595}, {4, -1, -1, 0, 1215}, {0, 0, 2, 2, -1110},
	{3, 0, -1, 0, -892}, {2, 1, 1, 0, -810}, {4, -1, -2, 0, 759},
	{0, 2, -1, 0, -713}, {2, 2, -1, 0, -700}, {2, 1, -2, 0, 691},
	{2, -1, 0, -2, 596}, {4, 0, 1, 0, 549}, {0, 0, 4, 0, 537},
	{4, -1, 0, 0, 520}, {1, 0, -2, 0, -487}, {2, 1, 0, -2, -399},
	{0, 0, 2, -2, -381}, {1, 1, 1, 0, 351}, {3, 0, -2, 0, -340},
	{4, 0, -3, 0, 330}, {2, -1, 2, 0, 327}, {0, 2, 1, 0, -323},
	{1, 1, -1, 0, 299}, {2, 0, 3, 0, 294},
}

// moonGeometricLongitude is ch. 47's λ for T Julian centuries of TD from J2000.
func moonGeometricLongitude(T float64) float64 {
	T2, T3, T4 := T*T, T*T*T, T*T*T*T
	Lp := 218.3164477 + 481267.88123421*T - 0.0015786*T2 + T3/538841 - T4/65194000
	D := 297.8501921 + 445267.1114034*T - 0.0018819*T2 + T3/545868 - T4/113065000
	M := 357.5291092 + 35999.0502909*T - 0.0001536*T2 + T3/24490000
	Mp := 134.9633964 + 477198.8675055*T + 0.0087414*T2 + T3/69699 - T4/14712000
	F := 93.2720950 + 483202.0175233*T - 0.0036539*T2 - T3/3526000 + T4/863310000
	E := 1 - 0.002516*T - 0.0000074*T2
	A1 := 119.75 + 131.849*T
	A2 := 53.09 + 479264.290*T
	sum := 3958*sind(A1) + 1962*sind(Lp-F) + 318*sind(A2)
	for _, c := range lunarLongitudeTerms {
		// Terms in M shrink with the Earth's orbital eccentricity.
		amp := c[4] * math.Pow(E, math.Abs(c[1]))
		sum += amp * sind(c[0]*D+c[1]*M+c[2]*Mp+c[3]*F)
	}
	return mod360(Lp + sum/1e6)
}

// nutationLongitude is Δψ in degrees from the ch. 22 short series (0.5").
func nutationLongitude(T float64) float64 {
	omega := 125.04452 - 1934.136261*T
	L := 280.4665 + 36000.7698*T
	Lp := 218.3165 + 481267.8813*T
	return (-17.20*sind(omega) - 1.32*sind(2*L) - 0.23*sind(2*Lp) + 0.21*sind(2*omega)) / 3600
}

// sunApparentLongitude is ch. 25's low-accuracy apparent λ☉, with aberration
// and the main nutation term built in.
func sunApparentLongitude(T float64) float64 {
	L0 := 280.46646 + 36000.76983*T + 0.0003032*T*T
	M := 357.52911 + 35999.05029*T - 0.0001537*T*T
	C := (1.914602-0.004817*T-0.000014*T*T)*sind(M) + (0.019993-0.000101*T)*sind(2*M) + 0.000289*sind(3*M)
	omega := 125.04 - 1934.136*T
	return mod360(L0 + C - 0.00569 - 0.00478*sind(omega))
}

// centuries is Julian centuries of TT from J2000 at a UT Julian day.
func centuries(jd float64) float64 { return (jd + deltaT(jd)/86400 - jdJ2000) / 36525 }

func moonApparentLongitude(T float64) float64 {
	return mod360(moonGeometricLongitude(T) + nutationLongitude(T))
}

// positions returns the apparent ecliptic longitudes of the Moon and Sun at a UT Julian day.
func positions(jd float64) (moon, sun float64) {
	T := centuries(jd)
	return moonApparentLongitude(T), sunApparentLongitude(T)
}

func elongation(jd float64) float64 {
	moon, sun := positions(jd)
	return mod360(moon - sun)
}

// root finds where f, a wrapped angular difference in degrees, is zero near
// jd. Every f passed here rises monotonically at roughly rate degrees a day
// and has one zero within the reach of the first step, so the secant method
// converges to it; it stops at 1e-6 day (0.09 s).
func root(f func(float64) float64, jd, rate float64) float64 {
	x0, x1 := jd, jd-f(jd)/rate
	f0, f1 := f(x0), f(x1)
	for range 50 {
		if f1 == f0 {
			break
		}
		x0, x1 = x1, x1-f1*(x1-x0)/(f1-f0)
		f0, f1 = f1, f(x1)
		if math.Abs(x1-x0) < 1e-6 {
			break
		}
	}
	return x1
}

// crossing returns the instant near jd at which the elongation equals target.
// The elongation rises monotonically (the Moon outruns the Sun by 10–15° a
// day), so within half a cycle of jd the root is unique.
func crossing(jd, target float64) float64 {
	return root(func(x float64) float64 { return wrap180(elongation(x) - target) }, jd, meanRate)
}

// nextCrossing is the first instant strictly after jd with the given elongation.
func nextCrossing(jd, target float64) float64 {
	x := crossing(jd+mod360(target-elongation(jd))/meanRate, target)
	if x <= jd {
		x = crossing(x+synodicMonth, target)
	}
	return x
}

// prevCrossing is the last instant at or before jd with the given elongation.
func prevCrossing(jd, target float64) float64 {
	x := crossing(jd-mod360(elongation(jd)-target)/meanRate, target)
	if x > jd {
		x = crossing(x-synodicMonth, target)
	}
	return x
}
