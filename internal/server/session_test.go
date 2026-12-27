package server

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

const pageHost = "omen.localhost:7666"

// What the page's own requests carry, before it has a session.
var fromPage = map[string]string{"Host": pageHost, "Origin": "http://" + pageHost, "Sec-Fetch-Site": "same-origin"}

func newCode(t *testing.T) string {
	t.Helper()
	code, err := NewCode(testToken, "7666")
	if err != nil {
		t.Fatal(err)
	}
	return code
}

// login returns the headers of a logged-in page.
func login(t *testing.T, h http.Handler, hdr map[string]string) map[string]string {
	t.Helper()
	w := send(h, "POST", "/v1/session", `{"token":"`+testToken+`"}`, hdr)
	var got struct {
		Key string `json:"key"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != 200 || len(got.Key) != 64 {
		t.Fatalf("login: status %d, body %s", w.Code, w.Body)
	}
	cookie, _, _ := strings.Cut(w.Header().Get("Set-Cookie"), ";")
	return with(fromPage, "Cookie", cookie, "X-Omen-Key", got.Key)
}

func TestSession(t *testing.T) {
	h := newHandler(openStore(t))
	w := send(h, "POST", "/v1/session", `{"code":"`+newCode(t)+`"}`, fromPage)
	value, attrs, _ := strings.Cut(w.Header().Get("Set-Cookie"), ";")
	id, named := strings.CutPrefix(value, "__Host-omen=")
	if w.Code != 200 || !named || len(id) != 64 || attrs != " Path=/; HttpOnly; Secure; SameSite=Strict" {
		t.Fatalf("status %d, cookie %q", w.Code, w.Header().Get("Set-Cookie"))
	}
	if strings.Contains(w.Body.String(), id) {
		t.Error("the body carries the session id, out of HttpOnly's reach")
	}

	page := login(t, h, fromPage)
	if w := send(h, "GET", "/v1/session", "", page); w.Code != 204 || w.Body.Len() != 0 {
		t.Errorf("GET /v1/session: status %d, body %s", w.Code, w.Body)
	}
	if w := send(h, "GET", "/v1/cast/flip", "", page); w.Code != 200 {
		t.Errorf("cast: status %d", w.Code)
	}
	if w := send(h, "DELETE", "/v1/history", "", page); w.Code != 204 {
		t.Errorf("clear: status %d, body %s", w.Code, w.Body)
	}
	w = send(h, "DELETE", "/v1/session", "", page)
	if w.Code != 204 || !strings.HasPrefix(w.Header().Get("Set-Cookie"), "__Host-omen=; Path=/; Max-Age=0") {
		t.Errorf("logout: status %d, cookie %q", w.Code, w.Header().Get("Set-Cookie"))
	}
	if w := send(h, "GET", "/v1/session", "", page); w.Code != 401 {
		t.Errorf("after logout: status %d", w.Code)
	}
}

func TestLoginEndsTheEarlierSession(t *testing.T) {
	h := newHandler(nil)
	first := login(t, h, fromPage)
	if w := send(h, "POST", "/v1/session", `{"token":"wrong"}`, first); w.Code != 401 {
		t.Fatalf("wrong token: status %d", w.Code)
	}
	if w := send(h, "GET", "/v1/session", "", first); w.Code != 204 {
		t.Errorf("a failed login ended the session: status %d", w.Code)
	}
	second := login(t, h, first)
	if second["Cookie"] == first["Cookie"] || second["X-Omen-Key"] == first["X-Omen-Key"] {
		t.Error("the session id or page key was carried over")
	}
	if w := send(h, "GET", "/v1/session", "", first); w.Code != 401 {
		t.Errorf("the earlier session lives on: status %d", w.Code)
	}
	if w := send(h, "GET", "/v1/session", "", second); w.Code != 204 {
		t.Errorf("the new session: status %d", w.Code)
	}
}

func TestLoginRefusals(t *testing.T) {
	h := newHandler(nil)
	good := `{"token":"` + testToken + `"}`
	used := newCode(t)
	forged, err := NewCode(strings.Repeat("cd", 32), "7666")
	if err != nil {
		t.Fatal(err)
	}
	otherPort, err := NewCode(testToken, "7667")
	if err != nil {
		t.Fatal(err)
	}
	if w := send(h, "POST", "/v1/session", `{"code":"`+used+`"}`, fromPage); w.Code != 200 {
		t.Fatalf("first use: status %d", w.Code)
	}
	noOrigin := with(fromPage)
	delete(noOrigin, "Origin")
	cases := []struct {
		name, body string
		hdr        map[string]string
		status     int
	}{
		{"reused code", `{"code":"` + used + `"}`, fromPage, 401},
		{"reused code, other bytes", `{"code":"` + used[:9] + `\n` + used[9:] + `"}`, fromPage, 401}, // the decoder skips newlines
		{"code of another token", `{"code":"` + forged + `"}`, fromPage, 401},
		{"code for another port", `{"code":"` + otherPort + `"}`, fromPage, 401},
		{"short code", `{"code":"` + newCode(t)[:64] + `"}`, fromPage, 401},
		{"junk code", `{"code":"` + strings.Repeat("0", len(used)) + `"}`, fromPage, 401},
		{"wrong token", `{"token":"` + strings.Repeat("f", 64) + `"}`, fromPage, 401},
		{"token sent as a code", `{"code":"` + testToken + `"}`, fromPage, 401},
		{"both", `{"code":"x","token":"` + testToken + `"}`, fromPage, 400},
		{"neither", `{}`, fromPage, 400},
		{"empty token", `{"token":""}`, fromPage, 400},
		{"no body", "", fromPage, 400},
		{"unknown field", `{"token":"` + testToken + `","x":1}`, fromPage, 400},
		{"trailing data", good + `{}`, fromPage, 400},
		{"form body", good, with(fromPage, "Content-Type", "text/plain"), 415},
		{"no origin", good, noOrigin, 403},
		{"empty origin", good, with(fromPage, "Origin", ""), 403},
		{"null origin", good, with(fromPage, "Origin", "null"), 403},
		{"foreign origin", good, with(fromPage, "Origin", "http://evil.example"), 403},
		{"another port's origin", good, with(fromPage, "Origin", "http://omen.localhost:8080"), 403},
		{"https origin", good, with(fromPage, "Origin", "https://"+pageHost), 403},
		{"another allowed host", good, with(fromPage, "Host", addr, "Origin", "http://"+addr), 403},
		{"localhost", good, with(fromPage, "Host", "localhost:7666", "Origin", "http://localhost:7666"), 403},
		{"same-site", good, with(fromPage, "Sec-Fetch-Site", "same-site"), 403},
	}
	for _, c := range cases {
		w := send(h, "POST", "/v1/session", c.body, c.hdr)
		if w.Code != c.status || w.Header().Get("Set-Cookie") != "" {
			t.Errorf("%s: status %d, want %d (%s)", c.name, w.Code, c.status, w.Body)
		}
	}
	// A refused origin must not use up the code.
	code := `{"code":"` + newCode(t) + `"}`
	send(h, "POST", "/v1/session", code, noOrigin)
	if w := send(h, "POST", "/v1/session", code, fromPage); w.Code != 200 {
		t.Errorf("the code was spent by a refused request: status %d", w.Code)
	}
}

func TestCookieRefusals(t *testing.T) {
	h := newHandler(openStore(t))
	page := login(t, h, fromPage)
	other := login(t, h, fromPage)
	without := func(name string) map[string]string {
		m := with(page)
		delete(m, name)
		return m
	}
	cases := []struct {
		name          string
		hdr           map[string]string
		read, destroy int
	}{
		{"as the page sends it", page, 200, 204},
		{"a read needs no origin", without("Origin"), 200, 403},
		{"empty origin", with(page, "Origin", ""), 403, 403},
		{"wrong origin", with(page, "Origin", "http://evil.example"), 403, 403},
		{"another port's origin", with(page, "Origin", "http://omen.localhost:3000"), 403, 403},
		{"another allowed host's origin", with(page, "Origin", "http://"+addr), 403, 403},
		{"no page key", without("X-Omen-Key"), 401, 401},
		{"wrong page key", with(page, "X-Omen-Key", strings.Repeat("0", 64)), 401, 401},
		{"another session's page key", with(page, "X-Omen-Key", other["X-Omen-Key"]), 401, 401},
		{"the cookie alone", map[string]string{"Host": pageHost, "Cookie": page["Cookie"]}, 401, 401},
		{"the cookie alone, posing as the page", with(fromPage, "Cookie", page["Cookie"]), 401, 401},
		{"on 127.0.0.1", with(page, "Host", addr, "Origin", "http://"+addr), 401, 401},
		{"on localhost", with(page, "Host", "localhost:7666", "Origin", "http://localhost:7666"), 401, 401},
		{"no Sec-Fetch-Site", without("Sec-Fetch-Site"), 401, 401},
		{"Sec-Fetch-Site none", with(page, "Sec-Fetch-Site", "none"), 401, 401},
		{"Sec-Fetch-Site same-site", with(page, "Sec-Fetch-Site", "same-site"), 403, 403},
		{"Sec-Fetch-Site cross-site", with(page, "Sec-Fetch-Site", "cross-site"), 403, 403},
		{"no cookie", without("Cookie"), 401, 401},
		{"unknown session", with(page, "Cookie", cookieName+"="+strings.Repeat("0", 64)), 401, 401},
		{"cookie without the prefix", with(page, "Cookie", strings.TrimPrefix(page["Cookie"], "__Host-")), 401, 401},
		{"two cookies", with(page, "Cookie", page["Cookie"]+"; "+other["Cookie"]), 401, 401},
		{"wrong token beside a good cookie", with(page, "Authorization", "Bearer x"), 401, 401},
	}
	for _, c := range cases {
		if w := send(h, "GET", "/v1/profile-data", "", c.hdr); w.Code != c.read {
			t.Errorf("%s: GET status %d, want %d (%s)", c.name, w.Code, c.read, w.Body)
		}
		if w := send(h, "DELETE", "/v1/history", "", c.hdr); w.Code != c.destroy {
			t.Errorf("%s: DELETE status %d, want %d (%s)", c.name, w.Code, c.destroy, w.Body)
		}
	}
	for _, target := range []string{"POST /v1/profiles", "POST /v1/profile-data", "GET /v1/session", "DELETE /v1/session"} {
		method, path, _ := strings.Cut(target, " ")
		w := send(h, method, path, "", without("X-Omen-Key"))
		if w.Code != 401 || strings.Contains(w.Body.String(), page["X-Omen-Key"]) {
			t.Errorf("%s without the page key: status %d, body %s", target, w.Code, w.Body)
		}
	}
	for _, method := range []string{"GET", "DELETE"} {
		if w := send(h, method, "/v1/session", "", bearer); w.Code != 401 {
			t.Errorf("%s /v1/session with only a token: status %d", method, w.Code)
		}
	}
	// A header sent twice must not pass on the strength of the good one.
	for _, name := range []string{"Origin", "Sec-Fetch-Site"} {
		r := httptest.NewRequest("DELETE", "/v1/history", nil)
		for k, v := range page {
			r.Header.Set(k, v)
		}
		r.Host = pageHost
		r.Header.Add(name, "http://evil.example")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 403 {
			t.Errorf("second %s: status %d", name, w.Code)
		}
	}
}

func TestSessionTimeouts(t *testing.T) {
	status := func(h http.Handler, page map[string]string) int { return send(h, "GET", "/v1/session", "", page).Code }
	t.Run("idle", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h := newHandler(nil)
			page := login(t, h, fromPage)
			time.Sleep(sessionIdle - time.Second)
			if got := status(h, page); got != 204 {
				t.Errorf("just under the idle limit: status %d", got)
			}
			time.Sleep(sessionIdle)
			if got := status(h, page); got != 401 {
				t.Errorf("at the idle limit: status %d", got)
			}
		})
	})
	t.Run("absolute", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h := newHandler(nil)
			page := login(t, h, fromPage)
			for range 71 {
				time.Sleep(time.Hour)
				if got := status(h, page); got != 204 {
					t.Fatalf("a session in use ended early: status %d", got)
				}
			}
			time.Sleep(time.Hour)
			if got := status(h, page); got != 401 {
				t.Errorf("at the absolute limit: status %d", got)
			}
		})
	})
	t.Run("code", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			redeem := func(h http.Handler, code string) int {
				return send(h, "POST", "/v1/session", `{"code":"`+code+`"}`, fromPage).Code
			}
			old := newHandler(nil)
			early, late := newCode(t), newCode(t)
			time.Sleep(codeLife)
			if got := redeem(old, early); got != 200 {
				t.Errorf("at the limit: status %d", got)
			}
			if got := redeem(old, early); got != 401 {
				t.Errorf("replay at the limit: status %d", got)
			}
			time.Sleep(1)
			if got := redeem(old, late); got != 401 {
				t.Errorf("expired code: status %d", got)
			}
			if got := redeem(old, early); got != 401 {
				t.Errorf("expired replay: status %d", got)
			}

			// A restart forgets which codes were used, so it refuses all from before it.
			before := newCode(t)
			if got := redeem(old, before); got != 200 {
				t.Errorf("before the restart: status %d", got)
			}
			time.Sleep(1)
			restarted := newHandler(nil)
			if got := redeem(restarted, before); got != 401 {
				t.Errorf("a code from before the start: status %d", got)
			}
			if got := redeem(restarted, newCode(t)); got != 200 {
				t.Errorf("a code from after the start: status %d", got)
			}
		})
	})
}

func TestSessionCaps(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := &api{log: slog.New(slog.DiscardHandler), token: testToken, host: pageHost, port: "7666", sessions: newSessions()}
		h := a.handler(allowedHosts(a.port))
		for i := range maxUsedCodes + 1 {
			if got := a.redeem(newCode(t)); got != (i < maxUsedCodes) {
				t.Errorf("code %d: %v", i+1, got)
			}
		}
		time.Sleep(codeLife + 1)
		if !a.redeem(newCode(t)) || len(a.sessions.spent) != 1 {
			t.Errorf("%d used codes kept after they expired", len(a.sessions.spent))
		}

		pages := []map[string]string{}
		for range maxSessions + 1 {
			pages = append(pages, login(t, h, fromPage))
			time.Sleep(time.Second)
		}
		for i, page := range pages {
			want := 204
			if i == 0 {
				want = 401
			}
			if w := send(h, "GET", "/v1/session", "", page); w.Code != want {
				t.Errorf("session %d: status %d, want %d", i, w.Code, want)
			}
		}
		time.Sleep(sessionIdle)
		login(t, h, fromPage)
		if len(a.sessions.live) != 1 {
			t.Errorf("%d sessions kept after they expired", len(a.sessions.live))
		}
	})
}
