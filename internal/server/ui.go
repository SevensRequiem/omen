package server

import (
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// The web UI is static files in the binary. It holds no secret, and everything
// it does goes through the API like any other client.

//go:embed web
var webFS embed.FS

var contentTypes = map[string]string{
	".css": "text/css; charset=utf-8",
	".js":  "text/javascript; charset=utf-8",
	".svg": "image/svg+xml",
}

type asset struct {
	body  []byte
	ctype string
}

// loadAssets reads the embedded files once. version is a digest of all of
// them, put in every asset URL so a new binary is never paired with a cached
// script or stylesheet from the old one.
func loadAssets() (index string, static map[string]asset) {
	static = map[string]asset{}
	sum := sha256.New()
	err := fs.WalkDir(webFS, "web", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := webFS.ReadFile(p)
		if err != nil {
			return err
		}
		sum.Write([]byte(p))
		sum.Write(b)
		if p == "web/index.html" {
			index = string(b)
		} else {
			static[strings.TrimPrefix(p, "web/")] = asset{b, contentTypes[path.Ext(p)]}
		}
		return nil
	})
	if err != nil {
		panic(err) // the embedded tree is fixed at build time
	}
	version := hex.EncodeToString(sum.Sum(nil))[:12]
	return strings.ReplaceAll(index, "__V__", version), static
}

var indexHTML, staticAssets = loadAssets()

// page serves the UI on one host only, the one the session cookie counts on.
func (a *api) page(w http.ResponseWriter, r *http.Request) {
	if a.host != "" && strings.ToLower(r.Host) != a.host {
		http.Redirect(w, r, "http://"+a.host+"/", http.StatusTemporaryRedirect)
		return
	}
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal error")
		return
	}
	nonce := base64.StdEncoding.EncodeToString(raw)
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self' 'nonce-"+nonce+"'; style-src 'self'; img-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	_, _ = w.Write([]byte(strings.ReplaceAll(indexHTML, "__NONCE__", nonce))) // a failure here is a vanished client
}

func static(w http.ResponseWriter, r *http.Request) {
	a, ok := staticAssets[r.PathValue("file")]
	if !ok {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	h := w.Header()
	h.Set("Content-Type", a.ctype)
	h.Set("Cache-Control", "private, max-age=86400")
	_, _ = w.Write(a.body) // a failure here is a vanished client
}
