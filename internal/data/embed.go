package data

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"io"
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

// Regions names what a place search can be narrowed by: a country code, or
// country.region, then a tab and one name for it. The country names start from
// tzdata's public domain iso3166.tab.
//
//go:embed regions.tsv
var Regions string

//go:embed cities.tsv.gz
var citiesGz []byte

// Cities is GeoNames data, one city to a line in descending order of
// population: name, ASCII name (empty when the same), region, ISO country,
// latitude, longitude and IANA time zone, separated by tabs.
var Cities = sync.OnceValue(func() string {
	zr, err := gzip.NewReader(bytes.NewReader(citiesGz))
	if err != nil {
		panic(err)
	}
	raw, err := io.ReadAll(zr)
	if err != nil {
		panic(err)
	}
	return string(raw)
})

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
