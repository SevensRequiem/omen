package tui

import (
	"context"
	"errors"
	"io"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/SevensRequiem/omen/internal/history"
	"github.com/SevensRequiem/omen/internal/oracle"
	"github.com/SevensRequiem/omen/internal/places"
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
		{"arrows", "\x1b[A\x1b[B\x1bOA\x1b[C\x1b[D", []key{{code: keyUp}, {code: keyDown}, {code: keyUp}, {code: keyRight}, {code: keyLeft}}},
		{"paging and back tab", "\x1b[5~\x1b[6~\x1b[Z", []key{{code: keyPgUp}, {code: keyPgDn}, {code: keyBackTab}}},
		{"lone escape", "\x1b", []key{{code: keyEsc}}},
		{"escape then text", "\x1bq", []key{{code: keyEsc}, {code: keyRune, r: 'q'}}},
		{"enter, tab, backspace, ctrl-c", "\r\n\t\x7f\x08\x03", []key{{code: keyEnter}, {code: keyEnter}, {code: keyTab}, {code: keyBackspace}, {code: keyBackspace}, {code: keyCtrlC}}},
		{"unknown sequences are dropped", "\x1b[1;5Ca\x1b[3~b", r("ab")},
		{"paste is one key of text", "\x1b[200~q\r\ny\rz\t\x07\x1b[201~", []key{{code: keyPaste, s: "q\ny\nz "}}},
		{"a broken sequence ends where it breaks", "\x1b[1\ra", append([]key{{code: keyEnter}}, r("a")...)},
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

func parseKeys(b []byte) []key {
	var d decoder
	return append(d.feed(b), d.flush()...)
}

// Where the reads happen to end must not change what was typed.
func TestDecoder_SplitAnywhere(t *testing.T) {
	const in = "aé☽\x1b[A\x1bOB\x1b[5~\x1b[200~é\r\nq\x1b[201\x1b[201~z\x1b"
	want := parseKeys([]byte(in))
	for i := range len(in) + 1 {
		for j := i; j <= len(in); j++ {
			var d decoder
			got := append(d.feed([]byte(in[:i])), d.feed([]byte(in[i:j]))...)
			got = append(append(got, d.feed([]byte(in[j:]))...), d.flush()...)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("split at %d and %d: %v, want %v", i, j, got, want)
			}
		}
	}
}

func TestDecoder_APasteWithoutAnEndCanBeLeft(t *testing.T) {
	var d decoder
	d.feed([]byte("\x1b[200~" + strings.Repeat("a", 2*maxPaste)))
	if len(d.paste) != maxPaste || d.waiting() {
		t.Fatalf("%d bytes held", len(d.paste))
	}
	if got := d.feed([]byte{3}); !reflect.DeepEqual(got, []key{{code: keyCtrlC}}) || d.pasting {
		t.Fatalf("%v", got)
	}
}

func TestModel_PasteIsOnlyText(t *testing.T) {
	s := fakeStore()
	m := testModel(s)
	paste := func(v string) bool { return m.feed("\x1b[200~" + v + "\x1b[201~") }
	m.feed("2")
	if paste("nq") || m.prof.form != nil {
		t.Fatal("a paste ran a command")
	}
	m.feed("d")
	if paste("y"); m.confirm == nil || len(s.writes) != 0 {
		t.Fatal("a paste answered a question")
	}
	m.feed("nn" + strings.Repeat("\t", fieldNote))
	paste("first\rborn at home\r")
	if f := m.prof.form; f.focus != fieldNote || f.vals[fieldNote] != "first\nborn at home\n" || len(s.writes) != 0 {
		t.Fatalf("note %q, focus %d", f.vals[fieldNote], f.focus)
	}
	m.feed("\x1b[Z\x1b[Z\x1b[Z\x1b[Z\x1b[Z\x1b[Z\x1b[Z\x1b[Z")
	paste(strings.Repeat("é", 40) + "\n")
	if got := m.prof.form.vals[fieldLabel]; got != strings.Repeat("é", 32) {
		t.Fatalf("label %q", got)
	}
}

func TestModel_ATypedOverPlaceWarns(t *testing.T) {
	p := history.Profile{Name: "a", Place: "Chicago, IL, US", Params: url.Values{"lat": {"41.85"}, "lon": {"-87.65"}}}
	m := testModel(fakeStore())
	m.prof.form, m.tab = newForm(p, "a"), tabProfiles
	m.prof.form.focus = fieldPlace
	const warning = "still those of Chicago"
	if strings.Contains(m.screen(), warning) {
		t.Fatal("warned before any change")
	}
	m.feed("x\t")
	if !strings.Contains(m.screen(), warning) {
		t.Fatalf("no warning:\n%s", m.screen())
	}
	m.feed("\x7f")
	if strings.Contains(m.screen(), warning) {
		t.Fatal("warned after the coordinates changed")
	}
}

func TestModel_EnterWaitsForTheSearch(t *testing.T) {
	m := testModel(fakeStore())
	m.feed("2n\t\t\t\t")
	for _, k := range parseKeys([]byte("paris\r")) {
		m.press(k)
	}
	if m.prof.form.focus != fieldPlace {
		t.Fatalf("focus %d", m.prof.form.focus)
	}
	settle(m)
	if !m.prof.form.open() {
		t.Fatal("no list to choose from")
	}
}

func TestModel_QuitWaitsForAnInstall(t *testing.T) {
	env := fakeStore().env()
	env.Install = func(context.Context, io.Writer) error { return nil }
	for _, quit := range []string{"q", "\x03"} {
		m := newModel(env, false)
		settle(m)
		for _, k := range parseKeys([]byte("iy" + quit)) {
			if m.press(k) {
				t.Fatalf("%q quit during the install", quit)
			}
		}
		if !m.leaving {
			t.Fatalf("%q was forgotten", quit)
		}
		settle(m)
		if m.installing || !m.leave() {
			t.Fatal("still waiting")
		}
	}
}

func FuzzParseKeys(f *testing.F) {
	for _, s := range []string{"\x1b[A", "\x1b[", "\x1bO", "\x1b[1;5C", "q\r", "\xff\x1b\x1b[", "\x1b[200~rm -rf\x1b[201~", "2n\t\tx\t\tpar\r\r", "3/ab\rdyD"} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		env := fakeStore().env()
		m := newModel(env, false)
		settle(m)
		for _, k := range parseKeys(b) {
			if k.code == keyRune && k.r < 0x20 {
				t.Fatalf("control rune %q typed", k.r)
			}
			m.press(k)
			settle(m)
			if lines := m.view(); len(lines) != max(m.h, 5) {
				t.Fatalf("%d lines on a %d line screen", len(lines), m.h)
			}
		}
	})
}

type call struct {
	oracle string
	v      url.Values
}

// store is a small in-memory stand-in for what Env reaches.
type store struct {
	calls    []call
	castErr  error
	profiles []history.Profile
	entries  []history.Entry
	writes   []string
}

func fakeStore() *store {
	return &store{profiles: []history.Profile{{Name: "me"}, {Name: "mum"}}}
}

func (s *store) env() Env {
	note := func(w string) error { s.writes = append(s.writes, w); return nil }
	return Env{
		Cast: func(o oracle.Oracle, v url.Values) (string, error) {
			s.calls = append(s.calls, call{o.Name, v})
			return "the reading", s.castErr
		},
		Places:        places.Search,
		Profiles:      func(context.Context) ([]history.Profile, error) { return s.profiles, nil },
		CreateProfile: func(_ context.Context, p history.Profile) error { return note("create " + p.Name) },
		UpdateProfile: func(_ context.Context, old string, p history.Profile) error {
			return note("update " + old + " " + p.Name)
		},
		CopyProfile:       func(_ context.Context, from, to string) error { return note("copy " + from + " " + to) },
		DeleteProfile:     func(_ context.Context, name string) (bool, error) { return true, note("delete " + name) },
		SetDefaultProfile: func(_ context.Context, name string) error { return note("default " + name) },
		Readings: func(_ context.Context, q history.Query) ([]history.Entry, error) {
			var out []history.Entry
			for _, e := range s.entries {
				if (q.Before == 0 || e.ID < q.Before) && strings.Contains(e.Text, q.Text) && len(out) < q.Limit {
					out = append(out, e)
				}
			}
			return out, nil
		},
		DeleteReading: func(context.Context, int64) (bool, error) { return true, note("rm") },
		ClearReadings: func(context.Context) (int64, error) { return 1, note("clear") },
	}
}

// settle runs every queued job in order, as the UI loop eventually would.
func settle(m *model) {
	for jobs := m.take(); len(jobs) > 0; jobs = m.take() {
		for _, j := range jobs {
			j.run(context.Background())(m)
		}
	}
}

func testModel(s *store) *model {
	m := newModel(s.env(), false)
	settle(m)
	return m
}

func (m *model) pick(t *testing.T, name string) {
	t.Helper()
	for i, o := range m.casting.oracles {
		if o.Name == name {
			m.casting.sel = i
			return
		}
	}
	t.Fatalf("no oracle %s", name)
}

func (m *model) feed(s string) bool {
	quit := false
	for _, k := range parseKeys([]byte(s)) {
		quit = m.press(k) || quit
		settle(m)
	}
	return quit
}

func (m *model) screen() string { return strings.Join(m.view(), "\n") }

func TestModel_CastsWithTypedParams(t *testing.T) {
	s := fakeStore()
	m := testModel(s)
	m.pick(t, "natal")
	m.feed("\t1990-05-17x\x7f\x1b[B\x1b[B41.88\x1b[Bé-87\twhole\tme\r")
	want := url.Values{"date": {"1990-05-17"}, "lat": {"41.88"}, "lon": {"é-87"}, "houses": {"whole"}, "profile": {"me"}}
	if len(s.calls) != 1 || s.calls[0].oracle != "natal" || !reflect.DeepEqual(s.calls[0].v, want) {
		t.Fatalf("calls = %v", s.calls)
	}
	if view := m.screen(); !strings.Contains(view, "the reading") || !strings.Contains(view, "saved: me, mum") {
		t.Errorf("view:\n%s", view)
	}
	// Values belong to their oracle and survive a trip to another one.
	m.feed("\x1b\x1b[A\x1b[B")
	if m.casting.value(m.casting.current().Params[0]) != "1990-05-17" || m.casting.text != "" {
		t.Errorf("after leaving and returning: %q, text %q", m.casting.value(m.casting.current().Params[0]), m.casting.text)
	}
}

func TestModel_ProfileFieldCycles(t *testing.T) {
	m := testModel(fakeStore())
	m.pick(t, "natal")
	m.feed("\x1b[Z")
	profile := m.casting.current().Params[m.casting.focus]
	for _, c := range []struct{ keys, want string }{
		{"\x1b[C", "me"}, {"\x1b[C", "mum"}, {"\x1b[C", ""}, {"\x1b[D", "mum"}, {"x\x1b[D", "mum"},
	} {
		m.feed(c.keys)
		if got := m.casting.value(profile); got != c.want {
			t.Errorf("after %q: %q, want %q", c.keys, got, c.want)
		}
	}
}

func TestModel_BoolAndVariadic(t *testing.T) {
	s := fakeStore()
	m := testModel(s)
	m.pick(t, "tarot")
	m.feed("\t\tx \r \r")
	m.pick(t, "pick")
	m.casting.focus = -1
	m.feed("\ttea, coffee ,,water\r")
	want := []call{
		{"tarot", url.Values{"upright": {"true"}}},
		{"tarot", url.Values{}},
		{"pick", url.Values{"choice": {"tea", "coffee", "water"}}},
	}
	if !reflect.DeepEqual(s.calls, want) {
		t.Errorf("calls = %v", s.calls)
	}
}

func TestModel_Navigation(t *testing.T) {
	s := fakeStore()
	m := testModel(s)
	c := &m.casting
	last := len(c.oracles) - 1
	m.feed("kk\x1b[A")
	if c.sel != 0 {
		t.Errorf("above the top: %d", c.sel)
	}
	m.feed(strings.Repeat("j", last+5))
	if c.sel != last {
		t.Errorf("below the bottom: %d", c.sel)
	}
	m.pick(t, "natal")
	n := len(c.current().Params)
	m.feed(strings.Repeat("\t", n))
	if c.focus != n-1 {
		t.Errorf("after %d tabs: field %d", n, c.focus)
	}
	if m.feed("\t") || c.focus != -1 {
		t.Errorf("tab past the last field should return to the list: focus %d", c.focus)
	}
	m.feed("\x1b[Z")
	if c.focus != n-1 {
		t.Errorf("back tab from the list: field %d", c.focus)
	}
	if m.feed("q2") || m.tab != tabCast || !strings.HasSuffix(c.value(c.current().Params[n-1]), "q2") {
		t.Error("q and digits in a field must type")
	}
	if !m.feed("\x03") {
		t.Error("ctrl-c in a field must quit")
	}
	m.feed("\x1b")
	if !m.feed("q") {
		t.Error("q on the list must quit")
	}
	m.pick(t, "flip")
	c.focus = -1
	m.feed("\t\x1b[Zx\x7f \r")
	if c.focus != -1 || len(s.calls) != 1 {
		t.Errorf("an oracle with no fields: focus %d, calls %v", c.focus, s.calls)
	}
}

func TestModel_ErrorAndLimits(t *testing.T) {
	s := fakeStore()
	s.castErr = errors.New("date must be between 1900 and 2100")
	m := testModel(s)
	m.pick(t, "natal")
	m.feed("\t" + strings.Repeat("a", maxValueBytes+10) + "\r")
	if got := s.calls[0].v.Get("date"); len(got) != maxValueBytes {
		t.Errorf("value is %d bytes", len(got))
	}
	if !m.casting.failed || !strings.Contains(m.screen(), "date must be between 1900 and 2100") {
		t.Errorf("the error is not shown:\n%s", m.screen())
	}
	m.feed(strings.Repeat("\x7f", maxValueBytes+10))
	if m.casting.value(m.casting.current().Params[0]) != "" {
		t.Error("backspace past the start")
	}
}

// hostile is stored text that would drive or misalign a terminal.
const hostile = "a\x1b[2J\x07\u202eb\u009b31m漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字\nc"

func TestModel_ViewFitsAnyScreen(t *testing.T) {
	s := fakeStore()
	s.profiles = []history.Profile{{Name: "me", Label: hostile, Place: hostile, Note: hostile}}
	s.entries = []history.Entry{{ID: 1, Oracle: hostile, Text: strings.Repeat(hostile+"\n", 100), Params: url.Values{"q": {hostile}}}}
	m := testModel(s)
	m.pick(t, "natal")
	m.casting.text = strings.Repeat(hostile+"\n", 100)
	for _, open := range []string{"1", "2", "2\r\t\t\t\t", "3", "3\r"} {
		m.tab, m.prof.form, m.journal.open = tabCast, nil, nil
		m.feed(open)
		for _, size := range [][2]int{{80, 24}, {60, 15}, {1, 1}, {20, 5}, {300, 100}, {0, 0}} {
			m.w, m.h = size[0], size[1]
			for _, scroll := range []int{0, 50, 1 << 30} {
				m.casting.scroll, m.journal.scroll = scroll, scroll
				lines := m.view()
				if len(lines) != max(m.h, 5) {
					t.Errorf("%q %v: %d lines", open, size, len(lines))
				}
				for _, l := range lines {
					if width(l) > m.w || l != clean(l) {
						t.Fatalf("%q %v: unsafe or too wide line %q", open, size, l)
					}
				}
			}
		}
		m.w, m.h = 80, 24
	}
}

// The form must show the focused stop on a short screen.
func TestModel_FormOnAShortScreen(t *testing.T) {
	m := testModel(fakeStore())
	m.w, m.h = 60, 15
	m.feed("2n")
	for i, want := range []string{"› name", "› label", "› date", "› time", "› place", "› lat", "› lon", "› tz", "› houses", "› note", "[ save ]", "[ cancel ]"} {
		if !strings.Contains(m.screen(), want) {
			t.Errorf("stop %d: no %q in\n%s", i, want, m.screen())
		}
		m.feed("\t")
	}
}

func TestModel_ProfileFormPicksAPlace(t *testing.T) {
	s := fakeStore()
	var saved history.Profile
	env := s.env()
	env.CreateProfile = func(_ context.Context, p history.Profile) error {
		saved = p
		return p.Validate()
	}
	m := newModel(env, false)
	settle(m)
	m.feed("2nzed\r\r1990-05-17\r14:30\rchicago, il\x1b[B\x1b[A\r")
	// Past houses and note to the save button.
	m.feed("\t\t\r")
	want := url.Values{"date": {"1990-05-17 14:30"}, "lat": {saved.Params.Get("lat")}, "lon": {saved.Params.Get("lon")}, "tz": {"America/Chicago"}}
	if m.prof.form != nil || saved.Name != "zed" || saved.Place != "Chicago, IL, US" || saved.Params.Get("lat") == "" || !reflect.DeepEqual(saved.Params, want) {
		t.Fatalf("form %v, saved %+v", m.prof.form, saved)
	}
}

func TestModel_FormKeepsWhatItDoesNotChange(t *testing.T) {
	for _, date := range []string{"1990-05-17", "1990-05-17 14:30", "1990-05-17 14:30:05", "1990-05-17T14:30:00-05:00"} {
		p := history.Profile{Name: "a", Note: "two\nlines", Params: url.Values{"date": {date}, "tz": {"UTC"}}}
		if got := newForm(p, "a").profile(); !reflect.DeepEqual(got, p) {
			t.Errorf("%s: %+v", date, got)
		}
	}
}

func TestModel_FormAsksBeforeDroppingChanges(t *testing.T) {
	m := testModel(fakeStore())
	m.feed("2n\x1b")
	if m.prof.form != nil {
		t.Fatal("esc on an untouched form must leave")
	}
	m.feed("nx\x1b")
	if m.confirm == nil {
		t.Fatal("no question")
	}
	m.feed("n")
	if m.prof.form == nil || m.prof.form.vals[fieldName] != "x" {
		t.Fatal("no kept the form")
	}
	// Leaving the tab keeps the form, and quitting from there asks too.
	m.feed(strings.Repeat("\t", fieldSave) + "1")
	if m.tab != tabCast || m.feed("q") || m.confirm == nil {
		t.Fatal("q dropped an unsaved profile")
	}
	if !m.feed("y") {
		t.Fatal("y did not quit")
	}
	m.feed("2\x1by")
	if m.prof.form != nil {
		t.Fatal("y kept the form")
	}
}

func TestModel_ProfileKeys(t *testing.T) {
	s := fakeStore()
	m := testModel(s)
	m.feed("2j*c2\rdndy")
	// The fake list never changes, so the copy isn't there to be selected and
	// the delete falls on the first profile.
	want := []string{"default mum", "copy mum mum-copy2", "delete me"}
	if !reflect.DeepEqual(s.writes, want) {
		t.Errorf("writes = %v", s.writes)
	}
}

func TestModel_Journal(t *testing.T) {
	s := fakeStore()
	for id := int64(120); id > 0; id-- {
		s.entries = append(s.entries, history.Entry{ID: id, Oracle: "flip", Text: "heads"})
	}
	s.entries[3].Text = "the tower"
	m := testModel(s)
	m.feed("3")
	j := &m.journal
	if len(j.entries) != pageSize {
		t.Fatalf("%d entries", len(j.entries))
	}
	m.feed(strings.Repeat("j", 130))
	if len(j.entries) != 120 || j.cursor != 119 || !j.end {
		t.Fatalf("%d entries, cursor %d", len(j.entries), j.cursor)
	}
	m.feed("/tower\r")
	if len(j.entries) != 1 || j.entries[0].ID != 117 {
		t.Fatalf("search found %v", j.entries)
	}
	m.feed("\r")
	if j.open == nil || !strings.Contains(m.screen(), "the tower") {
		t.Fatalf("not open:\n%s", m.screen())
	}
	if m.feed("q") || j.open != nil {
		t.Fatal("q in an entry goes back")
	}
	m.feed("dn")
	if len(s.writes) != 0 {
		t.Fatal("deleted without a yes")
	}
	m.feed("dy")
	m.feed("Dy")
	if !reflect.DeepEqual(s.writes, []string{"rm", "clear"}) {
		t.Errorf("writes = %v", s.writes)
	}
}

// Results that come back late, or out of order, must not cover newer state.
func TestModel_LateResults(t *testing.T) {
	s := fakeStore()
	s.entries = []history.Entry{{ID: 2, Text: "alpha"}, {ID: 1, Text: "beta"}}
	m := testModel(s)
	run := func() []func(*model) {
		var out []func(*model)
		for _, j := range m.take() {
			out = append(out, j.run(context.Background()))
		}
		return out
	}
	press := func(in string) {
		for _, k := range parseKeys([]byte(in)) {
			m.press(k)
		}
	}

	press("3")
	old := run()
	press("/bet")
	if jobs := m.take(); len(jobs) != 0 {
		t.Fatalf("%d listings queued behind a running one", len(jobs))
	}
	old[0](m)
	if len(m.journal.entries) != 0 {
		t.Fatal("a superseded listing was shown")
	}
	settle(m)
	if len(m.journal.entries) != 1 || m.journal.entries[0].ID != 1 {
		t.Fatalf("entries = %v", m.journal.entries)
	}

	press("\r1")
	m.pick(t, "flip")
	press("\r")
	late := run()
	press("j")
	for _, apply := range late {
		apply(m)
	}
	if m.casting.text != "" {
		t.Errorf("a reading landed under another oracle: %q", m.casting.text)
	}
}

func TestModel_OneWriteAtATime(t *testing.T) {
	s := fakeStore()
	m := testModel(s)
	for _, k := range parseKeys([]byte("2**")) {
		m.press(k)
	}
	settle(m)
	if len(s.writes) != 1 || m.writing {
		t.Errorf("writes = %v", s.writes)
	}
}

func TestModel_AStaleSaveAsks(t *testing.T) {
	for answer, want := range map[string][]string{"y": {"mine"}, "n": nil} {
		env := fakeStore().env()
		var saved []string
		env.UpdateProfile = func(_ context.Context, _ string, p history.Profile) error {
			if p.Rev != "" {
				return history.ErrProfileChanged
			}
			saved = append(saved, p.Label)
			return nil
		}
		m := newModel(env, false)
		settle(m)
		m.tab, m.prof.form = tabProfiles, newForm(history.Profile{Name: "me", Rev: "old"}, "me")
		m.prof.form.vals[fieldLabel] = "mine"
		m.save(m.prof.form)
		settle(m)
		if m.confirm == nil || len(saved) != 0 || !strings.Contains(m.screen(), "save over") {
			t.Fatalf("no question:\n%s", m.screen())
		}
		m.feed(answer)
		if !slices.Equal(saved, want) {
			t.Errorf("%s: saved %q", answer, saved)
		}
		if kept := m.prof.form != nil && m.prof.form.vals[fieldLabel] == "mine"; kept != (answer == "n") {
			t.Errorf("%s: form kept %v", answer, kept)
		}
	}
}

func TestModel_PastedLinesAreSeparateOptions(t *testing.T) {
	m := testModel(fakeStore())
	m.pick(t, "pick")
	m.feed("\t")
	m.press(key{code: keyPaste, s: "tea\ncoffee\nwater\n"})
	if got := m.casting.query()[m.casting.current().Positional]; !slices.Equal(got, []string{"tea", "coffee", "water"}) {
		t.Errorf("options %q", got)
	}
}

func TestModel_APanicBecomesAMessage(t *testing.T) {
	env := fakeStore().env()
	env.Cast = func(oracle.Oracle, url.Values) (string, error) { panic("boom") }
	m := newModel(env, false)
	settle(m)
	m.feed("\r")
	if m.casting.slot.busy || !strings.Contains(m.screen(), "boom") {
		t.Errorf("screen:\n%s", m.screen())
	}
}

func TestModel_HistoryOff(t *testing.T) {
	env := fakeStore().env()
	m := newModel(Env{Cast: env.Cast, Places: env.Places}, false)
	for _, tab := range []string{"2", "3"} {
		m.feed(tab)
		if !strings.Contains(m.screen(), "history is off") {
			t.Errorf("tab %s:\n%s", tab, m.screen())
		}
		m.feed("n\rdy/x")
	}
}

func TestModel_Daemon(t *testing.T) {
	m := testModel(fakeStore())
	if out := m.screen(); strings.Contains(out, "page ") || m.feed("wi") || m.confirm != nil {
		t.Errorf("daemon keys without a daemon:\n%s", out)
	}
	env := fakeStore().env()
	installed, opened := false, false
	env.Status = func(context.Context) DaemonStatus {
		return DaemonStatus{Installed: installed, Up: installed, Current: installed}
	}
	env.Install = func(_ context.Context, w io.Writer) error {
		installed = true
		_, err := io.WriteString(w, "linger is off\n")
		return err
	}
	env.OpenPage = func(context.Context) error { opened = true; return nil }
	m = newModel(env, false)
	settle(m)
	if !strings.Contains(m.screen(), "page down · w open · i install") {
		t.Errorf("screen:\n%s", m.screen())
	}
	m.feed("in")
	if installed {
		t.Fatal("installed without a yes")
	}
	m.feed("iy")
	if !installed || !strings.Contains(m.screen(), "linger is off") {
		t.Errorf("screen:\n%s", m.screen())
	}
	m.feed("xw")
	if !opened || !strings.Contains(m.screen(), "page up") {
		t.Errorf("screen:\n%s", m.screen())
	}
}
