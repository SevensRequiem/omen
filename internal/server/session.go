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
	keyHeader       = "X-Omen-Key"
	maxSessions     = 32
	sessionIdle     = 24 * time.Hour
	sessionLifetime = 72 * time.Hour
)

type session struct {
	key           [sha256.Size]byte // digest of the page key
	created, used time.Time
}

// sessions holds the browser logins and the nonces of the codes that started
// them, in memory only: a restart logs everyone out. Ids and keys are kept as
// digests, so there is nothing to replay and lookups leak no prefix by timing.
type sessions struct {
	started time.Time  // with its monotonic reading
	mu      sync.Mutex // guards the maps
	live    map[[sha256.Size]byte]session
	spent   map[[nonceLen]byte]time.Time // used codes and when each was made
}

func newSessions() *sessions {
	return &sessions{started: time.Now(), live: map[[sha256.Size]byte]session{}, spent: map[[nonceLen]byte]time.Time{}}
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

// start drops expired sessions, then the oldest one if there is still no room.
func (s *sessions) start() (id, key string) {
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
	id, key = newSecret(), newSecret()
	s.live[digest(id)] = session{digest(key), now, now}
	return id, key
}

// touch reports whether id is a live session with that page key, and restarts
// its idle time if so.
func (s *sessions) touch(id, key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	k, got := digest(id), digest(key)
	v, ok := s.live[k]
	if !ok {
		return false
	}
	now := wallClock()
	if v.expired(now) {
		delete(s.live, k)
		return false
	}
	if subtle.ConstantTimeCompare(got[:], v.key[:]) != 1 {
		return false
	}
	v.used = now
	s.live[k] = v
	return true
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
	if !a.loggedIn(r) {
		return http.StatusUnauthorized, "not logged in"
	}
	if r.Method != http.MethodGet && r.Header.Get("Origin") != "http://"+a.host {
		return http.StatusForbidden, "missing or wrong origin"
	}
	return 0, ""
}

// isToken is false for everything when there is no token.
func (a *api) isToken(got string) bool {
	return a.token != "" && subtle.ConstantTimeCompare([]byte(got), []byte(a.token)) == 1
}

// loggedIn checks r's session. A cookie counts only on the page's own host,
// from the page itself, and with the page key: browsers send the cookie to
// every port of omen.localhost, but keep the page's storage to its own.
func (a *api) loggedIn(r *http.Request) bool {
	cookies := r.CookiesNamed(cookieName)
	return strings.ToLower(r.Host) == a.host && len(cookies) == 1 &&
		slices.Equal(r.Header.Values("Sec-Fetch-Site"), []string{"same-origin"}) &&
		a.sessions.touch(cookies[0].Value, r.Header.Get(keyHeader))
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
	// Asked again after the body: its sender chooses when that ends, and could
	// have opened the request before the daemon began to stop.
	if !decode(w, r, maxBody, &in) || a.refused(w) {
		return
	}
	if (in.Code == "") == (in.Token == "") {
		writeErr(w, http.StatusBadRequest, "send either a code or a token")
		return
	}
	if !a.isToken(in.Token) && !a.redeem(in.Code) {
		writeErr(w, http.StatusUnauthorized, "that was not accepted")
		return
	}
	a.endSessions(r)
	id, key := a.sessions.start()
	setCookie(w, id, 0)
	writeJSON(w, http.StatusOK, map[string]string{"key": key})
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
