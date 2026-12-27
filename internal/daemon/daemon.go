// Package daemon installs omen serve as a systemd user service and talks to it.
package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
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

// No proxy and no redirects: the token goes to the loopback address or nowhere.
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

// checkAddr keeps every request, and so the token, on this machine.
func checkAddr(addr string) (port string, err error) {
	host, port, err := net.SplitHostPort(addr)
	if err == nil {
		ip := net.ParseIP(host)
		n, perr := strconv.ParseUint(port, 10, 16)
		if (host == "localhost" || ip != nil && ip.IsLoopback()) && perr == nil && n > 0 {
			return port, nil
		}
	}
	return "", fmt.Errorf("address %q: want a loopback host and port, like %s", addr, DefaultAddr)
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
	mine, err := os.Stat("/proc/self/exe")
	return err == nil && os.SameFile(theirs, mine)
}

// Get reports on the service in under two seconds; what can't be learned is
// false or empty. Unstamped builds all call themselves "dev", so for those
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
		if _, err := checkAddr(addr); err == nil {
			s.Version = health(ctx, addr)
		}
	})
	if version == "dev" {
		wg.Go(func() { pid = mainPID(ctx) })
	}
	wg.Wait()
	s.Current = s.Version != "" && s.Version == version && (version != "dev" || runsThisBinary(pid))
	return s
}

// PageURL asks the daemon for a one-time code and returns the address that
// signs a browser in with it.
func PageURL(ctx context.Context, dbPath, addr string) (string, error) {
	port, err := checkAddr(addr)
	if err != nil {
		return "", err
	}
	db, err := realDB(dbPath)
	if err != nil {
		return "", err
	}
	const install = "run `omen daemon install`"
	raw, err := os.ReadFile(server.TokenPath(db)) // #nosec G304 -- the operator's own token path
	if errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("no token beside %s, so no daemon has run on it: %s", db, install)
	}
	if err != nil {
		return "", fmt.Errorf("read token: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+addr+"/v1/code", nil)
	if err != nil {
		return "", fmt.Errorf("sign in: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(raw)))
	res, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("no daemon answering at %s: %s (%w)", addr, install, err)
	}
	defer func() { _ = res.Body.Close() }()
	switch res.StatusCode {
	case http.StatusOK, http.StatusCreated:
	case http.StatusUnauthorized:
		return "", fmt.Errorf("the daemon at %s refused the token; it may be serving another database: %s", addr, install)
	case http.StatusNotFound, http.StatusMethodNotAllowed:
		return "", fmt.Errorf("the daemon at %s is an older build: %s", addr, install)
	default:
		return "", fmt.Errorf("sign in: the daemon answered %s", res.Status)
	}
	var body struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&body); err != nil || body.Code == "" {
		return "", errors.New("sign in: the daemon sent no code")
	}
	u := url.URL{Scheme: "http", Host: net.JoinHostPort("omen.localhost", port), Path: "/", Fragment: "code=" + body.Code}
	return u.String(), nil
}

// OpenPage opens the web page, signed in, in the desktop's browser.
func OpenPage(ctx context.Context, dbPath, addr string) error {
	page, err := PageURL(ctx, dbPath, addr)
	if err != nil {
		return err
	}
	if _, err := run(ctx, "xdg-open", page); err != nil {
		return fmt.Errorf("open the browser (`omen open --print` shows the address): %w", err)
	}
	return nil
}
