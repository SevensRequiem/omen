package oracle

import (
	"github.com/SevensRequiem/omen/internal/data"
	"github.com/SevensRequiem/omen/internal/rng"
)

type Fortune struct {
	Fortune string `json:"fortune"`
}

func (f Fortune) Text() string { return f.Fortune }

func init() {
	register(Oracle{
		Name:   "fortune",
		Short:  "Draw a fortune",
		Long:   "The stars have something to say. One line, drawn at random.",
		Record: true,
		Cast: func(Params) (Reading, error) {
			f := data.Fortunes()
			return Fortune{f[rng.Intn(len(f))]}, nil
		},
	})
}
