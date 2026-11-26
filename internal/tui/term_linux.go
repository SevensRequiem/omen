package tui

import (
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

// Supported reports whether Run can take over this terminal.
func Supported(in, out *os.File) bool {
	_, errIn := unix.IoctlGetTermios(int(in.Fd()), unix.TCGETS)
	_, errOut := unix.IoctlGetWinsize(int(out.Fd()), unix.TIOCGWINSZ)
	return errIn == nil && errOut == nil && os.Getenv("TERM") != "dumb"
}

// Run shows the interface until the user quits. It puts the terminal in raw
// mode on the alternate screen and restores it on every way out, including
// SIGTERM and SIGHUP.
func Run(in, out *os.File, cast Caster, profiles []string) error {
	fd := int(in.Fd())
	saved, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if err != nil {
		return fmt.Errorf("tui: %w", err)
	}
	raw := *saved
	raw.Iflag &^= unix.IGNBRK | unix.BRKINT | unix.PARMRK | unix.ISTRIP | unix.INLCR | unix.IGNCR | unix.ICRNL | unix.IXON
	raw.Lflag &^= unix.ECHO | unix.ECHONL | unix.ICANON | unix.ISIG | unix.IEXTEN
	raw.Cc[unix.VMIN], raw.Cc[unix.VTIME] = 1, 0
	if err := unix.IoctlSetTermios(fd, unix.TCSETS, &raw); err != nil {
		return fmt.Errorf("tui: %w", err)
	}
	// Autowrap is off so an overlong line is cut at the edge instead of breaking the layout.
	fmt.Fprint(out, "\x1b[?1049h\x1b[?25l\x1b[?7l")
	defer func() {
		fmt.Fprint(out, "\x1b[?7h\x1b[?25h\x1b[?1049l")
		_ = unix.IoctlSetTermios(fd, unix.TCSETS, saved)
	}()

	m := newModel(cast, profiles, os.Getenv("NO_COLOR") == "")
	draw := func() {
		if ws, err := unix.IoctlGetWinsize(int(out.Fd()), unix.TIOCGWINSZ); err == nil && ws.Col > 0 && ws.Row > 0 {
			m.w, m.h = int(ws.Col), int(ws.Row)
		}
		// One write per frame, each line cleared to its end, so nothing flickers.
		fmt.Fprint(out, "\x1b[H"+strings.Join(m.view(), "\x1b[K\r\n")+"\x1b[K\x1b[J")
	}

	keys := make(chan []key)
	readErr := make(chan error, 1)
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
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGWINCH, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(sig)

	for {
		draw()
		select {
		case ks := <-keys:
			for _, k := range ks {
				if m.press(k) {
					return nil
				}
			}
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
