package server

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	cookieName      = "__Host-omen"
	maxCodes        = 16
	codeLife        = time.Minute
	maxSessions     = 32
	sessionIdle     = 24 * time.Hour
	sessionLifetime = 72 * time.Hour
)

type session struct {
	csrf          string
	created, used time.Time
}

// sessions holds the browser logins and the one-time codes that start them, in
// memory only: a restart logs everyone out. Both are keyed by digest, so the
// maps hold nothing that could be replayed and lookups leak no prefix by timing.
type sessions struct {
	mu    sync.Mutex // guards the maps
	live  map[[sha256.Size]byte]session
	codes map[[sha256.Size]byte]time.Time // when each expires
}

func newSessions() *sessions {
	return &sessions{live: map[[sha256.Size]byte]session{}, codes: map[[sha256.Size]byte]time.Time{}}
}

// wallClock drops the monotonic reading, which stands still while the machine
// sleeps and would stretch every limit here.
func wallClock() time.Time { return time.Now().Round(0) }

func digest(secret string) [sha256.Size]byte { return sha256.Sum256([]byte(secret)) }

func newSecret() string {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		panic("crypto/rand failed: " + err.Error())
	}
	return hex.EncodeToString(raw)
}

func (s session) expired(now time.Time) bool {
	return now.Sub(s.used) >= sessionIdle || now.Sub(s.created) >= sessionLifetime
}

// newCode reports false when maxCodes are waiting to be used.
func (s *sessions) newCode() (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := wallClock()
	for k, expires := range s.codes {
		if !now.Before(expires) {
			delete(s.codes, k)
		}
	}
	if len(s.codes) >= maxCodes {
		return "", false
	}
	code := newSecret()
	s.codes[digest(code)] = now.Add(codeLife)
	return code, true
}

// redeem uses a code up, valid or not.
func (s *sessions) redeem(code string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := digest(code)
	expires, ok := s.codes[k]
	delete(s.codes, k)
	return ok && wallClock().Before(expires)
}

// start drops expired sessions, then the oldest one if there is still no room.
func (s *sessions) start() (id, csrf string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := wallClock()
	var oldest [sha256.Size]byte
	for k, v := range s.live {
		if v.expired(now) {
			delete(s.live, k)
		} else if o, ok := s.live[oldest]; !ok || v.created.Before(o.created) {
			oldest = k
		}
	}
	if len(s.live) >= maxSessions {
		delete(s.live, oldest)
	}
	id, csrf = newSecret(), newSecret()
	s.live[digest(id)] = session{csrf, now, now}
	return id, csrf
}

// touch returns the CSRF token of a live session and restarts its idle time.
func (s *sessions) touch(id string) (csrf string, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := digest(id)
	v, ok := s.live[k]
	if !ok {
		return "", false
	}
	now := wallClock()
	if v.expired(now) {
		delete(s.live, k)
		return "", false
	}
	v.used = now
	s.live[k] = v
	return v.csrf, true
}

func (s *sessions) end(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.live, digest(id))
}

// access is who may use a route. The zero value is private, so a route that
// doesn't say is closed.
type access int

const (
	private     access = iota // the bearer token or a session
	public                    // anyone who passes secure
	bearerOnly                // the bearer token
	sessionOnly               // a session
)

// admit decides whether r may use a route, and returns the refusal to send
// when it may not. Status 0 lets it through.
func (a *api) admit(need access, r *http.Request) (status int, msg string) {
	if need == public || a.host == "" {
		return 0, ""
	}
	// A bad Authorization header is refused even beside a good cookie.
	if auth := r.Header.Get("Authorization"); auth != "" && need != sessionOnly {
		if got, ok := strings.CutPrefix(auth, "Bearer "); ok && a.isToken(got) {
			return 0, ""
		}
		return http.StatusUnauthorized, "wrong bearer token"
	}
	if need == bearerOnly {
		return http.StatusUnauthorized, "this needs the bearer token"
	}
	csrf, ok := a.session(r)
	if !ok {
		return http.StatusUnauthorized, "not logged in"
	}
	if r.Method == http.MethodGet {
		return 0, ""
	}
	if r.Header.Get("Origin") != "http://"+a.host {
		return http.StatusForbidden, "missing or wrong origin"
	}
	if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-CSRF-Token")), []byte(csrf)) != 1 {
		return http.StatusForbidden, "missing or wrong CSRF token"
	}
	return 0, ""
}

// isToken is false for everything when there is no token.
func (a *api) isToken(got string) bool {
	return a.token != "" && subtle.ConstantTimeCompare([]byte(got), []byte(a.token)) == 1
}

// session returns the CSRF token of the session r's cookie names. A cookie
// counts only on the page's own host and from the page itself: other programs
// on this machine serve pages from localhost too, on other ports.
func (a *api) session(r *http.Request) (csrf string, ok bool) {
	cookies := r.CookiesNamed(cookieName)
	if strings.ToLower(r.Host) != a.host || len(cookies) != 1 ||
		!slices.Equal(r.Header.Values("Sec-Fetch-Site"), []string{"same-origin"}) {
		return "", false
	}
	return a.sessions.touch(cookies[0].Value)
}

func (a *api) newCode(w http.ResponseWriter, _ *http.Request) {
	code, ok := a.sessions.newCode()
	if !ok {
		writeErr(w, http.StatusTooManyRequests, "too many unused codes; wait a minute")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"code": code})
}

func (a *api) login(w http.ResponseWriter, r *http.Request) {
	if strings.ToLower(r.Host) != a.host || r.Header.Get("Origin") != "http://"+a.host {
		writeErr(w, http.StatusForbidden, "log in from the page at http://"+a.host+"/")
		return
	}
	var in struct {
		Code  string `json:"code"`
		Token string `json:"token"`
	}
	if !decode(w, r, maxBody, &in) {
		return
	}
	if (in.Code == "") == (in.Token == "") {
		writeErr(w, http.StatusBadRequest, "send either a code or a token")
		return
	}
	if !a.isToken(in.Token) && !a.sessions.redeem(in.Code) {
		writeErr(w, http.StatusUnauthorized, "that was not accepted")
		return
	}
	a.endSessions(r)
	id, csrf := a.sessions.start()
	setCookie(w, id, 0)
	writeJSON(w, http.StatusOK, map[string]string{"csrf": csrf})
}

func (a *api) sessionInfo(w http.ResponseWriter, r *http.Request) {
	csrf, ok := a.session(r)
	if !ok { // it ended since admit looked
		writeErr(w, http.StatusUnauthorized, "not logged in")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"csrf": csrf})
}

func (a *api) logout(w http.ResponseWriter, r *http.Request) {
	a.endSessions(r)
	setCookie(w, "", -1)
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) endSessions(r *http.Request) {
	for _, c := range r.CookiesNamed(cookieName) {
		a.sessions.end(c.Value)
	}
}

func setCookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: value, Path: "/", MaxAge: maxAge,
		Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode,
	})
}
