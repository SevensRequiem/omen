package server

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// TokenPath puts the token next to the database it protects.
func TokenPath(dbPath string) string { return filepath.Join(filepath.Dir(dbPath), "token") }

// EnsureToken returns the bearer token in path, creating it (32 random bytes,
// hex) with mode 0600 on first use and tightening a looser file.
func EnsureToken(path string) (string, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", fmt.Errorf("token: %w", err)
	}
	for range 2 {
		b, err := os.ReadFile(path) // #nosec G304 -- the operator's own token path
		if err == nil {
			tok := strings.TrimSpace(string(b))
			if len(tok) != 64 {
				return "", fmt.Errorf("token: %s is not a 64 character token; delete it to make a new one", path)
			}
			if fi, err := os.Stat(path); err == nil && fi.Mode().Perm()&0o077 != 0 {
				if err := os.Chmod(path, 0o600); err != nil {
					return "", fmt.Errorf("token: %w", err)
				}
			}
			return tok, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("token: %w", err)
		}
		raw := make([]byte, 32)
		if _, err := rand.Read(raw); err != nil {
			return "", fmt.Errorf("token: %w", err)
		}
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // #nosec G304 -- the operator's own token path
		if errors.Is(err, fs.ErrExist) {                                      // another serve won the race; read its token
			continue
		}
		if err != nil {
			return "", fmt.Errorf("token: %w", err)
		}
		tok := hex.EncodeToString(raw)
		_, werr := f.WriteString(tok + "\n")
		if cerr := f.Close(); werr == nil {
			werr = cerr
		}
		if werr != nil {
			return "", fmt.Errorf("token: %w", werr)
		}
		return tok, nil
	}
	return "", errors.New("token: could not create or read the token file")
}
