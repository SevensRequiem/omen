package oracle

import (
	"errors"
	"fmt"
	"math"
	"time"
)

type Moon struct {
	Time         time.Time `json:"time"`
	Phase        string    `json:"phase"`
	Emoji        string    `json:"emoji"`
	Illumination float64   `json:"illumination_percent"`
	AgeDays      float64   `json:"age_days"`
	Elongation   float64   `json:"elongation_degrees"`
	Sign         string    `json:"sign"`
	SignDegree   float64   `json:"sign_degree"`
	NextNew      time.Time `json:"next_new"`
	NextFull     time.Time `json:"next_full"`
	Void         bool      `json:"void"`
	VoidStart    time.Time `json:"void_start"`
	VoidEnd      time.Time `json:"void_end"`
	Enters       string    `json:"enters"`
	// LastAspect is null when no aspect perfects in the sign and the void
	// starts at the ingress.
	LastAspect *Aspect `json:"last_aspect"`
}

func (m Moon) Text() string {
	const stamp = "2006-01-02 15:04 UTC"
	clock := func(t time.Time) string {
		t = t.Round(time.Minute)
		if t.Format(time.DateOnly) == m.Time.Format(time.DateOnly) {
			return t.Format("15:04")
		}
		return t.Format("2006-01-02 15:04")
	}
	why := "no aspect in " + m.Sign
	if m.LastAspect != nil {
		why = "after " + m.LastAspect.Aspect + " " + m.LastAspect.Body
	}
	void := fmt.Sprintf("Void of course from %s to %s UTC (%s), then enters %s", clock(m.VoidStart), clock(m.VoidEnd), why, m.Enters)
	if m.Void {
		void = fmt.Sprintf("Void of course now until %s UTC (since %s, %s), then enters %s", clock(m.VoidEnd), clock(m.VoidStart), why, m.Enters)
	}
	return fmt.Sprintf("%s %s  %.0f%% illuminated\nMoon in %s %d°  ·  age %.1f days\nNext new %s  ·  next full %s\n%s",
		m.Emoji, m.Phase, m.Illumination,
		m.Sign, int(m.SignDegree), m.AgeDays,
		m.NextNew.Round(time.Minute).Format(stamp), m.NextFull.Round(time.Minute).Format(stamp),
		void)
}

// Indexed by eighths of the cycle from New; the even ones are the instants.
var moonPhases = [8]struct{ name, emoji string }{
	{"New Moon", "🌑"}, {"Waxing Crescent", "🌒"}, {"First Quarter", "🌓"}, {"Waxing Gibbous", "🌔"},
	{"Full Moon", "🌕"}, {"Waning Gibbous", "🌖"}, {"Last Quarter", "🌗"}, {"Waning Crescent", "🌘"},
}

var zodiacSigns = [12]string{
	"Aries", "Taurus", "Gemini", "Cancer", "Leo", "Virgo",
	"Libra", "Scorpio", "Sagittarius", "Capricorn", "Aquarius", "Pisces",
}

func zodiac(lon float64) (string, float64) {
	lon = mod360(lon)
	i := int(lon / 30)
	return zodiacSigns[i], lon - float64(i)*30
}

// phaseIndex names a principal phase only within 12 hours of its exact
// instant, found by root-finding; between them it names the span.
func phaseIndex(jd, elong float64) int {
	q := math.Mod(math.Round(elong/90), 4)
	if math.Abs(crossing(jd, q*90)-jd) <= 0.5 {
		return 2 * int(q)
	}
	return 2*int(elong/90) + 1
}

func readMoon(t time.Time, south, classical bool) Moon {
	jd := julianDay(t)
	moon, _ := positions(jd)
	e := elongation(jd)
	i := phaseIndex(jd, e)
	emoji := moonPhases[i].emoji
	if south {
		// Seen upside down, the lit limb swaps sides: 🌒 becomes 🌘 and so on.
		emoji = moonPhases[(8-i)%8].emoji
	}
	sign, deg := zodiac(moon)
	start, end, enters, last := voidOfCourse(jd, classical)
	voidStart := fromJulianDay(start)
	return Moon{
		Time:         t,
		Phase:        moonPhases[i].name,
		Emoji:        emoji,
		Illumination: (1 - math.Cos(e*math.Pi/180)) / 2 * 100,
		AgeDays:      jd - prevCrossing(jd, 0),
		Elongation:   e,
		Sign:         sign,
		SignDegree:   deg,
		NextNew:      fromJulianDay(nextCrossing(jd, 0)),
		NextFull:     fromJulianDay(nextCrossing(jd, 180)),
		// Judged against the reported second so that asking at void_start reads as void.
		Void:       !t.Before(voidStart),
		VoidStart:  voidStart,
		VoidEnd:    fromJulianDay(end),
		Enters:     enters,
		LastAspect: last,
	}
}

var errDate = errors.New("date must be RFC3339 (2006-01-02T15:04:05Z) or 2006-01-02, between 1900 and 2100")

// instant reads a date parameter in UTC; empty means now. The ephemeris and
// deltaT cover 1900 to 2100.
func instant(s string) (time.Time, error) {
	if s == "" {
		return time.Now().UTC(), nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t, err = time.Parse(time.DateOnly, s)
	}
	t = t.UTC()
	if err != nil || t.Year() < 1900 || t.Year() > 2100 {
		return time.Time{}, errDate
	}
	return t, nil
}

func init() {
	register(Oracle{
		Name:  "moon",
		Short: "Show the moon's phase and sign",
		Long: `What watches from above.

Prints the phase, the illuminated fraction, the Moon's tropical zodiac sign,
its age since the last new moon, the next new and full moons, and the Moon's
void of course, all in UTC, for now or for a given date from 1900 to 2100 (a
bare date means 00:00 UTC).

New, First Quarter, Full and Last Quarter are named only within 12 hours of
the exact instant. Positions follow Meeus, Astronomical Algorithms: the Moon
to about 10", the Sun to about 0.01°, so phase instants are good to about two
minutes. The illuminated fraction comes from the elongation alone, which
ignores the Moon's latitude and distance (under 0.3%).

The Moon is void of course from its last exact Ptolemaic aspect (conjunction,
sextile, square, trine, opposition, in apparent geocentric longitude) to
another body while in its sign, until it enters the next sign. With no aspect
in the sign, the void starts at the ingress. Aspects count to the Sun,
Mercury, Venus, Mars, Jupiter, Saturn, Uranus, Neptune and Pluto; --classical
keeps Sun through Saturn. Planets follow JPL's approximate elements (Standish,
valid 1800-2050) and Schlyter's perturbed elements for Jupiter and Saturn,
within about 1' of published positions, so void starts land within about 2
minutes and ingresses within about 1 minute of published tables. After 2050
the planetary elements are extrapolated and void times lose accuracy.`,
		Example:    "  omen moon\n  omen moon 2026-12-24\n  omen moon 2000-01-06T18:14:00Z --south\n  omen moon 2026-01-02T12:30:00Z --classical",
		Positional: "date",
		Params: []Param{
			{Name: "date", Usage: "RFC3339 time or 2006-01-02 (UTC); default now"},
			{Name: "south", Bool: true, Usage: "draw the moon as seen from the Southern Hemisphere"},
			{Name: "classical", Bool: true, Usage: "count void-of-course aspects to Sun through Saturn only"},
		},
		Cast: func(p Params) (Reading, error) {
			south, err := p.Bool("south")
			if err != nil {
				return nil, err
			}
			classical, err := p.Bool("classical")
			if err != nil {
				return nil, err
			}
			t, err := instant(p.Str("date"))
			if err != nil {
				return nil, err
			}
			return readMoon(t, south, classical), nil
		},
	})
}
