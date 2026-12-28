package oracle

import (
	"fmt"
	"strings"
	"time"
)

const vocStamp = "2006-01-02 15:04"

// VoidPeriod is the void of course that ends the Moon's stay in Sign.
type VoidPeriod struct {
	Sign   string    `json:"sign"`
	Start  time.Time `json:"start"`
	End    time.Time `json:"end"`
	Enters string    `json:"enters"`
	// LastAspect is null when no aspect perfects in the sign and the void
	// starts at the ingress.
	LastAspect *Aspect `json:"last_aspect"`
}

type Voc struct {
	Time time.Time `json:"time"`
	Void bool      `json:"void"`
	// Periods starts with the void of the Moon's current sign, which is under
	// way when Void is set.
	Periods []VoidPeriod `json:"periods"`
}

func (v Voc) Text() string {
	var b strings.Builder
	now := v.Periods[0]
	if v.Void {
		fmt.Fprintf(&b, "Moon in %s, void of course until %s UTC\n", now.Sign, now.End.Round(time.Minute).Format(vocStamp))
	} else {
		fmt.Fprintf(&b, "Moon in %s, not void until %s UTC\n", now.Sign, now.Start.Round(time.Minute).Format(vocStamp))
	}
	fmt.Fprintf(&b, "\n%-16s  %-16s  %-11s  %s", "void from (UTC)", "until (UTC)", "enters", "last aspect")
	for _, p := range v.Periods {
		last := "none in " + p.Sign
		if p.LastAspect != nil {
			last = p.LastAspect.Aspect + " " + p.LastAspect.Body
		}
		fmt.Fprintf(&b, "\n%s  %s  %-11s  %s", p.Start.Round(time.Minute).Format(vocStamp), p.End.Round(time.Minute).Format(vocStamp), p.Enters, last)
	}
	return b.String()
}

// voidPeriods lists the voids of the Moon's current sign and the n-1 after it.
func voidPeriods(t time.Time, n int, classical bool) []VoidPeriod {
	out := make([]VoidPeriod, n)
	jd := julianDay(t)
	for i := range out {
		sign, _ := zodiac(moonLongitudeAt(jd))
		start, end, enters, last := voidOfCourse(jd, classical)
		out[i] = VoidPeriod{sign, fromJulianDay(start), fromJulianDay(end), enters, last}
		// The Moon spends about two days or more in a sign, so half a day past
		// the ingress is well inside the next one.
		jd = end + 0.5
	}
	return out
}

// voidAt is the void of course under way at t, or nil.
func voidAt(t time.Time) *VoidPeriod {
	p := voidPeriods(t, 1, false)[0]
	if t.Before(p.Start) {
		return nil
	}
	return &p
}

func init() {
	register(Oracle{
		Name:  "voc",
		Short: "Show when the Moon is void of course",
		Long: `The hours when nothing comes of it.

Says whether the Moon is void of course now or at a given date (a bare date
means 00:00 UTC), then lists that void and the ones after it with the sign the
Moon enters and the last aspect it makes. Dates run from 1900 to 2100.

The Moon is void from its last exact Ptolemaic aspect in a sign until it enters
the next. Aspects count to the Sun and Mercury through Pluto; --classical stops
at Saturn. omen moon --help has the method and its accuracy.

Tarot, iching, runes, geomancy and 8ball readings cast while the Moon is void
say so, by the same rule without --classical.`,
		Example:    "  omen voc\n  omen voc -n 10\n  omen voc 2026-12-24 --classical",
		Positional: "date",
		Params: []Param{
			{Name: "date", Usage: "RFC3339 time or 2006-01-02 (UTC); default now"},
			{Name: "count", Short: "n", Default: "5", Usage: "number of voids to list, `COUNT` 1-100"},
			{Name: "classical", Bool: true, Usage: "count aspects to Sun through Saturn only"},
		},
		Cast: func(p Params) (Reading, error) {
			n, err := p.Int("count", 1, 100)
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
			ps := voidPeriods(t, n, classical)
			return Voc{Time: t, Void: !t.Before(ps[0].Start), Periods: ps}, nil
		},
	})
}
