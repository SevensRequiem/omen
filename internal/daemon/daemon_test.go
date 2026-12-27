package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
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
	during   func(call string)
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
	t.Setenv("XDG_RUNTIME_DIR", filepath.Join(home, "rt"))
	oldRun, oldExe, oldSelf, oldWait := run, executable, selfExe, healthWait
	run, healthWait = f.run, 400*time.Millisecond
	executable = func() (string, error) { return "/usr/bin/true", nil }
	selfExe = "/usr/bin/true"
	t.Cleanup(func() {
		run, executable, selfExe, healthWait = oldRun, oldExe, oldSelf, oldWait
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

func (f *fake) run(ctx context.Context, name string, args ...string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := ctx.Err(); err != nil { // as exec.CommandContext does
		return nil, err
	}
	call := strings.Join(append([]string{name}, args...), " ")
	if f.during != nil {
		f.during(call)
	}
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
		"stranger on the IPv6 port": {func(f *fake, _ *Options) {
			_, port, _ := net.SplitHostPort(f.addr)
			l, err := net.Listen("tcp", net.JoinHostPort("::1", port))
			if err != nil {
				f.t.Skip("no IPv6 loopback here:", err)
			}
			f.t.Cleanup(func() { _ = l.Close() })
		}, "something else is listening on [::1]", ""},
		"replaced binary": {func(_ *fake, _ *Options) { selfExe = "/proc/self/exe" }, "was replaced", ""},
		"old process survives": {func(f *fake, o *Options) {
			f.deaf, f.pid, o.Version = true, 7, "dev"
		}, "did not come up", "last journal lines"},
		"wrong version":        {func(f *fake, _ *Options) { f.version = "1.1.0" }, "version 1.1.0, not 1.2.0", "bind: nope"},
		"start refused":        {func(f *fake, _ *Options) { f.fail = " start " }, "refused by test", "bind: nope"},
		"not loopback":         {func(_ *fake, o *Options) { o.Addr = "0.0.0.0:7666" }, "not a loopback", ""},
		"unreachable loopback": {func(_ *fake, o *Options) { o.Addr = "127.0.0.2:7666" }, "not a loopback", ""},
		"database in home":     {func(_ *fake, o *Options) { o.DB = filepath.Join(os.Getenv("HOME"), "h.db") }, "directory of its own", ""},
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

func TestCancelledInstallStillStarts(t *testing.T) {
	for _, tc := range []struct {
		when, fail string
		started    bool
	}{{"enable omen", "", false}, {" stop ", "", true}, {" stop ", " stop ", true}, {"reset-failed", "", true}} {
		f := newFake(t)
		f.pid, f.fail = 7, tc.fail
		ctx, cancel := context.WithCancel(t.Context())
		f.during = func(call string) {
			if strings.Contains(call, tc.when) {
				cancel()
			}
		}
		if err := Install(ctx, options(f), &bytes.Buffer{}); err == nil {
			t.Errorf("cancelled during %q: no error", tc.when)
		}
		f.during = nil
		stopped := slices.Contains(f.calls, "systemctl --user stop omen.service")
		started := slices.Contains(f.calls, "systemctl --user start omen.service")
		if stopped != tc.started || started != tc.started {
			t.Errorf("cancelled during %q: %q", tc.when, f.calls)
		}
		cancel()
	}
}

func TestConfigured(t *testing.T) {
	f := newFake(t)
	if _, _, ok := Configured(); ok {
		t.Fatal("configured without a unit")
	}
	o := options(f)
	o.DB = filepath.Join(filepath.Dir(o.DB), `100%h $X`, `my "x" \\" --db y.db`)
	if err := Install(t.Context(), o, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if db, addr, ok := Configured(); !ok || db != o.DB || addr != o.Addr {
		t.Errorf("got %q %q %v, want %q %q", db, addr, ok, o.DB, o.Addr)
	}
	path, _ := unitPath()
	unit, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	_, foreign, _ := strings.Cut(string(unit), "\n")
	if err := writeUnit(path, foreign); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := Configured(); ok {
		t.Error("read somebody else's unit")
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
	selfExe = "/proc/self/exe"
	for _, shared := range []string{"dev", "v0.0.0-20261227085159-931049fb04c5+dirty"} {
		f.stop()
		f.serve(healthz(shared))
		// The test binary is "this binary"; pid 1 is not running it.
		f.pid = 1
		if s := Get(t.Context(), f.addr, shared); s.Current {
			t.Fatalf("%s: another process counts as current", shared)
		}
		f.pid = os.Getpid()
		if s := Get(t.Context(), f.addr, shared); !s.Current {
			t.Fatalf("%s: this very binary is not current: %+v", shared, s)
		}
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
	// A daemon too busy to answer is not one to install over.
	f.serve(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }))
	if _, err := PageURL(t.Context(), db, f.addr); err == nil || !strings.Contains(err.Error(), "busy") || strings.Contains(err.Error(), "daemon install") {
		t.Error("a dropped connection:", err)
	}
	f.stop()
	// Whoever holds the port without the token learns nothing and opens nothing.
	for name, stranger := range map[string]http.HandlerFunc{
		"no proof":    func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{}`)) },
		"wrong token": server.New(nil, slog.New(slog.DiscardHandler), f.addr, strings.Repeat("ab", 32), "dev").ServeHTTP,
		"older build": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) },
	} {
		f.serve(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if dump, _ := httputil.DumpRequest(r, true); r.Header.Get("Authorization") != "" || bytes.Contains(dump, []byte(token)) {
				t.Errorf("%s: the token was sent: %s", name, dump)
			}
			stranger(w, r)
		}))
		if err := OpenPage(t.Context(), db, f.addr); err == nil || f.launched != nil {
			t.Errorf("%s: %v, launched %q", name, err, f.launched)
		}
		f.stop()
	}

	real := server.New(nil, slog.New(slog.DiscardHandler), f.addr, token, "dev")
	f.serve(real)
	_, port, _ := net.SplitHostPort(f.addr)
	runtime := os.Getenv("XDG_RUNTIME_DIR")
	for _, tc := range []struct{ env, dir string }{
		{runtime, filepath.Join(runtime, "omen")},
		{runtime, filepath.Join(runtime, "omen")}, // the second takes the place of the first
		{"", filepath.Join(filepath.Dir(db), "run")},
	} {
		t.Setenv("XDG_RUNTIME_DIR", tc.env)
		if err := OpenPage(t.Context(), db, "localhost:"+port); err != nil {
			t.Fatal(err)
		}
		if len(f.launched) != 1 || filepath.Dir(f.launched[0]) != tc.dir {
			t.Fatalf("launched %q, want a file in %s", f.launched, tc.dir)
		}
		page, err := os.ReadFile(f.launched[0])
		if err != nil {
			t.Fatal(err)
		}
		_, rest, _ := strings.Cut(string(page), `content="0;url=http://omen.localhost:`+port+`/#code=`)
		code, _, _ := strings.Cut(rest, `"`)
		if code == "" || strings.Contains(string(page), token) {
			t.Fatalf("redirect: %s", page)
		}
		r := httptest.NewRequest(http.MethodPost, "http://omen.localhost:"+port+"/v1/session", strings.NewReader(`{"code":"`+code+`"}`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", "http://omen.localhost:"+port)
		w := httptest.NewRecorder()
		if real.ServeHTTP(w, r); w.Code != http.StatusOK {
			t.Errorf("the code was refused: %d %s", w.Code, w.Body)
		}
		entries, err := os.ReadDir(tc.dir)
		if err != nil || len(entries) != 1 {
			t.Errorf("%d files left, %v", len(entries), err)
		}
		for p, mode := range map[string]os.FileMode{f.launched[0]: 0o600, tc.dir: 0o700} {
			if fi, err := os.Stat(p); err != nil || fi.Mode().Perm() != mode {
				t.Error(p, err)
			}
		}
	}
	f.fail = "xdg-open"
	if err := OpenPage(t.Context(), db, f.addr); err == nil || !strings.Contains(err.Error(), "--print") {
		t.Error("xdg-open failed:", err)
	}
	if entries, _ := os.ReadDir(filepath.Join(filepath.Dir(db), "run")); len(entries) != 0 {
		t.Error("the file outlived a failed launch")
	}
	if err := os.WriteFile(server.TokenPath(db), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := PageURL(t.Context(), db, f.addr); err == nil {
		t.Error("an empty token file was used as a key")
	}
	for _, addr := range []string{"127.0.0.2:7666", "example.com:80", "192.168.1.2:7666", "unix:/tmp/s", "127.0.0.1:0", "127.0.0.1"} {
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
