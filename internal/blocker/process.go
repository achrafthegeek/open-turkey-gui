// =============================================================================
// Package blocker — Open Turkey process termination module
// =============================================================================
//
// This file implements the "process killer" — the part of Open Turkey that
// closes blocked programs (such as browsers or distracting apps). Here's how
// it works on Linux:
//
// WHAT IS A PROCESS?
// ------------------
// Every program running on your computer is a "process". When you open
// Firefox, Linux creates a process for it. Each process gets a unique number
// called a PID (Process ID), like an ID card — no other live process has the
// same number.
//
// WHAT IS /proc?
// --------------
// Linux has a virtual filesystem called /proc. It doesn't really exist on disk
// — the kernel generates this information in real time. Every live process has
// a /proc/[PID]/ folder with various information about it, as if each process
// had a "record card" the kernel keeps up to date.
//
// Two files interest us:
//
//	/proc/[PID]/comm    → The short process name (15 characters max).
//	                      Example: "firefox", "chrome", "slack"
//
//	/proc/[PID]/cmdline → The full command line used to start the process.
//	                      Example: "/usr/bin/firefox --new-window".
//	                      Arguments are separated by null bytes (\0), not
//	                      spaces — a Linux quirk.
//
// HOW DO WE "KILL" A PROCESS?
// ---------------------------
// On Linux, processes communicate through "signals" — special messages
// delivered by the kernel. There are several kinds:
//
//	SIGTERM (signal 15) → "Please exit gracefully." The process can catch this
//	                      signal, save its data and exit calmly.
//
//	SIGKILL (signal 9)  → "Die NOW." The process can NOT catch, ignore or
//	                      block this signal. The kernel kills it on the spot,
//	                      with no chance to do anything. It's the "emergency
//	                      button".
//
// We use SIGKILL because we're dealing with programs the user wants BLOCKED.
// There's no point politely asking Firefox to close — the user may have a tab
// open on the blocked site and the browser could simply ignore the request.
//
// WHY DO WE NEED ROOT?
// --------------------
// A regular user can only kill their own processes. But since Open Turkey runs
// as root (it needs that to edit /etc/hosts and iptables), it can also kill
// any process on the system.
//
// SAFETY PRECAUTIONS:
// -------------------
//   - We never kill PID 1 (init/systemd) — it's the "parent" of all processes.
//     Killing it would bring down the whole system.
//   - We never kill our own process — that would be suicide; blocking would stop.
//   - Processes can disappear at any moment (the user closed it, or it exited on
//     its own). That causes race conditions — we try to read the record of a
//     process that no longer exists. We simply ignore those errors and move on.
//
// =============================================================================
package blocker

import (
	"os"
	"strconv"
	"strings"
	"syscall"
)

// KillBlocked walks every live process on the system and kills those whose
// names match the given list.
//
// Parameters:
//   - processNames: names of programs to kill.
//     Examples: ["firefox", "chrome", "slack", "discord"]
//
// Returns:
//   - int:   number of processes actually killed.
//   - error: an error if /proc can't be read (if that fails, something is
//     seriously wrong with the system).
//
// Example:
//
//	killed, err := blocker.KillBlocked([]string{"firefox", "chrome"})
//	fmt.Printf("Processes killed: %d\n", killed)
func KillBlocked(processNames []string) (int, error) {
	// If the process list is empty, there's nothing to do.
	// Return 0 killed and no error.
	if len(processNames) == 0 {
		return 0, nil
	}

	// Read the contents of /proc. Each entry can be:
	// - A number (e.g. "1234") → a process folder (PID)
	// - A name (e.g. "cpuinfo", "meminfo") → a system file, ignored
	entries, err := os.ReadDir("/proc")
	if err != nil {
		// If we can't read /proc, something is seriously wrong.
		// Maybe /proc isn't mounted (very rare on Linux).
		return 0, err
	}

	// Get our own PID so we don't accidentally kill ourselves.
	// os.Getpid() returns the PID of the currently running program (Open Turkey).
	selfPID := os.Getpid()

	// Count of processes successfully killed.
	killed := 0

	// Walk each /proc entry looking for PIDs.
	for _, entry := range entries {
		// Try converting the entry name to a number.
		// If it works, it's a PID; otherwise it's a system file and we skip it.
		// Example: "1234" becomes 1234, but "cpuinfo" fails.
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			// Not a number → not a PID → next.
			continue
		}

		// SAFETY: Never kill PID 1 (init/systemd).
		// PID 1 is the first process the kernel starts — the ancestor of every
		// other process. Killing it would cause a kernel panic or shut the
		// system down.
		if pid == 1 {
			continue
		}

		// SAFETY: Never kill our own process.
		// If we killed ourselves, Open Turkey would stop working and every
		// block that depends on continuous monitoring would fail.
		if pid == selfPID {
			continue
		}

		// Check whether this process matches any name in the block list,
		// using two detection strategies (explained below).
		if matchesBlockedProcess(pid, processNames) {
			// Found a blocked process! Send SIGKILL (signal 9).
			//
			// syscall.Kill() asks the kernel to deliver a signal to a process.
			// SIGKILL is the most aggressive signal — it kills the process
			// instantly and it can NOT intercept or ignore it.
			err := syscall.Kill(pid, syscall.SIGKILL)
			if err != nil {
				// If killing failed, the process probably exited on its own
				// between reading /proc and trying to kill it. That's a race
				// condition — normal on systems with many processes. Just
				// ignore it and continue.
				continue
			}
			// Process killed successfully! Increment the counter.
			killed++
		}
	}

	// Return how many processes we killed. No error here, because individual
	// errors from processes that vanished are normal and were handled above.
	return killed, nil
}

// matchesBlockedProcess reports whether a process (identified by PID) has a
// name matching any of the names in the block list.
//
// We use TWO detection strategies to maximize the chance of catching the right
// process:
//
//  1. /proc/[pid]/comm — the short process name (fast and simple).
//     Works well for programs with short names like "firefox" or "chrome".
//     Limitation: 15 characters max. "firefox-esr" shows up as "firefox-esr",
//     but very long names get truncated.
//
//  2. /proc/[pid]/cmdline — the full command line (more detailed).
//     Contains the full path and all arguments. Useful when the comm name
//     doesn't match but the full executable does.
//     Example: comm may be "python3", while cmdline reveals
//     "/usr/bin/python3 /opt/slack/slack".
func matchesBlockedProcess(pid int, processNames []string) bool {
	// Build the base path for this PID: "/proc/1234"
	pidPath := "/proc/" + strconv.Itoa(pid)

	// --- STRATEGY 1: Check /proc/[pid]/comm ---
	//
	// The comm file contains only the executable name, without path or
	// arguments. It's the quickest way to identify a process.
	// Example content: "firefox\n" (with a trailing newline)
	commBytes, err := os.ReadFile(pidPath + "/comm")
	if err == nil {
		// strings.TrimSpace strips leading/trailing whitespace and newlines.
		// "firefox\n" becomes "firefox".
		comm := strings.TrimSpace(string(commBytes))

		// Compare against each name using EqualFold, which is
		// case-insensitive. So "Firefox", "FIREFOX" and "firefox" are all
		// recognized.
		for _, name := range processNames {
			if strings.EqualFold(comm, name) {
				return true
			}
		}
	}
	// If reading comm failed, the process may have disappeared.
	// Not a problem — we try the next strategy.

	// --- STRATEGY 2: Check /proc/[pid]/cmdline ---
	//
	// The cmdline file contains the full command line used to start the
	// process. Arguments are separated by null bytes (\0), not spaces — a
	// Linux kernel convention.
	//
	// Example (showing \0 as |):
	//   /usr/bin/firefox|--new-window|https://google.com
	//
	// Each piece between the \0s is one command "argument".
	cmdlineBytes, err := os.ReadFile(pidPath + "/cmdline")
	if err != nil {
		// If we can't read cmdline, the process is gone.
		// We can neither confirm nor deny — return false (no match).
		return false
	}

	// Convert the bytes to a string and split on null bytes (\0).
	// Result: ["/usr/bin/firefox", "--new-window", "https://google.com"]
	cmdline := string(cmdlineBytes)
	args := strings.Split(cmdline, "\x00")

	// Check each command-line argument against each name in the list.
	// We use Contains rather than EqualFold because the full path may be
	// "/usr/bin/firefox" and we want to find "firefox" inside it.
	//
	// Everything is lowercased so the comparison is case-insensitive.
	for _, arg := range args {
		// Empty arguments can appear (especially the last one, after the
		// trailing \0). Skip them to avoid false positives.
		if arg == "" {
			continue
		}
		argLower := strings.ToLower(arg)
		for _, name := range processNames {
			if strings.Contains(argLower, strings.ToLower(name)) {
				return true
			}
		}
	}

	// Neither strategy found a match — this process isn't on the list.
	return false
}
