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
}

func (m Moon) Text() string {
	const stamp = "2006-01-02 15:04 UTC"
	return fmt.Sprintf("%s %s  %.0f%% illuminated\nMoon in %s %d°  ·  age %.1f days\nNext new %s  ·  next full %s",
		m.Emoji, m.Phase, m.Illumination,
		m.Sign, int(m.SignDegree), m.AgeDays,
		m.NextNew.Round(time.Minute).Format(stamp), m.NextFull.Round(time.Minute).Format(stamp))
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

func readMoon(t time.Time, south bool) Moon {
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
	}
}

var errMoonDate = errors.New("date must be RFC3339 (2006-01-02T15:04:05Z) or 2006-01-02, between 1900 and 2100")

func init() {
	register(Oracle{
		Name:  "moon",
		Short: "Show the moon's phase and sign",
		Long: `What watches from above.

Prints the phase, the illuminated fraction, the Moon's tropical zodiac sign,
its age since the last new moon, and the next new and full moons in UTC, for
now or for a given date from 1900 to 2100 (a bare date means 00:00 UTC).

New, First Quarter, Full and Last Quarter are named only within 12 hours of
the exact instant. Positions follow Meeus, Astronomical Algorithms: the Moon
to about 10", the Sun to about 0.01°, so phase instants are good to about two
minutes. The illuminated fraction comes from the elongation alone, which
ignores the Moon's latitude and distance (under 0.3%).`,
		Example:    "  omen moon\n  omen moon 2026-12-24\n  omen moon 2000-01-06T18:14:00Z --south",
		Positional: "date",
		Params: []Param{
			{Name: "date", Usage: "RFC3339 time or 2006-01-02 (UTC); default now"},
			{Name: "south", Bool: true, Usage: "draw the moon as seen from the Southern Hemisphere"},
		},
		Cast: func(p Params) (Reading, error) {
			south, err := p.Bool("south")
			if err != nil {
				return nil, err
			}
			t := time.Now().UTC()
			if s := p.Str("date"); s != "" {
				t, err = time.Parse(time.RFC3339, s)
				if err != nil {
					t, err = time.Parse(time.DateOnly, s)
				}
				t = t.UTC()
				if err != nil || t.Year() < 1900 || t.Year() > 2100 {
					return nil, errMoonDate
				}
			}
			return readMoon(t, south), nil
		},
	})
}
