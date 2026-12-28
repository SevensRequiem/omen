package oracle

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/SevensRequiem/omen/internal/data"
	"github.com/SevensRequiem/omen/internal/rng"
)

type Hexagram = data.Hexagram

type IChing struct {
	Method   string    `json:"method"`
	Lines    []int     `json:"lines"`
	Changing []int     `json:"changing,omitempty"`
	Primary  Hexagram  `json:"primary"`
	Relating *Hexagram `json:"relating,omitempty"`
}

func (r IChing) Text() string {
	var b strings.Builder
	title := func(label string, h Hexagram) {
		fmt.Fprintf(&b, "%s %d %s %s · %s\n%s over %s (%s over %s)", label, h.Number, h.Glyph, h.Name, h.English,
			h.Upper.Image, h.Lower.Image, h.Upper.Name, h.Lower.Name)
	}
	title("Hexagram", r.Primary)
	b.WriteString("\n\n")
	for i := 5; i >= 0; i-- {
		var line string
		switch r.Lines[i] {
		case 6:
			line = "——— ———  x"
		case 7:
			line = "—————————"
		case 8:
			line = "——— ———"
		default:
			line = "—————————  o"
		}
		fmt.Fprintf(&b, "%d  %s\n", i+1, line)
	}
	if r.Relating == nil {
		return strings.TrimSuffix(b.String(), "\n")
	}
	nums := make([]string, len(r.Changing))
	for i, n := range r.Changing {
		nums[i] = strconv.Itoa(n)
	}
	fmt.Fprintf(&b, "\nChanging lines: %s\n\n", strings.Join(nums, ", "))
	title("Relating", *r.Relating)
	return b.String()
}

func throw(method string) int {
	if method == "yarrow" {
		switch n := rng.Intn(16); {
		case n < 1:
			return 6
		case n < 6:
			return 7
		case n < 13:
			return 8
		default:
			return 9
		}
	}
	sum := 0
	for range 3 {
		sum += 2
		if rng.Bool() {
			sum++
		}
	}
	return sum
}

func init() {
	register(Oracle{
		Name:  "iching",
		Short: "Cast an I Ching hexagram",
		Long: `Six lines rise from the bottom, and the changing ones turn the answer into another. Every casting is written to the history.

Methods: coins (three coins a line, odds 1/8, 3/8, 3/8, 1/8 for 6, 7, 8, 9) and
yarrow (yarrow stalks, odds 1/16, 5/16, 7/16, 3/16). 6 and 9 are changing
lines. Output is the hexagram in King Wen order, its lines, and the relating
hexagram when any line changes. No judgment text is included.`,
		Example: "  omen iching\n  omen iching -m yarrow --json",
		Params: []Param{
			{Name: "method", Short: "m", Default: "coins", Usage: "casting `METHOD`: coins or yarrow"},
		},
		Record:     true,
		Divination: true,
		Cast: func(p Params) (Reading, error) {
			method := p.Str("method")
			if method != "coins" && method != "yarrow" {
				return nil, fmt.Errorf("method must be coins or yarrow")
			}
			res := IChing{Method: method, Lines: make([]int, 6)}
			var primary, relating [6]bool
			for i := range res.Lines {
				v := throw(method)
				res.Lines[i] = v
				primary[i] = v == 7 || v == 9
				relating[i] = v == 7 || v == 6
				if v == 6 || v == 9 {
					res.Changing = append(res.Changing, i+1)
				}
			}
			res.Primary = data.HexagramByLines(primary)
			if len(res.Changing) > 0 {
				h := data.HexagramByLines(relating)
				res.Relating = &h
			}
			return res, nil
		},
	})
}
