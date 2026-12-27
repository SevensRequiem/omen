# omen

a pocket oracle for the terminal. casts tarot, i ching, runes, geomancy, the moon, the planets and natal charts, draws lots, and keeps a few plain tools on the same altar. castings go to a local sqlite history. `omen serve` exposes everything as json on loopback. nothing leaves the machine.

## install

```
go install github.com/SevensRequiem/omen@latest
```

Needs Go 1.26 or later (see `go.mod`).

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
| `omen sky [DATE]` | the sign and degree of the Sun, Moon, Mercury through Pluto and the North Node, retrogrades, and the aspects between them. `DATE` as for `moon`. alias `planets` | no |
| `omen natal DATE [--tz ZONE] [--lat LAT --lon LON] [--houses SYSTEM]` | a natal chart: planets by sign, degree and house, Ascendant, Midheaven, the twelve cusps, aspects, and the element and modality balance. `DATE` is RFC3339, or `"YYYY-MM-DD HH:MM"` local to `ZONE` (an IANA zone, default `UTC`), or a bare date for an unknown birth time (local noon, no houses). `LAT` is north positive, `LON` east positive; without them there are no houses. `SYSTEM` is `placidus` (default), `whole` or `equal`. alias `chart` | no |
| `omen transits DATE [--at WHEN] [natal flags]` | where the planets stand at `WHEN` (default now) and the aspects they make within 2° to the natal chart of `DATE` | no |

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
| `omen` | with no command, on a terminal: a full-screen interface over every oracle. piped or redirected it prints the help |
| `omen serve [--addr ADDR]` | serve the oracles and history as JSON with a web UI, in the foreground. `ADDR` defaults to `127.0.0.1:7666`, or `unix:PATH` for a socket |
| `omen history [ORACLE] [-n COUNT] [--search TEXT] [--before ID]` | past castings, newest first. `ORACLE` filters by name or alias. `COUNT` is 1 to 1000, default 20. `--search` keeps those with `TEXT` in the reading or its parameters, in any case. `--before` keeps those older than an entry, for paging back |
| `omen history rm ID`, `omen history clear` | remove one casting, or all of them. `clear` asks first, and needs `--yes` when not on a terminal |
| `omen profile set NAME DATE [natal flags] [--place TEXT] [--label TEXT] [--note TEXT]` | save a birth time and place under `NAME` (1 to 32 lowercase letters, digits, `-` or `_`), replacing any there. then `omen natal --profile NAME` and `omen transits --profile NAME` fill in whatever you leave out. up to 100 profiles. `--place` finds a city offline and fills in `--lat`, `--lon` and `--tz`; a region or country code narrows it, as in `"springfield, il"` or `"paris fr"`. with `--lat` and `--lon` given it is only stored |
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

`at` is UTC. `params` appears only when a parameter was given. The shape of `result` depends on the oracle. Run `--json` on the oracle to see its fields.

`omen history --json` prints an array of entries with `id`, `at`, `oracle`, `params`, `result` and `text`.

## terminal interface

Run `omen` alone on a terminal. The oracles are listed on the left; the right side holds the chosen oracle's parameters and its reading.

| key | what it does |
|-----|--------------|
| `↑` `↓` or `k` `j` | choose an oracle, or move between fields while editing |
| `enter` | cast |
| `tab`, `shift-tab` | step through the fields and back to the list |
| `space` | toggle a yes/no field |
| `esc` | back to the list |
| `pgup`, `pgdn` | scroll the reading |
| `q` on the list, `ctrl-c` anywhere | quit |

Several values for one field (`pick`'s choices) are separated with commas. Castings are journaled and `--profile` names resolved exactly as on the command line, and `--db` and `--no-history` apply. Linux only for now; `NO_COLOR` turns the colours off.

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

`omen serve` listens on `127.0.0.1:7666` unless `--addr` says otherwise. Logs are JSON on stderr, or text when stderr is a terminal.

| route | what it does |
|-------|--------------|
| `GET /` | the web UI. no token needed to load it |
| `GET /static/...` | the web UI's script and styles |
| `GET /v1/` | list the oracles with their parameters. no token needed |
| `GET /v1/cast/{oracle}?name=value` | cast. parameter names match the flags. the response is the `--json` envelope plus `text`, the terminal rendering, and `id` when the casting was recorded |
| `GET /v1/history?oracle=NAME&limit=N` | history, newest first. `limit` defaults to 50, 1 to 100 |
| `GET /v1/profiles` | the saved profile names, as an array. `profile=NAME` on a cast fills in the birth data, and a cast with no `date` uses the default profile |
| `GET /healthz` | `{"status":"ok"}`. no token needed |

Errors come back as `{"error":"..."}`. Bad input is 400, an unknown oracle or route is 404, a missing or wrong token is 401, and every method but GET is 405 (HEAD included). at most 16 requests run at once, the rest get 503.

```
curl -s -H "Authorization: Bearer $(cat ~/.local/share/omen/token)" 'http://127.0.0.1:7666/v1/cast/roll?dice=2d6%2B3'
```

Encode `+` as `%2B` in query strings, or it arrives as a space.

```
{"id":12,"oracle":"roll","at":"2026-11-25T17:46:14.087862732Z","params":{"dice":["2d6+3"]},"result":{"notation":"2d6+3","rolls":[2,3],"modifier":3,"total":8},"text":"[2 3] +3 → 8"}
```

### web ui

Open `http://127.0.0.1:7666/` in a browser. The page lists every oracle with a form built from its parameters, shows the reading as the terminal prints it, draws a chart wheel for `sky`, `natal` and `transits`, and lists the journal. It ships inside the binary and loads nothing from the network.

It asks for the token once per page load and keeps it in memory only, never in browser storage; a password manager can remember it. Saved profiles appear as buttons that open their natal chart, and the `profile` field on `natal` and `transits` offers the names; profiles are made with `omen profile set`, since the service only answers GET. The chosen theme is the one thing saved in the browser. A socket address has no web UI to speak of, since browsers don't open Unix sockets.

To run it in the background as a systemd user service:

```
mkdir -p ~/.local/share/omen
cp contrib/omen.service ~/.config/systemd/user/
systemctl --user daemon-reload
systemctl --user enable --now omen
```

The unit runs `%h/go/bin/omen serve --db %h/.local/share/omen/history.db`, so install the binary first. It uses `ProtectSystem=strict` and `ProtectHome=tmpfs` with only the data directory bound writable and the binary bound read-only, plus `MemoryMax=256M` and `TasksMax=64`. A different db path needs `ExecStart` and `BindPaths` edited to match.

### access

loopback tcp doesn't say who is calling, so `/v1/cast/...` and `/v1/history` need a bearer token. on first `serve` a 32 byte random token is written, hex encoded, to a file named `token` next to the database (0600, tightened if looser; with `--db` it sits beside that path). the startup log names the file. send it as `Authorization: Bearer TOKEN`. a wrong or missing token is 401. delete the file to rotate it.

`--addr unix:PATH` listens on a unix socket instead: mode 0600 in a 0700 directory, no token, removed on shutdown. file permissions are the access control. for example `curl --unix-socket PATH http://omen/v1/history`.

it also refuses what a browser page could send: a `Host` other than `localhost`, `127.0.0.1`, `::1` or the `--addr` host, any `Origin` header, and any `Sec-Fetch-Site` other than `none` or `same-origin` all get 403. no CORS headers are sent. query strings are capped at 8 KiB, one parameter takes at most 1000 values, and each request has a 10 second deadline. binding a non-loopback address logs a warning and starts anyway: the token is the only protection there, and it travels in clear text.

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
