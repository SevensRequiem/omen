package oracle

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// Chart maths shared by sky, natal and transits: where every body stands,
// which aspects they make, and the houses over a place on Earth. Sidereal
// time, the obliquity and the angles follow Meeus chs. 12, 22 and 13.

type Placement struct {
	Body       string  `json:"body"`
	Longitude  float64 `json:"longitude"`
	Sign       string  `json:"sign"`
	SignDegree float64 `json:"sign_degree"`
	// Speed is in degrees a day; negative is retrograde.
	Speed      float64 `json:"speed"`
	Retrograde bool    `json:"retrograde"`
	// House is 0 when the chart has no houses.
	House int `json:"house,omitempty"`
}

type ChartAspect struct {
	A      string `json:"a"`
	B      string `json:"b"`
	Aspect string `json:"aspect"`
	// Orb is the distance from exact, in degrees.
	Orb      float64 `json:"orb"`
	Applying bool    `json:"applying"`
}

type Angle struct {
	Longitude  float64 `json:"longitude"`
	Sign       string  `json:"sign"`
	SignDegree float64 `json:"sign_degree"`
}

type Houses struct {
	System    string  `json:"system"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	Ascendant Angle   `json:"ascendant"`
	Midheaven Angle   `json:"midheaven"`
	// Cusps holds the longitudes where houses 1 to 12 begin.
	Cusps [12]float64 `json:"cusps"`
}

// meanNode is the Moon's mean ascending node of date (Meeus ch. 47).
func meanNode(T float64) float64 {
	T2 := T * T
	return mod360(125.0445479 - 1934.1362891*T + 0.0020754*T2 + T2*T/467441 - T2*T2/60616000 + nutationLongitude(T))
}

var chartBodies = func() []body {
	b := []body{bodies[0], {"Moon", true, moonApparentLongitude}}
	b = append(b, bodies[1:]...)
	return append(b, body{"North Node", false, meanNode})
}()

// The node is a point, not a planet: it stays out of the element balance.
const planetCount = 10

func placements(T float64) []Placement {
	const hour = 1.0 / 24 / 36525
	out := make([]Placement, len(chartBodies))
	for i, b := range chartBodies {
		lon := b.lon(T)
		speed := wrap180(b.lon(T+hour)-b.lon(T-hour)) * 12
		sign, deg := zodiac(lon)
		out[i] = Placement{Body: b.name, Longitude: lon, Sign: sign, SignDegree: deg, Speed: speed, Retrograde: speed < 0}
	}
	return out
}

var chartAspects = [...]struct {
	angle, orb float64
	name       string
}{
	{0, 8, "conjunction"}, {60, 5, "sextile"}, {90, 7, "square"}, {120, 7, "trine"}, {180, 8, "opposition"},
}

// aspectBetween finds the aspect a makes to b, with each aspect's orb capped
// at maxOrb. The orbs are narrower than the 60° between aspect angles, so at
// most one matches.
func aspectBetween(a, b Placement, maxOrb float64) (ChartAspect, bool) {
	d := wrap180(a.Longitude - b.Longitude)
	sep := math.Abs(d)
	for _, asp := range chartAspects {
		off := sep - asp.angle
		if math.Abs(off) > min(asp.orb, maxOrb) {
			continue
		}
		closing := (a.Speed - b.Speed) * math.Copysign(1, d)
		return ChartAspect{A: a.Body, B: b.Body, Aspect: asp.name, Orb: math.Abs(off), Applying: off*closing < 0}, true
	}
	return ChartAspect{}, false
}

// aspectsAmong pairs every point with every later one. Points from fixed on
// are chart angles, which are not paired with each other.
func aspectsAmong(points []Placement, fixed int) []ChartAspect {
	out := []ChartAspect{}
	for i, a := range points[:fixed] {
		for _, b := range points[i+1:] {
			if asp, ok := aspectBetween(a, b, math.Inf(1)); ok {
				out = append(out, asp)
			}
		}
	}
	return out
}

func tand(x float64) float64 { return math.Tan(x * math.Pi / 180) }

// obliquity is the true obliquity of the ecliptic in degrees (Meeus ch. 22).
func obliquity(T float64) float64 {
	omega := 125.04452 - 1934.136261*T
	L := 280.4665 + 36000.7698*T
	Lp := 218.3165 + 481267.8813*T
	mean := 23.4392911 - (46.8150*T+0.00059*T*T-0.001813*T*T*T)/3600
	return mean + (9.20*cosd(omega)+0.57*cosd(2*L)+0.10*cosd(2*Lp)-0.09*cosd(2*omega))/3600
}

// siderealTime is the apparent sidereal time at Greenwich in degrees for a UT
// Julian day (Meeus 12.4 plus the equation of the equinoxes).
func siderealTime(jd, eps float64) float64 {
	d := jd - jdJ2000
	t := d / 36525
	return 280.46061837 + 360.98564736629*d + 0.000387933*t*t - t*t*t/38710000 + nutationLongitude(centuries(jd))*cosd(eps)
}

// eclipticAt is the longitude of the ecliptic point with right ascension ra.
func eclipticAt(ra, eps float64) float64 {
	return mod360(math.Atan2(sind(ra), cosd(ra)*cosd(eps)) * 180 / math.Pi)
}

func angle(lon float64) Angle {
	sign, deg := zodiac(lon)
	return Angle{mod360(lon), sign, deg}
}

var houseSystems = map[string]string{"placidus": "Placidus", "whole": "whole sign", "equal": "equal"}

// houses raises the chart angles and the twelve cusps over a place. lat is
// north positive and lon east positive, in degrees.
func houses(system string, jd, lat, lon float64) (*Houses, error) {
	eps := obliquity(centuries(jd))
	ramc := siderealTime(jd, eps) + lon
	mc := eclipticAt(ramc, eps)
	asc := mod360(math.Atan2(cosd(ramc), -(sind(ramc)*cosd(eps)+tand(lat)*sind(eps))) * 180 / math.Pi)
	// Inside the polar circles the formula can return the descending point:
	// the Ascendant is the one on the eastern side of the meridian.
	if mod360(asc-mc) > 180 {
		asc = mod360(asc + 180)
	}
	h := &Houses{System: system, Latitude: lat, Longitude: lon, Ascendant: angle(asc), Midheaven: angle(mc)}
	c := &h.Cusps
	switch system {
	case "whole":
		for i := range c {
			c[i] = mod360(math.Floor(asc/30)*30 + float64(i)*30)
		}
	case "equal":
		for i := range c {
			c[i] = mod360(asc + float64(i)*30)
		}
	case "placidus":
		// Some degrees of the ecliptic never rise or set there, so their
		// semi-arcs, which Placidus trisects, don't exist.
		if math.Abs(lat)+eps >= 90 {
			return nil, errors.New("placidus houses don't exist inside the polar circles; use houses=whole or houses=equal")
		}
		// A cusp is the ecliptic degree whose right ascension, a function of
		// its own diurnal semi-arc, puts it a set fraction of the way from
		// the meridian to the horizon. Its declination depends on where it
		// lands, so iterate to the fixed point.
		cusp := func(ra func(semiArc float64) float64) float64 {
			l := eclipticAt(ra(90), eps)
			for range 100 {
				dec := math.Asin(sind(eps)*sind(l)) * 180 / math.Pi
				next := eclipticAt(ra(math.Acos(-tand(lat)*tand(dec))*180/math.Pi), eps)
				moved := math.Abs(wrap180(next - l))
				l = next
				if moved < 1e-9 {
					break
				}
			}
			return l
		}
		c[0], c[9] = asc, mc
		c[10] = cusp(func(d float64) float64 { return ramc + d/3 })
		c[11] = cusp(func(d float64) float64 { return ramc + 2*d/3 })
		c[1] = cusp(func(d float64) float64 { return ramc + 180 - 2*(180-d)/3 })
		c[2] = cusp(func(d float64) float64 { return ramc + 180 - (180-d)/3 })
		for _, i := range []int{9, 10, 11, 0, 1, 2} {
			c[(i+6)%12] = mod360(c[i] + 180)
		}
	default:
		return nil, errors.New("houses must be placidus, whole or equal")
	}
	return h, nil
}

func (h *Houses) of(lon float64) int {
	for i, c := range h.Cusps {
		if mod360(lon-c) < mod360(h.Cusps[(i+1)%12]-c) {
			return i + 1
		}
	}
	return 12
}

// dm prints degrees within a sign, truncated to the minute as almanacs do, so
// 29°59.9' is never shown as the next sign's 0°.
func dm(deg float64) string {
	m := int(deg * 60)
	return fmt.Sprintf("%2d°%02d'", m/60, m%60)
}

func placementLines(ps []Placement) string {
	var b strings.Builder
	for i, p := range ps {
		if i > 0 {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "%-11s %-11s %s", p.Body, p.Sign, dm(p.SignDegree))
		if p.Retrograde {
			b.WriteString(" R")
		}
		if p.House > 0 {
			if !p.Retrograde {
				b.WriteString("  ")
			}
			fmt.Fprintf(&b, "  house %d", p.House)
		}
	}
	return b.String()
}

func aspectLines(as []ChartAspect) string {
	if len(as) == 0 {
		return "no aspects in orb"
	}
	var b strings.Builder
	for i, a := range as {
		if i > 0 {
			b.WriteByte('\n')
		}
		dir := "separating"
		if a.Applying {
			dir = "applying"
		}
		fmt.Fprintf(&b, "%-11s %-11s %-11s %s  %s", a.A, a.Aspect, a.B, dm(a.Orb), dir)
	}
	return b.String()
}

var birthParams = []Param{
	{Name: "date", Usage: "birth time: RFC3339, or \"2006-01-02 15:04\" local to tz; a bare date is an unknown time"},
	{Name: "tz", Default: "UTC", Usage: "IANA zone of the birthplace for a time without an offset, e.g. America/Chicago"},
	{Name: "lat", Usage: "birthplace latitude in degrees, north positive"},
	{Name: "lon", Usage: "birthplace longitude in degrees, east positive"},
	{Name: "houses", Default: "placidus", Usage: "house system: placidus, whole or equal"},
	{Name: "profile", Usage: "saved profile that fills in the birth data left out (see omen profile)"},
}

var localLayouts = []string{"2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04:05", "2006-01-02 15:04"}

// birth is a natal chart's raw material. houses is nil unless both the time
// of day and the place are known.
type birth struct {
	t         time.Time
	timeKnown bool
	points    []Placement
	houses    *Houses
}

func coordinate(p Params, name string, limit float64) (float64, error) {
	x, err := strconv.ParseFloat(p.Str(name), 64)
	// Written so that NaN, which ParseFloat accepts, fails too.
	if err != nil || !(x >= -limit && x <= limit) {
		return 0, fmt.Errorf("%s must be a number of degrees from %g to %g", name, -limit, limit)
	}
	return x, nil
}

func readBirth(p Params) (birth, error) {
	// The front ends swap a profile for its values before Run; one that gets
	// here had no store to be looked up in.
	if p.Str("profile") != "" {
		return birth{}, errors.New("profiles need the history database, which is turned off")
	}
	s := p.Str("date")
	if s == "" {
		return birth{}, errors.New("give a birth date (RFC3339, \"2006-01-02 15:04\" with tz, or 2006-01-02) or a saved profile; with several profiles, pick the default with omen profile default NAME")
	}
	b := birth{timeKnown: true}
	var err error
	if b.t, err = time.Parse(time.RFC3339, s); err != nil {
		tz := p.Str("tz")
		// "Local" would answer with the server's own zone.
		loc, lerr := time.LoadLocation(tz)
		if lerr != nil || tz == "Local" {
			return birth{}, fmt.Errorf("tz %q is not an IANA time zone such as Europe/Berlin", tz)
		}
		for _, layout := range localLayouts {
			if b.t, err = time.ParseInLocation(layout, s, loc); err == nil {
				break
			}
		}
		if err != nil {
			// Noon keeps the Sun and planets within half a day's motion of the truth.
			b.timeKnown = false
			if b.t, err = time.ParseInLocation(time.DateOnly, s, loc); err != nil {
				return birth{}, errors.New("date must be RFC3339, \"2006-01-02 15:04\" with tz, or 2006-01-02")
			}
			b.t = b.t.Add(12 * time.Hour)
		}
	}
	b.t = b.t.UTC()
	if b.t.Year() < 1900 || b.t.Year() > 2100 {
		return birth{}, errors.New("date must be between 1900 and 2100")
	}
	jd := julianDay(b.t)
	b.points = placements(centuries(jd))
	system := p.Str("houses")
	if houseSystems[system] == "" {
		return birth{}, errors.New("houses must be placidus, whole or equal")
	}
	hasLat, hasLon := p.Str("lat") != "", p.Str("lon") != ""
	if hasLat != hasLon {
		return birth{}, errors.New("give both lat and lon, or neither")
	}
	if !hasLat {
		return b, nil
	}
	lat, err := coordinate(p, "lat", 90)
	if err != nil {
		return birth{}, err
	}
	lon, err := coordinate(p, "lon", 180)
	if err != nil {
		return birth{}, err
	}
	if !b.timeKnown {
		return b, nil
	}
	if b.houses, err = houses(system, jd, lat, lon); err != nil {
		return birth{}, err
	}
	for i := range b.points {
		b.points[i].House = b.houses.of(b.points[i].Longitude)
	}
	return b, nil
}

// withAngles appends the Ascendant and Midheaven as fixed points for aspects.
func (b birth) withAngles() []Placement {
	if b.houses == nil {
		return b.points
	}
	asc, mc := b.houses.Ascendant, b.houses.Midheaven
	return append(b.points[:len(b.points):len(b.points)],
		Placement{Body: "Ascendant", Longitude: asc.Longitude, Sign: asc.Sign, SignDegree: asc.SignDegree},
		Placement{Body: "Midheaven", Longitude: mc.Longitude, Sign: mc.Sign, SignDegree: mc.SignDegree})
}
