package tui

import (
	"bytes"
	"context"
)

func (m *model) refreshStatus() {
	status := m.env.Status
	if status == nil {
		return
	}
	m.latest(&m.statusSlot, false, func(ctx context.Context) func(*model) {
		s := status(ctx)
		return func(m *model) { m.status = &s }
	})
}

func (m *model) daemonText() string {
	s := m.status
	if s == nil {
		return ""
	}
	out, verb := "page down", "install"
	switch {
	case s.Up && s.Current:
		out, verb = "page up", "reinstall"
	case s.Up:
		// Which of the two is newer can't be told from the versions.
		out, verb = "another build running", "reinstall"
	case s.Installed:
		verb = "reinstall"
	}
	if m.typing() {
		return out
	}
	if m.env.OpenPage != nil {
		out += " · w open"
	}
	if m.env.Install != nil {
		out += " · i " + verb
	}
	return out
}

func (m *model) openPage() {
	open := m.env.OpenPage
	m.jobs = append(m.jobs, job{run: safely(func(ctx context.Context) func(*model) {
		err := open(ctx)
		return func(m *model) {
			if err != nil {
				m.say(err.Error(), true)
				return
			}
			m.say("opened the page", false)
		}
	}, func(*model) {})})
}

// maxReport bounds what an install may print.
const maxReport = 16 << 10

type tailWriter struct{ b bytes.Buffer }

func (w *tailWriter) Write(p []byte) (int, error) {
	w.b.Write(p)
	if n := w.b.Len() - maxReport; n > 0 {
		w.b.Next(n)
	}
	return len(p), nil
}

func (m *model) install() {
	if m.installing {
		m.say("already installing", true)
		return
	}
	m.installing = true
	m.say("installing the daemon…", false)
	install := m.env.Install
	m.jobs = append(m.jobs, job{run: safely(func(ctx context.Context) func(*model) {
		var out tailWriter
		err := install(ctx, &out)
		return func(m *model) {
			m.msg = ""
			m.report = out.b.String()
			if err != nil {
				m.report += "\ninstall failed: " + err.Error()
			} else {
				m.report += "\nthe daemon is installed"
			}
			m.refreshStatus()
		}
	}, func(m *model) { m.installing = false })})
}
