# Open Turkey

A productivity blocker for Linux (command-line tool plus optional desktop app), backed by a `systemd` service.

> **Credits:** Open Turkey was created by **Bruno Oliveira** ([@bdcdo](https://github.com/bdcdo)) — original project: [github.com/bdcdo/open-turkey](https://github.com/bdcdo/open-turkey). This fork adds a desktop GUI (Wails + Svelte) with a system tray, timed blocks, weekly schedules, a local API for the daemon, and an English translation of the codebase. All credit for the original design and the blocking engine goes to him.

Open Turkey is an open-source, Linux-native alternative to [Cold Turkey](https://getcoldturkey.com/): it blocks distracting websites and applications and keeps them blocked, even against your own attempts to undo it on impulse. Where Cold Turkey is paid and centered on Windows/macOS, Open Turkey is free, built in Go, and designed around the way Linux actually enforces policy.

It organizes blocking into **blocks** — named groups of:

- **Sites** (domains, e.g. `youtube.com`)
- **Apps** (process names, e.g. `discord`, `telegram-desktop`)

When you **activate** a block, a daemon continuously ensures the blocking layers stay applied.

## How it works — 4 enforcement layers

Open Turkey doesn't rely on a single, easily-bypassed mechanism. Each active block is enforced on four independent layers, and a `systemd` daemon re-applies them every 5 seconds if anything is tampered with:

1. **`/etc/hosts`** — resolves blocked domains to `0.0.0.0` (affects every program, not just browsers).
2. **Firewall (iptables)** — blocks network connections to the blocked sites.
3. **Browser enterprise policies** — managed `URLBlocklist`/`WebsiteFilter` policies for Firefox, Chromium, Google Chrome and Brave. The user cannot disable these from inside the browser, not even in private/incognito mode.
4. **Process kill** — terminates blocked apps that are running (SIGKILL).

Because the hosts and firewall layers act below the browser, blocking works even for browsers installed via Snap or Flatpak (where the system-wide browser policy file may not be read).

## Installation

Prerequisites:

- Linux with `systemd`
- `iptables` available
- Go (to build), at `/usr/local/go/bin` or otherwise on your `PATH`

Recommended:

```bash
sudo ./install.sh
```

This:

- compiles the binary (`CGO_ENABLED=0`, pure-Go SQLite via `modernc.org/sqlite`)
- installs `open-turkey` (a wrapper) and `open-turkey-bin` (the real binary) into `/usr/local/bin`
- adds a rule in `/etc/sudoers.d/open-turkey` so it runs without a password prompt
- installs and starts the `systemd` service `open-turkey.service`
- creates the database at `/var/lib/open-turkey/open-turkey.db`

The installed program is independent of the source directory — once installed, you can remove the project folder and it keeps working.

### Desktop app (optional)

Open Turkey also ships a desktop GUI (`open-turkey-gui`) with everything the CLI does, plus a system-tray icon, an app picker and timers/schedules. To install it as well:

```bash
sudo ./install.sh --with-gui
```

Extra build requirements for the GUI: Node.js/npm and the GTK 4 + WebKitGTK 6.0 development packages (`pkg-config gtk4 webkitgtk-6.0` must succeed). The GUI is built as your user, not as root.

This adds **Open Turkey** to your applications menu and starts it in the tray at login. Closing the window keeps it in the tray. Blocking never depends on the GUI: the daemon enforces everything, and quitting the GUI changes nothing.

What the GUI offers:

- **Blocks dashboard**: every block with its status (inactive / active / locked) and a live countdown for timed blocks.
- **Block editor**: add or remove websites (full URLs are accepted) and apps. **Browse…** lets you pick from installed applications (`.desktop` entries, including Flatpak/Snap) or from processes that are running right now.
- **Start dialog**: choose a duration (until stopped, 25 min, 1 h, 2 h, 4 h or custom) and optionally lock the block with a challenge length.
- **Unlock dialog**: the typing challenge is drawn as an image, so it can't be copied, and pasting or dropping text is disabled.
- **Schedules**: recurring windows, e.g. weekdays 09:00–17:00.
- **Tray menu**: active blocks with time left, *Quick start* (until stopped / 25 min / 1 h / 2 h), *Stop* for unlocked blocks, and *Open*/*Quit*. The icon is grey when idle, orange when active and red when locked.

## Concepts

- **Block**: a set of sites/apps you want to block together.
- **Active**: a block that is currently in effect (the system is enforcing it).
- **Lock (`--lock`)**: when enabled, prevents deactivation via `stop`. The only way to deactivate a locked block early is `unlock`, which requires completing a typing challenge — deliberate friction to outlast an impulse.
- **Timer (`--for`)**: a block activated with a duration is deactivated automatically by the daemon when the time runs out, even if it is locked.
- **Schedule**: a recurring window (days + start/end time) during which the daemon activates a block automatically.

## Commands

### 1) Create and configure a block

```bash
open-turkey block create social-media
open-turkey block add-site social-media instagram.com x.com facebook.com
open-turkey block add-app  social-media discord telegram
```

Show details:

```bash
open-turkey block info social-media
```

List all blocks:

```bash
open-turkey block list
```

### 2) Activate / deactivate

Activate:

```bash
open-turkey start social-media
```

Activate with a lock:

```bash
open-turkey start social-media --lock
```

Activate for a fixed time (deactivates automatically, even if locked):

```bash
open-turkey start social-media --for 90m
open-turkey start social-media --for 2h --lock --lock-chars 500
```

Show status (timed blocks show the time left):

```bash
open-turkey status
```

Deactivate (only if not locked):

```bash
open-turkey stop social-media
```

Unlock a locked block (this also **deactivates** it):

```bash
open-turkey unlock social-media
```

### 3) Editing a block's lists

Remove a domain from a block:

```bash
open-turkey block remove-site social-media instagram.com
```

Notes:

- If the block is **active**, Open Turkey re-applies the layers so the change takes effect immediately. This also applies to locked blocks.
- If removing an item leaves an active block empty, the block is deactivated.
- App names must be at least 3 characters long. Names that would match essential processes (Open Turkey itself, the shell, the desktop session, `systemd`…) are rejected, because an app matches whenever its name appears anywhere in a process's command line.

Remove an app (process) from a block:

```bash
open-turkey block remove-app social-media discord
```

Remove an entire block (must be inactive):

```bash
open-turkey block remove social-media
```

### 4) Schedules

Activate a block automatically during a recurring window:

```bash
open-turkey block schedule add work --days mon-fri --from 09:00 --to 17:00
open-turkey block schedule add games --days fri,sat --from 22:00 --to 06:00 --lock   # overnight
open-turkey block schedule list
open-turkey block schedule remove 2
```

- `--days` accepts `mon-fri`, `mon,wed,fri`, `weekdays`, `weekend` or `all`.
- If `--to` is earlier than `--from`, the window ends the next day. A window belongs to the day it starts on.
- When the window starts, the daemon activates the block until the window ends. If the block is already active with an earlier end time, the end time is extended instead.
- Each window triggers only once. If you unlock or stop the block mid-window, it is not re-activated until the next window.

## Service (daemon) and logs

The daemon is managed by `systemd`:

```bash
systemctl status open-turkey
systemctl restart open-turkey
journalctl -u open-turkey -f
```

### Local API (used by the GUI)

The daemon serves a small HTTP/JSON API on the Unix socket `/run/open-turkey/api.sock`; this is what the GUI talks to. The socket is world-writable, matching the existing sudoers rule that already lets any local user run `open-turkey-bin` as root. Every state-changing request is logged with the caller's UID:

```bash
curl --unix-socket /run/open-turkey/api.sock http://localhost/v1/status
journalctl -u open-turkey | grep api:
```

## Uninstall

```bash
sudo make uninstall
```

## Credits

- **Bruno Oliveira** ([@bdcdo](https://github.com/bdcdo)) — original author of Open Turkey: CLI, daemon and the four blocking layers. Upstream: <https://github.com/bdcdo/open-turkey>.
- **Achraf Khadraoui** ([@achrafthegeek](https://github.com/achrafthegeek)) — desktop GUI, system tray, timers and schedules, daemon API, English translation.

## License

MIT — see [LICENSE](LICENSE). Original work © 2026 Bruno Oliveira; modifications © 2026 Achraf Khadraoui.
