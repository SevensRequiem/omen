package tui

import (
	"context"
	"slices"
	"strings"

	"github.com/SevensRequiem/omen/internal/history"
)

type profilesTab struct {
	list []history.Profile
	err  string
	// cursor is a name, so a reload keeps the same profile selected.
	cursor string
	slot   slot
	form   *form
	// copyFrom is set while the name of a copy is being typed into copyTo.
	copyFrom, copyTo string
}

func (p *profilesTab) index() int {
	return max(slices.IndexFunc(p.list, func(x history.Profile) bool { return x.Name == p.cursor }), 0)
}

func (m *model) loadProfiles() {
	list := m.env.Profiles
	if list == nil {
		return
	}
	m.latest(&m.prof.slot, false, func(ctx context.Context) func(*model) {
		ps, err := list(ctx)
		return func(m *model) {
			p := &m.prof
			if err != nil {
				p.err = err.Error()
				return
			}
			// A selection that is gone moves to its neighbour.
			i := p.index()
			p.list, p.err = ps, ""
			if !slices.ContainsFunc(ps, func(x history.Profile) bool { return x.Name == p.cursor }) && len(ps) > 0 {
				p.cursor = ps[min(i, len(ps)-1)].Name
			}
		}
	})
}

// changed reports a finished write and reads the list again.
func (m *model) changed(err error, done string) {
	if err != nil {
		m.say(err.Error(), true)
	} else {
		m.say(done, false)
	}
	m.loadProfiles()
}

func (m *model) pressProfiles(k key) {
	p := &m.prof
	switch {
	case !m.history():
		return
	case p.form != nil:
		m.pressForm(k)
		return
	case p.copyFrom != "":
		switch k.code {
		case keyEsc:
			p.copyFrom = ""
		case keyEnter:
			from, to, cp := p.copyFrom, p.copyTo, m.env.CopyProfile
			m.write(func(ctx context.Context) error { return cp(ctx, from, to) }, func(m *model, err error) {
				// A refused name stays on screen to be fixed.
				if err == nil {
					m.prof.copyFrom, m.prof.cursor = "", to
				}
				m.changed(err, "copied "+from+" to "+to)
			})
		default:
			p.copyTo = edit(p.copyTo, k, 32)
		}
		return
	}
	if by := step(k); by != 0 && len(p.list) > 0 {
		p.cursor = p.list[min(max(p.index()+by, 0), len(p.list)-1)].Name
		return
	}
	if k.code == keyRune && k.r == 'n' {
		p.form = newForm(history.Profile{}, "")
		return
	}
	if len(p.list) == 0 {
		return
	}
	cur := p.list[p.index()]
	switch {
	case k.code == keyEnter:
		p.form = newForm(cur, cur.Name)
	case k.code != keyRune:
	case k.r == 'c':
		p.copyFrom, p.copyTo = cur.Name, cur.Name[:min(len(cur.Name), 27)]+"-copy"
	case k.r == 'd':
		del := m.env.DeleteProfile
		m.ask("delete the profile "+cur.Name+"?", func() {
			m.write(func(ctx context.Context) error {
				_, err := del(ctx, cur.Name)
				return err
			}, func(m *model, err error) { m.changed(err, "deleted "+cur.Name) })
		})
	case k.r == '*':
		def := m.env.SetDefaultProfile
		m.write(func(ctx context.Context) error { return def(ctx, cur.Name) },
			func(m *model, err error) { m.changed(err, cur.Name+" is the default") })
	}
}

func (m *model) viewProfiles(height int) (body []line, help string) {
	p := &m.prof
	if p.form != nil {
		return m.viewForm(height)
	}
	if p.err != "" {
		for _, l := range wrap(p.err, m.w-2) {
			body = append(body, text(hot, " "+l))
		}
		return body, "1 cast · q quit"
	}
	if p.copyFrom != "" {
		return []line{
			text("", " copy "+p.copyFrom+" to:"),
			{{bold, " › "}, {"", p.copyTo}, {accent, "▏"}},
		}, "enter copy · esc cancel"
	}
	if len(p.list) == 0 {
		return []line{text(dim, " no profiles yet; n makes one")}, "n new · 1 cast · q quit"
	}
	at := p.index()
	// Narrow screens give the names less room so the place still shows.
	nameW := min(max(m.w/5, 8), 16)
	for i, x := range p.list {
		style, mark := "", "  "
		if i == at {
			style, mark = bold, "✦ "
		}
		def := "  "
		if x.Default {
			def = "* "
		}
		body = append(body, line{{style, " " + mark}, {cyan, def}, {style, pad(x.Name, nameW) + " "}, {"", pad(x.Label, nameW) + " "}, {dim, strings.TrimSpace(x.Place)}})
	}
	return window(body, height, at), "n new · enter edit · c copy · d del · * default · q quit"
}
