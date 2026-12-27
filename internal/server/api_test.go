package server

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/SevensRequiem/omen/internal/history"
)

func profileJSON(name string) string {
	return `{"name":"` + name + `","label":"Ada L","place":"London, GB","note":"tall","params":{"date":["1915-12-10"]}}`
}

// withRev is body as an update of the profile at target has to send it.
func withRev(h http.Handler, target, body string) string {
	var p history.Profile
	_ = json.Unmarshal(send(h, "GET", target, "", bearer).Body.Bytes(), &p) // none stored leaves it empty
	return strings.Replace(body, "{", `{"rev":"`+cmp.Or(p.Rev, "none")+`",`, 1)
}

// Every route is tried without a login, so one added without saying who may
// use it shows up here.
func TestRoutesAreClosedByDefault(t *testing.T) {
	open := map[string]bool{"GET /{$}": true, "GET /static/{file...}": true, "GET /healthz": true, "GET /v1/{$}": true, "GET /v1/proof": true, "POST /v1/session": true}
	fill := strings.NewReplacer("{$}", "", "{file...}", "app.js", "{oracle}", "flip", "{name}", "ada", "{id}", "1")
	for _, token := range []string{testToken, ""} {
		a := &api{store: openStore(t), log: slog.New(slog.DiscardHandler), token: token, host: pageHost, port: "7666", sessions: newSessions()}
		h := a.handler(allowedHosts(a.port))
		for _, rt := range a.routes() {
			if open[rt.pattern] != (rt.need == public) {
				t.Errorf("%s: access %v", rt.pattern, rt.need)
			}
			if rt.need == public {
				continue
			}
			method, path, _ := strings.Cut(fill.Replace(rt.pattern), " ")
			for _, auth := range []string{"", "Bearer", "Bearer ", "Bearer x"} {
				if w := send(h, method, path, "", with(fromPage, "Authorization", auth)); w.Code != 401 {
					t.Errorf("%s with Authorization %q: status %d", rt.pattern, auth, w.Code)
				}
			}
		}
	}
}

func TestMethods(t *testing.T) {
	h := newHandler(openStore(t))
	for _, method := range []string{"HEAD", "OPTIONS", "PATCH", "TRACE", "CONNECT", "PROPFIND"} {
		if w := send(h, method, "/v1/profiles", "", bearer); w.Code != 405 || w.Header().Get("Allow") != "GET, POST, PUT, DELETE" {
			t.Errorf("%s: status %d, Allow %q", method, w.Code, w.Header().Get("Allow"))
		}
	}
	for target, method := range map[string]string{"/healthz": "POST", "/v1/": "DELETE", "/v1/cast/flip": "PUT", "/v1/session": "PUT", "/v1/history/1": "GET", "/v1/default-profile": "GET"} {
		if w := send(h, method, target, "", bearer); w.Code != 405 || w.Header().Get("Allow") == "" {
			t.Errorf("%s %s: status %d", method, target, w.Code)
		}
	}
	for _, name := range []string{"X-HTTP-Method-Override", "X-Method-Override", "X-HTTP-Method"} {
		if w := get(h, "/v1/history", map[string]string{name: "DELETE"}); w.Code != 400 {
			t.Errorf("%s: status %d", name, w.Code)
		}
	}
}

func TestPageHost(t *testing.T) {
	h := newHandler(nil)
	link := map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "document"}
	for _, host := range []string{addr, "localhost:7666", "[::1]:7666"} {
		w := send(h, "GET", "/?next=//evil.example", "", with(link, "Host", host))
		if w.Code != 307 || w.Header().Get("Location") != "http://omen.localhost:7666/" {
			t.Errorf("%s: status %d to %q", host, w.Code, w.Header().Get("Location"))
		}
	}
	cases := []struct {
		name, method, target string
		hdr                  map[string]string
		status               int
	}{
		{"a link to the page", "GET", "/", link, 200},
		{"a link to the API", "GET", "/v1/", link, 403},
		{"a link to a file", "GET", "/static/app.js", link, 403},
		{"the page in a frame", "GET", "/", with(link, "Sec-Fetch-Dest", "iframe"), 403},
		{"the page fetched", "GET", "/", with(link, "Sec-Fetch-Mode", "no-cors", "Sec-Fetch-Dest", "empty"), 403},
		{"a form posted to the page", "POST", "/", link, 403},
		{"a link with a foreign origin", "GET", "/", with(link, "Origin", "http://evil.example"), 403},
		{"its own origin", "GET", "/v1/", fromPage, 200},
		{"upper case host", "GET", "/", map[string]string{"Host": "OMEN.localhost:7666"}, 200},
		{"no port", "GET", "/", map[string]string{"Host": "omen.localhost"}, 403},
		{"a subdomain", "GET", "/", map[string]string{"Host": "x.omen.localhost:7666"}, 403},
	}
	for _, c := range cases {
		if w := send(h, c.method, c.target, "", with(map[string]string{"Host": pageHost}, flat(c.hdr)...)); w.Code != c.status {
			t.Errorf("%s: status %d, want %d", c.name, w.Code, c.status)
		}
	}
	if w := send(h, "GET", "/healthz", "", nil); w.Body.String() != `{"status":"ok","version":"v9.9.9"}`+"\n" {
		t.Errorf("healthz: %s", w.Body)
	}
}

func flat(m map[string]string) (out []string) {
	for k, v := range m {
		out = append(out, k, v)
	}
	return out
}

func TestBodies(t *testing.T) {
	h := newHandler(openStore(t))
	// pad brings a body to n bytes with spaces, which are not trailing data.
	pad := func(body string, n int) string { return body + strings.Repeat(" ", n-len(body)) }
	ada := profileJSON("ada")
	imported := `{"profiles":[` + profileJSON("eve") + `],"replace":false}`
	cases := []struct {
		name, method, target, body string
		hdr                        map[string]string
		status                     int
	}{
		{"at the cap", "POST", "/v1/profiles", pad(ada, maxBody), bearer, 201},
		{"over the cap", "PUT", "/v1/profiles/ada", pad(ada, maxBody+1), bearer, 413},
		{"over the cap in one value", "PUT", "/v1/profiles/ada", `{"note":"` + strings.Repeat("a", maxBody) + `"}`, bearer, 413},
		{"default over the cap", "PUT", "/v1/default-profile", pad(`{"name":"ada"}`, maxBody+1), bearer, 413},
		{"import at its own cap", "POST", "/v1/profile-data", pad(imported, maxImportBody), bearer, 204},
		{"import over its cap", "POST", "/v1/profile-data", pad(imported, maxImportBody+1), bearer, 413},
		{"unknown field", "PUT", "/v1/profiles/ada", `{"name":"ada","admin":true}`, bearer, 400},
		{"unknown field in an import", "POST", "/v1/profile-data", `{"profiles":[{"name":"x","id":1}]}`, bearer, 400},
		{"unknown import option", "POST", "/v1/profile-data", `{"profiles":[],"force":true}`, bearer, 400},
		{"import without profiles", "POST", "/v1/profile-data", `{"replace":true}`, bearer, 400},
		{"trailing value", "PUT", "/v1/default-profile", `{"name":"ada"} {}`, bearer, 400},
		{"trailing junk", "PUT", "/v1/default-profile", `{"name":"ada"}x`, bearer, 400},
		{"wrong type", "PUT", "/v1/default-profile", `{"name":1}`, bearer, 400},
		{"empty", "POST", "/v1/profiles", "", bearer, 400},
		{"null", "POST", "/v1/profiles", "null", bearer, 400},
		{"no content type", "POST", "/v1/profiles", ada, with(bearer, "Content-Type", ""), 415},
		{"form content type", "POST", "/v1/profiles", ada, with(bearer, "Content-Type", "application/x-www-form-urlencoded"), 415},
		{"JSON-ish content type", "POST", "/v1/profiles", ada, with(bearer, "Content-Type", "application/jsonp"), 415},
		{"charset", "PUT", "/v1/profiles/ada", ada, with(bearer, "Content-Type", "application/json; charset=utf-8"), 200},
	}
	for _, c := range cases {
		if c.name == "charset" {
			c.body = withRev(h, c.target, c.body)
		}
		w := send(h, c.method, c.target, c.body, c.hdr)
		if w.Code != c.status {
			t.Errorf("%s: status %d, want %d (%.200s)", c.name, w.Code, c.status, w.Body)
		}
		if strings.Contains(w.Body.String(), "json:") || strings.Contains(w.Body.String(), "Go ") {
			t.Errorf("%s: the decoder's error got out: %s", c.name, w.Body)
		}
	}
}

func TestProfileUpdateNeedsTheStoredRev(t *testing.T) {
	store := openStore(t)
	h := newHandler(store)
	send(h, "POST", "/v1/profiles", profileJSON("ada"), bearer)
	old := withRev(h, "/v1/profiles/ada", profileJSON("ada"))
	if w := send(h, "PUT", "/v1/profiles/ada", strings.Replace(old, "tall", "born at noon", 1), bearer); w.Code != 200 {
		t.Fatalf("a fresh update: %d %s", w.Code, w.Body)
	}
	for _, c := range []struct {
		body   string
		status int
		want   string
	}{
		{profileJSON("ada"), 400, "rev is missing"},
		{old, 409, "changed somewhere else"},
		{strings.Replace(old, `"name":"ada"`, `"name":"eve"`, 1), 409, "changed somewhere else"},
	} {
		if w := send(h, "PUT", "/v1/profiles/ada", c.body, bearer); w.Code != c.status || !strings.Contains(w.Body.String(), c.want) {
			t.Errorf("%s: %d %s", c.body, w.Code, w.Body)
		}
	}
	if p, err := store.Profile(context.Background(), "ada"); err != nil || p.Note != "born at noon" {
		t.Errorf("a refused update changed %+v, %v", p, err)
	}
}

func TestProfileRoutes(t *testing.T) {
	h := newHandler(openStore(t))
	badDate := strings.Replace(profileJSON("bad"), "1915-12-10", "soon", 1)
	steps := []struct {
		name, method, target, body string
		status                     int
		want                       string
	}{
		{"create", "POST", "/v1/profiles", profileJSON("ada"), 201, `"label":"Ada L"`},
		{"create again", "POST", "/v1/profiles", profileJSON("ada"), 409, "already exists"},
		{"create a second", "POST", "/v1/profiles", profileJSON("bob"), 201, `"name":"bob"`},
		{"bad date", "POST", "/v1/profiles", badDate, 400, "invalid profile"},
		{"bad name", "POST", "/v1/profiles", profileJSON("../x"), 400, "invalid profile"},
		{"names", "GET", "/v1/profiles", "", 200, `["ada","bob"]`},
		{"read", "GET", "/v1/profiles/ada", "", 200, `"params":{"date":["1915-12-10"]}`},
		{"read a missing one", "GET", "/v1/profiles/eve", "", 404, "no such profile"},
		{"read an escaped path", "GET", "/v1/profiles/..%2fada", "", 404, "no such profile"},
		{"default", "PUT", "/v1/default-profile", `{"name":"ada"}`, 204, ""},
		{"default to a missing one", "PUT", "/v1/default-profile", `{"name":"eve"}`, 404, "no such profile"},
		{"rename", "PUT", "/v1/profiles/ada", profileJSON("eve"), 200, `"name":"eve"`},
		{"the rename keeps the default", "GET", "/v1/profiles/eve", "", 200, `"default":true`},
		{"rename onto another", "PUT", "/v1/profiles/eve", profileJSON("bob"), 409, "already exists"},
		{"update a missing one", "PUT", "/v1/profiles/ada", profileJSON("ada"), 404, "no such profile"},
		{"update badly", "PUT", "/v1/profiles/eve", badDate, 400, "invalid profile"},
		{"import a clash", "POST", "/v1/profile-data", `{"profiles":[` + profileJSON("new") + `,` + profileJSON("bob") + `],"replace":false}`, 409, "already exists"},
		{"a failed import changes nothing", "GET", "/v1/profiles", "", 200, `["bob","eve"]`},
		{"import and replace", "POST", "/v1/profile-data", `{"profiles":[` + profileJSON("new") + `,` + profileJSON("bob") + `],"replace":true}`, 204, ""},
		{"import too many", "POST", "/v1/profile-data", `{"profiles":[` + strings.Repeat(`{},`, 100) + `{}]}`, 400, "there is room for"},
		{"delete", "DELETE", "/v1/profiles/bob", "", 204, ""},
		{"delete again", "DELETE", "/v1/profiles/bob", "", 404, "no such profile"},
		{"names after", "GET", "/v1/profiles", "", 200, `["eve","new"]`},
	}
	for _, s := range steps {
		if s.method == "PUT" && strings.HasPrefix(s.target, "/v1/profiles/") {
			s.body = withRev(h, s.target, s.body)
		}
		w := send(h, s.method, s.target, s.body, bearer)
		if w.Code != s.status || !strings.Contains(w.Body.String(), s.want) || s.status == 204 && w.Body.Len() != 0 {
			t.Errorf("%s: status %d, want %d, body %s", s.name, w.Code, s.status, w.Body)
		}
	}
	// What is exported can be imported as it is.
	export := send(h, "GET", "/v1/profile-data", "", bearer).Body.String()
	other := newHandler(openStore(t))
	if w := send(other, "POST", "/v1/profile-data", `{"profiles":`+export+`}`, bearer); w.Code != 204 {
		t.Fatalf("import of an export: status %d, body %s", w.Code, w.Body)
	}
	if again := send(other, "GET", "/v1/profile-data", "", bearer).Body.String(); again != export || !strings.Contains(export, `"note":"tall"`) {
		t.Errorf("round trip:\n%s\n%s", export, again)
	}
}

func TestHistoryRoutes(t *testing.T) {
	h := newHandler(openStore(t))
	for _, target := range []string{"/v1/cast/flip", "/v1/cast/8ball?question=will+it+rain", "/v1/cast/flip"} {
		if w := get(h, target, nil); w.Code != 200 {
			t.Fatalf("%s: status %d, body %s", target, w.Code, w.Body)
		}
	}
	list := func(query string) []int64 {
		var entries []history.Entry
		w := get(h, "/v1/history?"+query, nil)
		if err := json.Unmarshal(w.Body.Bytes(), &entries); err != nil || w.Code != 200 {
			t.Fatalf("%s: status %d, body %s", query, w.Code, w.Body)
		}
		ids := []int64{}
		for _, e := range entries {
			ids = append(ids, e.ID)
		}
		return ids
	}
	for query, want := range map[string]string{"": "[3 2 1]", "limit=2": "[3 2]", "before=3": "[2 1]", "before=1": "[]", "oracle=flip": "[3 1]", "q=WILL+IT": "[2]", "q=%25": "[]", "q=will&before=2": "[]"} {
		if got := fmt.Sprint(list(query)); got != want {
			t.Errorf("%q: %s, want %s", query, got, want)
		}
	}
	for _, bad := range []string{"before=0", "before=-1", "before=x", "before=9223372036854775808", "limit=-1", "limit=9223372036854775808"} {
		if w := get(h, "/v1/history?"+bad, nil); w.Code != 400 {
			t.Errorf("%s: status %d", bad, w.Code)
		}
	}
	for _, s := range []struct {
		target string
		status int
	}{{"/v1/history/2", 204}, {"/v1/history/2", 404}, {"/v1/history/0", 404}, {"/v1/history/x", 404}, {"/v1/history/9223372036854775808", 404}} {
		if w := send(h, "DELETE", s.target, "", bearer); w.Code != s.status {
			t.Errorf("DELETE %s: status %d, want %d", s.target, w.Code, s.status)
		}
	}
	if got := fmt.Sprint(list("")); got != "[3 1]" {
		t.Errorf("after deleting one: %s", got)
	}
	if w := send(h, "DELETE", "/v1/history", "", bearer); w.Code != 204 || len(list("")) != 0 {
		t.Errorf("clear: status %d, left %v", w.Code, list(""))
	}
}

func TestPlaces(t *testing.T) {
	h := newHandler(nil)
	w := get(h, "/v1/places?q=chicago", nil)
	if w.Code != 200 || !strings.HasPrefix(w.Body.String(), `[{"name":"Chicago","region":"IL","country":"US","lat":"`) || !strings.Contains(w.Body.String(), `"label":"Chicago, IL, US"`) {
		t.Errorf("status %d, body %s", w.Code, w.Body)
	}
	var many []any
	if err := json.Unmarshal(get(h, "/v1/places?q=san", nil).Body.Bytes(), &many); err != nil || len(many) != maxPlaces {
		t.Errorf("%d places, %v", len(many), err)
	}
	for _, q := range []string{"", "?q=", "?q=" + strings.Repeat("a", 129)} {
		if w := get(h, "/v1/places"+q, nil); w.Code != 200 || w.Body.String() != "[]\n" {
			t.Errorf("%q: status %d, body %s", q, w.Code, w.Body)
		}
	}
}

func TestUnixHasNoSessions(t *testing.T) {
	h := New(openStore(t), slog.New(slog.DiscardHandler), "", "", "dev")
	for _, s := range []struct {
		method, target string
		hdr            map[string]string
		status         int
	}{
		{"GET", "/v1/profile-data", nil, 200},
		{"DELETE", "/v1/history", nil, 204},
		{"GET", "/", nil, 200},
		{"GET", "/v1/proof?challenge=" + strings.Repeat("0", 64), nil, 404},
		{"GET", "/v1/session", nil, 404},
		{"POST", "/v1/session", nil, 404},
		{"DELETE", "/v1/session", nil, 404},
		{"GET", "/v1/profile-data", map[string]string{"Origin": "http://" + addr}, 403},
		{"GET", "/v1/profile-data", map[string]string{"Sec-Fetch-Site": "cross-site"}, 403},
	} {
		if w := send(h, s.method, s.target, "", s.hdr); w.Code != s.status {
			t.Errorf("%s %s: status %d, want %d", s.method, s.target, w.Code, s.status)
		}
	}
}

func TestServeRefusesNonLoopback(t *testing.T) {
	// Already cancelled, so an address let through by mistake is not left open.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, bad := range []string{":0", "0.0.0.0:0", "[::]:0", "192.168.1.2:0", "10.0.0.1:0", "example.com:0", "omen.localhost:0", "127.1:0", "127.0.0.2:0", "[::ffff:127.0.0.1]:0", "127.0.0.1:http", "127.0.0.1", ""} {
		if err := Serve(ctx, bad, nil, slog.New(slog.DiscardHandler), testToken, "dev"); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	if err := Serve(ctx, "localhost:0", nil, slog.New(slog.DiscardHandler), testToken, "dev"); err != nil {
		t.Errorf("localhost: %v", err)
	}
	if err := Serve(ctx, "127.0.0.1:0", nil, slog.New(slog.DiscardHandler), "", "dev"); err == nil {
		t.Error("TCP without a token was accepted")
	}
}

func TestLogHoldsNothingPrivate(t *testing.T) {
	var log bytes.Buffer
	store := openStore(t)
	h := New(store, slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug})), addr, testToken, "dev")
	code := newCode(t)
	send(h, "POST", "/v1/session", `{"code":"`+code+`"}`, fromPage)
	page := login(t, h, fromPage)
	requests := func() {
		for _, r := range [][3]string{
			{"POST", "/v1/profiles", profileJSON("ada")},
			{"POST", "/v1/profiles", profileJSON("ada")},
			{"POST", "/v1/profiles", `{"name":"ada","secret":1}`},
			{"GET", "/v1/profiles/ada", ""},
			{"PUT", "/v1/profiles/ada", profileJSON("lovelace")},
			{"PATCH", "/v1/profiles/lovelace", ""},
			{"GET", "/v1/profiles/lovelace/more", ""},
			{"GET", "/v1//profiles/lovelace", ""},
			{"PUT", "/v1/default-profile", `{"name":"lovelace"}`},
			{"GET", "/v1/profile-data", ""},
			{"POST", "/v1/profile-data", `{"profiles":[` + profileJSON("lovelace") + `]}`},
			{"GET", "/v1/cast/natal?profile=lovelace", ""},
			{"GET", "/v1/cast/natal?profile=ada", ""},
			{"GET", "/v1/cast/8ball?question=lovelace", ""},
			{"GET", "/v1/places?q=London", ""},
			{"GET", "/v1/history?q=lovelace", ""},
			{"GET", "/lovelace", ""},
			{"DELETE", "/v1/history/1", ""},
			{"DELETE", "/v1/history", ""},
			{"DELETE", "/v1/profiles/lovelace", ""},
		} {
			if r[0] == "PUT" && r[1] == "/v1/profiles/ada" {
				r[2] = withRev(h, r[1], r[2])
			}
			for _, hdr := range []map[string]string{page, bearer, nil, with(page, "Host", "lovelace.example"), with(page, "Origin", "http://lovelace.example")} {
				send(h, r[0], r[1], r[2], hdr)
			}
		}
	}
	requests()
	// Again with every store call failing, which is logged with its error.
	_ = store.Close()
	requests()
	if w := send(h, "GET", "/v1/profile-data", "", bearer); w.Code != 500 || w.Body.String() != `{"error":"internal error"}`+"\n" {
		t.Errorf("database failure: status %d, body %s", w.Code, w.Body)
	}
	send(h, "DELETE", "/v1/session", "", page)

	out := log.String()
	if !strings.Contains(out, `route="PUT /v1/profiles/{name}"`) || !strings.Contains(out, "level=ERROR") {
		t.Fatalf("the log is not what this test expects:\n%.2000s", out)
	}
	_, id, _ := strings.Cut(page["Cookie"], "=")
	for what, private := range map[string]string{
		"token": testToken, "code": code, "session id": id, "page key": page["X-Omen-Key"], "cookie": cookieName,
		"profile name": "ada", "new profile name": "lovelace", "label": "Ada", "place": "London", "note": "tall", "birth date": "1915-12",
	} {
		if i := strings.Index(out, private); i >= 0 {
			t.Errorf("the log holds the %s: %s", what, out[max(0, i-200):min(len(out), i+80)])
		}
	}
}

// The checks run in one order: what a request claims to be is refused before
// its query, its body or its login is looked at.
func TestRefusalOrder(t *testing.T) {
	h := newHandler(openStore(t))
	long := "/v1/profiles?x=" + strings.Repeat("a", maxQueryBytes)
	all := map[string]string{"Host": "evil.example", "Origin": "http://evil.example", "Sec-Fetch-Site": "cross-site", "X-Method-Override": "GET", "Content-Type": "text/plain"}
	for _, s := range []struct {
		fix, method string
		status      int
	}{
		{"", "PATCH", 405},
		{"", "POST", 400},
		{"X-Method-Override", "POST", 403},
		{"Host", "POST", 403},
		{"Origin", "POST", 403},
		{"Sec-Fetch-Site", "POST", 414},
	} {
		delete(all, s.fix)
		if w := send(h, s.method, long, "{}", all); w.Code != s.status {
			t.Errorf("%s without %q: status %d, want %d", s.method, s.fix, w.Code, s.status)
		}
	}
	if w := send(h, http.MethodPost, "/v1/profiles", "{}", all); w.Code != 415 {
		t.Errorf("content type: status %d", w.Code)
	}
	delete(all, "Content-Type")
	if w := send(h, http.MethodPost, "/v1/profiles", "not json", all); w.Code != 401 {
		t.Errorf("a body was read before the login: status %d", w.Code)
	}
}
