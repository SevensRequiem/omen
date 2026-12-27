package tui

import (
	"bytes"
	"strings"
	"unicode"
	"unicode/utf8"
)

type keyCode int

const (
	keyRune keyCode = iota
	keyUp
	keyDown
	keyLeft
	keyRight
	keyEnter
	keyTab
	keyBackTab
	keyEsc
	keyBackspace
	keyPgUp
	keyPgDn
	keyCtrlC
	// keyPaste is a whole bracketed paste, which is only ever text.
	keyPaste
)

type key struct {
	code keyCode
	r    rune
	s    string
}

const (
	// maxPaste is well past the longest field, so what is cut here would have
	// been cut there too.
	maxPaste = 8 << 10
	// maxSequence drops an escape sequence that never ends.
	maxSequence = 32
)

var pasteStart, pasteEnd = []byte("\x1b[200~"), []byte("\x1b[201~")

// decoder turns raw terminal input into keys. A read can end anywhere, so an
// unfinished rune, escape sequence or paste is carried into the next one.
type decoder struct {
	pending []byte
	pasting bool
	paste   []byte
}

// waiting reports whether only time can tell what is held back: a lone ESC is
// the Esc key unless the rest of a sequence follows at once.
func (d *decoder) waiting() bool { return !d.pasting && len(d.pending) > 0 && d.pending[0] == 0x1b }

// flush gives up on the rest of a sequence.
func (d *decoder) flush() []key {
	if !d.waiting() {
		return nil
	}
	p := d.pending
	d.pending = nil
	switch len(p) {
	case 1:
		return []key{{code: keyEsc}}
	case 2:
		return []key{{code: keyEsc}, {code: keyRune, r: rune(p[1])}}
	}
	return nil
}

// feed returns the keys that b completes. Unknown escape sequences and control
// bytes are dropped rather than typed into a field.
func (d *decoder) feed(b []byte) []key {
	// A ctrl-c arriving by itself is typed, not pasted: it is the way out of a
	// paste whose end never comes.
	if d.pasting && len(b) == 1 && b[0] == 0x03 {
		*d = decoder{}
		return []key{{code: keyCtrlC}}
	}
	b = append(d.pending, b...)
	d.pending = nil
	var out []key
	for len(b) > 0 {
		if d.pasting {
			end := bytes.Index(b, pasteEnd)
			text, rest := b, []byte(nil)
			if end >= 0 {
				text, rest = b[:end], b[end+len(pasteEnd):]
			} else {
				// The end marker may itself be split.
				for n := min(len(pasteEnd)-1, len(b)); n > 0; n-- {
					if bytes.HasPrefix(pasteEnd, b[len(b)-n:]) {
						text, d.pending = b[:len(b)-n], bytes.Clone(b[len(b)-n:])
						break
					}
				}
			}
			d.paste = append(d.paste, text[:min(len(text), maxPaste-len(d.paste))]...)
			if end >= 0 {
				out = append(out, key{code: keyPaste, s: pasteText(d.paste)})
				d.pasting, d.paste = false, nil
			}
			b = rest
			continue
		}
		switch c := b[0]; {
		case c == 0x1b && len(b) == 1:
			d.pending = bytes.Clone(b)
			return out
		case c == 0x1b && (b[1] == '[' || b[1] == 'O'):
			end := 2
			for end < len(b) && b[end] >= 0x20 && b[end] < 0x40 {
				end++
			}
			if end == len(b) {
				if len(b) <= maxSequence {
					d.pending = bytes.Clone(b)
				}
				return out
			}
			// Anything else breaks the sequence off and is read for itself.
			if b[end] < 0x40 || b[end] > 0x7e {
				b = b[end:]
				continue
			}
			if bytes.Equal(b[:end+1], pasteStart) {
				d.pasting = true
			}
			codes := map[string]keyCode{"A": keyUp, "B": keyDown, "C": keyRight, "D": keyLeft, "Z": keyBackTab, "5~": keyPgUp, "6~": keyPgDn}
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
		case !utf8.FullRune(b):
			d.pending = bytes.Clone(b)
			return out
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

// pasteText keeps the text of a paste: line ends become newlines, tabs spaces,
// and other controls go.
func pasteText(b []byte) string {
	s := strings.ReplaceAll(strings.ToValidUTF8(string(b), ""), "\r\n", "\n")
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\r' || r == '\n':
			return '\n'
		case r == '\t':
			return ' '
		case unicode.IsControl(r):
			return -1
		}
		return r
	}, s)
}
