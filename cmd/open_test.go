package cmd

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SevensRequiem/omen/internal/server"
)

func TestOpenPrint(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "history.db")
	token, err := server.EnsureToken(server.TokenPath(db))
	if err != nil {
		t.Fatal(err)
	}
	var h http.Handler
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { h.ServeHTTP(w, r) }))
	defer srv.Close()
	addr := srv.Listener.Addr().String()
	h = server.New(nil, slog.New(slog.DiscardHandler), addr, token, "dev")

	// The installed service's settings stand in for flags that aren't given.
	t.Setenv("OMEN_DB", "")
	config := filepath.Join(dir, "config")
	t.Setenv("XDG_CONFIG_HOME", config)
	unit, err := os.ReadFile("../internal/daemon/omen.service")
	if err != nil {
		t.Fatal(err)
	}
	units := filepath.Join(config, "systemd", "user")
	if err := os.MkdirAll(units, 0o700); err != nil {
		t.Fatal(err)
	}
	text := strings.Replace(string(unit), "@EXEC@", `:"/bin/omen" serve --addr "`+addr+`" --db "`+db+`"`, 1)
	if err := os.WriteFile(filepath.Join(units, "omen.service"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	_, port, _ := strings.Cut(addr, ":")
	for _, args := range [][]string{{"--db", db, "--addr", addr}, {}} {
		out, _, err := run(t, append([]string{"open", "--print"}, args...)...)
		if err != nil || !strings.HasPrefix(out, "http://omen.localhost:"+port+"/#code=") {
			t.Errorf("%q: %v %q", args, err, out)
		}
	}
	for flag, value := range map[string]string{"--db": filepath.Join(dir, "other", "h.db"), "--addr": "127.0.0.2:1"} {
		if out, _, err := run(t, "open", "--print", flag, value); err == nil {
			t.Errorf("%s did not win over the unit: %q", flag, out)
		}
	}
	// $OMEN_DB comes before the unit and after the flag.
	t.Setenv("OMEN_DB", filepath.Join(dir, "other", "h.db"))
	if out, _, err := run(t, "open", "--print"); err == nil {
		t.Errorf("$OMEN_DB did not win over the unit: %q", out)
	}
	if out, _, err := run(t, "open", "--print", "--db", db); err != nil {
		t.Errorf("--db did not win over $OMEN_DB: %v %q", err, out)
	}
}
