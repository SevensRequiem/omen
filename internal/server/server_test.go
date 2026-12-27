package server

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/SevensRequiem/omen/internal/history"
)

const addr = "127.0.0.1:7666"

// Not a credential: a fixed 64-character stand-in for the generated token.
var testToken = strings.Repeat("ab", 32)

func openStore(t *testing.T) *history.Store {
	t.Helper()
	s, err := history.Open(filepath.Join(t.TempDir(), "h.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

// send adds the JSON content type to a body unless hdr names another.
func send(h http.Handler, method, target, body string, hdr map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://"+addr+target, strings.NewReader(body))
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	for k, v := range hdr {
		if k == "Host" {
			r.Host = v
			continue
		}
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// with returns base with the changes laid over it.
func with(base map[string]string, changes ...string) map[string]string {
	out := maps.Clone(base)
	for i := 0; i < len(changes); i += 2 {
		out[changes[i]] = changes[i+1]
	}
	return out
}

var bearer = map[string]string{"Authorization": "Bearer " + testToken}

func get(h http.Handler, target string, hdr map[string]string) *httptest.ResponseRecorder {
	all := with(bearer)
	maps.Copy(all, hdr)
	return send(h, http.MethodGet, target, "", all)
}

func newHandler(s *history.Store) http.Handler {
	return New(s, slog.New(slog.DiscardHandler), addr, testToken, "v9.9.9")
}

func TestNoHistory(t *testing.T) {
	h := newHandler(nil)
	cases := []struct {
		name   string
		target string
		hdr    map[string]string
		status int
	}{
		{"cast flip", "/v1/cast/flip", nil, 200},
		{"list", "/v1/", nil, 200},
		{"healthz", "/healthz", nil, 200},
		{"unknown oracle", "/v1/cast/nope", nil, 404},
		{"unknown path", "/nope", nil, 404},
		{"bad param", "/v1/cast/flip?bogus=1", nil, 400},
		{"history disabled", "/v1/history", nil, 404},
		{"localhost host", "/healthz", map[string]string{"Host": "localhost:7666"}, 200},
		{"ipv6 host", "/healthz", map[string]string{"Host": "[::1]:7666"}, 200},
		{"foreign host", "/healthz", map[string]string{"Host": "evil.example:7666"}, 403},
		{"rebound host", "/healthz", map[string]string{"Host": "evil.example"}, 403},
		{"wrong port", "/healthz", map[string]string{"Host": "127.0.0.1:80"}, 403},
		{"origin", "/v1/cast/flip", map[string]string{"Origin": "http://evil.example"}, 403},
		{"cross-site", "/v1/cast/flip", map[string]string{"Sec-Fetch-Site": "cross-site"}, 403},
		{"same-site", "/v1/cast/flip", map[string]string{"Sec-Fetch-Site": "same-site"}, 403},
		{"fetch none", "/v1/cast/flip", map[string]string{"Sec-Fetch-Site": "none"}, 200},
		{"fetch same-origin", "/v1/cast/flip", map[string]string{"Sec-Fetch-Site": "same-origin"}, 200},
		{"oversized query", "/v1/cast/flip?x=" + strings.Repeat("a", maxQueryBytes), nil, 414},
		{"too many values", "/v1/cast/flip?" + strings.Repeat("x=1&", maxValuesPerKey+1), nil, 400},
		{"malformed query", "/v1/cast/flip?%zz", nil, 400},
		{"no token", "/v1/cast/flip", map[string]string{"Authorization": ""}, 401},
		{"wrong token", "/v1/cast/flip", map[string]string{"Authorization": "Bearer " + strings.Repeat("f", 64)}, 401},
		{"short token", "/v1/history", map[string]string{"Authorization": "Bearer x"}, 401},
		{"wrong scheme", "/v1/history", map[string]string{"Authorization": testToken}, 401},
		{"list needs no token", "/v1/", map[string]string{"Authorization": ""}, 200},
		{"healthz needs no token", "/healthz", map[string]string{"Authorization": ""}, 200},
		{"alias", "/v1/cast/coinflip", nil, 200},
		{"repeated param", "/v1/cast/tarot?spread=one&spread=three", nil, 400},
		{"control character", "/v1/cast/tarot?spread=one%1b%5b31m", nil, 400},
		{"long value", "/v1/cast/tarot?spread=" + strings.Repeat("a", 513), nil, 400},
		{"history limit cap", "/v1/history?limit=101", nil, 404},
	}
	for _, c := range cases {
		w := get(h, c.target, c.hdr)
		if w.Code != c.status {
			t.Errorf("%s: status %d, want %d (%s)", c.name, w.Code, c.status, w.Body)
		}
		hd := w.Header()
		if hd.Get("Content-Type") != "application/json; charset=utf-8" || hd.Get("X-Content-Type-Options") != "nosniff" ||
			hd.Get("Cache-Control") != "no-store" || hd.Get("Access-Control-Allow-Origin") != "" {
			t.Errorf("%s: headers %v", c.name, hd)
		}
		if c.status >= 400 && !strings.Contains(w.Body.String(), `"error"`) {
			t.Errorf("%s: body %q", c.name, w.Body)
		}
	}
}

func TestCastBodyAndList(t *testing.T) {
	h := newHandler(nil)
	var got map[string]any
	if err := json.Unmarshal(get(h, "/v1/cast/flip", nil).Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["oracle"] != "flip" || got["result"] == nil || got["id"] != nil {
		t.Errorf("body = %v", got)
	}
	var list []map[string]any
	if err := json.Unmarshal(get(h, "/v1/", nil).Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, o := range list {
		found = found || o["name"] == "flip"
	}
	if !found {
		t.Errorf("flip missing from %v", list)
	}
}

func TestCastCarriesText(t *testing.T) {
	var got struct {
		Text string `json:"text"`
	}
	w := get(newHandler(nil), "/v1/cast/sky?date=2000-01-01", nil)
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || !strings.HasPrefix(got.Text, "Sky at 2000-01-01 00:00 UTC\n") {
		t.Errorf("text = %q, %v", got.Text, err)
	}
}

func TestUI(t *testing.T) {
	h := newHandler(nil)
	noToken := map[string]string{"Authorization": "", "Host": pageHost}
	page := get(h, "/", noToken)
	csp := page.Header().Get("Content-Security-Policy")
	_, rest, _ := strings.Cut(csp, "'nonce-")
	nonce, _, _ := strings.Cut(rest, "'")
	body := page.Body.String()
	if page.Code != 200 || page.Header().Get("Content-Type") != "text/html; charset=utf-8" || page.Header().Get("Cache-Control") != "no-store" ||
		len(nonce) < 22 || !strings.Contains(body, `<script nonce="`+nonce+`">`) || strings.Contains(body, "__") {
		t.Fatalf("status %d, headers %v", page.Code, page.Header())
	}
	for _, banned := range []string{"unsafe-inline", "unsafe-eval", "*"} {
		if strings.Contains(csp, banned) {
			t.Errorf("CSP has %s: %s", banned, csp)
		}
	}
	if again := get(h, "/", noToken).Header().Get("Content-Security-Policy"); again == csp {
		t.Error("the nonce repeats between requests")
	}
	// The page and its files hold no secret; the token never appears in them.
	if strings.Contains(body, testToken) {
		t.Error("the page carries the token")
	}
	cases := []struct {
		target, ctype string
		status        int
	}{
		{"/static/app.js", "text/javascript; charset=utf-8", 200},
		{"/static/base.css", "text/css; charset=utf-8", 200},
		{"/static/favicon.svg", "image/svg+xml", 200},
		{"/static/themes/dirge.css", "text/css; charset=utf-8", 200},
		{"/static/themes/sakura.css?v=anything", "text/css; charset=utf-8", 200},
		{"/static/", "application/json; charset=utf-8", 404},
		{"/static/themes", "application/json; charset=utf-8", 404},
		{"/static/themes/", "application/json; charset=utf-8", 404},
		{"/static/index.html", "application/json; charset=utf-8", 404},
		{"/static/nope.js", "application/json; charset=utf-8", 404},
		{"/static/%2e%2e/server.go", "application/json; charset=utf-8", 404},
		{"/static/themes/..%2f..%2fui.go", "application/json; charset=utf-8", 404},
		{"/index.html", "application/json; charset=utf-8", 404},
	}
	for _, c := range cases {
		w := get(h, c.target, noToken)
		if w.Code != c.status || w.Header().Get("Content-Type") != c.ctype || w.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: status %d, headers %v", c.target, w.Code, w.Header())
		}
		if strings.Contains(w.Body.String(), "package server") {
			t.Errorf("%s served a source file", c.target)
		}
	}
	for _, theme := range []string{"dirge", "lain", "moe", "shell", "nge", "sakura"} {
		if _, ok := staticAssets["themes/"+theme+".css"]; !ok || !strings.Contains(body, "'"+theme+"'") {
			t.Errorf("theme %s is missing from the files or the page", theme)
		}
	}
	denied := []struct {
		name string
		hdr  map[string]string
	}{
		{"foreign host", map[string]string{"Host": "evil.example:7666"}},
		{"cross-site", map[string]string{"Sec-Fetch-Site": "cross-site"}},
		{"origin", map[string]string{"Origin": "http://evil.example"}},
	}
	for _, c := range denied {
		for _, target := range []string{"/", "/static/app.js"} {
			if w := get(h, target, c.hdr); w.Code != 403 {
				t.Errorf("%s %s: status %d", c.name, target, w.Code)
			}
		}
	}
	r := httptest.NewRequest(http.MethodPost, "http://"+addr+"/", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 405 {
		t.Errorf("POST /: status %d", w.Code)
	}
}

func TestProfiles(t *testing.T) {
	store := openStore(t)
	if err := store.SetProfile(context.Background(), history.Profile{Name: "me", Params: url.Values{"date": {"1955-02-24 19:15"}, "tz": {"America/Los_Angeles"}, "lat": {"37.7833"}, "lon": {"-122.4167"}}}); err != nil {
		t.Fatal(err)
	}
	h := newHandler(store)
	cases := []struct {
		name, target string
		hdr          map[string]string
		status       int
		body         string
	}{
		{"names only", "/v1/profiles", nil, 200, `["me"]`},
		{"list needs the token", "/v1/profiles", map[string]string{"Authorization": ""}, 401, "error"},
		{"list with a wrong token", "/v1/profiles", map[string]string{"Authorization": "Bearer " + strings.Repeat("f", 64)}, 401, "error"},
		{"cast by profile", "/v1/cast/natal?profile=me", nil, 200, "Virgo rising"},
		{"cast by the default profile", "/v1/cast/natal", nil, 200, "Virgo rising"},
		{"a typed date is another chart", "/v1/cast/natal?date=2000-01-01", nil, 200, "time unknown"},
		{"the default needs the token too", "/v1/cast/natal", map[string]string{"Authorization": ""}, 401, "error"},
		{"given values win", "/v1/cast/natal?profile=me&houses=whole", nil, 200, "whole sign houses"},
		{"transits by profile", "/v1/cast/transits?profile=me&at=2027-01-01", nil, 200, "1955-02-25T03:15:00Z"},
		{"cast needs the token", "/v1/cast/natal?profile=me", map[string]string{"Authorization": ""}, 401, "error"},
		{"unknown profile", "/v1/cast/natal?profile=nobody", nil, 400, "no such profile"},
		{"injection", "/v1/cast/natal?profile=me%27%20OR%20%271%27%3D%271", nil, 400, "no such profile"},
		{"oracle without profiles", "/v1/cast/flip?profile=me", nil, 400, "error"},
	}
	for _, c := range cases {
		w := get(h, c.target, c.hdr)
		if w.Code != c.status || !strings.Contains(w.Body.String(), c.body) {
			t.Errorf("%s: status %d, body %s", c.name, w.Code, w.Body)
		}
	}
	if w := get(h, "/v1/profiles", nil); strings.Contains(w.Body.String(), "1955") {
		t.Errorf("the list carries birth data: %s", w.Body)
	}
	none := newHandler(nil)
	if w := get(none, "/v1/profiles", nil); w.Code != 404 {
		t.Errorf("no store: status %d", w.Code)
	}
	if w := get(none, "/v1/cast/natal", nil); w.Code != 400 {
		t.Errorf("default profile with no store: status %d", w.Code)
	}
	if w := get(none, "/v1/cast/natal?profile=me", nil); w.Code != 400 {
		t.Errorf("cast by profile with no store: status %d", w.Code)
	}
}

func TestMethodNotAllowed(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "http://"+addr+"/v1/cast/flip", nil)
	w := httptest.NewRecorder()
	newHandler(nil).ServeHTTP(w, r)
	if w.Code != 405 {
		t.Errorf("status %d", w.Code)
	}
}

func TestServeStopsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := Serve(ctx, "127.0.0.1:0", nil, slog.New(slog.DiscardHandler), testToken, "dev"); err != nil {
		t.Fatal(err)
	}
}

func TestClosingAnswersNothing(t *testing.T) {
	a, h := build(nil, slog.New(slog.DiscardHandler), addr, testToken, "v9.9.9")
	a.closing.Store(true)
	for _, target := range []string{"/v1/proof?challenge=" + strings.Repeat("00", 32), "/healthz", "/v1/cast/flip"} {
		if w := get(h, target, nil); w.Code != 503 || w.Header().Get("Connection") != "close" || !strings.Contains(w.Body.String(), "shutting down") {
			t.Errorf("%s: %d %s", target, w.Code, w.Body)
		}
	}
}

// A request whose connection was open before the daemon began to stop, but which
// arrives after, gets nothing: by then the port can be someone else's.
func TestServeRefusesRequestsWhileStopping(t *testing.T) {
	const proof = "GET /v1/proof?challenge=%s HTTP/1.1\r\nHost: %s\r\n\r\n"
	for name, c := range map[string]struct {
		before, after func(host, port string) string
	}{
		"a proof": {
			func(string, string) string { return "" },
			func(host, _ string) string { return fmt.Sprintf(proof, strings.Repeat("00", 32), host) },
		},
		"a login half sent": {
			func(_, port string) string {
				body := `{"token":"` + testToken + `"}`
				return fmt.Sprintf("POST /v1/session HTTP/1.1\r\nHost: omen.localhost:%s\r\nOrigin: http://omen.localhost:%s\r\n"+
					"Content-Type: application/json\r\nContent-Length: %d\r\n\r\n", port, port, len(body))
			},
			func(string, string) string { return `{"token":"` + testToken + `"}` },
		},
	} {
		t.Run(name, func(t *testing.T) {
			probe, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			host := probe.Addr().String()
			_, port, _ := net.SplitHostPort(host)
			_ = probe.Close()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan error, 1)
			go func() { done <- Serve(ctx, host, nil, slog.New(slog.DiscardHandler), testToken, "dev") }()
			var conn net.Conn
			for range 200 {
				if conn, err = net.Dial("tcp4", host); err == nil {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			if _, err := io.WriteString(conn, c.before(host, port)); err != nil {
				t.Fatal(err)
			}
			time.Sleep(100 * time.Millisecond) // until the server has read what was sent
			cancel()
			for range 200 { // the listeners close once the daemon is stopping
				probe, err := net.Dial("tcp4", host)
				if err != nil {
					break
				}
				_ = probe.Close()
				time.Sleep(10 * time.Millisecond)
			}
			if _, err := io.WriteString(conn, c.after(host, port)); err != nil {
				t.Fatal(err)
			}
			res, err := http.ReadResponse(bufio.NewReader(conn), nil)
			switch {
			// net/http may drop a request it had not yet read, which answers nothing.
			case errors.Is(err, io.ErrUnexpectedEOF) && c.before(host, port) == "":
			case err != nil:
				t.Fatal(err)
			default:
				defer res.Body.Close()
				if res.StatusCode != http.StatusServiceUnavailable || !res.Close || len(res.Cookies()) != 0 {
					t.Errorf("status %d, close %v, cookies %v", res.StatusCode, res.Close, res.Cookies())
				}
			}
			if err := <-done; err != nil {
				t.Error(err)
			}
		})
	}
}

func TestCastRecordedWithHistory(t *testing.T) {
	h := newHandler(openStore(t))
	var got struct {
		ID *int64 `json:"id"`
	}
	if err := json.Unmarshal(get(h, "/v1/cast/flip", nil).Body.Bytes(), &got); err != nil || got.ID == nil {
		t.Fatalf("id = %v, %v", got.ID, err)
	}
	var entries []history.Entry
	w := get(h, "/v1/history?oracle=flip&limit=5", nil)
	if err := json.Unmarshal(w.Body.Bytes(), &entries); err != nil || len(entries) != 1 || entries[0].Oracle != "flip" {
		t.Fatalf("history = %s, %v", w.Body, err)
	}
	for _, bad := range []string{"limit=0", "limit=101", "limit=x"} {
		if w := get(h, "/v1/history?"+bad, nil); w.Code != 400 {
			t.Errorf("%s: status %d", bad, w.Code)
		}
	}
}

func TestUnrecordedNotStored(t *testing.T) {
	h := newHandler(openStore(t))
	var got map[string]any
	if err := json.Unmarshal(get(h, "/v1/cast/hex", nil).Body.Bytes(), &got); err != nil || got["id"] != nil {
		t.Fatalf("body = %v, %v", got, err)
	}
	var entries []history.Entry
	if err := json.Unmarshal(get(h, "/v1/history", nil).Body.Bytes(), &entries); err != nil || len(entries) != 0 {
		t.Errorf("hex was stored: %v, %v", entries, err)
	}
}

func TestUnauthorizedHeaders(t *testing.T) {
	w := get(newHandler(nil), "/v1/cast/flip", map[string]string{"Authorization": ""})
	if w.Header().Get("WWW-Authenticate") != "Bearer" || strings.Contains(w.Body.String(), testToken) {
		t.Errorf("headers %v body %s", w.Header(), w.Body)
	}
}

func TestHeadRejectedAndNotRecorded(t *testing.T) {
	st := openStore(t)
	h := newHandler(st)
	r := httptest.NewRequest(http.MethodHead, "http://"+addr+"/v1/cast/flip", nil)
	r.Header.Set("Authorization", "Bearer "+testToken)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 405 {
		t.Errorf("status %d", w.Code)
	}
	if got, err := st.List(context.Background(), history.Query{Limit: 10}); err != nil || len(got) != 0 {
		t.Errorf("recorded %v, %v", got, err)
	}
}

func TestHistoryLimitBounds(t *testing.T) {
	h := newHandler(openStore(t))
	for _, c := range []struct {
		q      string
		status int
	}{{"limit=100", 200}, {"limit=101", 400}, {"limit=1000", 400}, {"", 200}} {
		if w := get(h, "/v1/history?"+c.q, nil); w.Code != c.status {
			t.Errorf("%q: status %d", c.q, w.Code)
		}
	}
}

func TestInFlightCap(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{}, maxInFlight)
	h := inFlight(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		started <- struct{}{}
		<-release
	}))
	done := make(chan struct{}, maxInFlight)
	for range maxInFlight {
		go func() {
			h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
			done <- struct{}{}
		}()
	}
	for range maxInFlight {
		<-started
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	if w.Code != 503 {
		t.Errorf("status %d", w.Code)
	}
	close(release)
	for range maxInFlight {
		<-done
	}
}

func TestEnsureToken(t *testing.T) {
	path := TokenPath(filepath.Join(t.TempDir(), "sub", "h.db"))
	a, err := EnsureToken(path)
	if err != nil || len(a) != 64 {
		t.Fatalf("token %q, %v", a, err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := EnsureToken(path)
	if err != nil || b != a {
		t.Fatalf("second token %q, %v", b, err)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode().Perm())
	}
	if err := os.WriteFile(path, []byte("short"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := EnsureToken(path); err == nil {
		t.Error("bad token file accepted")
	}
}

func TestUnix(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "d", "s.sock")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, "unix:"+sock, nil, slog.New(slog.DiscardHandler), "", "dev") }()
	for range 1000 {
		select {
		case err := <-done:
			if errors.Is(err, syscall.EPERM) {
				t.Skip("unix sockets are blocked in this sandbox")
			}
			t.Fatal(err)
		default:
		}
		if _, err := os.Stat(sock); err == nil {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if fi, err := os.Stat(sock); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("socket %v, %v", fi, err)
	}
	c := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", sock)
		}}}
	resp, err := c.Get("http://omen.invalid/v1/cast/flip")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(body), `"flip"`) {
		t.Errorf("status %d body %s", resp.StatusCode, body)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(sock); err == nil {
		t.Error("socket left behind")
	}
}

func TestUnixRefusesNonSocketAndOpenDir(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "f")
	if err := os.WriteFile(f, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := listenUnix(f); err == nil {
		t.Error("replaced a regular file")
	}
	open := t.TempDir()
	if err := os.Chmod(open, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := listenUnix(filepath.Join(open, "s")); err == nil {
		t.Error("accepted a world-readable directory")
	}
}
