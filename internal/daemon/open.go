package daemon

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/SevensRequiem/omen/internal/server"
)

const installHint = "run `omen daemon install`"

// PageURL returns the address that signs a browser in, once, within a minute.
// The token stays here: the daemon first proves that it holds it too, and the
// code is signed with it.
func PageURL(ctx context.Context, dbPath, addr string) (string, error) {
	addr, port, err := checkAddr(addr)
	if err != nil {
		return "", err
	}
	db, err := realDB(dbPath)
	if err != nil {
		return "", err
	}
	raw, err := os.ReadFile(server.TokenPath(db)) // #nosec G304 -- the operator's own token path
	if errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("no token beside %s, so no daemon has run on it: %s", db, installHint)
	}
	if err != nil {
		return "", fmt.Errorf("read token: %w", err)
	}
	token := strings.TrimSpace(string(raw))
	if len(token) != 64 { // anyone could answer for an empty one
		return "", fmt.Errorf("%s does not hold a token; delete it and %s", server.TokenPath(db), installHint)
	}
	if err := checkProof(ctx, token, addr, port); err != nil {
		return "", err
	}
	code, err := server.NewCode(token, port)
	if err != nil {
		return "", fmt.Errorf("sign in: %w", err)
	}
	u := url.URL{Scheme: "http", Host: net.JoinHostPort("omen.localhost", port), Path: "/", Fragment: "code=" + code}
	return u.String(), nil
}

// checkProof fails unless whatever answers on addr holds the token.
func checkProof(ctx context.Context, token, addr, port string) error {
	challenge := make([]byte, 32)
	if _, err := rand.Read(challenge); err != nil {
		return fmt.Errorf("sign in: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/v1/proof?challenge="+hex.EncodeToString(challenge), nil)
	if err != nil {
		return fmt.Errorf("sign in: %w", err)
	}
	res, err := client.Do(req)
	// Only a refused connection means nothing is there. Installing over a busy
	// daemon would stop it, ending every session and freeing its port.
	if errors.Is(err, syscall.ECONNREFUSED) {
		return fmt.Errorf("no daemon answering at %s: %s (%w)", addr, installHint, err)
	}
	if err != nil {
		return fmt.Errorf("something listens at %s but did not answer: it may be busy, so try again or check `omen daemon status` (%w)", addr, err)
	}
	defer func() { _ = res.Body.Close() }()
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return fmt.Errorf("the daemon at %s is an older build: %s", addr, installHint)
	default:
		return fmt.Errorf("sign in: %s answered with status %d", addr, res.StatusCode)
	}
	var body struct {
		Proof string `json:"proof"`
	}
	if json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&body) != nil ||
		!hmac.Equal([]byte(body.Proof), []byte(server.Proof(token, port, challenge))) {
		return fmt.Errorf("what answers at %s does not hold this database's token: it serves another database (see --db) or is not your omen", addr)
	}
	return nil
}

// OpenPage opens the web page, signed in, in the desktop's browser. Every user
// can read process arguments, so the browser gets a private file that leads to
// the address instead of the address.
func OpenPage(ctx context.Context, dbPath, addr string) error {
	page, err := PageURL(ctx, dbPath, addr)
	if err != nil {
		return err
	}
	file, err := writeRedirect(dbPath, page)
	if err != nil {
		return fmt.Errorf("open the browser (`omen open --print` shows the address): %w", err)
	}
	if _, err := run(ctx, "xdg-open", file); err != nil {
		_ = os.Remove(file)
		return fmt.Errorf("open the browser (`omen open --print` shows the address): %w", err)
	}
	return nil
}

func writeRedirect(dbPath, page string) (path string, err error) {
	dir := filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), "omen")
	if !filepath.IsAbs(dir) { // unset
		db, err := realDB(dbPath)
		if err != nil {
			return "", err
		}
		dir = filepath.Join(filepath.Dir(db), "run")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil { // #nosec G703 -- the user's own runtime directory
		return "", err
	}
	if fi, err := os.Lstat(dir); err != nil { // #nosec G703 -- the user's own runtime directory
		return "", err
	} else if !fi.IsDir() {
		return "", fmt.Errorf("%s is not a directory", dir)
	} else if fi.Mode().Perm() != 0o700 {
		if err := os.Chmod(dir, 0o700); err != nil { // #nosec G302 G703 -- a directory needs its x bit; the user's own runtime directory
			return "", err
		}
	}
	// Their codes are spent or about to expire. ReadDir, as the path may hold glob characters.
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "open-") && strings.HasSuffix(e.Name(), ".html") {
			_ = os.Remove(filepath.Join(dir, e.Name())) // #nosec G703 -- a name just listed in the user's own directory
		}
	}
	f, err := os.CreateTemp(dir, "open-*.html") // 0600
	if err != nil {
		return "", err
	}
	to := html.EscapeString(page)
	_, err = fmt.Fprintf(f, `<!doctype html><meta charset="utf-8"><meta name="referrer" content="no-referrer"><meta http-equiv="refresh" content="0;url=%s"><title>omen</title><a href="%s">open omen</a>`+"\n", to, to)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(f.Name()) // #nosec G703 -- the file made above
		return "", err
	}
	return f.Name(), nil
}
