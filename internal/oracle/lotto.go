package oracle

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/SevensRequiem/omen/internal/rng"
)

const maxPool = 1000

type Lotto struct {
	Numbers []int `json:"numbers"`
	Max     int   `json:"max"`
}

func (l Lotto) Text() string {
	w := len(strconv.Itoa(l.Max))
	s := make([]string, len(l.Numbers))
	for i, n := range l.Numbers {
		s[i] = fmt.Sprintf("%0*d", w, n)
	}
	return strings.Join(s, "  ")
}

func init() {
	register(Oracle{
		Name:  "lotto",
		Short: "Draw lottery numbers",
		Long:  "Numbers from the ether, because hope is a resource. Draws COUNT distinct numbers from 1 to MAX, sorted. COUNT cannot exceed MAX, and MAX is at most 1000.",
		Params: []Param{
			{Name: "count", Short: "n", Default: "6", Usage: "how many `N` numbers to draw"},
			{Name: "max", Default: "49", Usage: "highest number in the pool, `MAX`"},
		},
		Record: true,
		Cast: func(p Params) (Reading, error) {
			hi, err := p.Int("max", 1, maxPool)
			if err != nil {
				return nil, err
			}
			count, err := p.Int("count", 1, hi)
			if err != nil {
				return nil, err
			}
			pool := make([]int, hi)
			for i := range pool {
				pool[i] = i + 1
			}
			rng.Shuffle(len(pool), func(i, j int) { pool[i], pool[j] = pool[j], pool[i] })
			picks := pool[:count]
			slices.Sort(picks)
			return Lotto{picks, hi}, nil
		},
	})
}
