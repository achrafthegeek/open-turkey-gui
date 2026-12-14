#!/bin/bash
# =============================================================================
# Open Turkey - Install Script
# Productivity blocker for Linux
#
# This script automates building and installing Open Turkey.
# It must be run as root (or via sudo).
# =============================================================================

set -euo pipefail

# --- Options ---
#   --with-gui   also builds and installs the graphical interface (open-turkey-gui)
WITH_GUI=0
for arg in "$@"; do
    case "$arg" in
        --with-gui) WITH_GUI=1 ;;
        -h|--help)
            echo "Usage: sudo ./install.sh [--with-gui]"
            exit 0
            ;;
        *)
            echo "Unknown option: $arg (use --with-gui or --help)"
            exit 1
            ;;
    esac
done

# --- Check that the script is running as root ---
# Open Turkey needs root privileges to:
#   - copy the binary to /usr/local/bin
#   - install the systemd service
#   - create the database directory
if [ "$(id -u)" -ne 0 ]; then
    echo "Error: this script must be run as root."
    echo "Usage: sudo ./install.sh"
    exit 1
fi

# --- Go to the project directory ---
# Makes sure the make commands find the Makefile
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$SCRIPT_DIR"

# --- Build the binary ---
echo "==> Step 1/2: Building Open Turkey..."
make build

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

    # The GUI is built as the user who invoked sudo, so that
    # node_modules/ and the Go cache don't end up owned by root.
    echo "==> GUI: building..."
    if [ -n "${SUDO_USER:-}" ] && [ "$SUDO_USER" != "root" ]; then
        sudo -H -u "$SUDO_USER" env "PATH=$PATH" make gui
    else
        make gui
    fi

    echo "==> GUI: installing..."
    make install-gui
fi

# --- Success message with usage instructions ---
echo ""
echo "============================================="
echo "  Open Turkey installed successfully!"
echo "============================================="
echo ""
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
