package tui

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/SevensRequiem/omen/internal/history"
	"github.com/SevensRequiem/omen/internal/places"
)

const (
	fieldName = iota
	fieldLabel
	fieldDate
	fieldTime
	fieldPlace
	fieldLat
	fieldLon
	fieldTZ
	fieldHouses
	fieldNote
	fieldCount
)

// The two buttons follow the fields in the focus order.
const (
	fieldSave = fieldCount + iota
	fieldCancel
	stopCount
)

const maxMatches = 8

var fields = [fieldCount]struct {
	name, hint string
	limit      int
}{
	{"name", "lowercase letters, digits, - and _", 32},
	{"label", "a longer name to show", 64},
	{"date", "2006-01-02", 64},
	{"time", "15:04, empty if unknown", 16},
	{"place", "type a city; a region or country code narrows it", 128},
	{"lat", "degrees, north positive", 32},
	{"lon", "degrees, east positive", 32},
	{"tz", "IANA zone, e.g. America/Chicago", 64},
	{"houses", "←→ placidus, whole or equal", 16},
	{"note", "anything", 1024},
}

// natalParams are the fields that map straight to a parameter.
var natalParams = map[int]string{fieldLat: "lat", fieldLon: "lon", fieldTZ: "tz", fieldHouses: "houses"}

type form struct {
	// old is the name being edited, empty for a new profile.
	old         string
	saved       history.Profile
	vals, first [fieldCount]string
	focus       int
	err         string
	// matches answers the place text matchFor; pick is the highlighted one.
	matches   []places.Place
	matchFor  string
	pick      int
	searching bool
	// from is the place text that lat, lon and tz were supplied with.
	from struct{ place, lat, lon string }
}

// stale reports coordinates left over from a place since typed over.
func (f *form) stale() bool {
	place := strings.TrimSpace(f.vals[fieldPlace])
	return f.from.place != "" && place != "" && place != f.from.place &&
		f.from.lat+f.from.lon != "" && f.vals[fieldLat] == f.from.lat && f.vals[fieldLon] == f.from.lon
}

func (m *model) setField(f *form, v string) {
	before := f.vals[f.focus]
	f.vals[f.focus] = v
	if f.focus == fieldPlace && v != before {
		m.search(f)
	}
}

// splitDate takes a local date and time apart. A value with its own offset
// stays whole in the date field.
func splitDate(s string) (date, clock string) {
	if len(s) > 11 {
		for _, layout := range []string{"15:04", "15:04:05"} {
			if _, err := time.Parse(layout, s[11:]); err == nil && (s[10] == ' ' || s[10] == 'T') {
				return s[:10], s[11:]
			}
		}
	}
	return s, ""
}

func newForm(p history.Profile, old string) *form {
	f := &form{old: old, saved: p}
	f.vals[fieldName], f.vals[fieldLabel], f.vals[fieldPlace], f.vals[fieldNote] = p.Name, p.Label, p.Place, p.Note
	f.vals[fieldDate], f.vals[fieldTime] = splitDate(p.Params.Get("date"))
	for i, name := range natalParams {
		f.vals[i] = p.Params.Get(name)
	}
	f.first = f.vals
	f.from.place, f.from.lat, f.from.lon = strings.TrimSpace(p.Place), f.vals[fieldLat], f.vals[fieldLon]
	return f
}

func (f *form) dirty() bool { return f.vals != f.first }

func (f *form) profile() history.Profile {
	val := func(i int) string { return strings.TrimSpace(f.vals[i]) }
	p := history.Profile{Name: val(fieldName), Label: val(fieldLabel), Place: val(fieldPlace), Note: f.vals[fieldNote], Params: maps.Clone(f.saved.Params), Rev: f.saved.Rev}
	if p.Params == nil {
		p.Params = map[string][]string{}
	}
	set := func(name, v string) {
		if v == "" {
			p.Params.Del(name)
		} else {
			p.Params.Set(name, v)
		}
	}
	date := val(fieldDate)
	if t := val(fieldTime); t != "" {
		date += " " + t
	}
	set("date", date)
	for i, name := range natalParams {
		set(name, val(i))
	}
	return p
}

// open reports whether the list of matches is showing under the place field.
func (f *form) open() bool {
	return f.focus == fieldPlace && len(f.matches) > 0 && f.matchFor == f.vals[fieldPlace]
}

func (m *model) search(f *form) {
	q, find := f.vals[fieldPlace], m.env.Places
	f.matches, f.pick, f.searching = nil, 0, true
	m.latest(&m.places, false, func(context.Context) func(*model) {
		found := find(q, maxMatches)
		return func(m *model) {
			if m.prof.form == f {
				f.matches, f.matchFor, f.searching = found, q, false
			}
		}
	})
}

func (m *model) save(f *form) { m.put(f, f.profile()) }

func (m *model) put(f *form, p history.Profile) {
	old := f.old
	create, update := m.env.CreateProfile, m.env.UpdateProfile
	f.err = ""
	m.write(func(ctx context.Context) error {
		if old == "" {
			return create(ctx, p)
		}
		return update(ctx, old, p)
	}, func(m *model, err error) {
		if errors.Is(err, history.ErrProfileChanged) {
			// Read again, so that leaving the form opens the stored copy.
			m.loadProfiles()
			f.err = err.Error() + "; to see that copy instead, leave with esc and open it again"
			m.ask("save over the stored copy?", func() {
				p.Rev = ""
				m.put(f, p)
			})
			return
		}
		if err != nil {
			f.err = err.Error()
			return
		}
		if m.prof.form == f {
			m.prof.form = nil
		}
		m.prof.cursor = p.Name
		m.changed(nil, "saved "+p.Name)
	})
}

func (m *model) closeForm(f *form) {
	if !f.dirty() {
		m.prof.form = nil
		return
	}
	m.ask("discard the changes?", func() { m.prof.form = nil })
}

func (m *model) pressForm(k key) {
	f := m.prof.form
	open := f.open()
	switch k.code {
	case keyEsc:
		if open {
			f.matches = nil
			return
		}
		m.closeForm(f)
	case keyTab, keyBackTab:
		by := 1
		if k.code == keyBackTab {
			by = -1
		}
		f.focus = (f.focus + by + stopCount) % stopCount
		f.matches = nil
	case keyUp, keyDown:
		if open {
			f.pick = min(max(f.pick+step(k), 0), len(f.matches)-1)
			return
		}
		f.focus = min(max(f.focus+step(k), 0), stopCount-1)
	case keyEnter:
		switch {
		case open:
			p := f.matches[f.pick]
			f.vals[fieldPlace], f.vals[fieldLat], f.vals[fieldLon], f.vals[fieldTZ] = p.String(), p.Lat, p.Lon, p.TZ
			f.from.place, f.from.lat, f.from.lon = p.String(), p.Lat, p.Lon
			f.matches = nil
			f.focus = fieldHouses
		case f.focus == fieldPlace && f.searching:
			// Moving on now would skip the choice that is about to show.
			m.say("still searching…", false)
		case f.focus == fieldSave:
			m.save(f)
		case f.focus == fieldCancel:
			m.closeForm(f)
		default:
			f.focus++
		}
	case keyLeft, keyRight:
		if f.focus == fieldHouses {
			systems := []string{"", "placidus", "whole", "equal"}
			by := 1
			if k.code == keyLeft {
				by = len(systems) - 1
			}
			f.vals[fieldHouses] = systems[(max(slices.Index(systems, f.vals[fieldHouses]), 0)+by)%len(systems)]
		}
	default:
		if f.focus >= fieldCount {
			return
		}
		m.setField(f, edit(f.vals[f.focus], k, fields[f.focus].limit))
	}
}

func (m *model) viewForm(height int) (body []line, help string) {
	f := m.prof.form
	heading := "new profile"
	if f.old != "" {
		heading = "edit " + f.old
	}
	body = []line{text(title, " "+heading)}
	if f.err != "" {
		for _, l := range wrap(f.err, m.w-2) {
			body = append(body, text(hot, " "+l))
		}
	}
	at := 0
	for i, field := range fields {
		if i == fieldPlace+1 && f.stale() && !f.open() {
			for _, l := range wrap("lat and lon are still those of "+f.from.place+": pick a city or change them", m.w-12) {
				body = append(body, text(hot, "           "+l))
			}
		}
		label := fmt.Sprintf("%-7s ", field.name)
		if i != f.focus {
			body = append(body, line{{accent, "   " + label}, {"", f.vals[i]}})
			continue
		}
		at = len(body)
		body = append(body,
			line{{bold, " › " + label}, {"", tail(clean(f.vals[i]), max(m.w-13, 4))}, {accent, "▏"}},
			text(dim, "           "+field.hint))
		if f.open() {
			for j, p := range f.matches {
				style, mark := dim, "  "
				if j == f.pick {
					style, mark, at = bold, "✦ ", len(body)
				}
				body = append(body, text(style, "         "+mark+p.String()))
			}
		}
	}
	buttons := line{{"", "  "}}
	for i, name := range []string{"save", "cancel"} {
		style, label := dim, "  "+name+"  "
		if f.focus == fieldSave+i {
			style, label, at = bold, "[ "+name+" ]", len(body)
		}
		buttons = append(buttons, span{style, label})
	}
	body = append(body, buttons)
	// Look one line past the focus so its hint shows too.
	help = "tab/↑↓ fields · enter next or press · esc leave"
	if f.open() {
		help = "↑↓ choose a city · enter pick · esc close the list"
	}
	return window(body, height, min(at+1, len(body)-1)), help
}
