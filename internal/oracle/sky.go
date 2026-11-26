package oracle

import (
	"fmt"
	"time"
)

type Sky struct {
	Time       time.Time     `json:"time"`
	Placements []Placement   `json:"placements"`
	Aspects    []ChartAspect `json:"aspects"`
}

func (s Sky) Text() string {
	return fmt.Sprintf("Sky at %s\n%s\n\n%s", s.Time.Format("2006-01-02 15:04 UTC"), placementLines(s.Placements), aspectLines(s.Aspects))
}

const ephemerisNote = `Longitudes are apparent, geocentric and tropical. The Sun and Moon follow
Meeus, the planets JPL's approximate elements (Standish, valid 1800-2050) with
Schlyter's perturbed Jupiter and Saturn, within about 1' of published
positions; after 2050 the planets are extrapolated. The North Node is the mean
node. Dates run from 1900 to 2100.`

func init() {
	register(Oracle{
		Name:    "sky",
		Aliases: []string{"planets"},
		Short:   "Show where the planets stand and the aspects between them",
		Long: `The wanderers and their angles.

Prints the zodiac position of the Sun, Moon, Mercury through Pluto and the
Moon's North Node for now or a given date (a bare date means 00:00 UTC), with
R marking a retrograde body, then the aspects between them: conjunction and
opposition within 8°, square and trine within 7°, sextile within 5°, each
applying (closing) or separating.

` + ephemerisNote,
		Example:    "  omen sky\n  omen sky 2026-12-24\n  omen sky 2000-01-01T12:00:00Z --json",
		Positional: "date",
		Params: []Param{
			{Name: "date", Usage: "RFC3339 time or 2006-01-02 (UTC); default now"},
		},
		Cast: func(p Params) (Reading, error) {
			t, err := instant(p.Str("date"))
			if err != nil {
				return nil, err
			}
			ps := placements(centuries(julianDay(t)))
			return Sky{Time: t, Placements: ps, Aspects: aspectsAmong(ps, len(ps))}, nil
		},
	})
}
