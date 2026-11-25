package oracle

import "math"

// Apparent geocentric longitudes of the planets, for void-of-course aspects.
// Mercury, Venus, Mars, Uranus, Neptune, Pluto and the Earth–Moon barycentre
// use JPL's "Approximate Positions of the Planets" (Standish), Table 1, valid
// 1800–2050. Jupiter and Saturn use Paul Schlyter's elements with the great
// inequality and other perturbation terms, since Table 1 only gets them to
// 400" and 600".

type vec [3]float64

func sub(a, b vec) vec { return vec{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }

func cosd(x float64) float64 { return math.Cos(x * math.Pi / 180) }

func spherical(v vec) (lon, lat, r float64) {
	r = math.Sqrt(v[0]*v[0] + v[1]*v[1] + v[2]*v[2])
	return mod360(math.Atan2(v[1], v[0]) * 180 / math.Pi), math.Asin(v[2]/r) * 180 / math.Pi, r
}

func cartesian(lon, lat, r float64) vec {
	return vec{r * cosd(lat) * cosd(lon), r * cosd(lat) * sind(lon), r * sind(lat)}
}

// kepler solves M = E − e·sin E for E, all in degrees, by Newton's method.
func kepler(M, e float64) float64 {
	m := wrap180(M) * math.Pi / 180
	E := m + e*math.Sin(m)
	for range 30 {
		dE := (E - e*math.Sin(E) - m) / (1 - e*math.Cos(E))
		E -= dE
		if math.Abs(dE) < 1e-14 {
			break
		}
	}
	return E * 180 / math.Pi
}

// jplElements is one Table 1 row: a (au), e, I, L, ϖ, Ω (degrees), each as
// value and rate per Julian century.
type jplElements [6][2]float64

var (
	jplMercury = jplElements{{0.38709927, 0.00000037}, {0.20563593, 0.00001906}, {7.00497902, -0.00594749}, {252.25032350, 149472.67411175}, {77.45779628, 0.16047689}, {48.33076593, -0.12534081}}
	jplVenus   = jplElements{{0.72333566, 0.00000390}, {0.00677672, -0.00004107}, {3.39467605, -0.00078890}, {181.97909950, 58517.81538729}, {131.60246718, 0.00268329}, {76.67984255, -0.27769418}}
	jplEMB     = jplElements{{1.00000261, 0.00000562}, {0.01671123, -0.00004392}, {-0.00001531, -0.01294668}, {100.46457166, 35999.37244981}, {102.93768193, 0.32327364}, {0, 0}}
	jplMars    = jplElements{{1.52371034, 0.00001847}, {0.09339410, 0.00007882}, {1.84969142, -0.00813131}, {-4.55343205, 19140.30268499}, {-23.94362959, 0.44441088}, {49.55953891, -0.29257343}}
	jplUranus  = jplElements{{19.18916464, -0.00196176}, {0.04725744, -0.00004397}, {0.77263783, -0.00242939}, {313.23810451, 428.48202785}, {170.95427630, 0.40805281}, {74.01692503, 0.04240589}}
	jplNeptune = jplElements{{30.06992276, 0.00026291}, {0.00859048, 0.00005105}, {1.77004347, 0.00035372}, {-55.12002969, 218.45945325}, {44.96476227, -0.32241464}, {131.78422574, -0.00508664}}
	jplPluto   = jplElements{{39.48211675, -0.00031596}, {0.24882730, 0.00005170}, {17.14001206, 0.00004818}, {238.92903833, 145.20780515}, {224.06891629, -0.04062942}, {110.30393684, -0.01183482}}
)

// orbit places a body from its elements, angles in degrees, in the frame of
// the node's reference plane.
func orbit(a, e, I, node, argPeri, M float64) vec {
	E := kepler(M, e)
	xp, yp := a*(cosd(E)-e), a*math.Sqrt(1-e*e)*sind(E)
	cw, sw, cn, sn, ci, si := cosd(argPeri), sind(argPeri), cosd(node), sind(node), cosd(I), sind(I)
	return vec{
		(cw*cn-sw*sn*ci)*xp + (-sw*cn-cw*sn*ci)*yp,
		(cw*sn+sw*cn*ci)*xp + (-sw*sn+cw*cn*ci)*yp,
		sw*si*xp + cw*si*yp,
	}
}

// heliocentricJ2000 is Table 1's position on the mean ecliptic and equinox of J2000.
func (el jplElements) heliocentricJ2000(T float64) vec {
	var v [6]float64
	for i, r := range el {
		v[i] = r[0] + r[1]*T
	}
	a, e, I, L, peri, node := v[0], v[1], v[2], v[3], v[4], v[5]
	return orbit(a, e, I, node, peri-node, L-peri)
}

// heliocentric precesses Table 1's output to the equinox of date by general
// precession in longitude. The ecliptic's own motion (47"/century) is left
// out: it shifts longitudes by a few arcseconds at most, even for Pluto.
func (el jplElements) heliocentric(T float64) vec {
	lon, lat, r := spherical(el.heliocentricJ2000(T))
	return cartesian(lon+(5029.0966*T+1.11113*T*T)/3600, lat, r)
}

// jupiterSaturn returns Schlyter's heliocentric positions, equinox of date,
// for d days of TT from 1999-12-31 0h.
func jupiterSaturn(d float64) (jupiter, saturn vec) {
	Mj := 19.8950 + 0.0830853001*d
	Ms := 316.9670 + 0.0334442282*d
	j := orbit(5.20256, 0.048498+4.469e-9*d, 1.3030-1.557e-7*d, 100.4542+2.76854e-5*d, 273.8777+1.64505e-5*d, Mj)
	s := orbit(9.55475, 0.055546-9.499e-9*d, 2.4886-1.081e-7*d, 113.6634+2.38980e-5*d, 339.3939+2.97661e-5*d, Ms)
	jl, jb, jr := spherical(j)
	jl += -0.332*sind(2*Mj-5*Ms-67.6) - 0.056*sind(2*Mj-2*Ms+21) + 0.042*sind(3*Mj-5*Ms+21) -
		0.036*sind(Mj-2*Ms) + 0.022*cosd(Mj-Ms) + 0.023*sind(2*Mj-3*Ms+52) - 0.016*sind(Mj-5*Ms-69)
	sl, sb, sr := spherical(s)
	sl += 0.812*sind(2*Mj-5*Ms-67.6) - 0.229*cosd(2*Mj-4*Ms-2) + 0.119*sind(Mj-2*Ms-3) +
		0.046*sind(2*Mj-6*Ms-69) + 0.014*sind(Mj-3*Ms+32)
	sb += -0.020*cosd(2*Mj-4*Ms-2) + 0.018*sind(2*Mj-6*Ms-49)
	return cartesian(jl, jb, jr), cartesian(sl, sb, sr)
}

const (
	earthMoonMassRatio = 81.30056
	moonMeanDistance   = 384400 / 149597870.7 // au
	lightTimePerAU     = 0.0057755183         // days
)

// earth is the geocentre, heliocentric, equinox of date: the barycentre less
// the Moon's share. The Moon sits at its mean distance on the ecliptic; the
// whole correction is under 24", so its distance and latitude don't matter.
func earth(T float64) vec {
	moon := cartesian(moonGeometricLongitude(T), 0, moonMeanDistance/(1+earthMoonMassRatio))
	return sub(jplEMB.heliocentric(T), moon)
}

// apparent turns a heliocentric position function into an apparent
// geocentric longitude of date: one light-time iteration, annual aberration
// and nutation.
func apparent(helio func(T float64) vec, T float64) float64 {
	e := earth(T)
	_, _, dist := spherical(sub(helio(T), e))
	lon, lat, _ := spherical(sub(helio(T-lightTimePerAU*dist/36525), e))
	sunLon, _, _ := spherical(vec{-e[0], -e[1], -e[2]})
	return mod360(lon - 20.49552/3600*cosd(sunLon-lon)/cosd(lat) + nutationLongitude(T))
}

type body struct {
	name      string
	classical bool
	// lon is the apparent geocentric longitude of date at T centuries of TT.
	lon func(T float64) float64
}

func jplBody(el jplElements) func(float64) float64 {
	return func(T float64) float64 { return apparent(el.heliocentric, T) }
}

func schlyterBody(pick func(j, s vec) vec) func(float64) float64 {
	return func(T float64) float64 {
		return apparent(func(T float64) vec { return pick(jupiterSaturn(T*36525 + jdJ2000 - 2451543.5)) }, T)
	}
}

var bodies = []body{
	{"Sun", true, sunApparentLongitude},
	{"Mercury", true, jplBody(jplMercury)},
	{"Venus", true, jplBody(jplVenus)},
	{"Mars", true, jplBody(jplMars)},
	{"Jupiter", true, schlyterBody(func(j, _ vec) vec { return j })},
	{"Saturn", true, schlyterBody(func(_, s vec) vec { return s })},
	{"Uranus", false, jplBody(jplUranus)},
	{"Neptune", false, jplBody(jplNeptune)},
	{"Pluto", false, jplBody(jplPluto)},
}
