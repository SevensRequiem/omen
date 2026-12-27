package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/SevensRequiem/omen/internal/history"
)

const (
	pageSize = 50
	// maxSearchBytes matches what a stored value can hold.
	maxSearchBytes = maxValueBytes
)

type journalTab struct {
	entries []history.Entry
	cursor  int
	search  string
	typing  bool
	oracle  string
	open    *history.Entry
	scroll  int
	err     string
	// end means there is nothing older than the last entry.
	end, loaded bool
	// epoch counts fresh listings, so a page asked for before one is dropped.
	epoch       int
	fresh, more slot
}

func (m *model) loadJournal() {
	list := m.env.Readings
	if list == nil {
		return
	}
	j := &m.journal
	j.epoch++
	q := history.Query{Oracle: j.oracle, Text: j.search, Limit: pageSize}
	m.latest(&j.fresh, false, func(ctx context.Context) func(*model) {
		entries, err := list(ctx, q)
		return func(m *model) {
			j := &m.journal
			j.loaded = true
			if err != nil {
				j.entries, j.err = nil, err.Error()
				return
			}
			j.entries, j.err, j.end = entries, "", len(entries) < pageSize
			j.cursor = max(min(j.cursor, len(entries)-1), 0)
		}
	})
}

// loadOlder reads the next page once the cursor is at the last entry.
func (m *model) loadOlder() {
	j := &m.journal
	if j.end || j.fresh.busy || j.more.busy || len(j.entries) == 0 || j.cursor < len(j.entries)-1 {
		return
	}
	list, epoch := m.env.Readings, j.epoch
	q := history.Query{Oracle: j.oracle, Text: j.search, Limit: pageSize, Before: j.entries[len(j.entries)-1].ID}
	m.latest(&j.more, false, func(ctx context.Context) func(*model) {
		entries, err := list(ctx, q)
		return func(m *model) {
			j := &m.journal
			switch {
			case j.epoch != epoch:
			case err != nil:
				m.say(err.Error(), true)
			default:
				j.entries, j.end = append(j.entries, entries...), len(entries) < pageSize
			}
		}
	})
}

// refilter lists from the top under a changed search or filter.
func (m *model) refilter() {
	m.journal.cursor = 0
	m.loadJournal()
}

func (m *model) deleteEntry(id int64) {
	del := m.env.DeleteReading
	m.write(func(ctx context.Context) error {
		_, err := del(ctx, id)
		return err
	}, func(m *model, err error) {
		if err != nil {
			m.say(err.Error(), true)
			return
		}
		m.say(fmt.Sprintf("deleted entry %d", id), false)
		j := &m.journal
		j.entries = slices.DeleteFunc(j.entries, func(e history.Entry) bool { return e.ID == id })
		j.cursor = max(min(j.cursor, len(j.entries)-1), 0)
		if j.open != nil && j.open.ID == id {
			j.open = nil
		}
		// A listing still on its way may hold the entry just removed.
		if j.fresh.busy || len(j.entries) == 0 {
			m.loadJournal()
		}
	})
}

func (m *model) clearJournal() {
	clearAll := m.env.ClearReadings
	var n int64
	m.write(func(ctx context.Context) (err error) {
		n, err = clearAll(ctx)
		return err
	}, func(m *model, err error) {
		if err != nil {
			m.say(err.Error(), true)
			return
		}
		m.say(fmt.Sprintf("deleted %d entries", n), false)
		m.journal.open = nil
		m.loadJournal()
	})
}

func (m *model) pressJournal(k key) {
	j := &m.journal
	if !m.history() {
		return
	}
	if j.typing {
		switch k.code {
		case keyEnter:
			j.typing = false
		case keyEsc:
			j.typing = false
			if j.search != "" {
				j.search = ""
				m.refilter()
			}
		default:
			if next := edit(j.search, k, maxSearchBytes); next != j.search {
				j.search = next
				m.refilter()
			}
		}
		return
	}
	if e := j.open; e != nil {
		switch {
		case k.code == keyEsc || k.code == keyEnter:
			j.open = nil
		case k.code == keyPgUp:
			j.scroll = max(j.scroll-m.h/2, 0)
		case k.code == keyPgDn:
			j.scroll += m.h / 2
		case k.code == keyRune && k.r == 'd':
			id := e.ID
			m.ask(fmt.Sprintf("delete entry %d?", id), func() { m.deleteEntry(id) })
		default:
			j.scroll = max(j.scroll+step(k), 0)
		}
		return
	}
	if by := step(k); by != 0 {
		j.cursor = max(min(j.cursor+by, len(j.entries)-1), 0)
		m.loadOlder()
		return
	}
	switch {
	case k.code == keyPgUp:
		j.cursor = max(j.cursor-max(m.h-6, 1), 0)
	case k.code == keyPgDn:
		j.cursor = max(min(j.cursor+max(m.h-6, 1), len(j.entries)-1), 0)
		m.loadOlder()
	case k.code == keyEnter && len(j.entries) > 0:
		e := j.entries[j.cursor]
		j.open, j.scroll = &e, 0
	case k.code == keyEsc && j.search != "":
		j.search = ""
		m.refilter()
	case k.code != keyRune:
	case k.r == '/':
		j.typing = true
	case k.r == 'f':
		// Only castings are journalled, so only those are worth filtering by.
		names := []string{""}
		for _, o := range m.casting.oracles {
			if o.Record {
				names = append(names, o.Name)
			}
		}
		j.oracle = names[(slices.Index(names, j.oracle)+1)%len(names)]
		m.refilter()
	case k.r == 'd' && len(j.entries) > 0:
		id := j.entries[j.cursor].ID
		m.ask(fmt.Sprintf("delete entry %d?", id), func() { m.deleteEntry(id) })
	case k.r == 'D':
		m.ask("delete the whole journal, not only what is listed?", m.clearJournal)
	}
}

// summary is the first line that is not a spread's position header.
func summary(s string) string {
	lines := strings.Split(s, "\n")
	for _, l := range lines {
		if !strings.HasPrefix(l, "──") {
			return l
		}
	}
	return lines[0]
}

func (m *model) viewJournal(height int) (body []line, help string) {
	j := &m.journal
	if e := j.open; e != nil {
		body = []line{text(title, fmt.Sprintf(" %d  %s  %s", e.ID, e.At.Local().Format(time.DateTime), e.Oracle))}
		for name, values := range e.Params {
			body = append(body, text(dim, " "+name+": "+strings.Join(values, " ")))
		}
		slices.SortFunc(body[1:], func(a, b line) int { return strings.Compare(a[0].text, b[0].text) })
		body = append(body, nil)
		for _, l := range wrap(e.Text, m.w-2) {
			body = append(body, text("", " "+l))
		}
		j.scroll = min(j.scroll, max(len(body)-height, 0))
		return body[j.scroll:], "↑↓ pgup/dn scroll · d delete · esc back"
	}

	filter := j.oracle
	if filter == "" {
		filter = "all"
	}
	head := line{{cyan, " filter: " + filter}, {dim, "   search: "}}
	if j.typing {
		head = append(head, span{"", tail(clean(j.search), max(m.w-32, 4))}, span{accent, "▏"})
	} else {
		head = append(head, span{"", j.search})
	}
	var rows []line
	for i, e := range j.entries {
		style, mark := "", "  "
		if i == j.cursor {
			style, mark = bold, "✦ "
		}
		date := e.At.Local().Format("01-02 15:04")
		rows = append(rows, line{{style, " " + mark}, {dim, date + "  "}, {cyan, pad(e.Oracle, 9) + " "}, {style, summary(e.Text)}})
	}
	switch {
	case j.err != "":
		rows = nil
		for _, l := range wrap(j.err, m.w-2) {
			rows = append(rows, text(hot, " "+l))
		}
	case !j.loaded:
		rows = []line{text(dim, " reading the journal…")}
	case len(rows) == 0:
		rows = []line{text(dim, " nothing here")}
	}
	help = "enter open · / find · f filter · d del · D clear · q quit"
	if j.typing {
		help = "type to search · enter keep · esc clear"
	}
	return append([]line{head}, window(rows, height-1, j.cursor)...), help
}
