package oracle

import (
	"fmt"

	"github.com/SevensRequiem/omen/internal/rng"
)

const maxChoices = 1000

type Pick struct {
	Choices []string `json:"choices"`
	Pick    string   `json:"pick"`
}

func (p Pick) Text() string { return p.Pick }

func init() {
	register(Oracle{
		Name:       "pick",
		Short:      "Pick one of several choices",
		Long:       "Give it options. It picks one. No take-backs. Needs at least 2 choices and at most 1000.",
		Example:    "  omen pick pizza tacos sushi",
		Params:     []Param{{Name: "choice", Usage: "a `CHOICE` to pick from"}},
		Positional: "choice",
		Variadic:   true,
		Record:     true,
		Cast: func(p Params) (Reading, error) {
			c := p.All("choice")
			if len(c) < 2 || len(c) > maxChoices {
				return nil, fmt.Errorf("choice needs from 2 to %d values", maxChoices)
			}
			return Pick{c, c[rng.Intn(len(c))]}, nil
		},
	})
}
