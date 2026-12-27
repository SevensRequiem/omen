package tui

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/SevensRequiem/omen/internal/oracle"
	"golang.org/x/sys/unix"
)

// openPTY returns both ends of a pseudo-terminal, or skips where there is none.
func openPTY(t *testing.T) (master, slave *os.File) {
	t.Helper()
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Skipf("no pty: %v", err)
	}
	t.Cleanup(func() { _ = master.Close() })
	fd := int(master.Fd())
	if err := unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
		t.Skipf("no pty: %v", err)
	}
	n, err := unix.IoctlGetInt(fd, unix.TIOCGPTN)
	if err != nil {
		t.Skipf("no pty: %v", err)
	}
	slave, err = os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Skipf("no pty: %v", err)
	}
	t.Cleanup(func() { _ = slave.Close() })
	if err := unix.IoctlSetWinsize(fd, unix.TIOCSWINSZ, &unix.Winsize{Row: 30, Col: 90}); err != nil {
		t.Fatal(err)
	}
	return master, slave
}

// The whole loop on a real terminal: raw mode on, keys in, frames out, and
// the terminal handed back as it was found.
func TestRun_OnAPTY(t *testing.T) {
	master, slave := openPTY(t)
	if !Supported(slave, slave) {
		t.Fatal("a pty is not supported")
	}
	before, err := unix.IoctlGetTermios(int(slave.Fd()), unix.TCGETS)
	if err != nil {
		t.Fatal(err)
	}
	screen := make(chan string)
	go func() {
		var all []byte
		buf := make([]byte, 4096)
		for {
			n, err := master.Read(buf)
			all = append(all, buf[:n]...)
			if err != nil || strings.Contains(string(all), "\x1b[?1049l") {
				screen <- string(all)
				return
			}
		}
	}()
	done := make(chan error, 1)
	go func() {
		done <- Run(slave, slave, Env{Cast: func(o oracle.Oracle, v url.Values) (string, error) {
			return "cast " + o.Name + " " + v.Encode(), nil
		}})
	}()
	first := oracle.All()[0].Name
	for _, keys := range []string{"\r", "q"} {
		// Separate writes arrive as separate reads, as typing does.
		time.Sleep(50 * time.Millisecond)
		if _, err := master.WriteString(keys); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("q did not quit")
	}
	out := <-screen
	for _, want := range []string{"\x1b[?1049h", "\x1b[?25l", "omen", "cast " + first, "\x1b[?25h", "\x1b[?1049l"} {
		if !strings.Contains(out, want) {
			t.Errorf("the screen never showed %q", want)
		}
	}
	after, err := unix.IoctlGetTermios(int(slave.Fd()), unix.TCGETS)
	if err != nil || *after != *before {
		t.Errorf("terminal settings were not restored: %v", err)
	}
}

// A signal during an install is held until it ends, and its report survives
// the alternate screen.
func TestRun_SignalWaitsForTheInstall(t *testing.T) {
	master, slave := openPTY(t)
	screen := make(chan string)
	go func() {
		var all []byte
		buf := make([]byte, 4096)
		for {
			n, err := master.Read(buf)
			all = append(all, buf[:n]...)
			if err != nil || strings.Contains(string(all), "the daemon is installed\r\n") {
				screen <- string(all)
				return
			}
		}
	}()
	started, release := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- Run(slave, slave, Env{Install: func(context.Context, io.Writer) error {
			close(started)
			<-release
			return nil
		}})
	}()
	time.Sleep(50 * time.Millisecond)
	if _, err := master.WriteString("iy"); err != nil {
		t.Fatal(err)
	}
	<-started
	if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		t.Fatalf("left during the install: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	close(release)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("did not leave after the install")
	}
	select {
	case out := <-screen:
		if !strings.Contains(out[strings.LastIndex(out, "\x1b[?1049l"):], "the daemon is installed") {
			t.Error("the report was not left on the screen")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no report")
	}
}

func TestSupported_NotATerminal(t *testing.T) {
	f, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if Supported(f, f) {
		t.Error("/dev/null passed for a terminal")
	}
}
