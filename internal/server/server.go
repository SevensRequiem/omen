// Package server exposes the oracle registry and the history as JSON over
// HTTP. Loopback TCP does not identify the caller, so casting and history
// need a bearer token (read from a 0600 file next to the database); a Unix
// socket in a 0700 directory relies on file permissions instead. Host, Origin
// and Sec-Fetch-Site checks keep web pages in the user's browser out. It is a
// local convenience, not a hardened internet service. The web UI at / is
// static files from the binary and uses the same API with the same token.
package server

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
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
)

const (
	maxQueryBytes    = 8 << 10
	maxValuesPerKey  = 1000
	maxHistoryLimit  = 100
	defaultHistLimit = 50
	requestTimeout   = 10 * time.Second
	maxInFlight      = 16
)

type api struct {
	store *history.Store
	log   *slog.Logger
	token string // empty on a Unix socket
}

// New builds the handler. addr is the TCP address the service listens on; its
// host is accepted in the Host header next to the loopback names. An empty
// addr means a Unix socket: no Host check and no token. A nil store disables
// history: the routes answer 404 and casts are not recorded.
func New(store *history.Store, logger *slog.Logger, addr, token string) http.Handler {
	a := &api{store, logger, token}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/{$}", a.list)
	mux.Handle("GET /v1/cast/{oracle}", a.auth(http.HandlerFunc(a.cast)))
	mux.Handle("GET /v1/history", a.auth(http.HandlerFunc(a.history)))
	mux.Handle("GET /v1/profiles", a.auth(http.HandlerFunc(a.profiles)))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /{$}", index)
	mux.HandleFunc("GET /static/{file...}", static)
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) { writeErr(w, http.StatusNotFound, "not found") })
	var hosts map[string]bool
	if addr != "" {
		hosts = allowedHosts(addr)
	}
	return a.logged(inFlight(secure(hosts, limits(deadline(mux)))))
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

func (a *api) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a.token != "" {
			got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
			if !ok || len(got) != len(a.token) || subtle.ConstantTimeCompare([]byte(got), []byte(a.token)) != 1 {
				w.Header().Set("WWW-Authenticate", "Bearer")
				writeErr(w, http.StatusUnauthorized, "missing or wrong bearer token")
				return
			}
		}
		next.ServeHTTP(w, r)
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

func (a *api) logged(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)
		a.log.LogAttrs(r.Context(), slog.LevelInfo, "request",
			slog.String("method", r.Method), slog.String("path", r.URL.Path),
			slog.Int("status", sw.status), slog.Duration("dur", time.Since(start)))
	})
}

func allowedHosts(addr string) map[string]bool {
	host, port, _ := net.SplitHostPort(addr)
	ok := map[string]bool{}
	for _, h := range []string{"localhost", "127.0.0.1", "::1", strings.ToLower(host)} {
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
		site := r.Header.Get("Sec-Fetch-Site")
		switch {
		case r.Method != http.MethodGet:
			h.Set("Allow", "GET")
			writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		case hosts != nil && !hosts[strings.ToLower(r.Host)]:
			writeErr(w, http.StatusForbidden, "forbidden host")
		case r.Header.Get("Origin") != "":
			writeErr(w, http.StatusForbidden, "cross-origin requests are not allowed")
		case site != "" && site != "none" && site != "same-origin":
			writeErr(w, http.StatusForbidden, "cross-site requests are not allowed")
		default:
			next.ServeHTTP(w, r)
		}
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
		next.ServeHTTP(w, r)
	})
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
			a.log.LogAttrs(r.Context(), slog.LevelError, "profile read failed", slog.Any("err", err))
			writeErr(w, http.StatusInternalServerError, "internal error")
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

func (a *api) history(w http.ResponseWriter, r *http.Request) {
	if a.store == nil {
		writeErr(w, http.StatusNotFound, "history is disabled")
		return
	}
	limit := defaultHistLimit
	if s := r.URL.Query().Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > maxHistoryLimit {
			writeErr(w, http.StatusBadRequest, "limit must be a whole number from 1 to "+strconv.Itoa(maxHistoryLimit))
			return
		}
		limit = n
	}
	entries, err := a.store.List(r.Context(), history.Query{Oracle: r.URL.Query().Get("oracle"), Limit: limit})
	if err != nil {
		a.log.LogAttrs(r.Context(), slog.LevelError, "history read failed", slog.Any("err", err))
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, entries)
}

// profiles lists the saved profile names; the birth data stays behind cast.
func (a *api) profiles(w http.ResponseWriter, r *http.Request) {
	if a.store == nil {
		writeErr(w, http.StatusNotFound, "history is disabled")
		return
	}
	saved, err := a.store.Profiles(r.Context())
	if err != nil {
		a.log.LogAttrs(r.Context(), slog.LevelError, "profile list failed", slog.Any("err", err))
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	names := []string{}
	for _, p := range saved {
		names = append(names, p.Name)
	}
	writeJSON(w, http.StatusOK, names)
}

// Serve listens on addr until ctx is cancelled, then drains in-flight
// requests. addr is host:port, or unix:PATH for a socket. token is required
// for TCP and ignored for a socket.
func Serve(ctx context.Context, addr string, store *history.Store, logger *slog.Logger, token string) error {
	var ln net.Listener
	var handler http.Handler
	if path, ok := strings.CutPrefix(addr, "unix:"); ok {
		var err error
		if ln, err = listenUnix(path); err != nil {
			return err
		}
		handler = New(store, logger, "", "")
	} else {
		if token == "" {
			return errors.New("serve: a TCP listener needs a token")
		}
		var err error
		if ln, err = net.Listen("tcp", addr); err != nil {
			return err
		}
		host, _, _ := net.SplitHostPort(addr)
		if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
			logger.Warn("listening on a non-loopback address: anyone who can reach it and holds the token can cast and read the history", slog.String("addr", addr))
		}
		_, port, _ := net.SplitHostPort(ln.Addr().String())
		handler = New(store, logger, net.JoinHostPort(host, port), token)
	}
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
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
