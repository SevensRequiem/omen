// Package history keeps castings in a local SQLite file shared by the CLI
// and the HTTP service.
package history

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/SevensRequiem/omen/internal/oracle"
	_ "modernc.org/sqlite"
)

// maxRows bounds the table: the journal is a convenience, not an archive.
var maxRows = 10000

//go:embed schema.sql
var schema string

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
		RawQuery: url.Values{"_pragma": {
			"busy_timeout(5000)", "journal_mode(WAL)", "foreign_keys(1)",
		}}.Encode(),
	}).String()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("history: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o700); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("history: %w", err)
	}
	// The file is created 0600 up front: sqlite would use the umask, and the history holds people's questions.
	f, err := os.OpenFile(abs, os.O_CREATE|os.O_RDONLY, 0o600) // #nosec G304 -- the operator's own --db / OMEN_DB path
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("history: %w", err)
	}
	_ = f.Close()
	// Each process holds a few connections at most; the CLI and the server share the file, not a pool.
	db.SetMaxOpenConns(4)
	if _, err := db.Exec(schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("history schema: %w", err)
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

func (s *Store) Close() error { return s.db.Close() }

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
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM readings WHERE id <= (SELECT id FROM readings ORDER BY id DESC LIMIT 1 OFFSET ?)`, maxRows); err != nil {
		return 0, fmt.Errorf("history trim: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("history add: %w", err)
	}
	return id, nil
}

// List returns the newest entries first. An empty oracleName matches all.
func (s *Store) List(ctx context.Context, oracleName string, limit int) ([]Entry, error) {
	if limit < 1 {
		return nil, errors.New("history list: limit must be positive")
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, at, oracle, params, result, text FROM readings
		 WHERE (? = '' OR oracle = ?) ORDER BY id DESC LIMIT ?`,
		oracleName, oracleName, limit)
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
