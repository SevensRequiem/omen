package oracle

import (
	"fmt"
	"time"
)

const transitOrb = 2

type Transits struct {
	Time  time.Time `json:"time"`
	Natal time.Time `json:"natal"`
	// Placements is the transiting sky, with houses from the natal chart.
	Placements []Placement `json:"placements"`
	Houses     *Houses     `json:"houses"`
	// Aspects run from a transiting body (a) to a natal point (b).
	Aspects []ChartAspect `json:"aspects"`
}

func (t Transits) Text() string {
	const stamp = "2006-01-02 15:04 UTC"
	return fmt.Sprintf("Transits at %s to the chart of %s\n%s\n\n%s",
		t.Time.Format(stamp), t.Natal.Format(stamp), placementLines(t.Placements), aspectLines(t.Aspects))
}

func init() {
	register(Oracle{
		Name:  "transits",
		Short: "Show the aspects today's planets make to a natal chart",
		Long: `The sky now, against the sky then.

Prints where the planets stand at --at (default now), in the houses of the
natal chart when its time and place are known, and every aspect a transiting
body makes to a natal planet, the North Node, the Ascendant or the Midheaven
within 2°. The first name in an aspect is the transiting body, the second the
natal point; applying means the aspect is still closing.

The birth is given as for natal: a time with its offset or with --tz, and
--lat and --lon for the angles and houses.

` + ephemerisNote,
		Example: `  omen transits "1990-05-17 14:30" --tz America/Chicago --lat 41.88 --lon -87.63
  omen transits 1990-05-17 --at 2027-01-01`,
		Positional: "date",
		Params:     append(birthParams[:len(birthParams):len(birthParams)], Param{Name: "at", Usage: "moment of the transits: RFC3339 time or 2006-01-02 (UTC); default now"}),
		Cast: func(p Params) (Reading, error) {
			b, err := readBirth(p)
			if err != nil {
				return nil, err
			}
			at, err := instant(p.Str("at"))
			if err != nil {
				return nil, fmt.Errorf("at: %w", err)
			}
			out := Transits{Time: at, Natal: b.t, Placements: placements(centuries(julianDay(at))), Houses: b.houses, Aspects: []ChartAspect{}}
			for i, tr := range out.Placements {
				if b.houses != nil {
					out.Placements[i].House = b.houses.of(tr.Longitude)
				}
				for _, n := range b.withAngles() {
					// A natal point stands still; only the transit moves.
					n.Speed = 0
					if asp, ok := aspectBetween(tr, n, transitOrb); ok {
						out.Aspects = append(out.Aspects, asp)
					}
				}
			}
			return out, nil
		},
	})
}
