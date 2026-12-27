package daemon

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"time"

	"github.com/SevensRequiem/omen/internal/server"
)

type Options struct {
	DB, Addr, Version string
	Force             bool
}

// healthWait is how long a started service gets to answer; tests shorten it.
var healthWait = 10 * time.Second

// Install writes the unit for this binary, (re)starts the service and returns
// only once the new process answers with this version. Running it again is how
// the daemon is upgraded.
func Install(ctx context.Context, o Options, w io.Writer) error {
	addr, port, err := checkAddr(o.Addr)
	if err != nil {
		return err
	}
	bin, err := binaryPath()
	if err != nil {
		return err
	}
	if err := checkReplaced(bin); err != nil {
		return err
	}
	db, err := prepareDB(o.DB)
	if err != nil {
		return err
	}
	unit, err := renderUnit(bin, db, addr)
	if err != nil {
		return err
	}
	path, err := unitPath()
	if err != nil {
		return err
	}
	if err := checkOwner(path, o.Force); err != nil {
		return err
	}
	if err := writeUnit(path, unit); err != nil {
		return err
	}
	_, _ = fmt.Fprintln(w, "wrote", path)
	for _, verb := range []string{"daemon-reload", "enable"} {
		args := []string{"--user", verb}
		if verb == "enable" {
			args = append(args, unitName)
		}
		if _, err := run(ctx, "systemctl", args...); err != nil {
			return err
		}
	}

	// Stop, look, start rather than restart: with the service down, anything
	// still listening is a stranger whose answer would pass for ours. From the
	// stop to the start the caller can no longer cancel, or a daemon that was
	// up would stay down.
	before := mainPID(ctx)
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := runAnyway(ctx, "systemctl", "--user", "stop", unitName); err != nil {
		_ = runAnyway(ctx, "systemctl", "--user", "start", unitName) // it may have stopped all the same
		return err
	}
	for _, host := range []string{"127.0.0.1", "::1"} {
		at := net.JoinHostPort(host, port)
		if conn, err := (&net.Dialer{Timeout: time.Second}).DialContext(context.WithoutCancel(ctx), "tcp", at); err == nil {
			_ = conn.Close()
			return fmt.Errorf("something else is listening on %s (an `omen serve` in a terminal?), so the daemon is stopped; end that and run this again", at)
		}
	}
	// Clears a start limit left by an earlier crash loop; fails when there is none.
	_ = runAnyway(ctx, "systemctl", "--user", "reset-failed", unitName)
	if err := runAnyway(ctx, "systemctl", "--user", "start", unitName); err != nil {
		showJournal(ctx, w)
		return err
	}
	if err := runAnyway(ctx, "loginctl", "enable-linger"); err != nil {
		_, _ = fmt.Fprintln(w, "warning: the daemon will stop at logout and not start at boot, because lingering could not be enabled:", err)
	}
	if err := waitUp(ctx, addr, o.Version, before, w); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(w, "omen %s is running on %s\n", o.Version, addr)
	return nil
}

// runAnyway runs a program to its end even when ctx is cancelled. The limit is
// above the 90 s systemd gives a service to stop.
func runAnyway(ctx context.Context, name string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
	defer cancel()
	_, err := run(ctx, name, args...)
	return err
}

// waitUp polls until a process other than before answers, with version want
// when that is given. The PID is read on both sides of the request so a service
// that is crash looping does not pass.
func waitUp(ctx context.Context, addr, want string, before int, w io.Writer) error {
	wait, cancel := context.WithTimeout(ctx, healthWait)
	defer cancel()
	got := ""
	for {
		pid := mainPID(wait)
		v := health(wait, addr)
		if v != "" {
			got = v
		}
		if pid != 0 && pid != before && v != "" && (want == "" || v == want) && mainPID(wait) == pid {
			return nil
		}
		select {
		case <-wait.Done():
			if err := ctx.Err(); err != nil {
				return err
			}
			showJournal(ctx, w)
			if got != "" && want != "" && got != want {
				return fmt.Errorf("the daemon at %s is version %s, not %s", addr, got, want)
			}
			return fmt.Errorf("the daemon did not come up on %s within %s", addr, healthWait)
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func showJournal(ctx context.Context, w io.Writer) {
	out, err := run(ctx, "journalctl", "--user", "--unit="+unitName, "--lines=20", "--no-pager")
	if err != nil {
		_, _ = fmt.Fprintln(w, "the journal could not be read:", err)
		return
	}
	_, _ = fmt.Fprintf(w, "last journal lines:\n%s", out)
}

// Restart restarts the installed service and waits for the new process.
func Restart(ctx context.Context, addr string, w io.Writer) error {
	addr, _, err := checkAddr(addr)
	if err != nil {
		return err
	}
	path, err := unitPath()
	if err != nil {
		return err
	}
	if _, err := os.Stat(path); err != nil {
		return errors.New("the daemon is not installed: run `omen daemon install`")
	}
	before := mainPID(ctx)
	if _, err := run(ctx, "systemctl", "--user", "restart", unitName); err != nil {
		showJournal(ctx, w)
		return err
	}
	if err := waitUp(ctx, addr, "", before, w); err != nil {
		return err
	}
	_, _ = fmt.Fprintln(w, "restarted")
	return nil
}

// Uninstall removes the service and leaves the data and lingering alone.
func Uninstall(ctx context.Context, dbPath string, force bool, w io.Writer) error {
	path, err := unitPath()
	if err != nil {
		return err
	}
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		_, _ = fmt.Fprintln(w, "the daemon is not installed")
		return nil
	}
	if err := checkOwner(path, force); err != nil {
		return err
	}
	if _, err := run(ctx, "systemctl", "--user", "disable", "--now", unitName); err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("remove unit: %w", err)
	}
	if _, err := run(ctx, "systemctl", "--user", "daemon-reload"); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(w, "removed %s\nkept the database %s and the token %s\nlingering is left as it was; `loginctl disable-linger` turns it off\n",
		path, filepath.Clean(dbPath), server.TokenPath(dbPath))
	return nil
}
