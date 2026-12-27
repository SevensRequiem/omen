// Package daemon installs omen serve as a systemd user service and talks to it.
package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/SevensRequiem/omen/internal/server"
)

// DefaultAddr is where the service listens unless told otherwise.
const DefaultAddr = "127.0.0.1:7666"

type Status struct {
	Installed bool   `json:"installed"`
	Active    bool   `json:"active"`
	Linger    bool   `json:"linger"`
	Addr      string `json:"addr"`
	Version   string `json:"version"` // what is running, empty when the page doesn't answer
	Current   bool   `json:"current"`
}

// No proxy and no redirects: requests go to the loopback address or nowhere.
var client = &http.Client{
	Timeout:       5 * time.Second,
	Transport:     &http.Transport{Proxy: nil, DisableKeepAlives: true},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// run is the one way out to other programs; tests replace it.
var run = func(ctx context.Context, name string, args ...string) ([]byte, error) {
	if name == "xdg-open" {
		return nil, launch(ctx, name, args...)
	}
	cmd := exec.CommandContext(ctx, name, args...) // #nosec G204 -- fixed program names, separate arguments
	if name == "systemctl" {
		// Ctrl-c during an install must not cut a stop or start short. Not for
		// loginctl, which may ask for a password on the terminal.
		ownSession(cmd)
	}
	cmd.WaitDelay = 200 * time.Millisecond
	out, err := cmd.Output()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok && len(exit.Stderr) > 0 {
		err = fmt.Errorf("%s: %w: %s", name, err, strings.TrimSpace(string(exit.Stderr)))
	} else if err != nil {
		err = fmt.Errorf("%s: %w", name, err)
	}
	return out, err
}

// launch does not tie the program to ctx or to pipes: xdg-open may turn into
// the browser itself, which must neither block us nor die with us. Only a
// quick failure is reported.
func launch(ctx context.Context, name string, args ...string) error {
	cmd := exec.CommandContext(context.WithoutCancel(ctx), name, args...) // #nosec G204 -- fixed program names, separate arguments
	ownSession(cmd)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	case <-time.After(3 * time.Second):
	case <-ctx.Done():
	}
	return nil
}

// checkAddr keeps every request on this machine, and returns the address to dial.
func checkAddr(addr string) (canonical, port string, err error) {
	canonical, port, err = server.LoopbackAddr(addr)
	if err == nil && port == "0" {
		err = fmt.Errorf("address %q: a loopback address with a fixed port is needed, like %s", addr, DefaultAddr)
	}
	return canonical, port, err
}

// health returns the running version, empty when nothing answers as omen. A
// server too old to report one answers "unknown".
func health(ctx context.Context, addr string) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/healthz", nil)
	if err != nil {
		return ""
	}
	res, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer func() { _ = res.Body.Close() }()
	var h struct{ Status, Version string }
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&h) != nil || h.Status != "ok" {
		return ""
	}
	// Whatever holds the port chose these bytes, and they reach a terminal.
	if h.Version == "" || len(h.Version) > 64 || strings.ContainsFunc(h.Version, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return "unknown"
	}
	return h.Version
}

// mainPID is the service's process, 0 when it has none or systemd won't say.
func mainPID(ctx context.Context) int {
	out, err := run(ctx, "systemctl", "--user", "show", "--property=MainPID", "--value", unitName)
	if err != nil {
		return 0
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(out)))
	return pid
}

// runsThisBinary compares files, not names, so a rebuild at the same path counts
// as different.
func runsThisBinary(pid int) bool {
	if pid <= 0 {
		return false
	}
	theirs, err := os.Stat("/proc/" + strconv.Itoa(pid) + "/exe")
	if err != nil {
		return false
	}
	mine, err := os.Stat(selfExe)
	return err == nil && os.SameFile(theirs, mine)
}

// Get reports on the service in under two seconds; what can't be learned is
// false or empty. Unstamped builds all call themselves "dev", and builds with
// uncommitted changes share their commit's version plus "+dirty", so for those
// Current also needs the service's process to be running this very file.
func Get(ctx context.Context, addr, version string) Status {
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	s := Status{Addr: addr}
	if path, err := unitPath(); err == nil {
		_, err = os.Stat(path)
		s.Installed = err == nil
	}
	var pid int
	var wg sync.WaitGroup
	wg.Go(func() {
		out, _ := run(ctx, "systemctl", "--user", "is-active", unitName)
		s.Active = strings.TrimSpace(string(out)) == "active"
	})
	wg.Go(func() {
		out, _ := run(ctx, "loginctl", "show-user", strconv.Itoa(os.Getuid()), "--property=Linger", "--value")
		s.Linger = strings.TrimSpace(string(out)) == "yes"
	})
	wg.Go(func() {
		if at, _, err := checkAddr(addr); err == nil {
			s.Version = health(ctx, at)
		}
	})
	shared := version == "dev" || strings.HasSuffix(version, "dirty")
	if shared {
		wg.Go(func() { pid = mainPID(ctx) })
	}
	wg.Wait()
	s.Current = s.Version != "" && s.Version == version && (!shared || runsThisBinary(pid))
	return s
}
