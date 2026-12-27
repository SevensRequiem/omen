// Package tui is the full-screen terminal front end shown by a bare `omen`.
// Like the CLI and the web UI its cast tab is generated from the oracle
// registry: the model knows nothing about any one oracle beyond natal's
// parameters, which are what a profile holds. The model is pure state and
// rendering; term_linux.go owns the terminal and runs the model's jobs.
package tui

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/SevensRequiem/omen/internal/history"
	"github.com/SevensRequiem/omen/internal/oracle"
	"github.com/SevensRequiem/omen/internal/places"
)

// Env is the outside world of the interface. Every function may block and is
// called off the UI loop, several at a time.
type Env struct {
	// Cast casts one oracle and returns its terminal text. The caller wires in
	// profiles and the journal, as the CLI does.
	Cast   func(o oracle.Oracle, v url.Values) (string, error)
	Places func(q string, limit int) []places.Place

	// The store functions are all nil when history is off.
	Profiles          func(context.Context) ([]history.Profile, error)
	CreateProfile     func(context.Context, history.Profile) error
	UpdateProfile     func(ctx context.Context, oldName string, p history.Profile) error
	CopyProfile       func(ctx context.Context, from, to string) error
	DeleteProfile     func(ctx context.Context, name string) (bool, error)
	SetDefaultProfile func(ctx context.Context, name string) error
	Readings          func(context.Context, history.Query) ([]history.Entry, error)
	DeleteReading     func(ctx context.Context, id int64) (bool, error)
	ClearReadings     func(context.Context) (int64, error)

	// The daemon functions are optional; what is nil is not offered.
	Status   func(context.Context) DaemonStatus
	Install  func(context.Context, io.Writer) error
	OpenPage func(context.Context) error
}

// DaemonStatus is what the status line says about the background service.
type DaemonStatus struct {
	Installed, Up, Current bool
	Version, Addr          string
}

type tabID int

const (
	tabCast tabID = iota
	tabProfiles
	tabJournal
)

// work runs off the UI loop and returns what to do with its result on it.
type work func(context.Context) func(*model)

type job struct {
	run work
	// keep marks work that writes, which quitting gives a moment to finish.
	keep bool
}

// slot holds one kind of read. Only one runs at a time, and a result that was
// asked for again meanwhile is dropped, so an old answer can't cover a new one.
type slot struct {
	busy bool
	next *job
}

type confirmation struct {
	question string
	yes      func()
}

type model struct {
	env   Env
	tab   tabID
	w, h  int
	color bool
	jobs  []job

	msg     string
	failed  bool
	confirm *confirmation
	// writing allows one change to the store at a time, so two can't land in
	// the other order.
	writing bool
	// report replaces the body until a key is pressed.
	report     string
	status     *DaemonStatus
	statusSlot slot
	installing bool
	// leaving means quit was asked for during an install.
	leaving bool

	casting castTab
	prof    profilesTab
	journal journalTab
	// places outlives any one profile form, so only one search ever runs.
	places slot
}

func newModel(env Env, color bool) *model {
	m := &model{env: env, w: 80, h: 24, color: color, casting: newCastTab()}
	m.loadProfiles()
	m.refreshStatus()
	return m
}

// take hands the queued jobs to the caller, which must run each of them.
func (m *model) take() []job {
	jobs := m.jobs
	m.jobs = nil
	return jobs
}

// safely turns a panic in a job into a message: one in a goroutine would end
// the process with the terminal still raw.
func safely(w work, done func(*model)) work {
	return func(ctx context.Context) (apply func(*model)) {
		defer func() {
			if r := recover(); r != nil {
				apply = func(m *model) {
					done(m)
					m.say(fmt.Sprintf("internal error: %v", r), true)
				}
			}
		}()
		then := w(ctx)
		return func(m *model) {
			done(m)
			then(m)
		}
	}
}

func (m *model) latest(s *slot, keep bool, w work) {
	if s.busy {
		s.next = &job{w, keep}
		return
	}
	s.busy = true
	run := safely(w, func(*model) {})
	m.jobs = append(m.jobs, job{keep: keep, run: func(ctx context.Context) func(*model) {
		apply := run(ctx)
		return func(m *model) {
			s.busy = false
			if n := s.next; n != nil {
				s.next = nil
				m.latest(s, n.keep, n.run)
				return
			}
			apply(m)
		}
	}})
}

// write changes the store. then runs on the UI loop with the outcome.
func (m *model) write(fn func(context.Context) error, then func(*model, error)) {
	if m.writing {
		m.say("still saving the last change", true)
		return
	}
	m.writing = true
	m.jobs = append(m.jobs, job{keep: true, run: safely(func(ctx context.Context) func(*model) {
		err := fn(ctx)
		return func(m *model) { then(m, err) }
	}, func(m *model) { m.writing = false })})
}

func (m *model) say(s string, failed bool) { m.msg, m.failed = s, failed }

func (m *model) ask(question string, yes func()) {
	m.confirm = &confirmation{question, yes}
}

func (m *model) history() bool { return m.env.Profiles != nil }

// typing reports whether a text field has the keys.
func (m *model) typing() bool {
	switch m.tab {
	case tabCast:
		return m.casting.focus >= 0
	case tabProfiles:
		if m.prof.form != nil {
			return m.prof.form.focus < fieldSave
		}
		return m.prof.copyFrom != ""
	default:
		return m.journal.typing
	}
}

func (m *model) switchTab(t tabID) {
	m.tab = t
	// The CLI and the page change the same file, so look again on arrival.
	switch t {
	case tabProfiles:
		m.loadProfiles()
	case tabJournal:
		m.loadJournal()
	}
}

func (m *model) quit() bool {
	if f := m.prof.form; f != nil && f.dirty() {
		m.ask("discard the unsaved profile and quit?", nil)
		return false
	}
	return m.leave()
}

// leave reports whether the interface may end now. An install cut short can
// leave the daemon stopped, so it is waited for.
func (m *model) leave() bool {
	if !m.installing {
		return true
	}
	m.leaving, m.confirm = true, nil
	m.say("finishing the install, then quitting…", false)
	return false
}

// press applies one key and reports whether to quit.
func (m *model) press(k key) bool {
	if m.leaving {
		return false
	}
	if k.code == keyCtrlC {
		return m.leave()
	}
	// Pasted text goes into the field that has the keys and nowhere else: it
	// answers no question and runs no command.
	if k.code == keyPaste {
		switch {
		case m.confirm != nil || m.report != "":
		case m.writing && m.tab == tabProfiles && m.prof.form != nil:
			m.say("saving…", false)
		case !m.typing():
			m.say("pasting needs a text field", false)
		default:
			m.msg = ""
			m.paste(k.s)
		}
		return false
	}
	if c := m.confirm; c != nil {
		m.confirm = nil
		if k.code != keyRune || k.r != 'y' && k.r != 'Y' {
			return false
		}
		// A question with nothing to do is the one about quitting.
		if c.yes == nil {
			return m.leave()
		}
		c.yes()
		return false
	}
	if m.report != "" {
		m.report = ""
		return false
	}
	m.msg = ""
	// The form's result closes it, so nothing may be typed into it meanwhile.
	if m.writing && m.tab == tabProfiles && m.prof.form != nil {
		m.say("saving…", false)
		return false
	}
	if k.code == keyRune && !m.typing() {
		switch k.r {
		case '1', '2', '3':
			m.switchTab(tabID(k.r - '1'))
			return false
		case 'w':
			if m.env.OpenPage != nil {
				m.openPage()
				return false
			}
		case 'i':
			if m.env.Install != nil {
				m.ask("install or upgrade the daemon?", m.install)
				return false
			}
		case 'q':
			// Inside the form or an open entry, esc is the way out.
			switch {
			case m.tab == tabProfiles && m.prof.form != nil:
			case m.tab == tabJournal && m.journal.open != nil:
				m.journal.open = nil
				return false
			default:
				return m.quit()
			}
		}
	}
	switch m.tab {
	case tabCast:
		m.pressCast(k)
	case tabProfiles:
		m.pressProfiles(k)
	default:
		m.pressJournal(k)
	}
	return false
}

// step is the direction an up or down key, or j and k, moves in a list.
func step(k key) int {
	switch {
	case k.code == keyUp, k.code == keyRune && k.r == 'k':
		return -1
	case k.code == keyDown, k.code == keyRune && k.r == 'j':
		return 1
	}
	return 0
}

// edit applies typing to a field value of at most limit bytes.
func edit(v string, k key, limit int) string {
	switch k.code {
	case keyBackspace:
		_, size := utf8.DecodeLastRuneInString(v)
		return v[:len(v)-size]
	case keyRune:
		if next := v + string(k.r); len(next) <= limit {
			return next
		}
	}
	return v
}

// paste adds pasted text to the field being typed in. Only a note holds lines.
func (m *model) paste(s string) {
	lines := strings.Trim(s, "\n")
	one := strings.ReplaceAll(lines, "\n", " ")
	add := func(v, s string, limit int) string {
		if n := max(limit-len(v), 0); len(s) > n {
			for n > 0 && !utf8.RuneStart(s[n]) {
				n--
			}
			m.say(fmt.Sprintf("pasted text cut to fit %d bytes", limit), true)
			s = s[:n]
		}
		return v + s
	}
	switch m.tab {
	case tabCast:
		c := &m.casting
		o := c.current()
		if p := o.Params[c.focus]; !p.Bool {
			v := one
			// A pasted list is one value per line, as the page reads it.
			if o.Variadic && p.Name == o.Positional {
				v = strings.ReplaceAll(lines, "\n", ", ")
			}
			c.setValue(p, add(c.value(p), v, maxValueBytes))
			c.follow = true
		}
	case tabProfiles:
		f := m.prof.form
		switch {
		case f == nil:
			m.prof.copyTo = add(m.prof.copyTo, one, 32)
		case f.focus != fieldHouses:
			if f.focus != fieldNote {
				s = one
			}
			m.setField(f, add(f.vals[f.focus], s, fields[f.focus].limit))
		}
	default:
		m.journal.search = add(m.journal.search, one, maxSearchBytes)
		m.refilter()
	}
}

// view renders the whole screen as h lines of at most w cells.
func (m *model) view() []string {
	bodyH := max(m.h-4, 1)
	head := line{{bold, " ✦ omen "}}
	for i, name := range []string{"cast", "profiles", "journal"} {
		style := dim
		if tabID(i) == m.tab {
			style = title
		}
		head = append(head, span{style, fmt.Sprintf("  %d %s", i+1, name)})
	}

	var body []line
	var help string
	switch {
	case m.report != "":
		for _, l := range wrap(m.report, m.w-2) {
			body = append(body, text("", " "+l))
		}
		// The end holds the outcome.
		body = body[max(len(body)-bodyH, 0):]
		help = "any key closes"
	case m.tab == tabCast:
		body, help = m.viewCast(bodyH)
	case !m.history():
		body = []line{text(dim, " history is off (--no-history), so there are no profiles or journal")}
		if m.w < 70 {
			body = []line{text(dim, " history is off (--no-history):"), text(dim, " no profiles or journal")}
		}
		help = "1 cast · q quit"
	case m.tab == tabProfiles:
		body, help = m.viewProfiles(bodyH)
	default:
		body, help = m.viewJournal(bodyH)
	}

	out := []string{m.render(head), ""}
	for i := range bodyH {
		var l line
		if i < len(body) {
			l = body[i]
		}
		out = append(out, m.render(l))
	}
	return append(out, m.render(m.statusLine()), m.render(text(dim, " "+help)))
}

func (m *model) statusLine() line {
	if m.confirm != nil {
		return text(hot, " "+m.confirm.question+" [y/n]")
	}
	var l line
	if d := m.daemonText(); d != "" {
		l = text(cyan, " "+d)
	}
	if m.msg != "" {
		style := ""
		if m.failed {
			style = hot
		}
		// The message goes first: on a narrow screen it matters more.
		l = append(line{{style, " " + m.msg + " "}}, l...)
	}
	return l
}
