package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SevensRequiem/omen/internal/server"
)

// fake stands in for systemd and the service it would run: start brings up a
// server on addr, stop takes it down.
type fake struct {
	t    *testing.T
	addr string

	mu       sync.Mutex
	calls    []string
	pid      int
	next     int
	version  string // what a started service reports
	deaf     bool   // stop and start leave the process alone
	fail     string // a call containing this fails
	srv      *httptest.Server
	launched []string
}

func newFake(t *testing.T) *fake {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fake{t: t, addr: l.Addr().String(), next: 100, version: "1.2.0"}
	_ = l.Close()
	oldRun, oldExe, oldWait := run, executable, healthWait
	run, healthWait = f.run, 400*time.Millisecond
	executable = func() (string, error) { return "/usr/bin/true", nil }
	t.Cleanup(func() {
		run, executable, healthWait = oldRun, oldExe, oldWait
		f.stop()
	})
	return f
}

func (f *fake) serve(h http.Handler) {
	l, err := net.Listen("tcp", f.addr)
	if err != nil {
		f.t.Error(err)
		return
	}
	f.srv = &httptest.Server{Listener: l, Config: &http.Server{Handler: h, ReadHeaderTimeout: time.Second}}
	f.srv.Start()
}

func healthz(version string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok", "version": version})
	})
}

func (f *fake) stop() {
	if f.srv != nil {
		f.srv.Close()
		f.srv = nil
	}
}

func (f *fake) run(_ context.Context, name string, args ...string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	call := strings.Join(append([]string{name}, args...), " ")
	if !strings.Contains(call, "MainPID") {
		f.calls = append(f.calls, call)
	}
	if f.fail != "" && strings.Contains(call, f.fail) {
		return nil, errors.New("refused by test")
	}
	switch {
	case strings.Contains(call, "MainPID"):
		return []byte(strconv.Itoa(f.pid) + "\n"), nil
	case strings.Contains(call, " stop ") && !f.deaf:
		f.stop()
		f.pid = 0
	case (strings.Contains(call, " start ") || strings.Contains(call, " restart ")) && !f.deaf:
		f.stop()
		f.next++
		f.pid = f.next
		f.serve(healthz(f.version))
	case strings.Contains(call, "is-active"):
		if f.pid == 0 {
			return []byte("inactive\n"), errors.New("exit status 3")
		}
		return []byte("active\n"), nil
	case name == "loginctl" && args[0] == "show-user":
		return []byte("yes\n"), nil
	case name == "journalctl":
		return []byte("omen: bind: nope\n"), nil
	case name == "xdg-open":
		f.launched = args
	}
	return nil, nil
}

func options(f *fake) Options {
	home, _ := os.UserHomeDir()
	return Options{DB: filepath.Join(home, "data", "history.db"), Addr: f.addr, Version: "1.2.0"}
}

func TestInstall(t *testing.T) {
	f := newFake(t)
	o := options(f)
	var out bytes.Buffer
	for range 2 { // the second run is the upgrade path
		if err := Install(t.Context(), o, &out); err != nil {
			t.Fatal(err, out.String())
		}
	}
	path, _ := unitPath()
	unit, err := os.ReadFile(path)
	if err != nil || !ours(unit) {
		t.Fatal(err, string(unit))
	}
	for _, want := range []string{
		`ExecStart=:"/usr/bin/true" serve --addr "` + f.addr + `" --db "` + o.DB + `"`,
		`BindPaths="` + filepath.Dir(o.DB) + `"`,
		`BindReadOnlyPaths="/usr/bin/true"`,
		"ProtectHome=tmpfs",
	} {
		if !strings.Contains(string(unit), want+"\n") {
			t.Errorf("unit lacks %s:\n%s", want, unit)
		}
	}
	for p, mode := range map[string]os.FileMode{path: 0o644, filepath.Dir(o.DB): 0o700} {
		if fi, err := os.Stat(p); err != nil || fi.Mode().Perm() != mode {
			t.Error(p, err, fi.Mode())
		}
	}
	want := []string{
		"systemctl --user daemon-reload", "systemctl --user enable omen.service", "systemctl --user stop omen.service",
		"systemctl --user reset-failed omen.service", "systemctl --user start omen.service", "loginctl enable-linger",
	}
	if !slices.Equal(f.calls, append(want, want...)) {
		t.Errorf("calls: %q", f.calls)
	}
}

func TestInstallFailures(t *testing.T) {
	for name, tc := range map[string]struct {
		setup     func(f *fake, o *Options)
		err, said string
	}{
		"stranger on the port": {func(f *fake, _ *Options) {
			l, err := net.Listen("tcp", f.addr)
			if err != nil {
				f.t.Fatal(err)
			}
			f.t.Cleanup(func() { _ = l.Close() })
		}, "something else is listening", ""},
		"old process survives": {func(f *fake, o *Options) {
			f.deaf, f.pid, o.Version = true, 7, "dev"
		}, "did not come up", "last journal lines"},
		"wrong version":    {func(f *fake, _ *Options) { f.version = "1.1.0" }, "version 1.1.0, not 1.2.0", "bind: nope"},
		"start refused":    {func(f *fake, _ *Options) { f.fail = " start " }, "refused by test", "bind: nope"},
		"not loopback":     {func(_ *fake, o *Options) { o.Addr = "0.0.0.0:7666" }, "want a loopback", ""},
		"database in home": {func(_ *fake, o *Options) { o.DB = filepath.Join(os.Getenv("HOME"), "h.db") }, "directory of its own", ""},
		"temporary binary": {func(f *fake, _ *Options) {
			p := filepath.Join(f.t.TempDir(), "omen")
			_ = os.WriteFile(p, nil, 0o700)
			executable = func() (string, error) { return p, nil }
		}, "temporary build", ""},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.t = t
			o := options(f)
			tc.setup(f, &o)
			var out bytes.Buffer
			err := Install(t.Context(), o, &out)
			if err == nil || !strings.Contains(err.Error(), tc.err) || !strings.Contains(out.String(), tc.said) {
				t.Fatalf("err %v, output %q", err, out.String())
			}
		})
	}
}

func TestLingerFailureStillInstalls(t *testing.T) {
	f := newFake(t)
	f.fail = "enable-linger"
	var out bytes.Buffer
	if err := Install(t.Context(), options(f), &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "stop at logout") || !strings.Contains(out.String(), "refused by test") {
		t.Fatal(out.String())
	}
}

func TestForeignUnit(t *testing.T) {
	f := newFake(t)
	o := options(f)
	path, _ := unitPath()
	if err := writeUnit(path, "[Unit]\nDescription=mine\n"); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	for _, err := range []error{Install(t.Context(), o, &out), Uninstall(t.Context(), o.DB, false, &out)} {
		if err == nil || !strings.Contains(err.Error(), "--force") {
			t.Fatal(err)
		}
	}
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), "mine") || len(f.calls) != 0 {
		t.Fatal("foreign unit was touched", f.calls)
	}
	o.Force = true
	if err := Install(t.Context(), o, &out); err != nil {
		t.Fatal(err)
	}
	if err := Uninstall(t.Context(), o.DB, false, &out); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unit still there", err)
	}
	if !slices.Contains(f.calls, "systemctl --user disable --now omen.service") || strings.Contains(strings.Join(f.calls, "\n"), "disable-linger") {
		t.Fatal(f.calls)
	}
}

func TestRestart(t *testing.T) {
	f := newFake(t)
	var out bytes.Buffer
	if err := Restart(t.Context(), f.addr, &out); err == nil {
		t.Fatal("restarted a daemon that is not installed")
	}
	if err := Install(t.Context(), options(f), &out); err != nil {
		t.Fatal(err)
	}
	if err := Restart(t.Context(), f.addr, &out); err != nil {
		t.Fatal(err)
	}
	f.deaf = true
	if err := Restart(t.Context(), f.addr, &out); err == nil {
		t.Fatal("the old process passed for a new one")
	}
}

func TestGet(t *testing.T) {
	f := newFake(t)
	if s := Get(t.Context(), f.addr, "1.2.0"); s != (Status{Linger: true, Addr: f.addr}) {
		t.Fatalf("nothing there: %+v", s)
	}
	var out bytes.Buffer
	if err := Install(t.Context(), options(f), &out); err != nil {
		t.Fatal(err)
	}
	want := Status{Installed: true, Active: true, Linger: true, Addr: f.addr, Version: "1.2.0", Current: true}
	if s := Get(t.Context(), f.addr, "1.2.0"); s != want {
		t.Fatalf("got %+v", s)
	}
	if s := Get(t.Context(), f.addr, "1.3.0"); s.Current {
		t.Fatal("an older daemon counts as current")
	}
	f.stop()
	f.serve(healthz("dev"))
	// The test binary is "this binary"; pid 1 is not running it.
	f.pid = 1
	if s := Get(t.Context(), f.addr, "dev"); s.Current {
		t.Fatal("dev: another process counts as current")
	}
	f.pid = os.Getpid()
	if s := Get(t.Context(), f.addr, "dev"); !s.Current {
		t.Fatalf("dev: this very binary is not current: %+v", s)
	}
	f.stop()
	f.serve(healthz("\x1b[2J"))
	if s := Get(t.Context(), f.addr, "1.2.0"); s.Version != "unknown" {
		t.Fatalf("escape sequence passed through: %q", s.Version)
	}
}

func TestOpenPage(t *testing.T) {
	f := newFake(t)
	db := options(f).DB
	if _, err := PageURL(t.Context(), db, f.addr); err == nil || !strings.Contains(err.Error(), "omen daemon install") {
		t.Fatal("no token:", err)
	}
	token, err := server.EnsureToken(server.TokenPath(db))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := PageURL(t.Context(), db, f.addr); err == nil || !strings.Contains(err.Error(), "omen daemon install") {
		t.Fatal("no daemon:", err)
	}
	f.serve(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/code" || r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"code":"abc_123-x"}`))
	}))
	if err := OpenPage(t.Context(), db, f.addr); err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(f.addr)
	if want := "http://omen.localhost:" + port + "/#code=abc_123-x"; !slices.Equal(f.launched, []string{want}) {
		t.Fatal(f.launched, want)
	}
	for _, addr := range []string{"example.com:80", "192.168.1.2:7666", "unix:/tmp/s", "127.0.0.1:0", "127.0.0.1"} {
		if _, err := PageURL(t.Context(), db, addr); err == nil || !strings.Contains(err.Error(), "loopback") {
			t.Error(addr, err)
		}
	}
}

func TestRenderUnit(t *testing.T) {
	unit, err := renderUnit("/opt/a b/%h/$HOME/omen", `/srv/o m/100%/my "x"\y.db`, DefaultAddr)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`ExecStart=:"/opt/a b/%%h/$HOME/omen" serve --addr "127.0.0.1:7666" --db "/srv/o m/100%%/my \"x\"\\y.db"`,
		`BindPaths="/srv/o m/100%%"`,
		`BindReadOnlyPaths="/opt/a b/%%h/$HOME/omen"`,
	} {
		if !strings.Contains(unit, want+"\n") {
			t.Errorf("lacks %s:\n%s", want, unit)
		}
	}
	for _, bad := range [][2]string{
		{"/bin/omen", "/srv/a\nExecStartPre=/bin/sh/history.db"},
		{"/bin/om\ten", "/srv/x/history.db"},
		{`/bin/"omen`, "/srv/x/history.db"},
		{"/bin/omen", "/srv/a:b/history.db"},
		{"/bin/omen", `/srv/a"b/history.db`},
		{"/bin/omen", `/srv/a\b/history.db`},
		{"/bin/omen", "/srv/\xff/history.db"},
	} {
		if _, err := renderUnit(bad[0], bad[1], DefaultAddr); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestSystemdAcceptsUnit(t *testing.T) {
	analyze, err := exec.LookPath("systemd-analyze")
	if err != nil {
		t.Skip("no systemd-analyze")
	}
	dir := filepath.Join(t.TempDir(), `od d %h $X`)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(t.TempDir(), "o m %n $Y")
	if err := os.Symlink("/usr/bin/true", bin); err != nil {
		t.Fatal(err)
	}
	unit, err := renderUnit(bin, filepath.Join(dir, "history.db"), DefaultAddr)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), unitName)
	if err := writeUnit(path, unit); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(analyze, "verify", "--user", "--recursive-errors=no", path).CombinedOutput() // #nosec G204 -- test paths
	t.Logf("systemd-analyze: %s", out)
	if strings.Contains(string(out), "Failed to setup working directory") {
		t.Skip("systemd-analyze cannot run here (read-only /tmp)")
	}
	if err != nil || strings.Contains(string(out), path) {
		t.Fatalf("%v: %s", err, out)
	}
}
