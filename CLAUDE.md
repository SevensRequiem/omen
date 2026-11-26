# omen

Go CLI and loopback JSON service. Oracles are the product. The CLI and `omen serve` are both generated from one registry.

## layout

- `main.go`: calls `cmd.Execute`
- `cmd/`: `root.go` makes one cobra command per registered oracle, with flags, `--json` and recording. `history.go`, `profile.go` and `serve.go` are the non-oracle commands. `cast` in `root.go` is the one path from parameters to a reading for the CLI and the TUI. Nothing oracle-specific belongs here
- `internal/oracle/`: one file per oracle. `oracle.go` holds `Oracle`, `Param`, `Params`, `Envelope`, `Run`, `All`, `Find` and `register`
- `internal/data/`: embedded tables and text (`go:embed`)
- `internal/rng/`: every random draw, from `crypto/rand`
- `internal/history/`: SQLite store (`modernc.org/sqlite`), schema in `schema.sql`. Also holds the profiles table
- `internal/tui/`: the full-screen interface a bare `omen` opens on a terminal. `model.go` is pure state, keys and rendering, generated from the registry like the other front ends; `term_linux.go` owns raw mode through `golang.org/x/sys/unix` (no TUI library) and must restore the terminal on every exit path
- `internal/server/`: the HTTP API over the registry and history, and the web UI in `web/` (embedded, served at `/` and `/static/`)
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

Astronomy lives beside the oracles: `moon_ephemeris.go` (Sun, Moon), `planets.go`, `chart.go` (placements, aspects, houses, birth parameters shared by `natal` and `transits`).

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

## profiles

A profile is a named `url.Values` of natal parameters in the `profiles` table (`omen profile set|list|rm`, at most 100). An oracle opts in by declaring a `profile` param. Both front ends call `Store.ApplyProfile` before `Run`, which swaps the name for the saved values without overriding anything given. With no name and no positional value (the birth date) it uses the default profile: the one set by `omen profile default`, else the only one saved. A typed date never picks up the default. `Cast` never looks profiles up; one that reaches it means there was no store, and it says so. `GET /v1/profiles` returns names only, behind the token. Birth data is personal: keep it out of logs and out of the journal.

## web ui

Raw HTML, CSS and JS in `internal/server/web`, no build step and no comments. The form for each oracle is generated from `GET /v1/`, so a new oracle shows up without touching the page. Anything with `placements` in its result gets the chart wheel.

- the page holds no secret. The token is typed in, kept in a JS variable and sent as a bearer header; never put it in the HTML, a URL, a cookie or browser storage
- the CSP is `default-src 'none'` plus `self` for scripts, styles, images and fetches. The one inline script (theme pick before first paint) carries a per-request nonce. No inline styles or handlers, no `innerHTML`, nothing from a CDN
- assets are cached for a day under a `?v=` digest of the embedded files, so a new binary gets new URLs
- six themes in `web/themes`, one file of custom properties each; `dirge` is the default. Adding one means the file, the list in the inline script and the `<select>`

## style

Comments explain why, not what. Keep them lean.

Git identity is the default git config.
