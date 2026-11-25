package oracle

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/SevensRequiem/omen/internal/rng"
)

const (
	maxDice  = 1000
	maxSides = 1000000
	maxMod   = 1000000
)

var diceRegex = regexp.MustCompile(`^(\d*)d(\d+)([+-]\d+)?$`)

type Roll struct {
	Notation string `json:"notation"`
	Rolls    []int  `json:"rolls"`
	Modifier int    `json:"modifier"`
	Total    int    `json:"total"`
}

func (r Roll) Text() string {
	switch {
	case len(r.Rolls) == 1 && r.Modifier == 0:
		return strconv.Itoa(r.Rolls[0])
	case r.Modifier == 0:
		return fmt.Sprintf("%v → %d", r.Rolls, r.Total)
	case r.Modifier < 0:
		return fmt.Sprintf("%v -%d → %d", r.Rolls, -r.Modifier, r.Total)
	}
	return fmt.Sprintf("%v +%d → %d", r.Rolls, r.Modifier, r.Total)
}

func parseDice(input string) (n, sides, mod int, err error) {
	input = strings.ToLower(strings.TrimSpace(input))
	if input == "" {
		return 1, 20, 0, nil
	}
	m := diceRegex.FindStringSubmatch(input)
	if m == nil {
		return 0, 0, 0, fmt.Errorf("invalid dice notation %q (use NdN, e.g. 2d6, d20, 4d8+3)", input)
	}
	n = 1
	if m[1] != "" {
		n, err = strconv.Atoi(m[1])
		if err != nil || n < 1 || n > maxDice {
			return 0, 0, 0, fmt.Errorf("number of dice must be from 1 to %d", maxDice)
		}
	}
	sides, err = strconv.Atoi(m[2])
	if err != nil || sides < 1 || sides > maxSides {
		return 0, 0, 0, fmt.Errorf("number of sides must be from 1 to %d", maxSides)
	}
	if m[3] != "" {
		mod, err = strconv.Atoi(m[3])
		if err != nil || mod < -maxMod || mod > maxMod {
			return 0, 0, 0, fmt.Errorf("modifier must be from -%d to %d", maxMod, maxMod)
		}
	}
	return n, sides, mod, nil
}

func init() {
	register(Oracle{
		Name:       "roll",
		Short:      "Roll dice",
		Long:       "Cast the bones. Dice are written NdN, with an optional modifier: 2d6+3, d20, 1d8-1. The default is d20. Limits: up to 1000 dice, 1000000 sides, and a modifier of at most 1000000 either way.",
		Example:    "  omen roll 2d6+1\n  omen roll d100",
		Params:     []Param{{Name: "dice", Default: "d20", Usage: "dice in `NdN+M` notation"}},
		Positional: "dice",
		Record:     true,
		Cast: func(p Params) (Reading, error) {
			n, sides, mod, err := parseDice(p.Str("dice"))
			if err != nil {
				return nil, err
			}
			rolls := make([]int, n)
			total := mod
			for i := range rolls {
				rolls[i] = rng.Intn(sides) + 1
				total += rolls[i]
			}
			return Roll{strings.ToLower(strings.TrimSpace(p.Str("dice"))), rolls, mod, total}, nil
		},
	})
}
