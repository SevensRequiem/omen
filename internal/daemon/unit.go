package daemon

import (
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const unitName = "omen.service"

//go:embed omen.service
var unitTemplate string

// Both are replaced by tests, whose own binary is a temporary one. selfExe
// leads to the running file even after its path has gone to another.
var (
	executable = os.Executable
	selfExe    = "/proc/self/exe"
)

// execLine matches what renderUnit writes.
var execLine = regexp.MustCompile(`(?m)^ExecStart=:"(?:[^"\\]|\\.)*" serve --addr "((?:[^"\\]|\\.)*)" --db "((?:[^"\\]|\\.)*)"$`)

// Configured returns the database and address the installed service was given.
// ok is false without a unit, or with one omen did not write.
func Configured() (db, addr string, ok bool) {
	path, err := unitPath()
	if err != nil {
		return "", "", false
	}
	unit, err := os.ReadFile(path) // #nosec G304 -- the user's own unit file
	if err != nil || !ours(unit) {
		return "", "", false
	}
	m := execLine.FindSubmatch(unit)
	if m == nil {
		return "", "", false
	}
	unquote := strings.NewReplacer(`\\`, `\`, `\"`, `"`, `%%`, `%`)
	return unquote.Replace(string(m[2])), unquote.Replace(string(m[1])), true
}

func unitPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("unit path: %w", err)
	}
	return filepath.Join(dir, "systemd", "user", unitName), nil
}

// ours reports whether the unit text starts with the template's marker line.
func ours(unit []byte) bool {
	marker, _, _ := strings.Cut(unitTemplate, "\n")
	first, _, _ := strings.Cut(string(unit), "\n")
	return first == marker
}

// checkOwner refuses to touch a unit somebody else wrote. A missing file is fine.
func checkOwner(path string, force bool) error {
	old, err := os.ReadFile(path) // #nosec G304 -- the user's own unit file
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read unit: %w", err)
	}
	if !force && !ours(old) {
		return fmt.Errorf("%s was not written by omen; use --force to replace or remove it", path)
	}
	return nil
}

// binaryPath is the real path of this program, refused when it will not
// outlive the build that made it.
func binaryPath() (string, error) {
	exe, err := executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err != nil {
		return "", fmt.Errorf("find this binary: %w", err)
	}
	temps := []string{os.TempDir(), "/tmp", "/var/tmp", "/dev/shm", os.Getenv("GOCACHE"), os.Getenv("GOTMPDIR")}
	if cache, err := os.UserCacheDir(); err == nil {
		temps = append(temps, filepath.Join(cache, "go-build"))
	}
	temporary := strings.Contains(exe, "/go-build")
	for _, dir := range temps {
		if dir == "" {
			continue
		}
		if real, err := filepath.EvalSymlinks(dir); err == nil {
			dir = real
		}
		temporary = temporary || within(exe, dir)
	}
	if temporary {
		return "", fmt.Errorf("%s is a temporary build; put omen somewhere lasting (go install, or go build -o) and run it from there", exe)
	}
	return exe, nil
}

// checkReplaced refuses when the file at bin is no longer the program that is
// running: the unit would start another build than the one asking for it.
func checkReplaced(bin string) error {
	mine, err := os.Stat(selfExe)
	if err != nil {
		return fmt.Errorf("find this binary: %w", err)
	}
	if there, err := os.Stat(bin); err != nil || !os.SameFile(there, mine) {
		return fmt.Errorf("%s was replaced while this omen was running; quit, start omen again and install from there", bin)
	}
	return nil
}

func within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
}

// realDB follows symlinks as far as the path exists, so the daemon and the
// clients agree on which directory holds the database and token.
func realDB(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("database path: %w", err)
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		return real, nil
	}
	if dir, err := filepath.EvalSymlinks(filepath.Dir(abs)); err == nil {
		return filepath.Join(dir, filepath.Base(abs)), nil
	}
	return abs, nil
}

// prepareDB creates the data directory and returns the database's real path.
// The whole directory is bound writable into the sandbox, so one that would
// hand over the home directory or the root is refused.
func prepareDB(path string) (string, error) {
	if path == "" {
		return "", errors.New("no database path")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", fmt.Errorf("data directory: %w", err)
	}
	db, err := realDB(path)
	if err != nil {
		return "", err
	}
	if home, err := os.UserHomeDir(); err == nil {
		if real, err := filepath.EvalSymlinks(home); err == nil {
			home = real
		}
		if dir := filepath.Dir(db); within(home, dir) {
			return "", fmt.Errorf("the database needs a directory of its own, not %s: the daemon can write to all of it", dir)
		}
	}
	return db, nil
}

// quote makes s one literal word of a unit setting: no specifiers, no word
// splitting, no escapes of its own.
func quote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, `%`, `%%`).Replace(s) + `"`
}

func renderUnit(bin, db, addr string) (string, error) {
	for _, p := range []string{bin, db} {
		if !utf8.ValidString(p) || strings.ContainsFunc(p, unicode.IsControl) {
			return "", fmt.Errorf("path %q has control characters or is not UTF-8", p)
		}
	}
	dir := filepath.Dir(db)
	// systemd refuses quotes and backslashes in a program name and, unlike
	// ExecStart, BindPaths keeps escapes literally. It reads a colon as the
	// start of a destination.
	for _, p := range []string{bin, dir} {
		if strings.ContainsAny(p, `"'\:`) {
			return "", fmt.Errorf("systemd cannot use a path with quotes, backslashes or colons: %s", p)
		}
	}
	// The leading colon turns off $VARIABLE expansion.
	start := ":" + strings.Join([]string{quote(bin), "serve", "--addr", quote(addr), "--db", quote(db)}, " ")
	return strings.NewReplacer("@EXEC@", start, "@DATA@", quote(dir), "@BIN@", quote(bin)).Replace(unitTemplate), nil
}

// writeUnit replaces the file in one rename, so systemd never sees half of it.
func writeUnit(path, text string) (err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return fmt.Errorf("unit directory: %w", err)
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".omen-*")
	if err != nil {
		return fmt.Errorf("write unit: %w", err)
	}
	defer func() {
		if err != nil {
			_ = f.Close()
			_ = os.Remove(f.Name())
		}
	}()
	if _, err = f.WriteString(text); err == nil {
		err = f.Chmod(0o644)
	}
	if err == nil {
		err = f.Sync()
	}
	if err == nil {
		err = f.Close()
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		return fmt.Errorf("write unit: %w", err)
	}
	return nil
}
