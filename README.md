# omen

a pocket oracle for the terminal. casts tarot, i ching, runes, geomancy, the moon, the planets and natal charts, draws lots, and keeps a few plain tools on the same altar. castings go to a local sqlite history. `omen serve` exposes everything as json and a web page on loopback, and `omen daemon` keeps it running. nothing leaves the machine.

## install

```
go install github.com/SevensRequiem/omen@latest
```

Needs Go 1.26 or later (see `go.mod`). The terminal interface is Linux only, `omen daemon` needs systemd, and `omen open` needs `xdg-open`.

to upgrade, run the same `go install` again, then `omen daemon install` if you use the service.

## commands

Every oracle and the history take `--json`. `Recorded` says whether a casting is written to the history.

divination

| command | what it does | recorded |
|---------|--------------|----------|
| `omen tarot [-s NAME] [--upright]` | draw from 78 cards. spreads: `one`, `three`, `cross`, `celtic`, or 2 to 10 unlabelled cards (1, 3 and 10 give `one`, `three` and `celtic`). half the cards reverse unless `--upright` | yes |
| `omen iching [-m METHOD]` | cast a hexagram with its changing lines and relating hexagram. `METHOD` is `coins` (default) or `yarrow` | yes |
| `omen runes [-n COUNT] [--upright]` | draw 1 to 9 Elder Futhark runes, no repeats. with 3, they read as Urd, Verdandi and Skuld | yes |
| `omen geomancy` | cast the sixteen figures and the shield | yes |
| `omen moon [DATE] [--south] [--classical]` | phase, illuminated fraction, tropical sign, age, the next new and full moon, and the void-of-course Moon, all in UTC. `DATE` is RFC3339 or `YYYY-MM-DD` (UTC), 1900 to 2100. `--south` draws the moon as seen from the Southern Hemisphere. `--classical` counts void-of-course aspects to the Sun through Saturn only | no |
| `omen voc [DATE] [-n COUNT] [--classical]` | whether the Moon is void of course, and the next `COUNT` voids (1 to 100, default 5) with the sign entered and the last aspect, in UTC. `DATE` and `--classical` as for `moon` | no |
| `omen sky [DATE]` | the sign and degree of the Sun, Moon, Mercury through Pluto and the North Node, retrogrades, and the aspects between them. `DATE` as for `moon`. alias `planets` | no |
| `omen natal DATE [--tz ZONE] [--lat LAT --lon LON] [--houses SYSTEM]` | a natal chart: planets by sign, degree and house, Ascendant, Midheaven, the twelve cusps, aspects, and the element and modality balance. `DATE` is RFC3339, or `"YYYY-MM-DD HH:MM"` local to `ZONE` (an IANA zone, default `UTC`), or a bare date for an unknown birth time (local noon, no houses). `LAT` is north positive, `LON` east positive; without them there are no houses. `SYSTEM` is `placidus` (default), `whole` or `equal`. alias `chart` | no |
| `omen transits DATE [--at WHEN] [natal flags]` | where the planets stand at `WHEN` (default now) and the aspects they make within 2° to the natal chart of `DATE` | no |

`tarot`, `iching`, `runes`, `geomancy` and `8ball` add a line when they are cast while the Moon is void of course, and the history keeps it: `omen history --search "void of course"` finds them.

lots

| command | what it does | recorded |
|---------|--------------|----------|
| `omen roll [DICE]` | dice as `NdN+M`, default `d20`. up to 1000 dice, 1000000 sides, modifier up to 1000000 either way | yes |
| `omen flip` | heads or tails. alias `coinflip` | yes |
| `omen pick [CHOICE...]` | pick one of 2 to 1000 choices | yes |
| `omen lotto [-n COUNT] [--max MAX]` | `COUNT` distinct numbers from 1 to `MAX`, sorted. defaults 6 and 49, `MAX` at most 1000 | yes |
| `omen 8ball [QUESTION...]` | an answer. the question is kept in the reading but doesn't change it, up to 500 bytes | yes |
| `omen fortune` | one fortune | yes |
| `omen void` | one line from the void | yes |
| `omen godword [-n COUNT]` | 1 to 1000 words from a 5000-word lexicon | yes |

tools

| command | what it does | recorded |
|---------|--------------|----------|
| `omen uuid [-n COUNT]` | version 4 UUIDs, 1 to 1000 | no |
| `omen epoch [TIME] [--unit UNIT]` | unix timestamp to date, or date to timestamp. no argument is now. `UNIT` is `auto` (default), `s`, `ms`, `us` or `ns` | no |
| `omen hex` | a random `#RRGGBB`. on a colour terminal a swatch follows it | no |

service

| command | what it does |
|---------|--------------|
| `omen` | with no command, on a terminal: a full-screen interface with cast, profiles and journal tabs. piped or redirected it prints the help |
| `omen serve [--addr ADDR]` | serve the oracles, profiles and history as JSON with a web UI, in the foreground. `ADDR` is `127.0.0.1`, `localhost` or `[::1]` with a port (default `127.0.0.1:7666`), or `unix:PATH` for a socket |
| `omen daemon install [--addr ADDR] [--force]` | run `omen serve` from boot as a systemd user service. run it again to upgrade |
| `omen daemon status` | whether it is installed, active and lingering, its address, and the running version against this binary. takes `--json` |
| `omen daemon restart` | restart it and wait until it answers |
| `omen daemon uninstall [--force]` | stop and remove it. the database and token stay, and lingering is left as it was |
| `omen open [--print] [--addr ADDR]` | open the web page in your browser, signed in. `--print` prints the address instead |
| `omen history [ORACLE] [-n COUNT] [--search TEXT] [--before ID]` | past castings, newest first. `ORACLE` filters by name or alias. `COUNT` is 1 to 1000, default 20. `--search` keeps those with `TEXT` in the reading or its parameters, in any case. `--before` keeps those older than an entry, for paging back |
| `omen history rm ID`, `omen history clear` | remove one casting, or all of them (profiles stay). `clear` asks first, and needs `--yes` when not on a terminal |
| `omen profile set NAME DATE [natal flags] [--place TEXT] [--label TEXT] [--note TEXT]` | save a birth time and place under `NAME` (1 to 32 lowercase letters, digits, `-` or `_`), replacing any there. then `omen natal --profile NAME` and `omen transits --profile NAME` fill in whatever you leave out. up to 100 profiles. `--place` finds a city offline and fills in `--lat`, `--lon` and `--tz`; a region or country code narrows it, as in `"springfield, il"` or `"paris fr"`, and if several cities still match it lists them. with `--lat` and `--lon` given it is only stored |
| `omen profile default NAME` | choose the profile `natal` and `transits` use when given no `DATE` and no `--profile`. a lone profile is the default without being chosen |
| `omen profile list`, `omen profile show NAME` | list the profiles with their birth data, or show one in full |
| `omen profile rename NAME NEW`, `omen profile copy NAME NEW`, `omen profile rm NAME` | rename a profile (the default stays the default), copy it, or remove it |
| `omen profile export`, `omen profile import FILE [--replace]` | print every profile as JSON, or save the ones in such a file, all or none. `-` reads standard input. a name already taken is an error without `--replace`. the entry marked as the default becomes the default |

global flags

| flag | what it does |
|------|--------------|
| `--json` | print the reading as JSON |
| `--db PATH` | history database for this run |
| `--no-history` | don't read or write the history |
| `-v`, `--version` | print the version |

## examples

```
$ omen roll 2d6+3
[3 5] +3 → 11

$ omen flip
Tails

$ omen moon 2026-12-24
🌕 Full Moon  100% illuminated
Moon in Cancer 1°  ·  age 15.0 days
Next new 2027-01-07 20:24 UTC  ·  next full 2026-12-24 01:29 UTC
Void of course from 2026-12-25 00:09 to 2026-12-25 21:12 UTC (after trine Venus), then enters Leo

$ omen epoch 1700000000
2023-11-14T16:13:20-06:00
```

`epoch` prints local time, so the offset in your output will differ.

## json

`--json` prints an envelope around the result:

```
$ omen flip --json
{
  "oracle": "flip",
  "at": "2026-11-25T17:46:07.765758554Z",
  "result": {
    "side": "Tails"
  }
}
```

`at` is UTC. `params` appears only when a parameter was given, and `moon_void` only on a divination cast while the Moon is void of course. History entries carry that in `text`. The shape of `result` depends on the oracle. Run `--json` on the oracle to see its fields.

`omen history --json` prints an array of entries with `id`, `at`, `oracle`, `params`, `result` and `text`.

## terminal interface

run `omen` alone on a terminal. there are three tabs: cast, profiles and journal. `1` `2` `3` switch between them whenever no text field has the keys.

| key | what it does |
|-----|--------------|
| `w` | open the web page |
| `i` | install or upgrade the daemon, after a y/n |
| `q` | quit. in the profile form use `esc`; in an open journal entry `q` closes it |
| `ctrl-c` | quit from anywhere |

`w`, `i` and `q` are ordinary letters while you're typing. the status line says whether the page is up, down, or served by a different build. deletes ask y/n first.

cast: the oracles are on the left, the chosen one's parameters and reading on the right.

| key | what it does |
|-----|--------------|
| `↑` `↓` or `k` `j` | choose an oracle. while editing, the arrows move between fields |
| `enter` | cast |
| `tab`, `shift-tab` | step through the fields and back to the list |
| `space` | toggle a yes/no field |
| `←` `→` | on `profile`, step through the saved names |
| `esc` | back to the list |
| `pgup`, `pgdn` | scroll the reading |

profiles: each with its label, place and a mark on the default.

| key | what it does |
|-----|--------------|
| `↑` `↓` or `k` `j` | choose a profile |
| `n`, `enter` | new profile, edit the chosen one |
| `c` | copy it under a new name |
| `d` | delete it |
| `*` | make it the default |

in the form, `tab` and the arrows move between fields, `←` `→` pick the house system, and `esc` leaves, asking first if something changed. typing in `place` lists matching cities: arrows choose, `enter` fills in lat, lon and tz. leave the time empty if it's unknown. if the profile was changed somewhere else while the form was open, saving asks before it writes over that copy.

journal: newest first, older entries load as you reach the end.

| key | what it does |
|-----|--------------|
| `↑` `↓` or `k` `j`, `pgup`, `pgdn` | move |
| `enter` | open an entry. `esc` goes back |
| `/` | search. `enter` keeps it, `esc` clears it |
| `f` | cycle the oracle filter |
| `d` | delete the entry |
| `D` | delete the whole journal |

several values for one field (`pick`'s choices) are separated with commas. castings are journaled and profile names resolved as on the command line, and `--db` and `--no-history` apply. with `--no-history` there are no profiles or journal. `NO_COLOR` turns the colours off.

## history

Castings marked `recorded` above are written to a SQLite database. `moon` and the plain tools are not written.

The database path is the first of these that is set:

1. `--db PATH`
2. `$OMEN_DB`
3. `$XDG_DATA_HOME/omen/history.db`
4. `~/.local/share/omen/history.db`

The directory is created 0700 and the file 0600. The database runs in WAL mode, so `-wal` and `-shm` files sit next to it. a looser existing file is tightened to 0600. only the newest 10000 castings are kept. parameter values are limited to 512 bytes of text without control characters. `--no-history` skips both reading and writing. What you remove is overwritten in the file, not just unlinked. omen upgrades an older file when it opens it, and refuses one from a newer omen. Profiles sit in the same database, so they share its permissions and `--no-history` turns them off too. If a casting can't be saved, the reading still prints and a warning goes to stderr.

```
omen history tarot -n 5
omen history --json -n 1
```

## service

`omen serve` listens on this machine only. for a loopback address it takes the port on both `127.0.0.1` and `[::1]` and won't start if either is taken (a host with no IPv6 gets just the first). any other address is an error. logs are JSON on stderr, or text when stderr is a terminal.

### daemon

```
omen daemon install
omen open
```

`install` writes the systemd user unit `omen.service` for the binary and database you run it with, starts it, turns on lingering so it runs from boot, and waits until the new process answers with this version. if lingering can't be enabled it says so, and the daemon stops at logout. rerun it after upgrading: it keeps the installed address and database unless `--addr`, `--db` or `$OMEN_DB` says otherwise. `daemon`, `open` and the terminal interface's `w` and `i` take the flag first, then `$OMEN_DB`, then the installed database, then the default; other commands don't look at the service, so with a database of your own set `$OMEN_DB`.

it refuses a temporary build (`go run`), a database whose directory is your home or above it, paths systemd can't take (quotes, backslashes, colons, control characters), and a unit file it didn't write (unless `--force`). it also stops if something else is listening on the port, such as an `omen serve` in a terminal.

the unit runs with `ProtectSystem=strict` and `ProtectHome=tmpfs`, with only the data directory bound writable and the binary bound read-only, plus `MemoryMax=256M` and `TasksMax=64`.

while the service is stopped nothing holds the port.

### web ui

run `omen open`. it checks that whatever answers on the port holds your token, then opens `http://omen.localhost:7666/` with a sign-in code that works once, for a minute. the code goes to the browser through a private file, not the command line. a sandboxed browser may not be able to read that file; paste the address from `omen open --print` instead. `127.0.0.1` and `localhost` redirect to `omen.localhost`.

the page has four views:

- cast: every oracle with a form built from its parameters, the reading as the terminal prints it, a chart wheel for `sky`, `natal` and `transits`, and the latest castings
- profiles: add, edit, duplicate and delete them, pick the default, search for a birthplace, cast a chart, export and import. saving over a profile that changed elsewhere takes a second, explicit yes
- journal: filter by oracle, search, reopen, cast again, delete one or all
- daemon: state, version, address and log out

a sign-in belongs to one tab. a new tab needs `omen open` again, and signing in there ends the earlier session. sessions also end after 24 hours idle, 72 hours in all, or when the service restarts. if you can't use `omen open`, the locked page takes the token pasted in; it doesn't keep it, though a password manager can.

it ships inside the binary and loads nothing from the network. there are six themes, and the chosen one is kept in the browser. a socket address has no web UI to speak of, since browsers don't open Unix sockets.

### access

loopback tcp doesn't say who is calling, so everything personal needs either the bearer token or a browser session. on first `serve` a 32 byte random token is written, hex encoded, to a file named `token` next to the database (0600, tightened if looser; with `--db` it sits beside that path). send it as `Authorization: Bearer TOKEN`. to rotate it, delete the file and restart the service.

a session is an `HttpOnly`, `Secure`, `SameSite=Strict` cookie plus a key the page holds in `sessionStorage` and sends as `X-Omen-Key`. neither works alone. the cookie counts only on `omen.localhost`, from the page itself.

`--addr unix:PATH` listens on a unix socket instead: mode 0600 in a 0700 directory, no token and no sessions, removed on shutdown. file permissions are the access control. for example `curl --unix-socket PATH http://omen/v1/history`.

it also refuses what another web page could send: a `Host` other than `omen.localhost`, `localhost`, `127.0.0.1` or `[::1]` at its port, an `Origin` other than its own, and a `Sec-Fetch-Site` other than `none` or `same-origin` (following a link to the page is allowed) all get 403. no CORS headers are sent.

### routes

`key` routes take the token or a session. on a unix socket nothing needs either.

| route | needs | what it does |
|-------|-------|--------------|
| `GET /`, `GET /static/...` | nothing | the web UI |
| `GET /healthz` | nothing | `{"status":"ok","version":"..."}` |
| `GET /v1/` | nothing | the oracles with their parameters |
| `GET /v1/cast/{oracle}?name=value` | key | cast. parameter names match the flags. the response is the `--json` envelope plus `text`, the terminal rendering, and `id` when the casting was recorded |
| `GET /v1/history?oracle=&limit=&before=&q=` | key | history, newest first. `limit` is 1 to 100, default 50. `before` pages back from an id, `q` searches |
| `DELETE /v1/history/{id}`, `DELETE /v1/history` | key | remove one casting, or all |
| `GET /v1/profiles` | key | the profile names |
| `POST /v1/profiles` | key | create a profile. 409 if the name is taken |
| `GET`, `PUT`, `DELETE /v1/profiles/{name}` | key | read, update or remove one. `PUT` renames when the body's name differs. it must send back the `rev` that was read: 400 without one, 409 if the stored copy has changed |
| `PUT /v1/default-profile` | key | `{"name":"..."}` |
| `GET /v1/profile-data` | key | every profile in full: the shape of `omen profile export`, plus `rev`, which import ignores |
| `POST /v1/profile-data` | key | `{"profiles":[...],"replace":false}`, all or none |
| `GET /v1/places?q=` | key | up to 10 cities matching `q` |
| `GET /v1/proof?challenge=HEX` | nothing | the server shows it holds the token, over your 32 byte challenge |
| `POST /v1/session` | code or token in the body | sign in. only from the page's own origin |
| `GET`, `DELETE /v1/session` | session | check it, or log out |

`profile=NAME` on a cast fills in the birth data, and a cast with no `date` uses the default profile.

request bodies are `application/json`, at most 64 KiB (1 MiB for an import), with no unknown fields. errors come back as `{"error":"..."}`: bad input is 400, a missing or wrong token or session is 401, an unknown oracle, route, profile or entry is 404 (a cast naming an unknown profile is 400), a taken profile name is 409, and any method but `GET`, `POST`, `PUT` and `DELETE` is 405 (`HEAD` included). query strings are capped at 8 KiB, one parameter takes at most 1000 values, and each request has a 10 second deadline. at most 16 requests run at once (the rest get 503) over at most 64 connections.

```
curl -s -H "Authorization: Bearer $(cat ~/.local/share/omen/token)" 'http://127.0.0.1:7666/v1/cast/roll?dice=2d6%2B3'
```

encode `+` as `%2B` in query strings, or it arrives as a space.

```
{"id":12,"oracle":"roll","at":"2026-11-25T17:46:14.087862732Z","params":{"dice":["2d6+3"]},"result":{"notation":"2d6+3","rolls":[2,3],"modifier":3,"total":8},"text":"[2 3] +3 → 8"}
```

## shell completions

```
source <(omen completion bash)
```

`omen completion` also takes `zsh`, `fish` and `powershell`. Bash completion needs the `bash-completion` package. `omen completion zsh --help` has the zsh steps.

## notes on accuracy

- moon: positions follow Meeus, *Astronomical Algorithms*. The Moon is good to about 10", the Sun to about 0.01°, so phase instants are within about two minutes. The four principal phases are named only within 12 hours of the exact instant. Illumination comes from the elongation alone and ignores the Moon's latitude and distance, which is under 0.3%. Delta T uses the Espenak–Meeus polynomials. Valid for 1900 to 2100.
- moon, void of course: the modern sign-bound rule almanacs publish. The void runs from the Moon's last exact Ptolemaic aspect (conjunction, sextile, square, trine, opposition, in apparent geocentric longitude) to the Sun, Mercury, Venus, Mars, Jupiter, Saturn, Uranus, Neptune or Pluto while in its sign, until it enters the next sign; with no aspect in the sign it starts at the ingress. `--classical` drops Uranus, Neptune and Pluto. Planets follow JPL's approximate elements (Standish, Table 1) and Paul Schlyter's perturbed elements for Jupiter and Saturn, within about 1' of published positions. Against 18 published void periods from 2024 to 2026, every last aspect and sign matched, starts were within 96 seconds and ingresses within 47 seconds. JPL's elements are fitted for 1800 to 2050, so void times after 2050 are extrapolated and less accurate.
- 8ball keeps the canonical ball's 50/25/25 odds: half the answers lean yes, a quarter maybe, a quarter no. The answer count doesn't set the odds.
- godword is a reference to TempleOS's GodWord, where Terry Davis drew random words and read them as God speaking.
- tarot is Rider-Waite-Smith, with Golden Dawn attributions for the elements and astrological correspondences. Strength is VIII and Justice is XI.
- iching is in King Wen order. Coins give 6, 7, 8 and 9 with odds 1/8, 3/8, 3/8 and 1/8. Yarrow gives 1/16, 5/16, 7/16 and 3/16. No judgment text is included.
- all randomness comes from `crypto/rand`.

## license

MIT. See `LICENSE`.

City data from GeoNames (geonames.org), CC BY 4.0.
