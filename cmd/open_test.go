package cmd

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SevensRequiem/omen/internal/server"
)

func TestOpenPrint(t *testing.T) {
	db := filepath.Join(t.TempDir(), "history.db")
	if _, err := server.EnsureToken(server.TokenPath(db)); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"code":"c0de"}`))
	}))
	defer srv.Close()
	out, _, err := run(t, "open", "--print", "--db", db, "--addr", srv.Listener.Addr().String())
	if err != nil || !strings.HasPrefix(out, "http://omen.localhost:") || !strings.HasSuffix(out, "/#code=c0de\n") {
		t.Fatal(err, out)
	}
}
