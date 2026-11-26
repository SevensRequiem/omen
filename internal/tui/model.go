// Package tui is the full-screen terminal front end shown by a bare `omen`.
// Like the CLI and the web UI it is generated from the oracle registry: the
// model here knows nothing about any one oracle. model.go is pure state and
// rendering; term_linux.go owns the terminal.
package tui

import (
	"fmt"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/SevensRequiem/omen/internal/oracle"
)

const (
	listWidth = 14
	// maxValueBytes matches what oracle.Run accepts for one value.
	maxValueBytes = 512
)

type keyCode int

const (
	keyRune keyCode = iota
	keyUp
	keyDown
	keyEnter
	keyTab
	keyBackTab
	keyEsc
	keyBackspace
	keyPgUp
	keyPgDn
	keyCtrlC
)

type key struct {
	code keyCode
	r    rune
}

// parseKeys turns raw terminal input into keys. Unknown escape sequences and
// control bytes are dropped rather than typed into a field.
func parseKeys(b []byte) []key {
	var out []key
	for len(b) > 0 {
		switch c := b[0]; {
		case c == 0x1b && len(b) > 2 && (b[1] == '[' || b[1] == 'O'):
			end := 2
			for end < len(b) && (b[end] < 0x40 || b[end] > 0x7e) {
				end++
			}
			if end == len(b) {
				return out
			}
			codes := map[string]keyCode{"A": keyUp, "B": keyDown, "Z": keyBackTab, "5~": keyPgUp, "6~": keyPgDn}
			if code, ok := codes[string(b[2:end+1])]; ok {
				out = append(out, key{code: code})
			}
			b = b[end+1:]
		case c == 0x1b:
			out = append(out, key{code: keyEsc})
			b = b[1:]
		case c == '\r' || c == '\n':
			out = append(out, key{code: keyEnter})
			b = b[1:]
		case c == '\t':
			out = append(out, key{code: keyTab})
			b = b[1:]
		case c == 0x7f || c == 0x08:
			out = append(out, key{code: keyBackspace})
			b = b[1:]
		case c == 0x03:
			out = append(out, key{code: keyCtrlC})
			b = b[1:]
		case c < 0x20:
			b = b[1:]
		default:
			r, size := utf8.DecodeRune(b)
			if r != utf8.RuneError {
				out = append(out, key{code: keyRune, r: r})
			}
			b = b[size:]
		}
	}
	return out
}

// Caster casts one oracle and returns its terminal text. The caller wires in
// profiles and the journal, as the CLI does.
type Caster func(o oracle.Oracle, v url.Values) (string, error)

type model struct {
	oracles  []oracle.Oracle
	cast     Caster
	profiles []string
	sel      int
	// focus is the field being edited, or -1 when the oracle list has the keys.
	focus  int
	values map[string]map[string]string
	text   string
	failed bool
	scroll int
	w, h   int
	color  bool
}

func newModel(cast Caster, profiles []string, color bool) *model {
	return &model{oracles: oracle.All(), cast: cast, profiles: profiles, focus: -1, values: map[string]map[string]string{}, w: 80, h: 24, color: color}
}

func (m *model) current() oracle.Oracle { return m.oracles[m.sel] }

func (m *model) value(p oracle.Param) string { return m.values[m.current().Name][p.Name] }

func (m *model) setValue(p oracle.Param, v string) {
	name := m.current().Name
	if m.values[name] == nil {
		m.values[name] = map[string]string{}
	}
	m.values[name][p.Name] = v
}

func (m *model) query() url.Values {
	o := m.current()
	v := url.Values{}
	for _, p := range o.Params {
		val := strings.TrimSpace(m.value(p))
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
	text, err := m.cast(m.current(), m.query())
	m.text, m.failed, m.scroll = text, err != nil, 0
	if err != nil {
		m.text = err.Error()
	}
}

// press applies one key and reports whether to quit.
func (m *model) press(k key) bool {
	params := m.current().Params
	switch k.code {
	case keyCtrlC:
		return true
	case keyPgUp:
		m.scroll = max(m.scroll-m.h/2, 0)
	case keyPgDn:
		m.scroll += m.h / 2
	case keyEnter:
		m.run()
	case keyEsc:
		m.focus = -1
	case keyTab, keyBackTab:
		step := 1
		if k.code == keyBackTab {
			step = -1
		}
		// The list is one more stop in the cycle, at -1.
		m.focus = (m.focus+1+step+len(params)+1)%(len(params)+1) - 1
	case keyUp, keyDown:
		step := 1
		if k.code == keyUp {
			step = -1
		}
		if m.focus >= 0 {
			m.focus = min(max(m.focus+step, 0), len(params)-1)
			break
		}
		m.sel = min(max(m.sel+step, 0), len(m.oracles)-1)
		m.text, m.failed, m.scroll = "", false, 0
	case keyBackspace:
		if m.focus >= 0 && !params[m.focus].Bool {
			v := m.value(params[m.focus])
			_, size := utf8.DecodeLastRuneInString(v)
			m.setValue(params[m.focus], v[:len(v)-size])
		}
	case keyRune:
		switch {
		case m.focus < 0 && k.r == 'q':
			return true
		case m.focus < 0 && (k.r == 'j' || k.r == 'k'):
			code := keyDown
			if k.r == 'k' {
				code = keyUp
			}
			return m.press(key{code: code})
		case m.focus < 0:
		case params[m.focus].Bool:
			if k.r == ' ' {
				v := ""
				if m.value(params[m.focus]) == "" {
					v = "true"
				}
				m.setValue(params[m.focus], v)
			}
		default:
			if v := m.value(params[m.focus]) + string(k.r); len(v) <= maxValueBytes {
				m.setValue(params[m.focus], v)
			}
		}
	}
	return false
}

// wrap breaks text into lines of at most width runes.
func wrap(text string, width int) []string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		r := []rune(line)
		for len(r) > width {
			out = append(out, string(r[:width]))
			r = r[width:]
		}
		out = append(out, string(r))
	}
	return out
}

func (m *model) paint(code, s string) string {
	if !m.color || s == "" {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

const (
	accent = "38;5;141"
	cyan   = "38;5;80"
	dim    = "38;5;245"
	hot    = "38;5;204"
)

// pane is everything right of the oracle list, unbounded in height.
func (m *model) pane(width int) []string {
	o := m.current()
	lines := []string{m.paint("1;"+cyan, o.Name), m.paint(dim, o.Short), ""}
	for i, p := range o.Params {
		val := m.value(p)
		if p.Bool {
			val = "[ ]"
			if m.value(p) != "" {
				val = "[x]"
			}
		} else if val == "" && i != m.focus {
			val = m.paint(dim, p.Default)
		}
		label := fmt.Sprintf("%-10s", p.Name)
		if i == m.focus {
			lines = append(lines, m.paint("1;"+accent, "› "+label)+val+m.paint(accent, "▏"))
			hint := p.Usage
			switch {
			case p.Bool:
				hint += " (space toggles)"
			case o.Variadic && p.Name == o.Positional:
				hint += " (separate with commas)"
			case p.Name == "profile" && len(m.profiles) > 0:
				hint += " (saved: " + strings.Join(m.profiles, ", ") + ")"
			}
			for _, h := range wrap(hint, max(width-4, 1)) {
				lines = append(lines, "    "+m.paint(dim, h))
			}
		} else {
			lines = append(lines, "  "+m.paint(accent, label)+val)
		}
	}
	if len(o.Params) > 0 {
		lines = append(lines, "")
	}
	style := ""
	if m.failed {
		style = hot
	}
	for _, l := range wrap(m.text, max(width, 1)) {
		lines = append(lines, m.paint(style, l))
	}
	return lines
}

// view renders the whole screen as h lines of at most w cells.
func (m *model) view() []string {
	bodyH := max(m.h-4, 1)
	width := max(m.w-listWidth-3, 10)
	pane := m.pane(width)
	m.scroll = min(m.scroll, max(len(pane)-bodyH, 0))
	pane = pane[m.scroll:]
	// Keep the selection on screen when the list is taller than the body.
	first := min(max(m.sel-bodyH/2, 0), max(len(m.oracles)-bodyH, 0))
	out := []string{m.paint("1;"+accent, " ✦ omen") + m.paint(dim, "  a pocket oracle"), ""}
	for row := range bodyH {
		left := strings.Repeat(" ", listWidth+2)
		if i := first + row; i < len(m.oracles) {
			name := fmt.Sprintf("%-*s", listWidth-2, m.oracles[i].Name)
			switch {
			case i == m.sel && m.focus < 0:
				left = m.paint("1;"+accent, " ✦ "+name) + " "
			case i == m.sel:
				left = m.paint(accent, " · "+name) + " "
			default:
				left = "   " + name + " "
			}
		}
		right := ""
		if row < len(pane) {
			right = pane[row]
		}
		out = append(out, left+m.paint(dim, "│")+" "+right)
	}
	help := " ↑↓ choose · enter cast · tab fields · pgup/pgdn scroll · q quit"
	if m.focus >= 0 {
		help = " type to edit · ↑↓ tab fields · enter cast · esc back to the list · ctrl-c quit"
	}
	return append(out, "", m.paint(dim, string([]rune(help)[:min(len([]rune(help)), max(m.w, 1))])))
}
