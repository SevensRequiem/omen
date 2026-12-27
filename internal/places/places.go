// Package places finds a city's coordinates and time zone by name, offline.
package places

import (
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/SevensRequiem/omen/internal/data"
)

const maxQueryBytes = 128

// Place keeps its coordinates as the decimal strings the oracles take.
type Place struct {
	Name    string `json:"name"`
	Region  string `json:"region"`
	Country string `json:"country"`
	Lat     string `json:"lat"`
	Lon     string `json:"lon"`
	TZ      string `json:"tz"`
}

// String is "Chicago, IL, US"; many countries have no usable region code.
func (p Place) String() string {
	if p.Region == "" {
		return p.Name + ", " + p.Country
	}
	return p.Name + ", " + p.Region + ", " + p.Country
}

type city struct {
	Place
	// keys are the folded spellings, padded with a space at each end so that a
	// word's edges can be matched as text.
	keys []string
}

// cities is in descending order of population, and so is everything found in it.
var cities = sync.OnceValue(func() []city {
	raw := data.Cities()
	out := make([]city, 0, strings.Count(raw, "\n")+1)
	for line := range strings.Lines(raw) {
		f := strings.Split(strings.TrimSuffix(line, "\n"), "\t")
		c := city{Place: Place{Name: f[0], Region: f[2], Country: f[3], Lat: f[4], Lon: f[5], TZ: f[6]}, keys: []string{" " + fold(f[0]) + " "}}
		if f[1] != "" {
			if k := " " + fold(f[1]) + " "; k != c.keys[0] {
				c.keys = append(c.keys, k)
			}
		}
		out = append(out, c)
	}
	return out
})

// accents maps the accented Latin letters to what people type for them.
// Unicode decomposition would need golang.org/x/text and still miss ø, ł and ß.
var accents = func() map[rune]string {
	m := map[rune]string{}
	for plain, accented := range map[string]string{
		"a": "àáâãäåāăąǎạảấầẩẫậắằẳẵặ", "ae": "æ", "c": "çćĉċč", "d": "ďđðḍḏḑ", "e": "èéêëēĕėęěẽẹẻếềểễệəǝ",
		"g": "ĝğġģǧ", "h": "ĥħḥḩẖ", "i": "ìíîïĩīĭįıǐḯỉị", "j": "ĵ", "k": "ķḳḵ", "l": "ĺļľłḷḻ", "m": "ṃ", "n": "ñńņňŋṅṇṉ",
		"o": "òóôõöøōŏőǒơọỏốồổỗộớờởỡợ", "oe": "œ", "r": "ŕŗřṛṟṞ", "s": "śŝşšșṣ", "ss": "ß", "t": "ţťŧțṭṯ", "th": "þ",
		"u": "ùúûüũūŭůűųǔưụủứừửữự", "w": "ŵẁẃẅ", "y": "ýÿŷỳỵỷỹ", "z": "źżžẓẕẔ",
	} {
		for _, r := range accented {
			m[unicode.ToLower(r)] = plain
		}
	}
	return m
}()

// fold reduces a name to lower-case unaccented words with one space between.
func fold(s string) string {
	var b strings.Builder
	for _, r := range s {
		r = unicode.ToLower(r)
		switch plain, ok := accents[r]; {
		case ok:
			b.WriteString(plain)
		case unicode.IsLetter(r) && r != 'ʻ' && r != 'ʼ', unicode.IsDigit(r):
			b.WriteRune(r)
		case unicode.Is(unicode.Mn, r), strings.ContainsRune("'`‘’ʻʼ", r):
			// Dropped, so Xi'an is found as xian.
		default:
			b.WriteByte(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// area is a country, or one region of it when region is set.
type area struct{ country, region string }

// areas maps each folded name in the table to everything called that: Georgia
// is a country and a state.
var areas = sync.OnceValue(func() map[string][]area {
	m := map[string][]area{}
	for line := range strings.Lines(data.Regions) {
		code, name, _ := strings.Cut(strings.TrimSuffix(line, "\n"), "\t")
		country, region, _ := strings.Cut(code, ".")
		m[fold(name)] = append(m[fold(name)], area{country, region})
	}
	return m
})

// qualifier narrows a search: a spelled-out name of one or more areas, or else
// a region or country code.
type qualifier struct {
	code  string
	named []area
}

func (q qualifier) matches(p Place) bool {
	if q.named == nil {
		return strings.EqualFold(q.code, p.Region) || strings.EqualFold(q.code, p.Country)
	}
	return slices.ContainsFunc(q.named, func(a area) bool {
		return a.country == p.Country && (a.region == "" || a.region == p.Region)
	})
}

// terms is fold for the qualifying end of a query, where stops may mark
// initials: "d.c.", "d. c." and the "dc" of "dc.us" are each one term.
func terms(s string) []string {
	var out []string
	glue := false
	for _, field := range strings.Fields(s) {
		for i, piece := range strings.SplitAfter(field, ".") {
			word := fold(strings.ReplaceAll(piece, "&", " and "))
			if word == "" {
				continue
			}
			initial := utf8.RuneCountInString(word) == 1 && (strings.HasSuffix(piece, ".") || glue && i > 0)
			if initial && glue {
				out[len(out)-1] += word
			} else {
				out = append(out, strings.Fields(word)...)
			}
			glue = initial
		}
		// Only a lone "d." is joined to what follows it, so "d.c. u.s." stays two.
		glue = glue && strings.Count(field, ".") == 1
	}
	return out
}

// qualifiers takes the longest name it can at each word, and the word itself as
// a code where none starts.
func qualifiers(words []string) []qualifier {
	var out []qualifier
	for i := 0; i < len(words); {
		j := len(words)
		var named []area
		for ; j > i; j-- {
			if named = areas()[strings.Join(words[i:j], " ")]; named != nil {
				break
			}
		}
		if named == nil {
			j = i + 1
		}
		out = append(out, qualifier{words[i], named})
		i = j
	}
	return out
}

// reading is one way to take a query apart: a name, and qualifiers that must
// all match.
type reading struct {
	name  string
	quals []qualifier
}

// Without a comma, this many words at the end can qualify: the longest name in
// the table has eight, and a state may come before it.
const maxTailWords = 10

// readings returns none for a query with no name in it.
func readings(q string) []reading {
	if len(q) > maxQueryBytes {
		return nil
	}
	if before, after, ok := strings.Cut(q, ","); ok {
		if before = fold(before); before == "" {
			return nil
		}
		var quals []qualifier
		for part := range strings.SplitSeq(after, ",") {
			quals = append(quals, qualifiers(terms(part))...)
		}
		return []reading{{" " + before, quals}}
	}
	whole := fold(q)
	if whole == "" {
		return nil
	}
	out := []reading{{" " + whole, nil}}
	// Without a comma the last words may qualify. The name before them has to
	// end on a word, or "new de" on its way to New Delhi finds Newark in Delaware.
	var spelled []reading
	typed := strings.Fields(q)
	for i := max(1, len(typed)-maxTailWords); i < len(typed); i++ {
		name := fold(strings.Join(typed[:i], " "))
		quals := qualifiers(terms(strings.Join(typed[i:], " ")))
		// No region or country code is longer than three letters.
		if name == "" || len(quals) == 0 || len(quals) > 2 ||
			slices.ContainsFunc(quals, func(q qualifier) bool { return q.named == nil && len(q.code) > 3 }) {
			continue
		}
		r := reading{" " + name + " ", quals}
		if slices.ContainsFunc(quals, func(q qualifier) bool { return q.named != nil }) {
			spelled = append(spelled, r)
		} else {
			out = append(out, r)
		}
	}
	// A spelled-out name is also an ordinary word of city names, so it narrows
	// only what matches nothing whole: "port washington" is not every Port in
	// Washington state.
	if len(spelled) > 0 && !slices.ContainsFunc(cities(), func(c city) bool { return c.rank(out[:1]) < none }) {
		out = append(out, spelled...)
	}
	return out
}

const (
	exact = iota
	prefix
	wordStart
	none
)

func (c city) rank(rs []reading) int {
	best := none
	for _, r := range rs {
		if slices.ContainsFunc(r.quals, func(q qualifier) bool { return !q.matches(c.Place) }) {
			continue
		}
		for _, k := range c.keys {
			switch {
			case strings.TrimSpace(k) == strings.TrimSpace(r.name):
				return exact
			case strings.HasPrefix(k, r.name):
				best = min(best, prefix)
			case strings.Contains(k, r.name):
				best = min(best, wordStart)
			}
		}
	}
	return best
}

// Search finds cities whose name starts with q, then those with a later word
// that does, the most populous first in each. Case and accents don't matter,
// and a region or country after the name narrows it: "springfield, il" or
// "paris france".
func Search(q string, limit int) []Place {
	rs := readings(q)
	if len(rs) == 0 || limit < 1 {
		return nil
	}
	var first, later []Place
	for _, c := range cities() {
		switch c.rank(rs) {
		case exact, prefix:
			if first = append(first, c.Place); len(first) == limit {
				return first
			}
		case wordStart:
			if len(later) < limit {
				later = append(later, c.Place)
			}
		}
	}
	return append(first, later[:min(len(later), limit-len(first))]...)
}

// Best returns the cities q names equally well, for a caller that needs one:
// every city called exactly that, else the best match and its namesakes.
func Best(q string) []Place {
	rs := readings(q)
	if len(rs) == 0 {
		return nil
	}
	var found [none][]city
	for _, c := range cities() {
		if r := c.rank(rs); r < none {
			found[r] = append(found[r], c)
		}
	}
	for r, cs := range found {
		var out []Place
		for _, c := range cs {
			if r == exact || c.keys[0] == cs[0].keys[0] {
				out = append(out, c.Place)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return nil
}
