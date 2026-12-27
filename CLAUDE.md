# omen

Go CLI, TUI and loopback JSON service with a web page. Oracles are the product; every front end is generated from one registry.

## layout

- `cmd/`: `root.go` makes one cobra command per registered oracle, with flags, `--json` and recording, and wires the TUI. `history.go`, `profile.go`, `serve.go`, `daemon.go` and `open.go` are the non-oracle commands. `cast` in `root.go` is the CLI and TUI's one path to a reading. Nothing oracle-specific belongs here
- `internal/oracle/`: one file per oracle. `oracle.go` holds the types, registry and `Run`
- `internal/data/`: embedded tables and text; `internal/rng/`: every random draw
- `internal/history/`: SQLite store (`modernc.org/sqlite`): the journal and the profiles. CLI and TUI open the file directly, so they work with the daemon down
- `internal/places/`: offline city search (GeoNames data; the README keeps the credit)
- `internal/daemon/`: the systemd user service (`omen.service` template, embedded), its status, and `omen open`
- `internal/tui/`: the full-screen interface a bare `omen` opens on a terminal (cast, profiles, journal; the world comes in through `Env`). The model is pure state and rendering; `term_linux.go` owns raw mode through `golang.org/x/sys/unix` (no TUI library) and must restore the terminal on every exit path
- `internal/server/`: the HTTP API, sign-in, and the web UI in `web/` (embedded, served at `/` and `/static/`)

## adding an oracle

Add one file in `internal/oracle`:

- a result struct with JSON tags and `Text() string`, which renders the terminal output without a trailing newline
- an `init` that calls `register(Oracle{...})` with `Name`, `Short`, `Long`, `Example`, `Params`, `Positional`, `Variadic`, `Record` and `Cast`

Commands, flags, routes and forms all come from that registration. Don't touch `cmd/` or `internal/server` for a new oracle. Add a row to the README command table.

Rules for `Cast`:

- `Run` rejects unknown parameters and fills defaults before `Cast` sees them. Range checks are `Cast`'s job, through `p.Int(name, lo, hi)` or explicit checks
- bound every count and size inside `Cast`. The HTTP handler calls `Run` with untrusted query strings, so the CLI is not the only caller
- write errors for the person at the keyboard or the HTTP client (`Run` errors are 400s)
- `Record: true` for castings: the chance-driven divinations and lots. Plain tools and the moon leave it off

## randomness

Only through `internal/rng` or `crypto/rand`. Never `math/rand`, and never time-based seeds.

## build and test

```
go build -o omen .        # gitignored
```

Astronomy is beside the oracles: `moon_ephemeris.go` (Sun, Moon), `planets.go`, `chart.go` (placements, aspects, houses, birth parameters shared by `natal` and `transits`).

Tests run oracles through `Find(name).Run(url.Values{...})`, as the CLI and HTTP do.

Gates:

```
gofmt -l .                # must print nothing
go vet ./...
go test ./...
gosec ./...
staticcheck ./...         # when installed
govulncheck ./...         # when installed
```

## schema

`PRAGMA user_version` is `len(migrations)` in `history.go`, now 1. Version 0 is an empty file or an unversioned one; `schema.sql` is migration 0→1. To change the schema, add a new embedded `.sql` and append it to `migrations`; never edit a shipped one, files past it won't rerun it. Pending migrations run in `Open` in one immediate transaction, re-reading the version under the lock. A newer file is refused untouched. Test steps in `migrate_test.go`.

`secure_delete` stays on; deletes and replaces also truncate the WAL (`scrub`). The history keeps the newest 10000 rows, and `Run` rejects parameter values over 512 bytes, invalid UTF-8 or control characters, so nothing stored can replay escape sequences to a terminal.

## service

A local convenience, never an internet service. TCP is loopback only (`127.0.0.1`, `localhost`, `[::1]`).

- **Both loopbacks are held** at one port, and `serve` fails if either is taken (no IPv6 on the host is tolerated): browsers try `::1` first for `omen.localhost`, so a free one lets another local user answer as omen
- **Accepted gap:** while the service is stopped nobody holds the port. A systemd socket unit would close it
- **The token** (`token` beside the db, 0600) is never logged and `omen open` never sends it. `GET /v1/proof` shows the server holds it (HMAC over the client's challenge), then the client signs its own code: one use, 60 s, not older than the server. Both MACs cover the port
- **A session** is the `__Host-omen` HttpOnly, Secure, SameSite=Strict cookie plus a page key in `sessionStorage`, sent as `X-Omen-Key`. Cookie requests need both, host `omen.localhost`, `Sec-Fetch-Site: same-origin`, and an exact `Origin` unless GET. In memory: 24 h idle, 72 h absolute, 32 at most
- `omen open` hands `xdg-open` a 0600 redirect file, never the code as an argument
- `--addr unix:PATH`: 0600 socket in a 0700 directory, no token, no sessions

Routes: public are `GET /`, `/static/`, `/healthz`, `/v1/`, `/v1/proof` and `POST /v1/session` (checks host, origin and secret itself); `GET`, `DELETE /v1/session` need a session; `/v1/cast`, `/v1/places`, `/v1/history`, `/v1/profiles`, `/v1/default-profile` and `/v1/profile-data` are private.

Private (bearer token or session) is the zero value of `access`. Add routes in `routes()` so they pass the gate. `proof` and `session` don't exist on a socket.

Keep the checks in front of the routes: logs carry the route pattern, never the path; 16 in flight, 64 connections; GET, POST, PUT, DELETE only, no method override; host allowlist; `Origin` must be the request's own; `Sec-Fetch-Site` `none` or `same-origin`, except navigating to `/`; query caps; bodies JSON through `decode` (64 KiB, import 1 MiB, strict); history limit 100.

## daemon

`install` is also the upgrade path: it succeeds only when a new process answers with this version. `Configured()` reads db and address back from omen's own unit; `daemon`, `open` and the TUI take the database from the flag, `$OMEN_DB`, the unit, then the default. A unit without the marker line isn't touched without `--force`. External programs go through the `run` variable, which tests replace; tests never touch the real systemd.

## profiles

A profile is a named `url.Values` of natal parameters plus label, place and note in the `profiles` table (at most 100). `Profile.Validate` is the only check and every write runs it. An oracle opts in by declaring a `profile` param. The CLI, TUI and server call `Store.ApplyProfile` before `Run`, which swaps the name for the saved values without overriding anything given. With no name and no positional value (the birth date) it uses the default profile: the one set by `omen profile default`, else the only one saved. A typed date never picks up the default. `Cast` never looks profiles up; one reaching it means there was no store, and it says so. `GET /v1/profiles` returns names only. `PUT` must send back the `Rev` it read; export files drop it. Birth data is personal: keep it out of logs and out of the journal.

## web ui

Raw HTML, CSS and JS in `internal/server/web`, no build step and no comments. Views: cast, profiles, journal, daemon, switched by hash. Oracle forms come from `GET /v1/`. Anything with `placements` in its result gets the chart wheel.

- it signs in with the `#code=` fragment (removed from the address bar at once) or a pasted token, which is never kept. The only secret it stores is the page key, in `sessionStorage`, removed on logout or when the session ends. Never put the token in the HTML, a URL, a cookie or storage. A new tab needs `omen open`
- deletes ask in a `<dialog>`
- the CSP is `default-src 'none'` plus `self` for scripts, styles, images and fetches. The one inline script (theme pick before first paint) carries a per-request nonce. No inline styles or handlers, no `innerHTML`, nothing from a CDN
- assets are cached for a day under a `?v=` digest of the embedded files
- six themes in `web/themes`; `dirge` is the default. A new one needs the file, the inline script's list and the `<select>`

Comments say why, not what. Git identity is the default git config.
