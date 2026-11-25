# omen

Go CLI and loopback JSON service. Oracles are the product. The CLI and `omen serve` are both generated from one registry.

## layout

- `main.go`: calls `cmd.Execute`
- `cmd/`: `root.go` makes one cobra command per registered oracle, with flags, `--json` and recording. `history.go` and `serve.go` are the two non-oracle commands. Nothing oracle-specific belongs here
- `internal/oracle/`: one file per oracle. `oracle.go` holds `Oracle`, `Param`, `Params`, `Envelope`, `Run`, `All`, `Find` and `register`
- `internal/data/`: embedded tables and text (`go:embed`)
- `internal/rng/`: every random draw, from `crypto/rand`
- `internal/history/`: SQLite store (`modernc.org/sqlite`), schema in `schema.sql`
- `internal/server/`: the HTTP API over the registry and history
- `contrib/omen.service`: systemd user unit

## adding an oracle

Add one file in `internal/oracle`:

- a result struct with JSON tags and `Text() string`, which renders the terminal output without a trailing newline
- an `init` that calls `register(Oracle{...})` with `Name`, `Short`, `Long`, `Example`, `Params`, `Positional`, `Variadic`, `Record` and `Cast`

The CLI command, its flags, `--json`, positional arguments and the HTTP route all come from that registration. Don't touch `cmd/` or `internal/server` for a new oracle. Add a row to the README command table.

Rules for `Cast`:

- `Run` rejects unknown parameters and fills defaults before `Cast` sees them. Range checks are `Cast`'s job, through `p.Int(name, lo, hi)` or explicit checks
- bound every count and size inside `Cast`. The HTTP handler calls `Run` with untrusted query strings, so the CLI is not the only caller
- write errors for the person at the keyboard or the HTTP client. `Run` errors reach the client as 400 responses
- `Record: true` for castings: the chance-driven divinations and lots. Plain tools and the moon leave it off

## randomness

Only through `internal/rng` or `crypto/rand`. Never `math/rand`, and never time-based seeds.

## build and test

```
go build -o omen .        # binary is gitignored
go test ./...
```

Tests run oracles through `Find(name)` and then `Run(url.Values{...})`, the same path the CLI and HTTP use.

Gates before committing:

```
gofmt -l .                # must print nothing
go vet ./...
go test ./...
gosec ./...
staticcheck ./...         # when installed
govulncheck ./...         # when installed
```

## service

`omen serve` is a local convenience, not an internet service. `/v1/cast/...` and `/v1/history` need a bearer token (`token` file beside the db, 0600, `crypto/rand`, constant-time compare, never logged). `--addr unix:PATH` serves a 0600 socket in a 0700 directory with no token. Keep the checks in `internal/server` in place when changing routes: token (`auth`), host allowlist, `Origin` and `Sec-Fetch-Site` rejection, GET only (HEAD is 405), query size and value caps, 16 in-flight requests, history limit 100.

The history keeps the newest 10000 rows, and `Run` rejects parameter values over 512 bytes, invalid UTF-8 or control characters, so nothing stored can replay escape sequences to a terminal.

## style

Comments explain why, not what. Keep them lean.

Git identity is the default git config.
