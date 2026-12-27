package tui

import "unicode/utf8"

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
