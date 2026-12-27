package tui

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	bold   = "1;38;5;141"
	accent = "38;5;141"
	cyan   = "38;5;80"
	title  = "1;38;5;80"
	dim    = "38;5;245"
	hot    = "38;5;204"
)

type span struct{ style, text string }

// line is one screen row before it is cut to the width and coloured.
type line []span

func text(style, s string) line { return line{{style, s}} }

// wide holds the code points a terminal gives two cells: East Asian wide and
// fullwidth, and the emoji drawn as pictures by default.
var wide = [][2]rune{
	{0x1100, 0x115f}, {0x231a, 0x231b}, {0x2329, 0x232a}, {0x23e9, 0x23ec}, {0x23f0, 0x23f0}, {0x23f3, 0x23f3},
	{0x25fd, 0x25fe}, {0x2614, 0x2615}, {0x2648, 0x2653}, {0x267f, 0x267f}, {0x2693, 0x2693}, {0x26a1, 0x26a1},
	{0x26aa, 0x26ab}, {0x26bd, 0x26be}, {0x26c4, 0x26c5}, {0x26ce, 0x26ce}, {0x26d4, 0x26d4}, {0x26ea, 0x26ea},
	{0x26f2, 0x26f3}, {0x26f5, 0x26f5}, {0x26fa, 0x26fa}, {0x26fd, 0x26fd}, {0x2705, 0x2705}, {0x270a, 0x270b},
	{0x2728, 0x2728}, {0x274c, 0x274c}, {0x274e, 0x274e}, {0x2753, 0x2755}, {0x2757, 0x2757}, {0x2795, 0x2797},
	{0x27b0, 0x27b0}, {0x27bf, 0x27bf}, {0x2b1b, 0x2b1c}, {0x2b50, 0x2b50}, {0x2b55, 0x2b55}, {0x2e80, 0x303e},
	{0x3041, 0x4dbf}, {0x4e00, 0xa4cf}, {0xa960, 0xa97f}, {0xac00, 0xd7a3}, {0xf900, 0xfaff}, {0xfe10, 0xfe19},
	{0xfe30, 0xfe6f}, {0xff00, 0xff60}, {0xffe0, 0xffe6}, {0x16fe0, 0x18fff}, {0x1b000, 0x1b2ff},
	{0x1f004, 0x1f004}, {0x1f0cf, 0x1f0cf}, {0x1f18e, 0x1f18e}, {0x1f191, 0x1f19a}, {0x1f200, 0x1f2ff},
	{0x1f300, 0x1f64f}, {0x1f680, 0x1f6ff}, {0x1f7e0, 0x1f7eb}, {0x1f900, 0x1f9ff}, {0x1fa70, 0x1faff},
	{0x20000, 0x3fffd},
}

func cellWidth(r rune) int {
	if unicode.In(r, unicode.Mn, unicode.Me) || r >= 0x1160 && r <= 0x11ff {
		return 0
	}
	for _, w := range wide {
		if r < w[0] {
			break
		}
		if r <= w[1] {
			return 2
		}
	}
	return 1
}

func width(s string) int {
	n := 0
	for _, r := range s {
		n += cellWidth(r)
	}
	return n
}

// clean is what keeps stored text from driving the terminal: controls, format
// characters such as bidi overrides, and line separators never reach it.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n':
			return '⏎'
		case r == '\t':
			return ' '
		case unicode.IsControl(r), unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp):
			return -1
		}
		return r
	}, s)
}

// cut splits s after at most n cells.
func cut(s string, n int) (head, rest string) {
	for i, r := range s {
		if n -= cellWidth(r); n < 0 {
			return s[:i], s[i:]
		}
	}
	return s, ""
}

// tail is the end of s that fits in n cells, so the cursor of a long value
// stays on screen.
func tail(s string, n int) string {
	for width(s) > n {
		_, size := utf8.DecodeRuneInString(s)
		s = s[size:]
	}
	return s
}

func pad(s string, n int) string {
	s, _ = cut(clean(s), n)
	return s + strings.Repeat(" ", n-width(s))
}

// wrap breaks text into lines of at most n cells.
func wrap(s string, n int) []string {
	n = max(n, 2)
	var out []string
	for _, l := range strings.Split(s, "\n") {
		l = clean(l)
		for {
			head, rest := cut(l, n)
			out = append(out, head)
			if l = rest; l == "" {
				break
			}
		}
	}
	return out
}

func (m *model) render(l line) string {
	var b strings.Builder
	left := m.w
	for _, s := range l {
		t, rest := cut(clean(s.text), max(left, 0))
		left -= width(t)
		if m.color && s.style != "" && t != "" {
			b.WriteString("\x1b[" + s.style + "m" + t + "\x1b[0m")
		} else {
			b.WriteString(t)
		}
		if rest != "" {
			break
		}
	}
	return b.String()
}

// window shows height lines, moved as little as needed from the top to keep
// line at in view.
func window(lines []line, height, at int) []line {
	first := 0
	if at >= height {
		first = max(min(at-height/2, len(lines)-height), 0)
	}
	return lines[first:min(first+height, len(lines))]
}
