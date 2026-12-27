package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const (
	statusEvery = 30 * time.Second
	// finishWait is how long quitting waits for a write already under way.
	finishWait = 2 * time.Second
)

// Supported reports whether Run can take over this terminal.
func Supported(in, out *os.File) bool {
	_, errIn := unix.IoctlGetTermios(int(in.Fd()), unix.TCGETS)
	_, errOut := unix.IoctlGetWinsize(int(out.Fd()), unix.TIOCGWINSZ)
	return errIn == nil && errOut == nil && os.Getenv("TERM") != "dumb"
}

// Run shows the interface until the user quits. It puts the terminal in raw
// mode on the alternate screen and restores it on every way out, including
// SIGINT, SIGTERM and SIGHUP.
func Run(in, out *os.File, env Env) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var writes sync.WaitGroup
	// Deferred before the terminal's restore, so it runs after it: the screen
	// is the user's again while a last write finishes.
	defer func() {
		finished := make(chan struct{})
		go func() {
			writes.Wait()
			close(finished)
		}()
		select {
		case <-finished:
		case <-time.After(finishWait):
		}
	}()

	fd := int(in.Fd())
	saved, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if err != nil {
		return fmt.Errorf("tui: %w", err)
	}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGWINCH, syscall.SIGINT, syscall.SIGQUIT, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(sig)
	raw := *saved
	raw.Iflag &^= unix.IGNBRK | unix.BRKINT | unix.PARMRK | unix.ISTRIP | unix.INLCR | unix.IGNCR | unix.ICRNL | unix.IXON
	raw.Lflag &^= unix.ECHO | unix.ECHONL | unix.ICANON | unix.ISIG | unix.IEXTEN
	raw.Cc[unix.VMIN], raw.Cc[unix.VTIME] = 1, 0
	if err := unix.IoctlSetTermios(fd, unix.TCSETS, &raw); err != nil {
		return fmt.Errorf("tui: %w", err)
	}
	// Autowrap is off so a line the width table gets wrong is cut at the edge
	// instead of breaking the layout.
	fmt.Fprint(out, "\x1b[?1049h\x1b[?25l\x1b[?7l")
	defer func() {
		fmt.Fprint(out, "\x1b[?7h\x1b[?25h\x1b[?1049l")
		_ = unix.IoctlSetTermios(fd, unix.TCSETS, saved)
	}()

	m := newModel(env, os.Getenv("NO_COLOR") == "")
	draw := func() {
		if ws, err := unix.IoctlGetWinsize(int(out.Fd()), unix.TIOCGWINSZ); err == nil && ws.Col > 0 && ws.Row > 0 {
			m.w, m.h = int(ws.Col), int(ws.Row)
		}
		// One write per frame, so nothing flickers. Each line is cleared before it
		// is drawn: after a full-width line the cursor is still on its last
		// cell, and clearing from there would erase it.
		fmt.Fprint(out, "\x1b[H\x1b[K"+strings.Join(m.view(), "\r\n\x1b[K"))
	}

	keys := make(chan []key)
	readErr := make(chan error, 1)
	results := make(chan func(*model))
	done := make(chan struct{})
	defer close(done)
	// The reader ends with the process: a blocked read on the terminal can't be
	// cancelled, and Run returning means omen is exiting.
	go func() {
		buf := make([]byte, 256)
		for {
			n, err := in.Read(buf)
			if err != nil {
				readErr <- err
				return
			}
			select {
			case keys <- parseKeys(buf[:n]):
			case <-done:
				return
			}
		}
	}()
	start := func() {
		for _, j := range m.take() {
			if j.keep {
				writes.Add(1)
			}
			go func() {
				apply := j.run(ctx)
				if j.keep {
					writes.Done()
				}
				select {
				case results <- apply:
				case <-done:
				}
			}()
		}
	}
	var tick <-chan time.Time
	if env.Status != nil {
		t := time.NewTicker(statusEvery)
		defer t.Stop()
		tick = t.C
	}

	for {
		start()
		draw()
		select {
		case ks := <-keys:
			for _, k := range ks {
				quit := m.press(k)
				// A write queued by a key still runs when a later key in the
				// same read quits.
				start()
				if quit {
					return nil
				}
			}
		case apply := <-results:
			apply(m)
		case <-tick:
			m.refreshStatus()
		case s := <-sig:
			if s != syscall.SIGWINCH {
				return nil
			}
		case err := <-readErr:
			if errors.Is(err, os.ErrClosed) {
				return nil
			}
			return fmt.Errorf("tui: %w", err)
		}
	}
}
