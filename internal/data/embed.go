package data

import (
	_ "embed"
	"strings"
	"sync"
)

//go:embed fortunes.txt
var fortunesRaw string

//go:embed eightball.txt
var eightballRaw string

//go:embed void.txt
var voidRaw string

//go:embed lexicon.txt
var lexiconRaw string

func lines(raw string) []string {
	var out []string
	for l := range strings.SplitSeq(raw, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// Answers are the eight ball replies grouped by leaning.
type Answers struct {
	Yes, Maybe, No []string
}

var (
	Fortunes = sync.OnceValue(func() []string { return lines(fortunesRaw) })
	Void     = sync.OnceValue(func() []string { return lines(voidRaw) })
	Lexicon  = sync.OnceValue(func() []string { return lines(lexiconRaw) })

	// Eightball sections are introduced by "# yes", "# maybe" and "# no".
	Eightball = sync.OnceValue(func() Answers {
		var a Answers
		var cur *[]string
		for _, l := range lines(eightballRaw) {
			switch l {
			case "# yes":
				cur = &a.Yes
			case "# maybe":
				cur = &a.Maybe
			case "# no":
				cur = &a.No
			default:
				*cur = append(*cur, l)
			}
		}
		return a
	})
)
