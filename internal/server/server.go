// Package server exposes the oracle registry, the profiles and the history as
// JSON over HTTP. Loopback TCP does not identify the caller, so everything
// personal needs a bearer token (read from a 0600 file next to the database) or
// a browser session started with it; a Unix socket in a 0700 directory relies
// on file permissions instead. Host, Origin and Sec-Fetch-Site checks keep
// other web pages in the user's browser out. It is a local convenience, not a
// hardened internet service. The web UI at / is static files from the binary
// and uses the same API.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/SevensRequiem/omen/internal/history"
	"github.com/SevensRequiem/omen/internal/oracle"
	"github.com/SevensRequiem/omen/internal/places"
)

const (
	maxQueryBytes    = 8 << 10
	maxValuesPerKey  = 1000
	maxBody          = 64 << 10
	maxImportBody    = 1 << 20
	maxHistoryLimit  = 100
	defaultHistLimit = 50
	maxPlaces        = 10
	requestTimeout   = 10 * time.Second
	maxInFlight      = 16
)

type api struct {
	store    *history.Store
	log      *slog.Logger
	token    string
	version  string
	host     string // the page's host and port; empty on a Unix socket, which needs no login
	sessions *sessions
}

type route struct {
	pattern string // method and path
	need    access
	handler http.HandlerFunc
}

// New builds the handler. addr is the TCP address the service listens on; its
// host is accepted in the Host header next to the loopback names. An empty
// addr means a Unix socket: no Host check, no token and no sessions. A nil
// store disables history and profiles: the routes answer 404 and casts are not
// recorded.
func New(store *history.Store, logger *slog.Logger, addr, token, version string) http.Handler {
	a := &api{store: store, log: logger, token: token, version: version, sessions: newSessions()}
	var hosts map[string]bool
	if addr != "" {
		_, port, _ := net.SplitHostPort(addr)
		a.host = net.JoinHostPort("omen.localhost", port)
		hosts = allowedHosts(addr)
	}
	return a.handler(hosts)
}

// handler puts the checks in front of the routes. The order matters: the
// request is counted, then refused by what it claims to be, and only then
// parsed, matched to a route and checked for a login.
func (a *api) handler(hosts map[string]bool) http.Handler {
	mux := http.NewServeMux()
	methods := map[string][]string{}
	for _, rt := range a.routes() {
		mux.HandleFunc(rt.pattern, a.gate(rt.need, rt.handler))
		method, path, _ := strings.Cut(rt.pattern, " ")
		methods[path] = append(methods[path], method)
	}
	for path, allowed := range methods {
		mux.HandleFunc(path, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Allow", strings.Join(allowed, ", "))
			writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		})
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) { writeErr(w, http.StatusNotFound, "not found") })
	return a.logged(mux, inFlight(secure(hosts, limits(deadline(mux)))))
}

func (a *api) routes() []route {
	routes := []route{
		{"GET /{$}", public, a.page},
		{"GET /static/{file...}", public, static},
		{"GET /healthz", public, a.health},
		{"GET /v1/{$}", public, a.list},
		{"GET /v1/cast/{oracle}", private, a.cast},
		{"GET /v1/places", private, a.places},
		{"GET /v1/history", private, a.stored(a.history)},
		{"DELETE /v1/history", private, a.stored(a.clearHistory)},
		{"DELETE /v1/history/{id}", private, a.stored(a.deleteReading)},
		{"GET /v1/profiles", private, a.stored(a.profileNames)},
		{"POST /v1/profiles", private, a.stored(a.createProfile)},
		{"GET /v1/profiles/{name}", private, a.stored(a.getProfile)},
		{"PUT /v1/profiles/{name}", private, a.stored(a.updateProfile)},
		{"DELETE /v1/profiles/{name}", private, a.stored(a.deleteProfile)},
		{"PUT /v1/default-profile", private, a.stored(a.setDefaultProfile)},
		{"GET /v1/profile-data", private, a.stored(a.exportProfiles)},
		{"POST /v1/profile-data", private, a.stored(a.importProfiles)},
	}
	if a.host != "" {
		routes = append(routes,
			route{"POST /v1/code", bearerOnly, a.newCode},
			route{"POST /v1/session", public, a.login}, // checks the host, the origin and the secret itself
			route{"GET /v1/session", sessionOnly, a.sessionInfo},
			route{"DELETE /v1/session", sessionOnly, a.logout})
	}
	return routes
}

func (a *api) gate(need access, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if status, msg := a.admit(need, r); status != 0 {
			if status == http.StatusUnauthorized {
				w.Header().Set("WWW-Authenticate", "Bearer")
			}
			writeErr(w, status, msg)
			return
		}
		next(w, r)
	}
}

func (a *api) stored(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if a.store == nil {
			writeErr(w, http.StatusNotFound, "history is disabled")
			return
		}
		next(w, r)
	}
}

func deadline(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
		defer cancel()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// inFlight sheds load instead of queueing: every request holds memory.
func inFlight(next http.Handler) http.Handler {
	sem := make(chan struct{}, maxInFlight)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case sem <- struct{}{}:
			defer func() { <-sem }()
			next.ServeHTTP(w, r)
		default:
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			writeErr(w, http.StatusServiceUnavailable, "busy")
		}
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

// logged records the route a request matches rather than its path, which can
// hold a profile's name, even in one that is refused or not found.
func (a *api) logged(mux *http.ServeMux, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		_, pattern := mux.Handler(r)
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)
		a.log.LogAttrs(r.Context(), slog.LevelInfo, "request",
			slog.String("method", r.Method), slog.String("route", pattern),
			slog.Int("status", sw.status), slog.Duration("dur", time.Since(start)))
	})
}

func allowedHosts(addr string) map[string]bool {
	host, port, _ := net.SplitHostPort(addr)
	ok := map[string]bool{}
	for _, h := range []string{"omen.localhost", "localhost", "127.0.0.1", "::1", strings.ToLower(host)} {
		if h != "" {
			ok[net.JoinHostPort(h, port)] = true
		}
	}
	return ok
}

// secure sets the response headers and blocks cross-site and DNS-rebinding
// requests before anything is read or cast.
func secure(hosts map[string]bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Type", "application/json; charset=utf-8")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Cache-Control", "no-store")
		h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		h.Set("Referrer-Policy", "no-referrer")
		switch r.Method {
		case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete:
		default:
			h.Set("Allow", "GET, POST, PUT, DELETE")
			writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		for _, name := range []string{"X-Http-Method-Override", "X-Method-Override", "X-Http-Method"} {
			if len(r.Header.Values(name)) > 0 {
				writeErr(w, http.StatusBadRequest, "method override headers are not allowed")
				return
			}
		}
		host := strings.ToLower(r.Host)
		if hosts != nil && !hosts[host] {
			writeErr(w, http.StatusForbidden, "forbidden host")
			return
		}
		for _, origin := range r.Header.Values("Origin") {
			// No page is served over a Unix socket, so there no origin is right.
			if hosts == nil || origin != "http://"+host {
				writeErr(w, http.StatusForbidden, "cross-origin requests are not allowed")
				return
			}
		}
		// Following a link to the page is harmless: it is static, and its own requests are same-origin.
		opensPage := r.Method == http.MethodGet && r.URL.Path == "/" &&
			r.Header.Get("Sec-Fetch-Mode") == "navigate" && r.Header.Get("Sec-Fetch-Dest") == "document"
		for _, site := range r.Header.Values("Sec-Fetch-Site") {
			if site != "none" && site != "same-origin" && !opensPage {
				writeErr(w, http.StatusForbidden, "cross-site requests are not allowed")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func limits(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(r.URL.RawQuery) > maxQueryBytes {
			writeErr(w, http.StatusRequestURITooLong, "query string too long")
			return
		}
		q, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "malformed query string")
			return
		}
		for _, vals := range q {
			if len(vals) > maxValuesPerKey {
				writeErr(w, http.StatusBadRequest, "too many values for one parameter")
				return
			}
		}
		if r.ContentLength != 0 { // -1 is a body of unknown length
			if ct, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || ct != "application/json" {
				writeErr(w, http.StatusUnsupportedMediaType, "a request body must be application/json")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// decode reads one JSON value of at most limit bytes into v, and answers the
// request itself when it reports false. The decoder's errors quote the body
// and Go's type names, so they are not passed on.
func decode(w http.ResponseWriter, r *http.Request, limit int64, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	dec.DisallowUnknownFields()
	err := dec.Decode(v)
	if err == nil {
		if _, err = dec.Token(); err == io.EOF {
			return true
		}
	}
	if tooLarge := (*http.MaxBytesError)(nil); errors.As(err, &tooLarge) {
		writeErr(w, http.StatusRequestEntityTooLarge, "request body too large")
	} else {
		writeErr(w, http.StatusBadRequest, "the body is not the JSON this route takes")
	}
	return false
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v) // a failure here is a vanished client; the status is already sent
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	w.WriteHeader(status)
	b, _ := json.Marshal(map[string]string{"error": msg})
	_, _ = w.Write(append(b, '\n'))
}

func (a *api) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "version": a.version})
}

type paramInfo struct {
	Name    string `json:"name"`
	Default string `json:"default"`
	Usage   string `json:"usage"`
	Bool    bool   `json:"bool"`
}

type oracleInfo struct {
	Name       string      `json:"name"`
	Aliases    []string    `json:"aliases"`
	Short      string      `json:"short"`
	Params     []paramInfo `json:"params"`
	Positional string      `json:"positional"`
	Variadic   bool        `json:"variadic"`
	Record     bool        `json:"record"`
}

func (a *api) list(w http.ResponseWriter, _ *http.Request) {
	out := []oracleInfo{}
	for _, o := range oracle.All() {
		info := oracleInfo{Name: o.Name, Aliases: o.Aliases, Short: o.Short, Params: []paramInfo{}, Positional: o.Positional, Variadic: o.Variadic, Record: o.Record}
		if info.Aliases == nil {
			info.Aliases = []string{}
		}
		for _, p := range o.Params {
			info.Params = append(info.Params, paramInfo{p.Name, p.Default, p.Usage, p.Bool})
		}
		out = append(out, info)
	}
	writeJSON(w, http.StatusOK, out)
}

type casting struct {
	ID *int64 `json:"id,omitempty"`
	oracle.Envelope
	// Text is the terminal rendering, as history entries carry it.
	Text string `json:"text"`
}

func (a *api) cast(w http.ResponseWriter, r *http.Request) {
	o, ok := oracle.Find(r.PathValue("oracle"))
	if !ok {
		writeErr(w, http.StatusNotFound, "unknown oracle")
		return
	}
	q := r.URL.Query()
	if a.store != nil {
		if err := a.store.ApplyProfile(r.Context(), o, q); errors.Is(err, history.ErrNoProfile) {
			writeErr(w, http.StatusBadRequest, "no such profile")
			return
		} else if err != nil {
			a.storeErr(w, r, "profile read", err)
			return
		}
	}
	reading, err := o.Run(q)
	if err != nil {
		// Run's errors are omen's own validation messages about the caller's input.
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	out := casting{Envelope: reading, Text: reading.Result.Text()}
	if o.Record && a.store != nil {
		if id, err := a.store.Add(r.Context(), reading); err != nil {
			a.log.LogAttrs(r.Context(), slog.LevelWarn, "history write failed", slog.String("oracle", o.Name), slog.Any("err", err))
		} else {
			out.ID = &id
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *api) places(w http.ResponseWriter, r *http.Request) {
	type labelled struct {
		places.Place
		Label string `json:"label"`
	}
	out := []labelled{}
	for _, p := range places.Search(r.URL.Query().Get("q"), maxPlaces) {
		out = append(out, labelled{p, p.String()})
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *api) history(w http.ResponseWriter, r *http.Request) {
	in := r.URL.Query()
	number := func(name string, def, hi int64) (int64, bool) {
		s := in.Get(name)
		if s == "" {
			return def, true
		}
		n, err := strconv.ParseInt(s, 10, 64)
		return n, err == nil && n >= 1 && n <= hi
	}
	limit, ok := number("limit", defaultHistLimit, maxHistoryLimit)
	if !ok {
		writeErr(w, http.StatusBadRequest, "limit must be a whole number from 1 to "+strconv.Itoa(maxHistoryLimit))
		return
	}
	before, ok := number("before", 0, math.MaxInt64)
	if !ok {
		writeErr(w, http.StatusBadRequest, "before must be the id of an entry")
		return
	}
	entries, err := a.store.List(r.Context(), history.Query{Oracle: in.Get("oracle"), Text: in.Get("q"), Before: before, Limit: int(limit)})
	if err != nil {
		a.storeErr(w, r, "history read", err)
		return
	}
	writeJSON(w, http.StatusOK, entries)
}

func (a *api) deleteReading(w http.ResponseWriter, r *http.Request) {
	var found bool
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err == nil {
		if found, err = a.store.DeleteReading(r.Context(), id); err != nil {
			a.storeErr(w, r, "history delete", err)
			return
		}
	}
	if !found {
		writeErr(w, http.StatusNotFound, "no such entry")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) clearHistory(w http.ResponseWriter, r *http.Request) {
	if _, err := a.store.ClearReadings(r.Context()); err != nil {
		a.storeErr(w, r, "history clear", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Serve listens on addr until ctx is cancelled, then drains in-flight
// requests. addr is a loopback host:port, or unix:PATH for a socket. token is
// required for TCP and ignored for a socket.
func Serve(ctx context.Context, addr string, store *history.Store, logger *slog.Logger, token, version string) error {
	var ln net.Listener
	var handler http.Handler
	if path, ok := strings.CutPrefix(addr, "unix:"); ok {
		var err error
		if ln, err = listenUnix(path); err != nil {
			return err
		}
		handler = New(store, logger, "", "", version)
	} else {
		if token == "" {
			return errors.New("serve: a TCP listener needs a token")
		}
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return fmt.Errorf("serve: %w", err)
		}
		if host == "localhost" {
			host = "127.0.0.1" // not left to the resolver, which could answer anything
		}
		if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
			return fmt.Errorf("serve: %s is not a loopback address; omen only listens on this machine, such as on 127.0.0.1:7666", addr)
		}
		if ln, err = net.Listen("tcp", net.JoinHostPort(host, port)); err != nil {
			return err
		}
		_, port, _ = net.SplitHostPort(ln.Addr().String())
		handler = New(store, logger, net.JoinHostPort(host, port), token, version)
	}
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
		// Otherwise net/http answers OPTIONS * itself, around every check.
		DisableGeneralOptionsHandler: true,
	}
	logger.Info("listening", slog.String("addr", ln.Addr().String()), slog.Bool("history", store != nil))
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	shut, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shut); err != nil {
		return err
	}
	if err := <-errc; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// listenUnix makes the socket reachable by this user only. Closing the
// listener unlinks it.
func listenUnix(path string) (net.Listener, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if fi, err := os.Stat(dir); err != nil {
		return nil, err
	} else if fi.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("socket directory %s must not be accessible to group or others (chmod 700)", dir)
	}
	if fi, err := os.Lstat(path); err == nil {
		if fi.Mode()&os.ModeSocket == 0 {
			return nil, fmt.Errorf("%s exists and is not a socket", path)
		}
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		_ = ln.Close()
		return nil, err
	}
	return ln, nil
}
