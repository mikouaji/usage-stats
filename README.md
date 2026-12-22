# Usage Stats

A small floating window for Fedora KDE that shows how much of your AI coding limits you have used and when they
refill:

- **Claude Code**: the 5-hour session, the weekly limits (all models and per model), and limit resets you can use.
- **OpenCode**: the Go 5-hour, weekly and monthly limits, and the Zen balance.

<p>
  <img src="docs/screenshots/full.png" width="360" alt="The full view: Claude Code with its 5-hour, weekly and Fable limits, and OpenCode with its 5-hour, weekly and monthly limits and the Zen balance in the header. Each limit has a bar, the percent used and the time until it resets.">
  <img src="docs/screenshots/ratelimited.png" width="360" alt="The same window while Anthropic rate-limits the usage endpoint: the Claude numbers are dimmed, marked as of an earlier time, with the next retry time in red.">
</p>
<p>
  <img src="docs/screenshots/compact.png" width="300" alt="Compact mode: one bar each for the Claude and OpenCode 5-hour limits, with percent and time until reset.">
</p>

The full view, the same view while Anthropic rate-limits the usage endpoint (the last numbers stay, dimmed, with
their age), and compact mode. Screenshots use sample data.

Click the tray icon to show or hide the window. Drag it by its top bar and resize it from any edge; it remembers both.
**Compact** (header button, tray menu or settings) shows only the two 5-hour limits; it keeps its own size. The tray
menu and the settings also switch always-on-top and all-desktops (off pins the window to the desktop where you open
it).

Each bar has a thin tick that shows how far through its window the clock is. When the fill is past the tick you are
using the limit faster than it refills.

For scripts and AI agents there is a command-line mode that prints the numbers and exits; see
[Command line](#command-line).

The tray icon has two rings: the outer one fills with the Claude 5-hour usage, the inner one with the OpenCode 5-hour
usage. Each turns orange from 75% and red from 90%; a grey ring has no data, and a service that
isn't installed has no ring. Hovering the icon shows one line per
service with its 5-hour usage and reset time.

## Requirements

- **KDE Plasma 6 on Wayland.** Always-on-top, desktop pinning and the saved position go through KWin. On another
  desktop environment the window still works, without those.
- **GTK 4 and WebKitGTK 6 at runtime** (Fedora 40+, Debian 13, Ubuntu 24.04+, Arch).
- **`sqlite3`** on the `PATH`, to read the OpenCode sign-in.
- **The CLIs, signed in:** Claude Code with a Claude subscription, and/or OpenCode with an OpenCode Console sign-in
  (`opencode auth login`, then pick OpenCode). You only need the one(s) you use: a
  service whose CLI isn't installed is hidden everywhere (window, compact mode, tray, `status`), and shows up by
  itself once you install it. One that is installed but not signed in shows a short note saying what to do.

## Install a release

Download `usage-stats-<version>-linux-amd64.tar.gz` (or `-arm64`) from the releases page, then:

```sh
mkdir -p ~/.local/bin
tar -xzf usage-stats-*-linux-amd64.tar.gz -C ~/.local/bin usage-stats
~/.local/bin/usage-stats
```

Or build from source and run `wails3 task install`, which also adds a launcher entry and the icon.

## Build from source

Needs Go 1.26+, pnpm, [`wails3`](https://v3.wails.io) (v3 nightly), the GTK 4 and WebKitGTK 6 development packages,
and a C compiler.

```sh
# Fedora
sudo dnf install gtk4-devel webkitgtk6.0-devel sqlite gcc
# Debian / Ubuntu
sudo apt install libgtk-4-dev libwebkitgtk-6.0-dev sqlite3 build-essential

go install github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0-nightly.20261205
```

```sh
wails3 task build     # bin/usage-stats
wails3 task install   # ~/.local/bin/usage-stats, a launcher entry and the icon
wails3 task run       # build and start
wails3 task test      # Go tests and the frontend type check
wails3 task icon      # redraw build/appicon.png
wails3 task screenshots   # retake docs/screenshots/*.png with sample data (headless KWin)
wails3 task release VERSION=0.1.0   # dist/usage-stats-0.1.0-linux-{amd64,arm64}.tar.gz and SHA256SUMS
```

`release` builds amd64 with the usual cgo GTK backend and arm64 with Wails' cgo-free backend (`-tags purego`), which
cross-compiles without an arm64 toolchain. Attach the two tarballs and `SHA256SUMS` to a GitHub release.

Start it from the launcher. While it runs it keeps `~/.config/autostart/usage-stats.desktop`, so if the session ends
with the app open, it starts again at login (with the window shown or hidden as you left it). **Quit** in the tray
menu or the settings removes the entry.

Settings and window state are in `~/.config/usage-stats/config.json`. The refresh interval is in minutes (default 3,
1 to 60). The header shows when the next refresh happens. **Reset window size** in the tray menu goes back to fitting
the window to its content.

## Command line

```sh
usage-stats status                 # aligned text
usage-stats status --json          # one JSON document, for scripts and agents
usage-stats status --cached        # only what is cached; never contacts the services
usage-stats status --max-age 10m   # reuse numbers up to 10 minutes old (default: the refresh interval)
usage-stats help
```

```
Claude Code (Pro)
  5-hour  41%  resets 2030-01-07 14:00 (in 3h 2m)
  Weekly  12%  resets 2030-01-14 10:00 (in 6d 23h)
  Fable    9%  resets 2030-01-14 10:00 (in 6d 23h)
  Limit resets: 0

OpenCode (Go)
  5-hour    0%  not started
  Weekly    5%  resets 2030-01-14 01:00 (in 6d 15h)
  Monthly  42%  resets 2030-02-05 10:30 (in 29d)
  Zen balance: $12.40
```

`status` doesn't open a window and needs no desktop session, so it works over SSH and from agents. It shares the
cache and the rate-limit back-off with the tray app: numbers younger than `--max-age` (default: the refresh interval,
minimum 1 minute) and services that are backing off come from the cache, so calling it often adds no requests. Exit
codes: 0 numbers printed, 1 no numbers for any service, 2 bad arguments. Parallel runs and the app take turns on the
cache through a file lock, so a run that waited reuses the numbers the other one just read.

**For AI agents:** point your model at [`llms.txt`](llms.txt)
(`https://raw.githubusercontent.com/mikouaji/usage-stats/main/llms.txt`). It describes the command, the JSON fields
and how to use them, for example to check the 5-hour and weekly limits before a long task.

## How it reads the data

No passwords or cookies are entered anywhere. The app reads the sign-ins the two CLIs already keep, on every poll,
and never refreshes them (a refresh would rotate the token and sign the CLI out). Open the CLI to renew an expired
sign-in.

| Service | Token | Endpoints | Notes |
| --- | --- | --- | --- |
| Claude Code | `~/.claude/.credentials.json` | `api.anthropic.com/api/oauth/usage?cedar_ember=1` | Internal endpoint behind `/usage`. Sends Claude Code's User-Agent, because the server only reports limit resets to the CLI. [Details](docs/research/claude-usage.md) |
| OpenCode | `opencode.db`, table `credential` (read-only, via `sqlite3`) | `opencode.ai/zen/go/v1/usage`, `opencode.ai/console/api/billing/status` | The balance endpoint is internal to the Console. The balance is read once a minute. [Details](docs/research/opencode-usage.md) |

Both services' endpoints are undocumented and can change or stop working without notice. The panel then shows an
error and keeps the last numbers, dimmed.

## Rate limits

Anthropic rate-limits the usage endpoint per account, and answers `429` with `Retry-After: 0`. The app:

- reads each service on its own schedule, so a Claude back-off doesn't hold up OpenCode;
- after a `429` waits 2, 4, 8, 16, then 30 minutes, and goes back to the normal interval after the first good read;
- never lets the refresh button force a read during a back-off, or within a minute of the last read (the header says
  when the skipped service is read next);
- keeps the last numbers, the schedule and the back-off in `~/.cache/usage-stats/state.json`, so restarting the app
  shows the cached numbers and doesn't read the services early. The app and `usage-stats status` both use this file:
  each takes over a newer read from the other instead of reading the service again;
- while a read fails, keeps showing the previous numbers, dimmed, with "as of HH:MM" in the header. A weekly or
  monthly window that has reset since then shows its next reset time.

## Window manager

The app is a native Wayland client, so it scales correctly on every monitor. A Wayland client can't keep itself above
other windows, pin itself to desktops or place itself, so `internal/wm/kwin.go` asks KWin: it loads a one-shot KWin
script over D-Bus that sets keep-above, skip-taskbar, skip-switcher (Alt+Tab), the desktops and the position, and
reports the window geometry back to the app over D-Bus. Wayland doesn't tell a client when it moves, so the position is
read back on every refresh, on hide and on quit.

## Appearance

`docs/design/previews.html` shows every colour scheme, font, row style and date format, using the app's own
`frontend/src/theme.css`. Pick a combination there and set it in `frontend/src/lib/appearance.ts`. The app uses
`palette=breezemoss font=noto layout=row dates=relative`.

## Layout

```
main.go, app.go            app, window, show/hide, settings
cli.go                     `usage-stats status` and its JSON shape
llms.txt                   instructions for AI agents
tray.go                    tray icon, menu and tooltip
internal/usage/            providers (claude.go, opencode.go, fake.go) and the poller
internal/wm/               KWin scripting: keep above, desktops, position
internal/config/           settings and window state
internal/autostart/        login autostart entry
internal/icon/             tray and app icon (two rings)
frontend/                  Vue 3 + Vite UI (styles in src/theme.css)
docs/design/previews.html  appearance picker
docs/screenshots/          README screenshots (sample data; `wails3 task screenshots`)
docs/research/             how the two services' usage data was found
test/nested/               end-to-end checks in a headless nested KWin
tools/genicon/             writes build/appicon.png
```

`frontend/bindings/` is generated by the build (`wails3 generate bindings`) and not kept in git.

## Tests

```sh
wails3 task test                        # Go tests (incl. the CLI) and the frontend type check
test/nested/run.sh look                 # screenshots (normal, compact); a resize is remembered
test/nested/run.sh desktops             # pinning to all desktops or one, and back to it after a restart
test/nested/run.sh tray                 # tray click show/hide, second launch, autostart kept on logout
test/nested/run.sh menu                 # tray menu checkboxes, Compact fits and back, Quit removes autostart
test/nested/run.sh tooltip              # tray tooltip lines and the signal Plasma re-reads it on
test/nested/run.sh offscreen            # a saved position on no screen is ignored
USAGE_STATS_FAKE=ratelimited test/nested/run.sh stale   # screenshot of a rate-limited Claude with its previous numbers
```

The nested tests run the app in a headless KWin with its own D-Bus and config, so nothing opens on your screen. They
use sample data, so they make no requests to Anthropic or OpenCode. They run the app at 100% scaling: the headless
KWin's `--scale` enlarges the virtual screen but doesn't scale the app, so fractional scaling is only checked on a real
desktop. KWin state lines go to the journal:
`journalctl --user --since -5min | grep INSPECT`.

`USAGE_STATS_FAKE=1 ./bin/usage-stats` runs the app with the same sample data; `USAGE_STATS_FAKE=ratelimited` shows
Claude as it looks after a `429`.

## Disclaimer

Not affiliated with Anthropic or OpenCode. It reads your own usage with your own sign-ins, through endpoints that are
not public APIs; for the Claude read it identifies itself as Claude Code. Use it at your own risk.

## Licence

[0BSD](LICENSE): do anything you want with it, no attribution needed.
