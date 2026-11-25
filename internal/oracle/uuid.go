package oracle

import (
	"crypto/rand"
	"fmt"
	"strings"
)

type UUID struct {
	IDs []string `json:"ids"`
}

func (u UUID) Text() string { return strings.Join(u.IDs, "\n") }

func init() {
	register(Oracle{
		Name:   "uuid",
		Short:  "Generate random UUIDs",
		Long:   "Summon a unique identifier. Version 4 UUIDs from the system's secure random source; 1 to 1000 at a time.",
		Params: []Param{{Name: "count", Short: "n", Default: "1", Usage: "how many `N` UUIDs to generate"}},
		Cast: func(p Params) (Reading, error) {
			n, err := p.Int("count", 1, 1000)
			if err != nil {
				return nil, err
			}
			ids := make([]string, n)
			for i := range ids {
				var u [16]byte
				if _, err := rand.Read(u[:]); err != nil {
					return nil, fmt.Errorf("generate uuid: %w", err)
				}
				u[6] = u[6]&0x0f | 0x40
				u[8] = u[8]&0x3f | 0x80
				ids[i] = fmt.Sprintf("%x-%x-%x-%x-%x", u[0:4], u[4:6], u[6:8], u[8:10], u[10:16])
			}
			return UUID{ids}, nil
		},
	})
}
