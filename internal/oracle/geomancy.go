package oracle

import (
	"fmt"
	"strings"

	"github.com/SevensRequiem/omen/internal/data"
	"github.com/SevensRequiem/omen/internal/rng"
)

type GeoFigure struct {
	Position string `json:"position"`
	data.GeoFigure
}

type Geomancy struct {
	Figures []GeoFigure `json:"figures"`
}

func geoDraw(f GeoFigure, line int) string {
	if f.Lines[line] == 1 {
		return "       *        "
	}
	return "      * *       "
}

// block draws figures side by side, first figure rightmost as on the traditional shield.
func geoBlock(title string, figs []GeoFigure) string {
	var b strings.Builder
	b.WriteString(title)
	for line := range 4 {
		b.WriteString("\n")
		for i := len(figs) - 1; i >= 0; i-- {
			b.WriteString(geoDraw(figs[i], line))
		}
	}
	b.WriteString("\n")
	for i := len(figs) - 1; i >= 0; i-- {
		fmt.Fprintf(&b, "%-16s", figs[i].Name)
	}
	return b.String()
}

func (g Geomancy) Text() string {
	f := g.Figures
	parts := []string{
		geoBlock("Mothers", f[0:4]),
		geoBlock("Daughters", f[4:8]),
		geoBlock("Nieces", f[8:12]),
		geoBlock("Witnesses (left, right)", f[12:14]),
		geoBlock("Judge", f[14:15]),
		geoBlock("Reconciler", f[15:16]),
	}
	j := f[14]
	parts = append(parts, fmt.Sprintf("Judge: %s, %s (%s, %s, %s)", j.Name, j.Meaning, j.Planet, j.Element, j.Nature))
	return strings.Join(parts, "\n\n")
}

func geoSum(a, b [4]int) [4]int {
	var out [4]int
	for i := range out {
		out[i] = 2 - (a[i]+b[i])%2
	}
	return out
}

func init() {
	register(Oracle{
		Name:  "geomancy",
		Short: "Cast a geomantic shield",
		Long: `Sixteen figures of earth, struck in sand, one point or two. Every casting is written to the history.

Four Mothers are cast at random. The Daughters are their lines turned on
their side; the Nieces, the Witnesses and the Judge each add two figures
(a line with an odd total is a single point, an even total a double). The
Reconciler is the first Mother plus the Judge. Each figure carries its Latin
name, meaning, element, planet and whether it is favourable.`,
		Example:    "  omen geomancy\n  omen geomancy --json",
		Record:     true,
		Divination: true,
		Cast: func(Params) (Reading, error) {
			var m [4][4]int
			for i := range m {
				for j := range m[i] {
					m[i][j] = 1
					if rng.Bool() {
						m[i][j] = 2
					}
				}
			}
			var d [4][4]int
			for i := range d {
				for j := range d[i] {
					d[i][j] = m[j][i]
				}
			}
			n := [4][4]int{geoSum(m[0], m[1]), geoSum(m[2], m[3]), geoSum(d[0], d[1]), geoSum(d[2], d[3])}
			rw, lw := geoSum(n[0], n[1]), geoSum(n[2], n[3])
			judge := geoSum(rw, lw)
			shield := [][4]int{m[0], m[1], m[2], m[3], d[0], d[1], d[2], d[3], n[0], n[1], n[2], n[3], rw, lw, judge, geoSum(m[0], judge)}
			names := []string{"Mother 1", "Mother 2", "Mother 3", "Mother 4", "Daughter 1", "Daughter 2", "Daughter 3", "Daughter 4",
				"Niece 1", "Niece 2", "Niece 3", "Niece 4", "Right Witness", "Left Witness", "Judge", "Reconciler"}
			figs := make([]GeoFigure, len(shield))
			for i, l := range shield {
				figs[i] = GeoFigure{names[i], data.GeoFigureByLines(l)}
			}
			return Geomancy{figs}, nil
		},
	})
}
