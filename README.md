# cs2-watch

Lightweight, HLSW-style **live watch panel** for Counter-Strike 2 servers. A single self-hosted binary: real-time log stream, RCON console and live player table in your browser.

[![CI](https://github.com/arieladasme/cs2-watch/actions/workflows/ci.yml/badge.svg)](https://github.com/arieladasme/cs2-watch/actions/workflows/ci.yml)
[![CodeQL](https://github.com/arieladasme/cs2-watch/actions/workflows/codeql.yml/badge.svg)](https://github.com/arieladasme/cs2-watch/actions/workflows/codeql.yml)
[![OpenSSF Scorecard](https://api.scorecard.dev/projects/github.com/arieladasme/cs2-watch/badge)](https://scorecard.dev/viewer/?uri=github.com/arieladasme/cs2-watch)
[![Release](https://img.shields.io/github/v/release/arieladasme/cs2-watch)](https://github.com/arieladasme/cs2-watch/releases/latest)
[![Go](https://img.shields.io/github/go-mod/go-version/arieladasme/cs2-watch)](go.mod)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

## Why

Classic HLSW died around 2015 and nothing replaced its *live watch* experience for CS2. Existing panels (css-bans, cs2-dashboard) focus on bans/admin management and depend on CounterStrikeSharp plugins — which break on every CS2 update.

cs2-watch uses **only stable Valve protocols**:

| Protocol | Used for |
|---|---|
| `logaddress_add_http` | Real-time log ingestion (native in CS2; the server POSTs log batches and even sends map/game-state/scores as HTTP headers) |
| RCON (TCP) | Console commands from the panel |
| A2S (UDP) | Player list polling |

No plugins to install on the game server. No database. One binary.

## Features

**Watch**

- **Live log** over SSE with under a second of latency. Kills, chat, joins, leaves and team changes are
  rendered as readable lines (colored by team, headshots marked), not raw server output. Filter it by text,
  or untick autoscroll to pause.
- **Scoreboard** with real names, teams, K/D/A, HS% and ping, parsed from the log and `status`. No plugin needed.
- **Server header** with map, game phase and CT/T score, taken straight from the log POST headers.
- **Chat tab** that separates player chat from the log, with *say* to talk to the server.

**Act**

- **RCON console** with the output of every command, and Up/Down to recall the ones you sent.
- **Quick commands** in a configurable bar (end warmup, restart, kick bots, ...) and one-click `changelevel`.
  Risky ones (`bot_kick`, `mp_restartgame`, `changelevel`, `quit`) ask for confirmation first.
- **Kick and ban** per player with an inline confirmation, plus unban and offline bans by SteamID. CS2 dropped
  native `banid`, so the panel keeps its own persistent ban list (SteamID or IP match, auto-kick on connect).

**Run**

- **Multiple servers** in one panel: a list with hostname, map, players and ping (A2S), add, edit and remove
  from the UI. Each server has a `kind`, so a GunGame one gets its stats tab and map list while a plain
  server shows only what every CS2 server has.
- **Self-registering**: it configures `logaddress_add_http` on the game server over RCON and re-registers
  after a restart.
- **Token auth**, binds to localhost by default, and the RCON password never leaves the panel host.
- **English and Spanish**, switched from the header. Keyboard navigable, with visible focus and a layout
  that stacks on narrow windows.

## Quick start

1. Download the binary for your OS from the [latest release](https://github.com/arieladasme/cs2-watch/releases/latest)
   (Windows, Linux amd64/arm64, macOS arm64).
2. Run it (double-click on Windows). On the first run it creates `config.json` with a random access token and
   opens the panel in your browser, already signed in.
   The binary is not code-signed, so Windows SmartScreen may say "Windows protected your PC": choose
   **More info**, then **Run anyway**.
   To confirm the download is genuine first, see [Verifying a download](SECURITY.md#verifying-a-download).
3. In the panel, fill in the **Add server** form and press Save:
   - **address**: the IP of the machine running CS2 and its port, usually `27015`. Use the machine's LAN IP,
     not `127.0.0.1`: CS2 does not listen for RCON there.
   - **rcon password**: the `rcon_password` of the game server.

   The panel tests the RCON login before saving, so a wrong address or password is reported right there.

That is all for a game server on the same network. If it lives somewhere the panel cannot be reached from, see
[Remote game server](#remote-game-server-panel-behind-nat). The address the game server posts its logs to can be
changed later from **Settings** in the action bar.

Building from source: the web UI is embedded, so build it first.

```sh
cd web && pnpm install && pnpm build && cd ..
go build -o cs2-watch.exe .
```

### Remote game server (panel behind NAT)

Each game server must reach `/ingest/<id>`. With [`cloudflared.exe`](https://github.com/cloudflare/cloudflared/releases) next to the binary, double-click `start.cmd`: it opens a quick tunnel, writes the new `ingest_base_url` into `config.json`, removes the previous run's log address from every server and opens the panel in its own window (app mode of Edge, Chrome or Brave: no tabs or address bar). Close with Ctrl+C.

## Config reference

Everything below can also be set from the panel. `config.json` is only worth editing by hand to script a setup
or to bind the panel to another address.

```json
{
  "listen": "127.0.0.1:8080",
  "auth_token": "a-long-random-string",
  "ingest_base_url": "http://127.0.0.1:8080",
  "servers": [
    {
      "id": "gungame",
      "name": "My GunGame server",
      "kind": "gungame",
      "game_server": "192.168.1.50:27015",
      "rcon_password": "yourpassword",
      "maps_command": "ggx_maps"
    }
  ]
}
```

`ingest_base_url` is this panel *as reachable from the game server*; each server posts to
`<base>/ingest/<id>`. A single-server config from an older version still works: it is migrated to a server called
`default` on startup. Run with `-config path/to/config.json` to use another file.

Top level:

| Key | Meaning | Default |
|---|---|---|
| `auth_token` | Static token for the panel UI/API | generated on first run |
| `servers` | The servers to administer (see below); add them from the panel | empty |
| `listen` | Panel bind address | `127.0.0.1:8080` |
| `ingest_base_url` | This panel's public base URL; logs go to `<base>/ingest/<id>` | `http://127.0.0.1:8080` |

Per server:

| Key | Meaning | Default |
|---|---|---|
| `id` | Slug used in URLs and file names (`a-z`, `0-9`, `-`, `_`) | — required |
| `game_server` | CS2 server `host:port` (LAN IP) | — required |
| `rcon_password` | RCON password | — required |
| `name` | Label in the server list | the A2S hostname |
| `kind` | `gungame` unlocks the stats tab and the map list; anything else is a plain server | `generic` |
| `maps` | Static map list for the map picker | — |
| `maps_command` | RCON command that prints the server's maps, one `name [workshop_id]` per line; asked live, overrides `maps`. Workshop maps change with `host_workshop_map` | — |
| `mysql_dsn` | Read-only game database for the stats tab: `user:pass@tcp(host:3306)/db` | — |
| `bans_file` | Panel-enforced ban list for this server | `bans-<id>.json` |
| `quick_commands` | Action-bar buttons (`label`, optional `label_key` for translation, `command`) | a sensible set |

## Security model

- The panel binds to `127.0.0.1` by default; opt into LAN with `"listen": "0.0.0.0:8080"`.
- Every UI/API request needs the `auth_token` (Bearer header, or `?token=` for the SSE stream).
- On the first run the sign-in link carries the token after a `#`, which the browser keeps to itself: it is never
  sent to the server or written to its logs.
- `/ingest/<id>` accepts POSTs only from that server's IP (or loopback).
- The server list never returns RCON passwords or database DSNs, only whether they are set.
- RCON is never exposed — the browser only ever talks to this panel.

## Development

```sh
go run . &                          # backend on :8080
cd web && pnpm dev                  # SvelteKit dev server, proxies /api + /events to :8080
```

Tests: `go test ./...` and `cd web && pnpm test`. CI runs both on every push; pushing a `v*` tag
builds the release binaries.

Real log samples captured from a live CS2 server (including the `X-Game-*` header contract) live in `testdata/log-samples.txt`.

## Roadmap

- Visual kill feed panel
- Persistent log history and search across sessions (SQLite)
- Optional CS2-SimpleAdmin integration for server-side bans

## Contributing

Issues and pull requests are welcome. Please run both test suites before opening a PR, and keep the
panel plugin-free: anything that needs a game-server plugin should stay optional.

## Security

Release binaries are built only by GitHub Actions and ship with a signed build provenance attestation and
SHA-256 checksums. Dependencies are scanned with `govulncheck`, `pnpm audit`, CodeQL and Dependabot. To report a
vulnerability or verify a download, see [SECURITY.md](SECURITY.md).

## Support

If cs2-watch makes running your server easier, you can support its development:

[![Ko-fi](https://img.shields.io/badge/Ko--fi-🍺_buy_me_a_beer-ff5e5b?logo=kofi&logoColor=white)](https://ko-fi.com/waha_)
[![GitHub Sponsors](https://img.shields.io/badge/GitHub_Sponsors-sponsor-ea4aaa?logo=githubsponsors&logoColor=white)](https://github.com/sponsors/arieladasme)

## License

MIT
