#!/bin/bash
# =============================================================================
# Open Turkey - Install Script
# Productivity blocker for Linux
#
# This script builds and installs Open Turkey, or updates an existing
# installation: run it again after pulling new code. The database is kept,
# so blocks, active sessions, timers, locks and schedules carry on, and the
# daemon is restarted so the new version takes over at once.
#
# Run it as your normal user: it asks for sudo itself (the GUI is built as
# you, not as root, and a running GUI is restarted in your session).
# =============================================================================

set -euo pipefail

# --- Options ---
#   --with-gui   also builds and installs the graphical interface (open-turkey-gui)
WITH_GUI=0
FROM_USER=0   # internal: set when this script re-runs itself through sudo
for arg in "$@"; do
    case "$arg" in
        --with-gui) WITH_GUI=1 ;;
        --from-user) FROM_USER=1 ;;
        -h|--help)
            echo "Usage: ./install.sh [--with-gui]   (install, or update an existing installation)"
            exit 0
            ;;
        *)
            echo "Unknown option: $arg (use --with-gui or --help)"
            exit 1
            ;;
    esac
done

# --- Get root ---
# Open Turkey needs root privileges to copy the binaries to /usr/local/bin,
# install the systemd service and create the database directory.
#
# When started as a normal user, re-run this script through sudo, then
# restart the GUI in the user's own session if it was running (the root
# half can't do that: it doesn't have the desktop session's environment).
if [ "$(id -u)" -ne 0 ]; then
    gui_was_running=0
    pgrep -u "$(id -u)" -x open-turkey-gui >/dev/null 2>&1 && gui_was_running=1

    sudo "$0" "$@" --from-user

    if [ "$WITH_GUI" -eq 1 ] && [ "$gui_was_running" -eq 1 ]; then
        echo "==> Restarting the desktop app with the new version..."
        pkill -u "$(id -u)" -x open-turkey-gui || true
        for _ in $(seq 50); do
            pgrep -u "$(id -u)" -x open-turkey-gui >/dev/null 2>&1 || break
            sleep 0.1
        done
        setsid -f /usr/local/bin/open-turkey-gui --tray >/dev/null 2>&1
        echo "    Open Turkey is back in the tray."
    fi
    exit 0
fi

# Updating an existing installation?
UPDATING=0
[ -x /usr/local/bin/open-turkey-bin ] && UPDATING=1
if [ "$UPDATING" -eq 1 ]; then
    echo "==> Existing installation found: updating (blocks, sessions and schedules are kept)."
fi

# --- Go to the project directory ---
# Makes sure the make commands find the Makefile
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$SCRIPT_DIR"

# Builds run as the user who invoked sudo, so that build outputs,
# node_modules/ and the Go cache don't end up owned by root.
as_user() {
    if [ -n "${SUDO_USER:-}" ] && [ "$SUDO_USER" != "root" ]; then
        sudo -H -u "$SUDO_USER" env "PATH=$PATH" "$@"
    else
        "$@"
    fi
}

# --- Build the binary ---
echo "==> Step 1/2: Building Open Turkey..."
# An older install.sh built as root: drop that root-owned binary first.
if [ -n "${SUDO_USER:-}" ] && [ -f open-turkey ] && [ "$(stat -c %U open-turkey)" = "root" ]; then
    rm -f open-turkey
fi
as_user make build

# --- Install the binary and service, and configure systemd ---
echo "==> Step 2/2: Installing Open Turkey..."
make install

# --- GUI (optional) ---
if [ "$WITH_GUI" -eq 1 ]; then
    echo "==> GUI: checking dependencies..."
    missing=0
    command -v npm >/dev/null 2>&1 || { echo "  - npm (Node.js) not found"; missing=1; }
    command -v pkg-config >/dev/null 2>&1 || { echo "  - pkg-config not found"; missing=1; }
    if command -v pkg-config >/dev/null 2>&1; then
        pkg-config --exists gtk4 || { echo "  - GTK4 (dev) not found (pkg-config gtk4)"; missing=1; }
        pkg-config --exists webkitgtk-6.0 || { echo "  - WebKitGTK 6.0 (dev) not found (pkg-config webkitgtk-6.0)"; missing=1; }
    fi
    if [ "$missing" -ne 0 ]; then
        echo "Error: install the dependencies above and run again with --with-gui."
        echo "(The CLI and the service were installed normally.)"
        exit 1
    fi

    echo "==> GUI: building..."
    as_user make gui

    echo "==> GUI: installing..."
    make install-gui
fi

# --- Success message with usage instructions ---
echo ""
echo "============================================="
if [ "$UPDATING" -eq 1 ]; then
    echo "  Open Turkey updated successfully!"
else
    echo "  Open Turkey installed successfully!"
fi
echo "============================================="
echo ""
if [ "$UPDATING" -eq 1 ]; then
    echo "The daemon was restarted with the new version. Your blocks, active"
    echo "sessions (including timers and locks) and schedules were kept."
    if [ "$WITH_GUI" -eq 1 ] && [ "$FROM_USER" -eq 0 ]; then
        echo "If the desktop app is open, quit and reopen it to use the new version."
    fi
    echo ""
fi
echo "Useful commands:"
echo "  open-turkey block create <block>                  - Create a block"
echo "  open-turkey block add-site <block> <domains...>   - Add sites to a block"
echo "  open-turkey block remove-site <block> <domains...> - Remove sites from a block"
echo "  open-turkey start <block>                         - Activate a block"
echo "  open-turkey stop <block>                          - Deactivate a block (if not locked)"
echo "  open-turkey status                                - Show block status"
echo ""
echo "  open-turkey start <block> --for 1h                - Activate for a set time"
echo "  open-turkey block schedule add <block> --days mon-fri --from 09:00 --to 17:00"
echo ""
if [ "$WITH_GUI" -eq 1 ]; then
    echo "Desktop app: open 'Open Turkey' from your applications menu"
    echo "  (or run: open-turkey-gui). It starts in the tray when you log in."
    echo ""
fi
echo "Service management:"
echo "  systemctl status open-turkey   - Show service status"
echo "  systemctl restart open-turkey  - Restart the service"
echo "  journalctl -u open-turkey -f   - Follow logs in real time"
echo ""
