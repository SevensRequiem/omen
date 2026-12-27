// Package history keeps castings in a local SQLite file shared by the CLI
// and the HTTP service.
package history

import (
	"context"
	"database/sql"
	"database/sql/driver"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/SevensRequiem/omen/internal/oracle"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// maxRows bounds the table: the journal is a convenience, not an archive.
var maxRows = 10000

//go:embed schema.sql
var schema string

// migrations[n] takes a file from user_version n to n+1. Version 0 is an empty
// file, or one from before the schema was versioned.
var migrations = []string{schema}

// createMu keeps createFile's descriptor from closing after another Store in
// this process has opened the same file: a POSIX close drops every lock the
// process holds on it, sqlite's included.
var createMu sync.Mutex

func init() {
	// LIKE and lower() only know ASCII case, and the questions in here aren't all English.
	sqlite.MustRegisterDeterministicScalarFunction("omen_fold", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		s, _ := args[0].(string)
		return strings.ToLower(s), nil
	})
}

type Store struct{ db *sql.DB }

type Entry struct {
	ID     int64           `json:"id"`
	At     time.Time       `json:"at"`
	Oracle string          `json:"oracle"`
	Params url.Values      `json:"params,omitempty"`
	Result json.RawMessage `json:"result"`
	Text   string          `json:"text"`
}

// DefaultPath is $OMEN_DB, else $XDG_DATA_HOME/omen/history.db, else
// ~/.local/share/omen/history.db.
func DefaultPath() (string, error) {
	if p := os.Getenv("OMEN_DB"); p != "" {
		return p, nil
	}
	if d := os.Getenv("XDG_DATA_HOME"); d != "" {
		return filepath.Join(d, "omen", "history.db"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("history path: %w", err)
	}
	return filepath.Join(home, ".local", "share", "omen", "history.db"), nil
}

// Open creates the file if needed. The busy timeout lets the CLI and the
// server write at the same time.
func Open(path string) (*Store, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("history: %w", err)
	}
	dsn := (&url.URL{
		Scheme: "file",
		Path:   abs,
		RawQuery: url.Values{
			// secure_delete zeroes what is removed: birth data and questions must not linger in free pages.
			// temp_store: VACUUM copies the whole file, which must not land in a temporary one.
			"_pragma": {"busy_timeout(5000)", "foreign_keys(1)", "secure_delete(1)", "temp_store(2)"},
			// A transaction that reads before it writes can't wait out another writer unless it locks first.
			"_txlock": {"immediate"},
		}.Encode(),
	}).String()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("history: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o700); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("history: %w", err)
	}
	if err := createFile(abs); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("history: %w", err)
	}
	// Each process holds a few connections at most; the CLI and the server share the file, not a pool.
	db.SetMaxOpenConns(4)
	if err := migrate(db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("history schema: %w", err)
	}
	// WAL is a property of the file, so one connection sets it for all. Busy
	// means another process is in the file, most likely making the same switch;
	// both work in either mode, and the next Open tries again.
	if _, err := db.Exec(`PRAGMA journal_mode(WAL)`); err != nil && !isBusy(err) {
		_ = db.Close()
		return nil, fmt.Errorf("history: %w", err)
	}
	if err := purge(db); err != nil && !isBusy(err) {
		_ = db.Close()
		return nil, fmt.Errorf("history purge: %w", err)
	}
	for _, p := range []string{abs, abs + "-wal", abs + "-shm"} {
		if fi, err := os.Stat(p); err == nil && fi.Mode().Perm()&0o077 != 0 {
			if err := os.Chmod(p, 0o600); err != nil {
				_ = db.Close()
				return nil, fmt.Errorf("history: %w", err)
			}
		}
	}
	return &Store{db}, nil
}

// createFile makes a missing file 0600 up front: sqlite would use the umask,
// and the history holds people's questions.
func createFile(path string) error {
	createMu.Lock()
	defer createMu.Unlock()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) // #nosec G304 -- the operator's own --db / OMEN_DB path
	if errors.Is(err, fs.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return f.Close()
}

func migrate(db *sql.DB) error {
	version := func(q interface{ QueryRow(string, ...any) *sql.Row }) (int, error) {
		var n int
		if err := q.QueryRow(`PRAGMA user_version`).Scan(&n); err != nil {
			return 0, err
		}
		if n < 0 || n > len(migrations) {
			return 0, fmt.Errorf("the database is version %d and this omen knows up to %d; upgrade omen", n, len(migrations))
		}
		return n, nil
	}
	if n, err := version(db); err != nil || n == len(migrations) {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	// Read again under the write lock: another process may have just migrated the file.
	n, err := version(tx)
	if err != nil {
		return err
	}
	for _, m := range migrations[n:] {
		if _, err := tx.Exec(m); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, len(migrations))); err != nil {
		return err
	}
	return tx.Commit()
}

func isBusy(err error) bool {
	var e *sqlite.Error
	return errors.As(err, &e) && e.Code()&0xff == sqlite3.SQLITE_BUSY
}

// purge rebuilds a file from before secure_delete, whose free space still holds
// what was deleted back then. The migration leaves a marker that goes only once
// the rebuild has reached the file, so a busy database is retried by a later Open.
func purge(db *sql.DB) error {
	var pending bool
	if err := db.QueryRow(`SELECT EXISTS (SELECT 1 FROM settings WHERE key = 'vacuum')`).Scan(&pending); err != nil || !pending {
		return err
	}
	if _, err := db.Exec(`VACUUM`); err != nil {
		return err
	}
	// A blocked checkpoint is not an error, only a first column that is not 0.
	var blocked, logged, moved int
	if err := db.QueryRow(`PRAGMA wal_checkpoint(TRUNCATE)`).Scan(&blocked, &logged, &moved); err != nil || blocked != 0 {
		return err
	}
	_, err := db.Exec(`DELETE FROM settings WHERE key = 'vacuum'`)
	return err
}

func (s *Store) Close() error { return s.db.Close() }

// scrub empties the write-ahead log after data is deleted or replaced, since
// the log still holds the pages as they were. The write is committed either
// way, so a caller that has gone doesn't stop it, and when a reader is in the
// way a later checkpoint does it.
func (s *Store) scrub(ctx context.Context) {
	_, _ = s.db.ExecContext(context.WithoutCancel(ctx), `PRAGMA wal_checkpoint(TRUNCATE)`)
}

func (s *Store) Add(ctx context.Context, env oracle.Envelope) (int64, error) {
	params, err := json.Marshal(env.Params)
	if err != nil {
		return 0, fmt.Errorf("history params: %w", err)
	}
	result, err := json.Marshal(env.Result)
	if err != nil {
		return 0, fmt.Errorf("history result: %w", err)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("history add: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx,
		`INSERT INTO readings (at, oracle, params, result, text) VALUES (?, ?, ?, ?, ?)`,
		env.At.UTC().Format(time.RFC3339Nano), env.Oracle, string(params), string(result), env.Result.Text())
	if err != nil {
		return 0, fmt.Errorf("history add: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("history add: %w", err)
	}
	res, err = tx.ExecContext(ctx,
		`DELETE FROM readings WHERE id <= (SELECT id FROM readings ORDER BY id DESC LIMIT 1 OFFSET ?)`, maxRows)
	if err != nil {
		return 0, fmt.Errorf("history trim: %w", err)
	}
	trimmed, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("history trim: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("history add: %w", err)
	}
	if trimmed > 0 {
		s.scrub(ctx)
	}
	return id, nil
}

// Query selects journal entries. Zero values other than Limit match all.
type Query struct {
	Oracle string
	// Text is a literal, case-insensitive substring of the reading's text or
	// of a parameter value.
	Text string
	// Before is an exclusive entry id, for paging back.
	Before int64
	Limit  int
}

// List returns the newest entries first.
func (s *Store) List(ctx context.Context, q Query) ([]Entry, error) {
	if q.Limit < 1 {
		return nil, errors.New("history list: limit must be positive")
	}
	if q.Before == 0 {
		q.Before = math.MaxInt64
	}
	// instr has no wildcards to escape, and json_each undoes the escaping that
	// would hide a quote or an ampersand. A question typed without quotes is
	// stored a word to a value, so the values are joined before looking.
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, at, oracle, params, result, text FROM readings
		 WHERE id < ?1 AND (?2 = '' OR oracle = ?2)
		 AND (?3 = '' OR instr(omen_fold(text), ?3) > 0 OR EXISTS (
			SELECT 1 FROM json_each(readings.params) AS p
			WHERE instr(omen_fold((SELECT group_concat(v.value, ' ') FROM json_each(p.value) AS v)), ?3) > 0))
		 ORDER BY id DESC LIMIT ?4`,
		q.Before, q.Oracle, strings.ToLower(q.Text), q.Limit)
	if err != nil {
		return nil, fmt.Errorf("history list: %w", err)
	}
	defer rows.Close()
	out := []Entry{}
	for rows.Next() {
		var e Entry
		var at, params, result string
		if err := rows.Scan(&e.ID, &at, &e.Oracle, &params, &result, &e.Text); err != nil {
			return nil, fmt.Errorf("history list: %w", err)
		}
		if e.At, err = time.Parse(time.RFC3339Nano, at); err != nil {
			return nil, fmt.Errorf("history entry %d: %w", e.ID, err)
		}
		if err := json.Unmarshal([]byte(params), &e.Params); err != nil {
			return nil, fmt.Errorf("history entry %d: %w", e.ID, err)
		}
		e.Result = json.RawMessage(result)
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("history list: %w", err)
	}
	return out, nil
}

// DeleteReading reports whether the entry existed.
func (s *Store) DeleteReading(ctx context.Context, id int64) (bool, error) {
	n, err := s.deleteReadings(ctx, `DELETE FROM readings WHERE id = ?`, id)
	return n > 0, err
}

// ClearReadings removes every entry and returns how many there were.
func (s *Store) ClearReadings(ctx context.Context) (int64, error) {
	return s.deleteReadings(ctx, `DELETE FROM readings`)
}

func (s *Store) deleteReadings(ctx context.Context, query string, args ...any) (int64, error) {
	res, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, fmt.Errorf("history delete: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("history delete: %w", err)
	}
	s.scrub(ctx)
	return n, nil
}
