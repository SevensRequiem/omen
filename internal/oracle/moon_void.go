package oracle

import "time"

type Aspect struct {
	Aspect string    `json:"aspect"`
	Body   string    `json:"body"`
	Time   time.Time `json:"time"`
}

// Ptolemaic aspects as Moon − body longitude, both sides of each body.
var aspectAngles = [...]struct {
	angle float64
	name  string
}{
	{0, "conjunction"}, {60, "sextile"}, {90, "square"}, {120, "trine"},
	{180, "opposition"}, {240, "trine"}, {270, "square"}, {300, "sextile"},
}

const moonMeanRate = 13.176358 // degrees a day

func moonLongitudeAt(jd float64) float64 { return moonApparentLongitude(centuries(jd)) }

// moonReaches is the instant near jd at which the Moon's longitude is lon.
// The Moon never stops or turns back (11.8–15.4° a day), so it is unique.
func moonReaches(jd, lon float64) float64 {
	return root(func(x float64) float64 { return wrap180(moonLongitudeAt(x) - lon) }, jd, moonMeanRate)
}

// voidOfCourse finds the void that ends at the Moon's next ingress after jd:
// it starts at the last exact aspect perfecting while the Moon is in its
// current sign, or at the ingress into that sign if none does. last is nil in
// that case.
//
// Against every body the Moon's relative longitude rises monotonically, by
// 25–36° over one sign span (the Moon's 30° less a body's motion of at most
// ~2.2° a day). Aspect angles are at least 60° apart, so each body perfects at
// most one aspect in the span and its sweep from r0 to r1 says which, with no
// scanning; the root is then unique within the span.
func voidOfCourse(jd float64, classical bool) (start, end float64, enters string, last *Aspect) {
	lon := moonLongitudeAt(jd)
	sign := int(lon / 30)
	cusp := float64(sign) * 30
	begin := moonReaches(jd-(lon-cusp)/moonMeanRate, cusp)
	end = moonReaches(jd+(cusp+30-lon)/moonMeanRate, cusp+30)
	enters = zodiacSigns[(sign+1)%12]
	start = begin
	T0, T1 := centuries(begin), centuries(end)
	m0, m1 := moonApparentLongitude(T0), moonApparentLongitude(T1)
	for _, b := range bodies {
		if classical && !b.classical {
			continue
		}
		r0 := mod360(m0 - b.lon(T0))
		sweep := mod360(m1 - b.lon(T1) - r0)
		rate := sweep / (end - begin)
		for _, a := range aspectAngles {
			ahead := mod360(a.angle - r0)
			if ahead > sweep {
				continue
			}
			f := func(x float64) float64 { return wrap180(moonLongitudeAt(x) - b.lon(centuries(x)) - a.angle) }
			// The secant stops within 0.09 s, which may step past the span's edge.
			x := min(max(root(f, begin+ahead/rate, rate), begin), end)
			if last == nil || x > start {
				start, last = x, &Aspect{a.name, b.name, fromJulianDay(x)}
			}
		}
	}
	return start, end, enters, last
}
