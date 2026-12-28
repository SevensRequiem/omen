// Package oracle holds every thing omen can cast. The CLI and the HTTP
// service are both generated from the registry here, so an oracle's
// parameters, limits and output are defined once.
package oracle

import (
	"cmp"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const maxValueBytes = 512

// Reading is one result. It marshals to JSON through its struct tags and
// renders itself for a terminal with Text, without a trailing newline.
type Reading interface {
	Text() string
}

// Param is a named input: a --flag on the CLI and a query parameter over HTTP.
type Param struct {
	Name    string
	Short   string
	Default string
	Usage   string
	Bool    bool
}

type Oracle struct {
	Name    string
	Aliases []string
	Short   string
	Long    string
	Example string
	Params  []Param
	// Positional names the Param that bare CLI arguments fill. Empty rejects them.
	Positional string
	// Variadic lets Positional take more than one argument.
	Variadic bool
	// Record marks castings worth keeping in the history. Plain tools leave it off.
	Record bool
	// Divination marks readings that answer a question, which note a
	// void-of-course Moon.
	Divination bool
	Cast       func(Params) (Reading, error)
}

type Envelope struct {
	Oracle string     `json:"oracle"`
	At     time.Time  `json:"at"`
	Params url.Values `json:"params,omitempty"`
	Result Reading    `json:"result"`
	// MoonVoid is set on a divination cast while the Moon is void of course.
	MoonVoid *VoidPeriod `json:"moon_void,omitempty"`
}

// Text is the whole reading as front ends show it and the journal keeps it.
func (e Envelope) Text() string {
	s := e.Result.Text()
	if v := e.MoonVoid; v != nil {
		s += fmt.Sprintf("\n\nMoon void of course until %s UTC, then enters %s", v.End.Round(time.Minute).Format(vocStamp), v.Enters)
	}
	return s
}

// Run is the one trust boundary for both front ends: it rejects unknown
// parameters, repeated or oversized values and control characters (which
// would otherwise be stored and replayed to a terminal), fills defaults, and
// leaves range checks to Cast.
func (o Oracle) Run(v url.Values) (Envelope, error) {
	for name := range v {
		if !slices.ContainsFunc(o.Params, func(p Param) bool { return p.Name == name }) {
			return Envelope{}, fmt.Errorf("%s has no parameter %q", o.Name, name)
		}
		for _, s := range v[name] {
			if len(s) > maxValueBytes || !utf8.ValidString(s) || strings.ContainsFunc(s, unicode.IsControl) {
				return Envelope{}, fmt.Errorf("%s: %s must be at most %d bytes of text without control characters", o.Name, name, maxValueBytes)
			}
		}
	}
	p := Params{}
	for _, d := range o.Params {
		if vals := v[d.Name]; len(vals) > 0 {
			if len(vals) > 1 && !(o.Variadic && d.Name == o.Positional) {
				return Envelope{}, fmt.Errorf("%s takes one %s, got %d", o.Name, d.Name, len(vals))
			}
			p[d.Name] = vals
		} else if d.Default != "" {
			p[d.Name] = []string{d.Default}
		}
	}
	r, err := o.Cast(p)
	if err != nil {
		return Envelope{}, err
	}
	env := Envelope{Oracle: o.Name, At: time.Now().UTC(), Params: url.Values(p), Result: r}
	if o.Divination {
		env.MoonVoid = voidAt(env.At)
	}
	return env, nil
}

type Params url.Values

func (p Params) Str(name string) string { return url.Values(p).Get(name) }

func (p Params) All(name string) []string { return p[name] }

func (p Params) Int(name string, lo, hi int) (int, error) {
	n, err := strconv.Atoi(p.Str(name))
	if err != nil || n < lo || n > hi {
		return 0, fmt.Errorf("%s must be a whole number from %d to %d", name, lo, hi)
	}
	return n, nil
}

func (p Params) Bool(name string) (bool, error) {
	s := p.Str(name)
	if s == "" {
		return false, nil
	}
	b, err := strconv.ParseBool(s)
	if err != nil {
		return false, fmt.Errorf("%s must be true or false", name)
	}
	return b, nil
}

var registry []Oracle

func register(o Oracle) { registry = append(registry, o) }

func All() []Oracle {
	return slices.SortedFunc(slices.Values(registry), func(a, b Oracle) int { return cmp.Compare(a.Name, b.Name) })
}

func Find(name string) (Oracle, bool) {
	i := slices.IndexFunc(registry, func(o Oracle) bool { return o.Name == name || slices.Contains(o.Aliases, name) })
	if i < 0 {
		return Oracle{}, false
	}
	return registry[i], true
}
