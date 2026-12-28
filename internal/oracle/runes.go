package oracle

import (
	"fmt"
	"strings"

	"github.com/SevensRequiem/omen/internal/data"
	"github.com/SevensRequiem/omen/internal/rng"
)

type RuneDraw struct {
	Position string `json:"position,omitempty"`
	Glyph    string `json:"glyph"`
	Name     string `json:"name"`
	Sound    string `json:"sound"`
	Reversed bool   `json:"reversed"`
	Meaning  string `json:"meaning"`
}

type Runes struct {
	Runes []RuneDraw `json:"runes"`
}

func (r Runes) Text() string {
	var b strings.Builder
	for i, d := range r.Runes {
		if i > 0 {
			b.WriteString("\n\n")
		}
		if d.Position != "" {
			fmt.Fprintf(&b, "── %s ──\n", d.Position)
		}
		orientation := ""
		if d.Reversed {
			orientation = " (merkstave)"
		}
		fmt.Fprintf(&b, "%s %s [%s]%s\n%s", d.Glyph, d.Name, d.Sound, orientation, d.Meaning)
	}
	return b.String()
}

func init() {
	register(Oracle{
		Name:  "runes",
		Short: "Draw Elder Futhark runes",
		Long: `Staves cut for Odin's sake and drawn blind from the bag. Every draw is written to the history.

Draws 1 to 9 of the 24 Elder Futhark runes without replacement. Three runes
are read as the Norns: Urd (past), Verdandi (present), Skuld (future). A rune
turns merkstave (reversed) half the time unless --upright is set; nine runes
(Gebo, Hagalaz, Nauthiz, Isa, Jera, Eihwaz, Sowilo, Ingwaz, Dagaz) cannot reverse.`,
		Example: "  omen runes\n  omen runes -n 3 --upright",
		Params: []Param{
			{Name: "count", Short: "n", Default: "1", Usage: "number of runes to draw, `COUNT` 1-9"},
			{Name: "upright", Bool: true, Usage: "never reverse a rune"},
		},
		Record:     true,
		Divination: true,
		Cast: func(p Params) (Reading, error) {
			n, err := p.Int("count", 1, 9)
			if err != nil {
				return nil, err
			}
			upright, err := p.Bool("upright")
			if err != nil {
				return nil, err
			}
			bag := make([]int, len(data.Runes))
			for i := range bag {
				bag[i] = i
			}
			rng.Shuffle(len(bag), func(i, j int) { bag[i], bag[j] = bag[j], bag[i] })
			norns := []string{"Urd (past)", "Verdandi (present)", "Skuld (future)"}
			out := make([]RuneDraw, n)
			for i := range out {
				r := data.Runes[bag[i]]
				d := RuneDraw{Glyph: r.Glyph, Name: r.Name, Sound: r.Sound, Meaning: r.Upright}
				if r.Reversible && !upright && rng.Bool() {
					d.Reversed, d.Meaning = true, r.Merkstave
				}
				if n == 3 {
					d.Position = norns[i]
				}
				out[i] = d
			}
			return Runes{out}, nil
		},
	})
}
