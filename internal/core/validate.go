package core

import (
	"strings"

	"github.com/achrafthegeek/open-turkey-gui/pkg/model"
)

// MinAppNameLen is the minimum length of a blocked process name.
//
// App blocking compares the name against /proc/<pid>/comm (equality) and also
// checks whether it appears as a SUBSTRING of any argument in
// /proc/<pid>/cmdline (see blocker.matchesBlockedProcess). A short name like
// "a" would match practically every process on the system.
const MinAppNameLen = 3

// protectedArgs are command-line fragments of processes that must never be
// killed. If the name to block is a substring of any of them, it is refused:
// killing the daemon would turn blocking off, and killing the compositor or
// session would bring down the whole desktop.
var protectedArgs = []string{
	// Open Turkey itself (the daemon runs as "open-turkey-bin daemon").
	"/usr/local/bin/open-turkey-bin",
	"/usr/local/bin/open-turkey",
	"/usr/local/bin/open-turkey-gui",
	"daemon",
	// Session, compositor and essential services.
	"systemd", "dbus-daemon", "dbus-broker", "sudo", "login",
	"kwin_wayland", "kwin_x11", "plasmashell", "ksmserver",
	"gnome-shell", "mutter", "xwayland", "xorg",
	"sddm", "gdm", "lightdm", "pipewire", "wireplumber",
	"bash", "zsh", "fish",
}

// validateAppName checks whether a process name is safe to block.
func validateAppName(name string) error {
	n := strings.ToLower(strings.TrimSpace(name))
	if len(n) < MinAppNameLen {
		return newErr(model.ErrUnsafeAppName,
			"process name '%s' is too short (minimum %d characters): it would match too many processes",
			name, MinAppNameLen)
	}
	for _, p := range protectedArgs {
		if strings.Contains(p, n) {
			return newErr(model.ErrUnsafeAppName,
				"process name '%s' would match an essential process ('%s') and cannot be blocked",
				name, p)
		}
	}
	return nil
}
