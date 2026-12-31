# Open Turkey

Productivity blocker for Linux: a command-line tool (CLI) plus a `systemd` service.

Blocking is organized into **blocks** (named groups) of **sites** (domains),
**apps** (process names) and **YouTube rules**. When a block is activated, a systemd daemon keeps
making sure the blocking layers stay applied.

## Build

```bash
export PATH="/usr/local/go/bin:$PATH"
make build            # CGO_ENABLED=0 go build -o open-turkey ./cmd/open-turkey
./install.sh          # builds + installs (or updates) the binary, wrapper, sudoers rule, systemd unit and DB; asks for sudo itself
```

The build is CGo-free because the SQLite driver is `modernc.org/sqlite` (pure Go).
To check the whole tree: `CGO_ENABLED=0 go build ./...` and `go test ./...`.

GUI (optional, separate Go module in `gui/`, needs CGo + npm + GTK4/WebKitGTK 6.0):

```bash
make gui                       # npm ci + vite build + go build -tags production
./install.sh --with-gui        # also installs the GUI, .desktop entry, icon and autostart (restarts a running GUI)
```

Developing the GUI without root (fake daemon that doesn't touch the system):

```bash
OPEN_TURKEY_SOCKET=$XDG_RUNTIME_DIR/ot-dev.sock ./open-turkey daemon --dry-run --db /tmp/ot-dev.db
OPEN_TURKEY_SOCKET=$XDG_RUNTIME_DIR/ot-dev.sock ./open-turkey-gui
```

(Unix socket paths are limited to 108 bytes — use a short path.)

## Architecture

- **Entrypoint** (`cmd/open-turkey/main.go`): minimal, just delegates to `cli.Execute()`.
- **Core** (`internal/core/`): ALL business rules (start/stop/lock/unlock,
  timers, schedules, app-name validation). The CLI and the API both call the
  core; don't duplicate rules in commands. Blocking layers sit behind the
  `Enforcer` interface (`SystemEnforcer` for real, `LogEnforcer` for `--dry-run`,
  fakes in tests).
- **CLI** (`internal/cli/`): thin Cobra commands over the core. `block.go` (CRUD),
  `control.go` (`start`/`stop`/`unlock`/`status`), `schedule.go`
  (`block schedule add|list|remove`). The CLI talks to the DB directly (works
  while the daemon is stopped).
- **API** (`internal/api/`): HTTP/JSON on the socket `/run/open-turkey/api.sock`
  (mode 0666, caller UID logged via SO_PEERCRED). Unlock challenges are
  generated and verified inside the daemon (in memory, single use, 15 min).
- **Public packages** (`pkg/`): `model` (API types and error codes),
  `client` (Go API client), `apps` (running/installed apps for the GUI's app
  picker). They live in `pkg/` because the GUI is another module and can't
  import `internal/`.
- **GUI** (`gui/`): Wails v3 (GTK4 + WebKitGTK 6.0) + Svelte 5/TypeScript in
  `gui/frontend/`. `service.go` exposes methods to JS (`main.GUI.<Method>`),
  polls the status every 2s (`status` event) and feeds the tray (`tray.go`).
  Errors reach JS as `error.cause = {code, message}`; user-facing text comes
  from the code→message map in `frontend/src/lib/errors.ts`.
- **Blocking layers** (`internal/blocker/`): `/etc/hosts`, iptables firewall,
  browser policies (Firefox/Chrome/Chromium/Brave) and process killing.
  The enforcer receives one `core.Spec{Domains, Apps, YouTube}` (merged from
  the active blocks).
- **YouTube filter** (`internal/ytfilter/`): per-block YouTube rules
  (`model.YouTubeRules`: home, shorts, related, subscriptions, explore,
  search, comments). Runs only inside the daemon (`SystemEnforcer.Filter`; the
  CLI saves rules and the daemon applies them on its next cycle). In-memory CA
  name-constrained to youtube.com → temporary trust (Chromium-family
  `open-turkey-filter.json` with `CACertificatesWithConstraints`, p11-kit
  `trust anchor` for Firefox) → its own `/etc/hosts` section
  (`# BEGIN OPEN-TURKEY-FILTER`) pointing YouTube at `127.42.42.42:443`, a
  reverse proxy that injects `assets/filter.css` + `assets/filter.js` (with the
  page's CSP nonce) and strips autoplay/Mix data. The page script polls
  `/__open-turkey/state` every second, so turning off is instant without a
  reload. Off = remove hosts section, pass-through for 2 min, then stop and
  remove trust; `filter-cleanup` (systemd `ExecStopPost`, daemon start,
  uninstall) removes every trace. ALL YouTube page knowledge (selectors, page
  types) lives in `assets/`; test against live YouTube with the hidden
  `youtube-filter-dev` command (see README "Development"). Removing YouTube
  rules (like sites and apps) is refused while the block is active and locked.
  The stand-alone YouTube blocker is the built-in block `model.YouTubeBlock`
  (`":youtube"`, created by DB migration v3, shown as "YouTube" via
  `model.DisplayName`). It reuses start/lock/unlock/schedules, can't be removed
  and only takes YouTube rules; names starting with `:` are reserved. Lists of
  user blocks (CLI `block list`, dashboard) hide built-ins (`model.IsBuiltinBlock`).
- **Redirect** (`internal/redirect/`): sends page visits to blocked sites to the
  user's links (global list + random switch, DB migration v4, `model.RedirectStatus`
  in the status). Daemon-only, like the YouTube filter: `Controller.Sync` runs a
  server on `127.42.42.43:443`/`:80` and returns the names it answers for;
  `blocker.ApplyHosts`/`ApplyBrowserPolicies` take those as `redirected` (hosts
  entry → server IP, exact-name policy exemption). No names returned = plain block,
  so every failure and the CLI fail closed; on shutdown the daemon reapplies plain
  layers. Links covered by an active block are skipped (`core.usableTargets`), so
  editing the list is allowed while locked.
- **Local CAs** (`internal/localca/`): name-constrained in-memory CAs and browser trust,
  shared by the YouTube filter and the redirect. All CAs go in one Chromium policy
  file (`open-turkey-filter.json`): Chromium doesn't merge a policy set in two files.
- **Daemon** (`internal/daemon/`): systemd service; every 5s calls
  `core.Enforce()` (expires timers, fires schedules, re-applies layers that
  were changed by hand) and serves the API.
- **DB** (`internal/db/`): SQLite at `/var/lib/open-turkey/open-turkey.db` (WAL).
  Versioned migrations via `PRAGMA user_version` in `migrate()`; newer dates are
  stored as UTC TEXT (`timeFormat`). Errors are classified with `ErrNotFound`/`ErrConflict`.
- **Lock** (`internal/lock/`): typing challenge that guards deactivating a
  block (`--lock`), adding friction against impulsive deactivation. While a
  block is active and locked, the core also refuses removing anything from it
  (only adding), so it can't be emptied to get around the challenge.
  A locked schedule is locked itself: `DeleteSchedule` refuses it, and
  removing it takes a challenge (`NewScheduleChallenge`/`UnlockSchedule`,
  API `/v1/schedules/{id}/unlock[/challenge]`). While a block has a locked
  schedule, removals from it and deleting it are refused (`refuseIfScheduleLocked`).

## System installation

`make install` copies everything out of the source tree: the real binary at
`/usr/local/bin/open-turkey-bin`, the `open-turkey` wrapper (does `exec sudo`),
the rule in `/etc/sudoers.d/open-turkey`, the `open-turkey.service` unit and the
DB in `/var/lib/open-turkey/`. The installed program doesn't depend on the
project folder. `make install-gui` installs `/usr/local/bin/open-turkey-gui`,
the `.desktop` entry (`io.github.openturkey.OpenTurkey`, matching the Wayland
app id), the icon and the autostart entry in `/etc/xdg/autostart/` (starts with `--tray`).

## Commands

Full usage and examples are in `README.md`. Summary:
`block create|add-site|add-app|remove-site|remove-app|list|info|remove`,
`block add-youtube|remove-youtube`, `block schedule add|list|remove`,
`youtube status|add|remove|start|stop|unlock|schedule add|list|remove` (the built-in YouTube blocker),
`redirect list|add|remove|random on|off`,
`start [--lock] [--lock-chars N] [--for 1h]`,
`stop`, `unlock`, `status`. Hidden: `filter-cleanup` (systemd `ExecStopPost`), `youtube-filter-dev`
(filter server alone, for selector work), `uninstall-check` (used by `make uninstall`, which is refused
while any block is active or any schedule exists; on success it clears the layers).
