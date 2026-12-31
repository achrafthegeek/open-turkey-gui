# Open Turkey GUI

**A free, Linux-native website and app blocker with a desktop app: an open-source alternative to [Cold Turkey](https://getcoldturkey.com/).**

Open Turkey GUI is a fork of **[Open Turkey](https://github.com/bdcdo/open-turkey)** by **Bruno Oliveira** ([@bdcdo](https://github.com/bdcdo)), which brought the Cold Turkey idea to Linux as a command-line tool and a `systemd` service. It blocks distracting websites and applications, and keeps them blocked even when you try to undo it on impulse. Cold Turkey is paid and focused on Windows and macOS. Open Turkey is free, written in Go, and built on the mechanisms Linux already uses to enforce policy.

This fork adds:

- a **desktop app** with a **system tray** icon and a **dashboard** of every session running now, with live countdowns;
- an **app picker** that lists installed and running apps;
- **timed blocks** and **weekly schedules**;
- a **YouTube filter** that hides the home feed, Shorts, suggestions, autoplay, comments and the other algorithmic feeds, in every browser and without an extension;
- a stand-alone **YouTube blocker** with its own lock and schedules: lock it with no time limit and only typing the unlock challenge turns it off;
- a **redirect**: blocked websites lead to links you pick, in order or at random, instead of an error page;
- **locked blocks can't be emptied**: while a block is locked you can add to it, but not remove anything;
- **locked schedules**: removing one takes the typing challenge, and its block can't be emptied or deleted in the meantime;
- a local API that lets the daemon and the GUI talk to each other;
- an English translation of the whole codebase.

All the original CLI features are still here.

> Open Turkey is an independent project. It is not affiliated with or endorsed by Cold Turkey or its developer.

---

## Install (desktop app)

### 1. Install the dependencies

You need:

- Linux with `systemd` and `iptables`
- **Go 1.26+**
- **Node.js 22+** with npm
- a C compiler
- the **GTK 4** and **WebKitGTK 6.0** development packages

Arch / CachyOS / Manjaro:

```bash
sudo pacman -S --needed base-devel go nodejs npm gtk4 webkitgtk-6.0 pkgconf iptables
```

Fedora:

```bash
sudo dnf install gcc golang nodejs npm gtk4-devel webkitgtk6.0-devel pkgconf-pkg-config iptables
```

Debian / Ubuntu (Ubuntu 24.04+ or Debian 13+):

```bash
sudo apt install build-essential nodejs npm libgtk-4-dev libwebkitgtk-6.0-dev pkg-config iptables
# Distribution Go packages are often too old: install Go 1.26+ from https://go.dev/dl/
```

Check that everything is in place:

```bash
go version && node --version && pkg-config --exists gtk4 webkitgtk-6.0 && echo OK
```

### 2. Build and install

```bash
git clone https://github.com/achrafthegeek/open-turkey-gui.git
cd open-turkey-gui
./install.sh --with-gui
```

Run it as your normal user: it asks for your password through `sudo` itself. The script:

- builds and installs the `open-turkey` CLI and the root daemon (`open-turkey.service`), then starts the daemon;
- builds the desktop app **as your user**, not as root, and installs it as `/usr/local/bin/open-turkey-gui`;
- adds **Open Turkey** to your applications menu and sets it to start in the tray when you log in.

Once installed, the program doesn't need the source folder any more.

### Updating

Pull the new version and run the same command again:

```bash
git pull
./install.sh --with-gui
```

The script detects the existing installation and updates it in place. It:

- **keeps your database**, including every block, its sites and apps, and your schedules;
- **restarts the daemon** with the new version. Active sessions carry on, along with their timers and locks, and nothing is unblocked during the restart;
- **restarts the desktop app** if it was running, so the tray icon comes back on the new version.

### 3. First run

Open **Open Turkey** from your applications menu, or run `open-turkey-gui`. Then:

1. Click **New block** and name it, for example `Social media`.
2. Add websites (`youtube.com`, or full URLs). Add apps by typing a process name, or click **Browse…** and pick from installed or running apps.
3. Click **Start**. Pick a duration (until stopped, 25 min, 1 h, 2 h, 4 h or custom), and optionally **lock** the block.

Closing the window keeps Open Turkey running in the tray. **The daemon does all the blocking, not the GUI.** Quitting the app, or never opening it, changes nothing about what is blocked.

## Using the desktop app

- **Dashboard:** every session running right now (regular blocks and the YouTube blocker), locked ones first, each with a live countdown (or "until unlocked"), the websites, apps and YouTube rules it blocks, and **Unlock…**/**Stop**. Totals at the top, and the next scheduled sessions of the week below.
- **Blocks:** every block with its status (inactive, active or locked) and a live countdown for timed blocks.
- **Block editor:**
  - add or remove websites and apps;
  - **Browse…** lists installed applications (`.desktop` entries, including Flatpak and Snap) and processes that are running right now;
  - you get a warning for app names short enough to match unrelated processes.
- **Start dialog:** set a duration and a lock, with a configurable challenge length.
- **Unlock dialog:** to deactivate a locked block early, you have to type a long random challenge.
  - The challenge is drawn as an image, so you can't copy it.
  - Pasting and dropping text are disabled.
  - If you make a mistake, it shows where the first error is.
- **YouTube** (left panel): a stand-alone **YouTube blocker** with its own switches for each part of YouTube, **Start…** (locked by default), **Unlock…** and its own schedules, plus a live status showing whether YouTube is being filtered right now. Every block page also has a YouTube card, so a regular block can hide parts of YouTube too. See [YouTube filter](#youtube-filter).
- **Redirect** (left panel): the links blocked websites lead to, and a **Random link** switch. See [Redirect](#redirect).
- **Schedules:** recurring windows such as weekdays 09:00–17:00 or Fri–Sat 22:00–06:00. During a window the block activates automatically, with an optional lock.
- **Tray menu:**
  - shows active blocks with their time left;
  - **Quick start** (until stopped, 25 min, 1 h, 2 h);
  - **Stop** for unlocked blocks;
  - **Open** and **Quit**.

  The icon is grey when idle, orange when a block is active and red when one is locked.

If the daemon isn't running, the app shows a banner with the command to start it: `sudo systemctl start open-turkey`.

## How it works: 4 enforcement layers

Open Turkey doesn't rely on one mechanism that's easy to get around. Each active block is enforced on four independent layers. A `systemd` daemon runs as root and re-applies them every 5 seconds if anything is changed:

1. **`/etc/hosts`:** resolves blocked domains to `0.0.0.0`. This affects every program, not just browsers.
2. **Firewall (iptables):** blocks network connections to the blocked sites, along with known DNS-over-HTTPS servers, which could otherwise be used to get around the hosts file.
3. **Browser enterprise policies:** managed `URLBlocklist`/`WebsiteFilter` policies for Firefox, Chromium, Google Chrome and Brave. You can't turn these off from inside the browser, not even in private or incognito mode.
4. **Process kill:** stops blocked apps that are running (SIGKILL).

The hosts and firewall layers work below the browser, so blocking still applies to browsers installed through Snap or Flatpak, which may not read the system-wide browser policy file.

## YouTube filter

Blocking youtube.com outright is often too much: you need it for a tutorial or a talk, and then the recommendations pull you in. A block can instead hide the parts of YouTube that are built to keep you watching, while search and the videos you look for keep working:

| Rule | What it hides |
|---|---|
| `home` | The home page feed (the page shows a short message instead) |
| `shorts` | Shorts shelves, tabs and links; a Short you open plays as a normal video |
| `related` | Suggestions next to and after a video, end screens, YouTube Mixes, and autoplay into a suggestion (playlists you picked keep working) |
| `subscriptions` | The subscriptions feed |
| `explore` | Explore, Trending, Gaming, Music, News and the other algorithmic feeds |
| `search` | "For you", "People also watched", Mixes and Shorts mixed into search results |
| `comments` | Comments |

Rules can be used in two ways:

- **The YouTube blocker:** a built-in block that only holds YouTube rules, with its own start, lock and schedules (the **YouTube** page in the app, `open-turkey youtube …` on the command line). Start it locked with no time limit and the only way to switch it off is typing the unlock challenge.
- **On a regular block**, next to its websites and apps, following that block's timer, schedule and lock.

Whichever way, rules can be added but not removed while their block is **active and locked**. When several active blocks have rules, the filter hides everything any of them asks for.

**How it works.** While any active block (the YouTube blocker included) has YouTube rules, the daemon:

1. generates a certificate authority **in memory**. It is limited by an X.509 name constraint to `youtube.com` and its subdomains, so browsers reject anything it signs for any other site. Its private key is never written to disk, and a new one is made every time the filter starts;
2. makes the browsers trust it **temporarily**: a managed policy (`CACertificatesWithConstraints`, Chrome/Chromium/Brave 132+) in its own `open-turkey-filter.json` file, plus a p11-kit trust anchor, which Firefox reads through the system store. Browsers pick both up without a restart;
3. points `youtube.com`, `www.youtube.com` and `m.youtube.com` at a local filter (`127.42.42.42:443`) in its own `/etc/hosts` section. The filter forwards every request to the real YouTube and adds a small style sheet and script to its pages. Videos and images are fetched directly from YouTube's CDNs and never pass through it.

The page script checks with the filter every second, so open tabs follow rule changes within about a second. When the last block with YouTube rules ends, the hosts section is removed, open tabs go back to normal **without a reload**, and two minutes later the filter stops and the policy files and anchor are removed. They are also removed when the service stops (including after a crash, through `ExecStopPost`) and when it starts. **Nothing is ever written to a browser profile.**

Limits:

- Browsers installed through **Snap or Flatpak** don't use the system trust store or policies, so they show a certificate error on YouTube while the filter is on.
- After a block starts, **reload** YouTube tabs that were already open.
- `music.youtube.com` and YouTube videos embedded on other sites aren't filtered.
- The filter runs inside the service: stopping the service turns it off. Site and app blocks stay in place.
- If an active block lists `youtube.com` as a website, YouTube is blocked outright and the filter stays off.
- YouTube changes its pages from time to time. Every page selector lives in [`internal/ytfilter/assets/`](internal/ytfilter/assets/), so a fix stays in one place.

## Redirect

By default a blocked website just doesn't load. Give Open Turkey a list of links, and opening a blocked website takes you to one of them instead: the next one in the list each time, or a random one if you switch **Random link** on. The list applies to every block. An empty list turns the redirect off.

```bash
open-turkey redirect add duolingo.com https://en.wikipedia.org/wiki/Special:Random
open-turkey redirect random on                  # or: off (go down the list in order)
open-turkey redirect list
open-turkey redirect remove duolingo.com
```

**How it works.** While websites are blocked and there are links to go to, the daemon runs a small local server on `127.42.42.43` (ports 443 and 80), points the blocked names at it in `/etc/hosts` instead of at `0.0.0.0`, and exempts those exact names from the browser policies. For HTTPS it uses the same kind of temporary, in-memory certificate authority as the YouTube filter, limited to the blocked domains and removed when the block ends. Requests are never forwarded to the blocked site or logged.

If the server can't run (for example because another program uses port 443 on every address) or the service stops, websites are blocked the plain way.

Limits:

- Each website is redirected with and without `www.`. Its **other subdomains are blocked without a redirect**: add them as websites of their own (`old.reddit.com`) to redirect them too.
- Links on a website that is blocked at the moment are skipped.
- **Firefox** reads its policies only when it starts: if it keeps showing its own "blocked" page, restart it.
- **Snap and Flatpak** browsers show a certificate error instead. The website stays blocked.

## Concepts

- **Block:** a set of sites and apps you want to block together.
- **Active:** a block that is in effect right now, so the system is enforcing it.
- **Lock:** a locked block can't be stopped normally, and nothing can be removed from it (adding is fine). The only way to deactivate it early is **unlock**, which means completing a typing challenge. That deliberate friction is there to outlast an impulse.
- **Timer:** a block activated with a duration deactivates automatically when the time runs out, even if it is locked.
- **Schedule:** a recurring window (days plus a start and end time) during which the daemon activates a block automatically. A **locked schedule** starts its sessions locked and is itself locked: removing it takes the typing challenge, and until it's removed nothing can be taken out of its block and the block can't be deleted.

## Command line

Everything in the GUI is also available from the terminal. The CLI works even when the daemon is stopped.

### CLI-only install

If you don't want the desktop app, you only need Go and `iptables`:

```bash
./install.sh
```

This:

- builds the CLI without CGo (it uses a pure-Go SQLite driver);
- installs `open-turkey`, a wrapper that runs the real binary `open-turkey-bin` through `sudo`, and adds a rule in `/etc/sudoers.d/open-turkey` so it runs without a password prompt;
- installs and starts `open-turkey.service`;
- creates the database at `/var/lib/open-turkey/open-turkey.db`.

You can add the GUI later with `./install.sh --with-gui`. The same command also updates an existing installation.

### 1) Create and configure a block

```bash
open-turkey block create social-media
open-turkey block add-site social-media instagram.com x.com facebook.com
open-turkey block add-app  social-media discord telegram
open-turkey block info social-media
open-turkey block list
```

### 2) Activate and deactivate

```bash
open-turkey start social-media                    # until stopped
open-turkey start social-media --lock             # locked
open-turkey start social-media --for 90m          # deactivates automatically
open-turkey start social-media --for 2h --lock --lock-chars 500
open-turkey status                                # timed blocks show the time left
open-turkey stop social-media                     # only if not locked
open-turkey unlock social-media                   # typing challenge, then deactivates
```

### 3) Edit a block's lists

```bash
open-turkey block remove-site social-media instagram.com
open-turkey block remove-app  social-media discord
open-turkey block remove social-media             # the block must be inactive
```

- If the block is **active**, the layers are re-applied straight away.
- While a block is **active and locked**, you can add to it but not remove anything (websites, apps or YouTube rules) until it ends or is unlocked. Otherwise emptying the block would get around the lock.
- If removing an item leaves an active block empty, the block is deactivated.
- App names must be at least 3 characters long. Names that would match essential processes (Open Turkey itself, the shell, the desktop session, `systemd`…) are rejected. The reason is that an app matches whenever its name appears anywhere in a process's command line.

### 4) YouTube

The stand-alone YouTube blocker has its own commands:

```bash
open-turkey youtube add home shorts related     # or: all  (open-turkey youtube add --help lists every rule)
open-turkey youtube start --lock                # until you type the challenge: no time limit
open-turkey youtube start --for 2h              # or a timed session (add --lock to lock it)
open-turkey youtube status
open-turkey youtube stop                        # only when unlocked
open-turkey youtube unlock                      # typing challenge, then it switches off
open-turkey youtube remove comments             # refused while it is locked

open-turkey youtube schedule add --days mon-fri --from 09:00 --to 17:00 --lock
open-turkey youtube schedule list
open-turkey youtube schedule remove 3
```

A regular block can carry YouTube rules too, next to its websites and apps:

```bash
open-turkey block add-youtube focus home shorts related   # or: all
open-turkey block remove-youtube focus comments           # refused while the block is locked
```

A block with only YouTube rules can be started like any other.

### 5) Schedules

```bash
open-turkey block schedule add work --days mon-fri --from 09:00 --to 17:00
open-turkey block schedule add games --days fri,sat --from 22:00 --to 06:00 --lock   # overnight
open-turkey block schedule list
open-turkey block schedule remove 2        # a locked schedule asks for the typing challenge
```

- `--days` accepts `mon-fri`, `mon,wed,fri`, `weekdays`, `weekend` or `all`.
- If `--to` is earlier than `--from`, the window ends the next day. A window belongs to the day it starts on.
- When the window starts, the block is activated until the window ends. If the block is already active with an earlier end time, its end time is extended instead.
- Each window fires only once. If you unlock or stop the block in the middle of a window, it isn't reactivated until the next window.
- A schedule added with `--lock` is locked: removing it takes the typing challenge (the same length as its lock), and until then nothing can be removed from its block and the block can't be deleted. Adding is always allowed.

## Service and logs

```bash
systemctl status open-turkey
systemctl restart open-turkey
journalctl -u open-turkey -f
```

### Local API

The daemon serves a small HTTP/JSON API on the Unix socket `/run/open-turkey/api.sock`. The GUI uses it to talk to the daemon. Any local user can write to the socket. That matches the existing sudoers rule, which already lets any local user run `open-turkey-bin` as root. Every request that changes state is logged with the caller's UID:

```bash
curl --unix-socket /run/open-turkey/api.sock http://localhost/v1/status
journalctl -u open-turkey | grep api:
```

## Development

You can work on the GUI without root by running a fake daemon that never touches the system:

```bash
make build && make gui
OPEN_TURKEY_SOCKET=$XDG_RUNTIME_DIR/ot-dev.sock ./open-turkey daemon --dry-run --db /tmp/ot-dev.db
OPEN_TURKEY_SOCKET=$XDG_RUNTIME_DIR/ot-dev.sock ./open-turkey-gui
```

To work on the YouTube filter's selectors against live YouTube, run its server alone and use a throwaway browser profile. This touches neither `/etc/hosts` nor any trust store:

```bash
./open-turkey youtube-filter-dev --listen 127.0.0.1:8443 --rules all   # SIGUSR1 toggles it on/off
chromium --user-data-dir=/tmp/ot-yt --ignore-certificate-errors \
  --host-resolver-rules="MAP www.youtube.com 127.0.0.1:8443" https://www.youtube.com
```

Tests: `CGO_ENABLED=0 go build ./... && go test ./...`. The architecture is described in [CLAUDE.md](CLAUDE.md).

## Uninstall

```bash
sudo make uninstall
```

This removes the CLI, the daemon, the sudoers rule and the desktop app, and clears every blocking layer (hosts entries, firewall rules, browser policies). The database in `/var/lib/open-turkey/` is kept.

Uninstalling is **refused while any block is active (locked or not) or any schedule exists**, so it can't be used to escape a block. It lists what is still in place and how to remove it:

```bash
open-turkey stop <block>               # or: open-turkey unlock <block> if it's locked
open-turkey block schedule list
open-turkey block schedule remove <id>  # locked schedules take the typing challenge
```

## Credits

- **Bruno Oliveira** ([@bdcdo](https://github.com/bdcdo)) is the creator and original author of [Open Turkey](https://github.com/bdcdo/open-turkey). He built the CLI, the daemon, the four blocking layers (hosts, firewall, browser policies, process kill), the typing-challenge lock and the Brave/Chromium support. This project exists thanks to his work.
- **Achraf Khadraoui** ([@achrafthegeek](https://github.com/achrafthegeek)) built this fork: the desktop app and system tray, the app picker, timers and schedules, the daemon API, and the English translation.
- Inspired by [Cold Turkey](https://getcoldturkey.com/), the blocker that started it all.
- Built with [Go](https://go.dev/), [Cobra](https://github.com/spf13/cobra), [modernc.org/sqlite](https://gitlab.com/cznic/sqlite), [Wails](https://wails.io/) and [Svelte](https://svelte.dev/).
- The unlock text uses [Atkinson Hyperlegible Mono](https://github.com/googlefonts/atkinson-hyperlegible-next-mono) (SIL Open Font License 1.1).

Contributions are welcome. Open an issue or a pull request.

## License

MIT. See [LICENSE](LICENSE). The original work is © 2026 Bruno Oliveira, and the modifications are © 2026 Achraf Khadraoui.
