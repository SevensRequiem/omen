package oracle

import "github.com/SevensRequiem/omen/internal/rng"

type Flip struct {
	Side string `json:"side"`
}

func (f Flip) Text() string { return f.Side }

func init() {
	register(Oracle{
		Name:    "flip",
		Aliases: []string{"coinflip"},
		Short:   "Flip a coin",
		Long:    "Toss a coin into the dark. Heads or Tails, even odds.",
		Record:  true,
		Cast: func(Params) (Reading, error) {
			if rng.Bool() {
				return Flip{"Heads"}, nil
			}
			return Flip{"Tails"}, nil
		},
	})
}
