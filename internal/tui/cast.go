package tui

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/SevensRequiem/omen/internal/oracle"
)

const (
	listWidth = 14
	// maxValueBytes matches what oracle.Run accepts for one value.
	maxValueBytes = 512
)

type castTab struct {
	oracles []oracle.Oracle
	sel     int
	// focus is the field being edited, or -1 when the oracle list has the keys.
	focus  int
	values map[string]map[string]string
	text   string
	failed bool
	scroll int
	// follow scrolls to the focused field at the next draw.
	follow bool
	slot   slot
	// seq changes with the chosen oracle, so a late reading isn't shown under
	// another one.
	seq int
}

func newCastTab() castTab {
	return castTab{oracles: oracle.All(), focus: -1, values: map[string]map[string]string{}}
}

func (c *castTab) current() oracle.Oracle { return c.oracles[c.sel] }

func (c *castTab) value(p oracle.Param) string { return c.values[c.current().Name][p.Name] }

func (c *castTab) setValue(p oracle.Param, v string) {
	name := c.current().Name
	if c.values[name] == nil {
		c.values[name] = map[string]string{}
	}
	c.values[name][p.Name] = v
}

func (c *castTab) query() url.Values {
	o := c.current()
	v := url.Values{}
	for _, p := range o.Params {
		val := strings.TrimSpace(c.value(p))
		switch {
		case val == "":
		case o.Variadic && p.Name == o.Positional:
			for _, part := range strings.Split(val, ",") {
				if part = strings.TrimSpace(part); part != "" {
					v.Add(p.Name, part)
				}
			}
		default:
			v.Set(p.Name, val)
		}
	}
	return v
}

func (m *model) run() {
	c := &m.casting
	o, v, seq, cast := c.current(), c.query(), c.seq, m.env.Cast
	c.text, c.failed, c.scroll, c.follow = "casting…", false, 0, false
	m.latest(&c.slot, true, func(context.Context) func(*model) {
		out, err := cast(o, v)
		return func(m *model) {
			c := &m.casting
			if c.seq != seq {
				return
			}
			c.text, c.failed, c.scroll = out, err != nil, 0
			if err != nil {
				c.text = err.Error()
			}
		}
	})
}

// cycle moves a profile field through none and each saved name. Anything else
// typed there counts as none.
func (m *model) cycle(v string, by int) string {
	names := []string{""}
	for _, p := range m.prof.list {
		names = append(names, p.Name)
	}
	i := max(slices.Index(names, v), 0)
	return names[(i+by+len(names))%len(names)]
}

func (m *model) pressCast(k key) {
	c := &m.casting
	params := c.current().Params
	switch k.code {
	case keyPgUp:
		c.scroll = max(c.scroll-m.h/2, 0)
	case keyPgDn:
		c.scroll += m.h / 2
	case keyEnter:
		m.run()
	case keyEsc:
		c.focus = -1
	case keyTab, keyBackTab:
		by := 1
		if k.code == keyBackTab {
			by = -1
		}
		// The list is one more stop in the cycle, at -1.
		c.focus = (c.focus+1+by+len(params)+1)%(len(params)+1) - 1
		c.follow = true
	default:
		if c.focus < 0 {
			if by := step(k); by != 0 {
				c.sel = min(max(c.sel+by, 0), len(c.oracles)-1)
				c.text, c.failed, c.scroll = "", false, 0
				c.seq++
			}
			return
		}
		p := params[c.focus]
		c.follow = true
		switch {
		case k.code == keyUp || k.code == keyDown:
			c.focus = min(max(c.focus+step(k), 0), len(params)-1)
		case p.Bool:
			if k.code == keyRune && k.r == ' ' {
				v := ""
				if c.value(p) == "" {
					v = "true"
				}
				c.setValue(p, v)
			}
		case p.Name == "profile" && (k.code == keyLeft || k.code == keyRight):
			by := 1
			if k.code == keyLeft {
				by = -1
			}
			c.setValue(p, m.cycle(c.value(p), by))
		default:
			c.setValue(p, edit(c.value(p), k, maxValueBytes))
		}
	}
}

// castPane is everything right of the oracle list, unbounded in height. at is
// the focused field's line.
func (m *model) castPane(width int) (lines []line, at int) {
	c := &m.casting
	o := c.current()
	lines = []line{text(title, o.Name), text(dim, o.Short), nil}
	for i, p := range o.Params {
		val := span{"", c.value(p)}
		if p.Bool {
			val.text = "[ ]"
			if c.value(p) != "" {
				val.text = "[x]"
			}
		} else if val.text == "" && i != c.focus {
			val = span{dim, p.Default}
		}
		label := fmt.Sprintf("%-10s", p.Name)
		if i != c.focus {
			lines = append(lines, line{{"", "  "}, {accent, label}, val})
			continue
		}
		at = len(lines)
		val.text = tail(clean(val.text), max(width-13, 4))
		lines = append(lines, line{{bold, "› " + label}, val, {accent, "▏"}})
		hint := p.Usage
		switch {
		case p.Bool:
			hint += " (space toggles)"
		case o.Variadic && p.Name == o.Positional:
			hint += " (separate with commas)"
		case p.Name == "profile" && len(m.prof.list) > 0:
			names := make([]string, len(m.prof.list))
			for j, saved := range m.prof.list {
				names[j] = saved.Name
			}
			hint += " (←→ saved: " + strings.Join(names, ", ") + ")"
		}
		for _, h := range wrap(hint, width-4) {
			lines = append(lines, text(dim, "    "+h))
		}
	}
	if len(o.Params) > 0 {
		lines = append(lines, nil)
	}
	style := ""
	if c.failed {
		style = hot
	}
	for _, l := range wrap(c.text, width) {
		lines = append(lines, text(style, l))
	}
	return lines, at
}

func (m *model) viewCast(height int) (body []line, help string) {
	c := &m.casting
	pane, at := m.castPane(max(m.w-listWidth-4, 10))
	c.scroll = min(c.scroll, max(len(pane)-height, 0))
	if c.follow && c.focus >= 0 {
		// The line below the field is the first of its hint.
		c.scroll = max(min(c.scroll, at), at+2-height)
		c.follow = false
	}
	pane = pane[c.scroll:]
	// Keep the selection on screen when the list is taller than the body.
	first := min(max(c.sel-height/2, 0), max(len(c.oracles)-height, 0))
	for row := range height {
		left := span{"", strings.Repeat(" ", listWidth+2)}
		if i := first + row; i < len(c.oracles) {
			name := pad(c.oracles[i].Name, listWidth-2)
			switch {
			case i == c.sel && c.focus < 0:
				left = span{bold, " ✦ " + name + " "}
			case i == c.sel:
				left = span{accent, " · " + name + " "}
			default:
				left = span{"", "   " + name + " "}
			}
		}
		l := line{left, {dim, "│"}, {"", " "}}
		if row < len(pane) {
			l = append(l, pane[row]...)
		}
		body = append(body, l)
	}
	if c.focus >= 0 {
		return body, "enter cast · tab/↑↓ fields · esc list · ctrl-c quit"
	}
	return body, "↑↓ choose · enter cast · tab fields · pgup/dn · q quit"
}
