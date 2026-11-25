package oracle

import (
	"github.com/SevensRequiem/omen/internal/data"
	"github.com/SevensRequiem/omen/internal/rng"
)

type Void struct {
	Message string `json:"message"`
}

func (v Void) Text() string { return v.Message }

func init() {
	register(Oracle{
		Name:   "void",
		Short:  "Hear the void",
		Long:   "Whispers from the other side. One line, drawn at random.",
		Record: true,
		Cast: func(Params) (Reading, error) {
			m := data.Void()
			return Void{m[rng.Intn(len(m))]}, nil
		},
	})
}
