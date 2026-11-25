package oracle

import (
	"fmt"

	"github.com/SevensRequiem/omen/internal/rng"
)

type Hex struct {
	Hex string `json:"hex"`
	R   int    `json:"r"`
	G   int    `json:"g"`
	B   int    `json:"b"`
}

func (h Hex) Text() string { return h.Hex }

// Swatch is a truecolor block. The CLI appends it only on a colour terminal.
func (h Hex) Swatch() string {
	return fmt.Sprintf("\033[48;2;%d;%d;%dm    \033[0m", h.R, h.G, h.B)
}

func init() {
	register(Oracle{
		Name:  "hex",
		Short: "Pick a random colour",
		Long:  "A colour from the spectrum, as #RRGGBB. On a colour terminal a swatch follows it.",
		Cast: func(Params) (Reading, error) {
			r, g, b := rng.Intn(256), rng.Intn(256), rng.Intn(256)
			return Hex{fmt.Sprintf("#%02X%02X%02X", r, g, b), r, g, b}, nil
		},
	})
}
