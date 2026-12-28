package oracle

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/SevensRequiem/omen/internal/data"
	"github.com/SevensRequiem/omen/internal/rng"
)

var spreads = map[string][]string{
	"one":    {"Present"},
	"three":  {"Past", "Present", "Future"},
	"cross":  {"Present", "Challenge", "Past", "Future", "Outcome"},
	"celtic": {"Present", "Challenge", "Crown", "Foundation", "Past", "Future", "Self", "Environment", "Hopes and Fears", "Outcome"},
}

type TarotCard struct {
	Position    string `json:"position,omitempty"`
	Name        string `json:"name"`
	Arcana      string `json:"arcana"`
	Number      *int   `json:"number,omitempty"`
	Suit        string `json:"suit,omitempty"`
	Rank        string `json:"rank,omitempty"`
	Element     string `json:"element,omitempty"`
	Attribution string `json:"attribution,omitempty"`
	Reversed    bool   `json:"reversed"`
	Meaning     string `json:"meaning"`
}

type Tarot struct {
	Spread string      `json:"spread"`
	Cards  []TarotCard `json:"cards"`
}

func (t Tarot) Text() string {
	var b strings.Builder
	for i, c := range t.Cards {
		if i > 0 {
			b.WriteString("\n\n")
		}
		if c.Position != "" {
			fmt.Fprintf(&b, "── %s ──\n", c.Position)
		}
		orientation := "Upright"
		if c.Reversed {
			orientation = "Reversed"
		}
		fmt.Fprintf(&b, "%s (%s)\n", c.Name, orientation)
		if c.Number != nil {
			fmt.Fprintf(&b, "Major Arcana %s · %s\n", data.Roman(*c.Number), c.Attribution)
		} else {
			fmt.Fprintf(&b, "%s · %s\n", c.Suit, c.Element)
		}
		b.WriteString(c.Meaning)
	}
	return b.String()
}

func resolveSpread(s string) (name string, labels []string, n int, err error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if l, ok := spreads[s]; ok {
		return s, l, len(l), nil
	}
	n, convErr := strconv.Atoi(s)
	if convErr != nil || n < 1 || n > 10 {
		return "", nil, 0, fmt.Errorf("spread must be one, three, cross, celtic, or a number from 1 to 10")
	}
	switch n {
	case 1:
		return "one", spreads["one"], 1, nil
	case 3:
		return "three", spreads["three"], 3, nil
	case 10:
		return "celtic", spreads["celtic"], 10, nil
	}
	return fmt.Sprintf("%d cards", n), nil, n, nil
}

func init() {
	register(Oracle{
		Name:  "tarot",
		Short: "Draw tarot cards",
		Long: `Seventy-eight cards, shuffled in the dark. Every draw is written to the history.

Spreads: one, three (Past, Present, Future), cross (Present, Challenge, Past,
Future, Outcome), celtic (Waite's ten positions). A number from 1 to 10 draws
that many unlabelled cards, except 1, 3 and 10 which give one, three and celtic.
Each card is reversed half the time unless --upright is set.`,
		Example: "  omen tarot\n  omen tarot -s celtic --upright",
		Params: []Param{
			{Name: "spread", Short: "s", Default: "1", Usage: "spread `NAME` or card count (one, three, cross, celtic, 1-10)"},
			{Name: "upright", Bool: true, Usage: "never reverse a card"},
		},
		Record:     true,
		Divination: true,
		Cast: func(p Params) (Reading, error) {
			name, labels, n, err := resolveSpread(p.Str("spread"))
			if err != nil {
				return nil, err
			}
			upright, err := p.Bool("upright")
			if err != nil {
				return nil, err
			}
			deck := make([]int, len(data.TarotDeck))
			for i := range deck {
				deck[i] = i
			}
			rng.Shuffle(len(deck), func(i, j int) { deck[i], deck[j] = deck[j], deck[i] })

			cards := make([]TarotCard, n)
			for i := range cards {
				c := data.TarotDeck[deck[i]]
				reversed := !upright && rng.Bool()
				tc := TarotCard{Name: c.Name, Arcana: c.Arcana, Suit: c.Suit, Rank: c.Rank,
					Element: c.Element, Attribution: c.Attribution, Reversed: reversed, Meaning: c.Upright}
				if i < len(labels) {
					tc.Position = labels[i]
				}
				if c.Arcana == "Major" {
					num := c.Number
					tc.Number = &num
				}
				if reversed {
					tc.Meaning = c.Reversed
				}
				cards[i] = tc
			}
			return Tarot{Spread: name, Cards: cards}, nil
		},
	})
}
