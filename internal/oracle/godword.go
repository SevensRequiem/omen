package oracle

import (
	"strings"

	"github.com/SevensRequiem/omen/internal/data"
	"github.com/SevensRequiem/omen/internal/rng"
)

type Godword struct {
	Words []string `json:"words"`
}

func (g Godword) Text() string { return strings.Join(g.Words, " ") }

func init() {
	register(Oracle{
		Name:  "godword",
		Short: "Draw random words from a lexicon",
		Long: "Words from beyond. After TempleOS's GodWord: Terry Davis drew random words from a list and read them as God speaking. " +
			"Here the list is a lexicon of 5000 words; draw 1 to 1000 of them.",
		Params: []Param{{Name: "count", Short: "n", Default: "1", Usage: "how many `N` words to draw"}},
		Record: true,
		Cast: func(p Params) (Reading, error) {
			n, err := p.Int("count", 1, 1000)
			if err != nil {
				return nil, err
			}
			lex := data.Lexicon()
			words := make([]string, n)
			for i := range words {
				words[i] = lex[rng.Intn(len(lex))]
			}
			return Godword{words}, nil
		},
	})
}
