package oracle

import (
	"fmt"
	"strings"

	"github.com/SevensRequiem/omen/internal/data"
	"github.com/SevensRequiem/omen/internal/rng"
)

const maxQuestion = 500

type Eightball struct {
	Question string `json:"question,omitempty"`
	Answer   string `json:"answer"`
	Leaning  string `json:"leaning"`
}

func (e Eightball) Text() string { return e.Answer }

func init() {
	register(Oracle{
		Name:  "8ball",
		Short: "Ask the magic 8 ball",
		Long: "Ask a question. Or don't. The answer doesn't care.\n\n" +
			"Odds follow the classic ball's balance rather than the answer count: half the time the answer leans yes, a quarter maybe, a quarter no. " +
			"The question is kept in the reading but does not change it. Up to 500 bytes.",
		Example:    "  omen 8ball will it rain tomorrow",
		Params:     []Param{{Name: "question", Usage: "the `QUESTION` to ask"}},
		Positional: "question",
		Variadic:   true,
		Record:     true,
		Divination: true,
		Cast: func(p Params) (Reading, error) {
			q := strings.Join(p.All("question"), " ")
			if len(q) > maxQuestion {
				return nil, fmt.Errorf("question must be at most %d bytes", maxQuestion)
			}
			a := data.Eightball()
			leaning, pool := "yes", a.Yes
			switch rng.Intn(4) {
			case 0:
				leaning, pool = "maybe", a.Maybe
			case 1:
				leaning, pool = "no", a.No
			}
			return Eightball{q, pool[rng.Intn(len(pool))], leaning}, nil
		},
	})
}
