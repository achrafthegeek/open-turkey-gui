# =============================================================================
# Open Turkey - Makefile
# Productivity blocker for Linux
# =============================================================================

# Name of the binary built by Go
BINARY_NAME=open-turkey

# Name of the binary installed on the system.
# The real binary is installed as "open-turkey-bin" so that the wrapper
# script the user runs can take the name "open-turkey".
BINARY_INSTALLED=open-turkey-bin

# Install location for binaries
INSTALL_PATH=/usr/local/bin

# sudoers file that allows running without a password.
# We use /etc/sudoers.d/ (a drop-in directory) instead of editing
# /etc/sudoers directly — the rule stays isolated and easy to remove.
SUDOERS_FILE=/etc/sudoers.d/open-turkey

# Where the systemd unit is installed
SERVICE_PATH=/etc/systemd/system

# Directory holding the SQLite database
DB_DIR=/var/lib/open-turkey

# Graphical interface (optional). It's a separate Go module (gui/) because it
# needs CGo (Wails + GTK4/WebKitGTK 6.0); the CLI keeps building without CGo.
GUI_BINARY=open-turkey-gui
APP_ID=io.github.openturkey.OpenTurkey
DESKTOP_DIR=/usr/share/applications
ICON_DIR=/usr/share/icons/hicolor/scalable/apps
AUTOSTART_DIR=/etc/xdg/autostart

# Add the Go toolchain installed in /usr/local/go/bin to PATH
export PATH := /usr/local/go/bin:$(PATH)

# -------------------------------------------------------
# build: compiles the binary
# CGO_ENABLED=0 because we use modernc.org/sqlite
# (pure Go implementation, no CGo dependency)
# -------------------------------------------------------
.PHONY: build
build:
	@echo ">> Building $(BINARY_NAME)..."
	CGO_ENABLED=0 go build -o $(BINARY_NAME) ./cmd/open-turkey

# -------------------------------------------------------
# install: builds, copies the binary, installs the systemd
#          service, creates the database directory,
#          configures sudoers and creates the wrapper script
#
# After installing, the user can run:
#   open-turkey start ...
# without typing "sudo" or a password.
# -------------------------------------------------------
.PHONY: install
install: build
	@echo ">> Installing the real binary as $(BINARY_INSTALLED)..."
	# The real binary gets a different name so the wrapper
	# script can take the name "open-turkey".
	# We copy to a temporary file and do an atomic rename.
	# This avoids "Text file busy" (ETXTBSY) while the daemon
	# is running the current binary.
	tmp="$(INSTALL_PATH)/.$(BINARY_INSTALLED).tmp.$$"; \
	cp $(BINARY_NAME) "$$tmp"; \
	chmod 755 "$$tmp"; \
	mv -f "$$tmp" $(INSTALL_PATH)/$(BINARY_INSTALLED)

	@echo ">> Creating the wrapper script at $(INSTALL_PATH)/$(BINARY_NAME)..."
	# The wrapper script is what the user runs when typing "open-turkey".
	# It calls "sudo open-turkey-bin" under the hood.
	# "exec" replaces the shell process with sudo, avoiding an
	# unnecessary intermediate process in the process tree.
	# "$$@" forwards all of the user's arguments (e.g. start, block, etc.)
	printf '#!/bin/bash\n\
# Open Turkey wrapper script\n\
# Calls the real binary (open-turkey-bin) through sudo, transparently.\n\
# The rule in /etc/sudoers.d/open-turkey allows this without a password.\n\
# "exec" replaces this process with sudo — no leftover shell.\n\
exec sudo $(INSTALL_PATH)/$(BINARY_INSTALLED) "$$@"\n' > $(INSTALL_PATH)/$(BINARY_NAME)
	chmod 755 $(INSTALL_PATH)/$(BINARY_NAME)

	@echo ">> Configuring sudoers for passwordless execution..."
	# sudoers rule: lets ANY user run open-turkey-bin
	# as root without a password.
	#   ALL ALL=(root) NOPASSWD: /usr/local/bin/open-turkey-bin
	#    |   |    |       |
	#    |   |    |       +-- no password prompt
	#    |   |    +---------- runs as root
	#    |   +--------------- any user
	#    +------------------- on any host
	#
	# chmod 440: only root and the root group can read the file.
	# This is mandatory — sudo refuses files with open permissions.
	printf 'ALL ALL=(root) NOPASSWD: $(INSTALL_PATH)/$(BINARY_INSTALLED)\n' > $(SUDOERS_FILE)
	chmod 440 $(SUDOERS_FILE)

	@echo ">> Installing the systemd service..."
	cp systemd/open-turkey.service $(SERVICE_PATH)/open-turkey.service
	chmod 644 $(SERVICE_PATH)/open-turkey.service

	@echo ">> Creating the database directory at $(DB_DIR)..."
	mkdir -p $(DB_DIR)

	@echo ">> Enabling and (re)starting the service..."
	# "restart" (not "start"): on an update the service is already running
	# the old binary. Restarting loads the new one; it reads the existing
	# database at startup, so blocks, active sessions, timers and locks
	# carry on as before. Stopping the daemon doesn't clear the blocking
	# layers, so nothing is unblocked during the restart.
	systemctl daemon-reload
	systemctl enable open-turkey.service
	systemctl restart open-turkey.service

	@echo ">> Installation complete!"

# -------------------------------------------------------
# gui: builds the graphical interface (open-turkey-gui)
#
# Requires Node.js/npm and the GTK4 and WebKitGTK 6.0
# development libraries (pkg-config: gtk4 webkitgtk-6.0).
# Run as a regular user (not root): npm creates node_modules/.
# -------------------------------------------------------
.PHONY: gui
gui:
	@echo ">> Building the GUI frontend..."
	cd gui/frontend && npm ci && npm run build
	@echo ">> Building $(GUI_BINARY)..."
	cd gui && CGO_ENABLED=1 go build -tags production -trimpath -ldflags "-s -w" -o ../$(GUI_BINARY) .

# -------------------------------------------------------
# install-gui: installs the already-built GUI (run "make gui" first),
#              the application-menu entry, the icon and the
#              autostart entry (starts in the tray at login)
# -------------------------------------------------------
.PHONY: install-gui
install-gui:
	@test -f $(GUI_BINARY) || { echo "Error: $(GUI_BINARY) not found. Run 'make gui' first (as a regular user)."; exit 1; }
	@echo ">> Installing $(GUI_BINARY)..."
	tmp="$(INSTALL_PATH)/.$(GUI_BINARY).tmp.$$$$"; \
	cp $(GUI_BINARY) "$$tmp"; \
	chmod 755 "$$tmp"; \
	mv -f "$$tmp" $(INSTALL_PATH)/$(GUI_BINARY)
	install -Dm644 packaging/$(APP_ID).desktop $(DESKTOP_DIR)/$(APP_ID).desktop
	install -Dm644 packaging/$(APP_ID).svg $(ICON_DIR)/$(APP_ID).svg
	install -Dm644 packaging/open-turkey-gui-autostart.desktop $(AUTOSTART_DIR)/open-turkey-gui.desktop
	-gtk-update-icon-cache -q -t /usr/share/icons/hicolor 2>/dev/null
	-update-desktop-database -q $(DESKTOP_DIR) 2>/dev/null
	@echo ">> GUI installed. Open 'Open Turkey' from your applications menu."

# -------------------------------------------------------
# uninstall: stops and disables the service, removes the
#            binaries and the systemd unit
#
# Refused while any block is active or any schedule exists:
# otherwise uninstalling would be a way around a (locked)
# block. "open-turkey-bin uninstall-check" exits non-zero in
# that case, and on success removes leftover blocking layers.
# It runs twice: before touching anything, and again once the
# daemon is stopped (nothing can start a block in between);
# if that second check fails, the service is started again.
# -------------------------------------------------------
.PHONY: uninstall
uninstall:
	@echo ">> Checking that no block or schedule is in place..."
	@if [ -x $(INSTALL_PATH)/$(BINARY_INSTALLED) ]; then \
		$(INSTALL_PATH)/$(BINARY_INSTALLED) uninstall-check || { echo ">> Uninstall aborted: nothing was removed."; echo "   (If the error says unknown command, the installed binary predates this check: run sudo ./install.sh first.)"; exit 1; }; \
	else \
		echo "   ($(INSTALL_PATH)/$(BINARY_INSTALLED) not found, skipping the check)"; \
	fi

	@echo ">> Stopping the service..."
	-systemctl stop open-turkey.service

	@if [ -x $(INSTALL_PATH)/$(BINARY_INSTALLED) ] && ! $(INSTALL_PATH)/$(BINARY_INSTALLED) uninstall-check; then \
		echo ">> Uninstall aborted: restarting the service, nothing was removed."; \
		systemctl start open-turkey.service; \
		exit 1; \
	fi

	@echo ">> Disabling the service..."
	-systemctl disable open-turkey.service

	@echo ">> Removing the service file..."
	rm -f $(SERVICE_PATH)/open-turkey.service
	systemctl daemon-reload

	@echo ">> Removing the wrapper script and the real binary..."
	rm -f $(INSTALL_PATH)/$(BINARY_NAME)
	rm -f $(INSTALL_PATH)/$(BINARY_INSTALLED)

	@echo ">> Removing the sudoers rule..."
	rm -f $(SUDOERS_FILE)

	@echo ">> Removing the GUI (if installed)..."
	rm -f $(INSTALL_PATH)/$(GUI_BINARY)
	rm -f $(DESKTOP_DIR)/$(APP_ID).desktop
	rm -f $(ICON_DIR)/$(APP_ID).svg
	rm -f $(AUTOSTART_DIR)/open-turkey-gui.desktop

	@echo ">> Uninstall complete!"

# -------------------------------------------------------
# clean: removes build artifacts
# -------------------------------------------------------
.PHONY: clean
clean:
	@echo ">> Cleaning build artifacts..."
	rm -f $(BINARY_NAME) $(GUI_BINARY)
	rm -rf gui/frontend/dist
	@echo ">> Clean complete!"
