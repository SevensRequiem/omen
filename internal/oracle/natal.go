package oracle

import (
	"fmt"
	"math"
	"strings"
	"time"
)

type Balance struct {
	Fire     int `json:"fire"`
	Earth    int `json:"earth"`
	Air      int `json:"air"`
	Water    int `json:"water"`
	Cardinal int `json:"cardinal"`
	Fixed    int `json:"fixed"`
	Mutable  int `json:"mutable"`
}

type Natal struct {
	Time time.Time `json:"time"`
	// TimeKnown is false for a bare date: the chart is cast for local noon,
	// the Moon may be up to 7° off, and there are no houses.
	TimeKnown  bool        `json:"time_known"`
	Placements []Placement `json:"placements"`
	// Houses is null without a known time and place.
	Houses  *Houses       `json:"houses"`
	Aspects []ChartAspect `json:"aspects"`
	// Balance counts the ten planets by element and modality.
	Balance Balance `json:"balance"`
}

func place(h *Houses) string {
	ns, ew := "N", "E"
	if h.Latitude < 0 {
		ns = "S"
	}
	if h.Longitude < 0 {
		ew = "W"
	}
	return fmt.Sprintf("%.2f°%s %.2f°%s", math.Abs(h.Latitude), ns, math.Abs(h.Longitude), ew)
}

func (n Natal) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Natal chart for %s", n.Time.Format("2006-01-02 15:04 UTC"))
	if !n.TimeKnown {
		b.WriteString(" (time unknown: cast for local noon, no houses)")
	}
	fmt.Fprintf(&b, "\nSun in %s  ·  Moon in %s", n.Placements[0].Sign, n.Placements[1].Sign)
	if h := n.Houses; h != nil {
		fmt.Fprintf(&b, "  ·  %s rising\n%s  ·  %s houses", h.Ascendant.Sign, place(h), houseSystems[h.System])
	}
	fmt.Fprintf(&b, "\n\n%s", placementLines(n.Placements))
	if h := n.Houses; h != nil {
		fmt.Fprintf(&b, "\n%-11s %-11s %s\n%-11s %-11s %s\n\nHouses", "Ascendant", h.Ascendant.Sign, dm(h.Ascendant.SignDegree), "Midheaven", h.Midheaven.Sign, dm(h.Midheaven.SignDegree))
		for i, c := range h.Cusps {
			sign, deg := zodiac(c)
			sep := "  ·  "
			if i%3 == 0 {
				sep = "\n"
			}
			fmt.Fprintf(&b, "%s%2d %-11s %s", sep, i+1, sign, dm(deg))
		}
	}
	bal := n.Balance
	fmt.Fprintf(&b, "\n\n%s\n\nFire %d  ·  Earth %d  ·  Air %d  ·  Water %d\nCardinal %d  ·  Fixed %d  ·  Mutable %d",
		aspectLines(n.Aspects), bal.Fire, bal.Earth, bal.Air, bal.Water, bal.Cardinal, bal.Fixed, bal.Mutable)
	return b.String()
}

func init() {
	register(Oracle{
		Name:    "natal",
		Aliases: []string{"chart"},
		Short:   "Cast a natal chart: planets, houses and aspects for a birth",
		Long: `The sky you arrived under.

Casts the chart for a birth time and place: the sign, degree and house of the
Sun, Moon, Mercury through Pluto and the Moon's North Node (R marks a
retrograde body), the Ascendant and Midheaven, the twelve house cusps, the
aspects between all of them (conjunction and opposition within 8°, square and
trine within 7°, sextile within 5°), and the count of planets in each element
and modality.

The time is RFC3339 with its UTC offset, or local clock time with --tz naming
the birthplace's IANA zone, which applies the daylight saving rules in force
on that day. Give --lat and --lon for the houses; without them the chart has
planets only. --profile NAME fills in whatever is left out from a profile
saved with omen profile set. With no date and no --profile, the default
profile is used: the one chosen with omen profile default, or the only one
saved. A bare date is a birth with no known time: the chart is cast for
local noon, the Moon may be up to 7° off, and there are no houses.

Houses are Placidus, whole sign or equal. Placidus doesn't exist inside the
polar circles. The birth time and place are not stored anywhere.

` + ephemerisNote,
		Example: `  omen natal "1990-05-17 14:30" --tz America/Chicago --lat 41.88 --lon -87.63
  omen natal 1990-05-17T14:30:00-05:00 --lat 41.88 --lon -87.63 --houses whole
  omen natal 1990-05-17`,
		Positional: "date",
		Params:     birthParams,
		Cast: func(p Params) (Reading, error) {
			b, err := readBirth(p)
			if err != nil {
				return nil, err
			}
			n := Natal{Time: b.t, TimeKnown: b.timeKnown, Placements: b.points, Houses: b.houses, Aspects: aspectsAmong(b.withAngles(), len(b.points))}
			for _, pt := range b.points[:planetCount] {
				sign := int(pt.Longitude / 30)
				*[]*int{&n.Balance.Fire, &n.Balance.Earth, &n.Balance.Air, &n.Balance.Water}[sign%4]++
				*[]*int{&n.Balance.Cardinal, &n.Balance.Fixed, &n.Balance.Mutable}[sign%3]++
			}
			return n, nil
		},
	})
}
