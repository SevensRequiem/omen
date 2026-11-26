package tui

import (
	"errors"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/SevensRequiem/omen/internal/oracle"
)

func TestParseKeys(t *testing.T) {
	r := func(s string) []key {
		var out []key
		for _, c := range s {
			out = append(out, key{code: keyRune, r: c})
		}
		return out
	}
	cases := []struct {
		name, in string
		want     []key
	}{
		{"text", "aé☽", r("aé☽")},
		{"arrows", "\x1b[A\x1b[B\x1bOA", []key{{code: keyUp}, {code: keyDown}, {code: keyUp}}},
		{"paging and back tab", "\x1b[5~\x1b[6~\x1b[Z", []key{{code: keyPgUp}, {code: keyPgDn}, {code: keyBackTab}}},
		{"lone escape", "\x1b", []key{{code: keyEsc}}},
		{"escape then text", "\x1bq", []key{{code: keyEsc}, {code: keyRune, r: 'q'}}},
		{"enter, tab, backspace, ctrl-c", "\r\n\t\x7f\x08\x03", []key{{code: keyEnter}, {code: keyEnter}, {code: keyTab}, {code: keyBackspace}, {code: keyBackspace}, {code: keyCtrlC}}},
		{"unknown sequences are dropped", "\x1b[1;5Ca\x1b[200~b\x1b[201~", r("ab")},
		{"control bytes are dropped", "a\x00\x07\x1ab", r("ab")},
		{"cut-off sequence", "a\x1b[1;", r("a")},
		{"invalid utf-8", "a\xff\xfeb", r("ab")},
		{"empty", "", nil},
	}
	for _, c := range cases {
		if got := parseKeys([]byte(c.in)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func FuzzParseKeys(f *testing.F) {
	for _, s := range []string{"\x1b[A", "\x1b[", "\x1bO", "\x1b[1;5C", "q\r", "\xff\x1b\x1b[", "\x1b[200~rm -rf\x1b[201~"} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		m := newModel(func(oracle.Oracle, url.Values) (string, error) { return "ok", nil }, nil, false)
		for _, k := range parseKeys(b) {
			if k.code == keyRune && k.r < 0x20 {
				t.Fatalf("control rune %q typed", k.r)
			}
			m.press(k)
			if lines := m.view(); len(lines) != m.h {
				t.Fatalf("%d lines on a %d line screen", len(lines), m.h)
			}
		}
	})
}

type call struct {
	oracle string
	v      url.Values
}

func testModel(calls *[]call, err error) *model {
	return newModel(func(o oracle.Oracle, v url.Values) (string, error) {
		*calls = append(*calls, call{o.Name, v})
		return "the reading\nsecond line", err
	}, []string{"me", "mum"}, false)
}

func (m *model) pick(t *testing.T, name string) {
	t.Helper()
	for i, o := range m.oracles {
		if o.Name == name {
			m.sel = i
			return
		}
	}
	t.Fatalf("no oracle %s", name)
}

func (m *model) feed(s string) bool {
	quit := false
	for _, k := range parseKeys([]byte(s)) {
		quit = quit || m.press(k)
	}
	return quit
}

func TestModel_CastsWithTypedParams(t *testing.T) {
	var calls []call
	m := testModel(&calls, nil)
	m.pick(t, "natal")
	m.feed("\t1990-05-17x\x7f\x1b[B\x1b[B41.88\x1b[Bé-87\twhole\tme\r")
	want := url.Values{"date": {"1990-05-17"}, "lat": {"41.88"}, "lon": {"é-87"}, "houses": {"whole"}, "profile": {"me"}}
	if len(calls) != 1 || calls[0].oracle != "natal" || !reflect.DeepEqual(calls[0].v, want) {
		t.Fatalf("calls = %v", calls)
	}
	if view := strings.Join(m.view(), "\n"); !strings.Contains(view, "the reading") || !strings.Contains(view, "saved: me, mum") {
		t.Errorf("view:\n%s", view)
	}
	// Values belong to their oracle and survive a trip to another one.
	m.feed("\x1b\x1b[A\x1b[B")
	if m.value(m.current().Params[0]) != "1990-05-17" || m.text != "" {
		t.Errorf("after leaving and returning: %q, text %q", m.value(m.current().Params[0]), m.text)
	}
}

func TestModel_BoolAndVariadic(t *testing.T) {
	var calls []call
	m := testModel(&calls, nil)
	m.pick(t, "tarot")
	m.feed("\t\tx \r \r")
	m.pick(t, "pick")
	m.focus = -1
	m.feed("\ttea, coffee ,,water\r")
	want := []call{
		{"tarot", url.Values{"upright": {"true"}}},
		{"tarot", url.Values{}},
		{"pick", url.Values{"choice": {"tea", "coffee", "water"}}},
	}
	if !reflect.DeepEqual(calls, want) {
		t.Errorf("calls = %v", calls)
	}
}

func TestModel_Navigation(t *testing.T) {
	var calls []call
	m := testModel(&calls, nil)
	last := len(m.oracles) - 1
	m.feed("kk\x1b[A")
	if m.sel != 0 {
		t.Errorf("above the top: %d", m.sel)
	}
	m.feed(strings.Repeat("j", last+5))
	if m.sel != last {
		t.Errorf("below the bottom: %d", m.sel)
	}
	m.pick(t, "natal")
	n := len(m.current().Params)
	m.feed(strings.Repeat("\t", n))
	if m.focus != n-1 {
		t.Errorf("after %d tabs: field %d", n, m.focus)
	}
	if m.feed("\t") || m.focus != -1 {
		t.Errorf("tab past the last field should return to the list: focus %d", m.focus)
	}
	m.feed("\x1b[Z")
	if m.focus != n-1 {
		t.Errorf("back tab from the list: field %d", m.focus)
	}
	if m.feed("q") || !strings.HasSuffix(m.value(m.current().Params[n-1]), "q") {
		t.Error("q in a field must type, not quit")
	}
	if !m.feed("\x03") {
		t.Error("ctrl-c in a field must quit")
	}
	m.feed("\x1b")
	if !m.feed("q") {
		t.Error("q on the list must quit")
	}
	m.pick(t, "flip")
	m.focus = -1
	m.feed("\t\x1b[Zx\x7f \r")
	if m.focus != -1 || len(calls) != 1 {
		t.Errorf("an oracle with no fields: focus %d, calls %v", m.focus, calls)
	}
}

func TestModel_ErrorAndLimits(t *testing.T) {
	var calls []call
	m := testModel(&calls, errors.New("date must be between 1900 and 2100"))
	m.pick(t, "natal")
	m.feed("\t" + strings.Repeat("a", maxValueBytes+10) + "\r")
	if got := calls[0].v.Get("date"); len(got) != maxValueBytes {
		t.Errorf("value is %d bytes", len(got))
	}
	if !m.failed || !strings.Contains(strings.Join(m.view(), "\n"), "date must be between 1900 and 2100") {
		t.Error("the error is not shown")
	}
	m.feed(strings.Repeat("\x7f", maxValueBytes+10))
	if m.value(m.current().Params[0]) != "" {
		t.Error("backspace past the start")
	}
}

func TestModel_ViewFitsAnyScreen(t *testing.T) {
	var calls []call
	m := testModel(&calls, nil)
	m.pick(t, "natal")
	m.text = strings.Repeat("a long line of reading text \n", 200)
	for _, size := range [][2]int{{80, 24}, {1, 1}, {20, 5}, {300, 100}, {0, 0}} {
		m.w, m.h = size[0], size[1]
		for _, scroll := range []int{0, 50, 1 << 30} {
			m.scroll = scroll
			if lines := m.view(); len(lines) != max(m.h, 5) {
				t.Errorf("%v scroll %d: %d lines", size, scroll, len(lines))
			}
		}
	}
	m.w, m.h, m.scroll = 80, 24, 0
	m.feed("\x1b[6~\x1b[6~\x1b[5~\x1b[5~\x1b[5~")
	if m.scroll != 0 {
		t.Errorf("scroll = %d", m.scroll)
	}
}
