// Package blocker implements site blocking at the operating-system level.
//
// HOW BLOCKING VIA /etc/hosts WORKS:
//
// When you type "facebook.com" into the browser, the operating system has to
// find out the real IP address of that server (e.g. 157.240.1.35). To do so it
// performs a "DNS lookup" — basically asking a name server "what is the IP of
// facebook.com?".
//
// BUT before doing that lookup over the internet, Linux ALWAYS checks the
// /etc/hosts file first. This file works like a "local phone book": if the
// domain is listed there, the system uses the IP defined in the file and does
// NOT even query external DNS.
//
// The trick is simple: we map the domains we want to block to the address
// 0.0.0.0 (an invalid/non-existent destination). When the browser tries to
// reach the site, it gets this fake IP and the connection fails immediately.
//
// WHY 0.0.0.0 AND NOT 127.0.0.1?
// 127.0.0.1 (localhost) might have a web server running and would show a
// confusing error page. 0.0.0.0 simply does not exist as a destination — the
// connection fails instantly, with no waiting. It is faster and cleaner.
//
// IMPORTANT: This block affects ALL programs on the computer, not just the
// browser. Apps, email clients, anything that uses DNS will be blocked. That is
// why it is so effective — you can't get around it by switching browsers.
//
// HOW WE MANAGE OUR SECTION:
// To avoid messing up the original /etc/hosts entries (which may include
// important system settings), we use special markers:
//
//	# BEGIN OPEN-TURKEY
//	0.0.0.0 facebook.com
//	0.0.0.0 www.facebook.com
//	# END OPEN-TURKEY
//
// That way, when we need to remove the block, we know exactly which lines are
// ours and which belong to the system. We never touch anything outside the
// markers.
package blocker

import (
	"fmt"
	"os"
	"strings"
	"sync"
)

// hostsMu serializes every read-modify-write of /etc/hosts within this
// process: the daemon writes the main section and the YouTube filter's
// section from different goroutines.
var hostsMu sync.Mutex

// hostsPath is the path of the Linux hosts file.
// This file exists on every Unix/Linux system and is read automatically by the
// operating system before any DNS lookup.
const hostsPath = "/etc/hosts"

// beginMarker and endMarker delimit the section managed by Open Turkey.
// Everything BETWEEN these two lines was written by us and can be safely
// removed. Everything OUTSIDE these lines belongs to the system and must NEVER
// be changed.
const (
	beginMarker = "# BEGIN OPEN-TURKEY"
	endMarker   = "# END OPEN-TURKEY"
)

// ApplyHosts takes a list of domains and blocks all of them in /etc/hosts.
//
// The process is:
//  1. Read the current content of /etc/hosts (to preserve system entries)
//  2. Remove any previous Open Turkey section (avoids duplicates)
//  3. Build a new section with every domain pointing to 0.0.0.0
//  4. Write the file back with the correct permissions (0644)
//
// For each domain we add TWO entries:
//   - 0.0.0.0 domain.com       (without www)
//   - 0.0.0.0 www.domain.com   (with www)
//
// This is needed because "facebook.com" and "www.facebook.com" are treated as
// DIFFERENT domains by the system. If we blocked only one, the user could get
// in through the other.
//
// Names listed in redirected (see RedirectNames) point at the local redirect
// server (RedirectIP) instead of 0.0.0.0.
func ApplyHosts(domains, redirected []string) error {
	hostsMu.Lock()
	defer hostsMu.Unlock()

	// Step 1: Read the current content of /etc/hosts.
	// We must preserve everything that is already there (system entries such
	// as "127.0.0.1 localhost") and only add/update our section.
	content, err := os.ReadFile(hostsPath)
	if err != nil {
		return fmt.Errorf("failed to read %s: %w", hostsPath, err)
	}

	// Step 2: Remove any previous Open Turkey section.
	// This guarantees we won't end up with duplicate entries if the user
	// changes the list of blocked sites.
	cleanContent := removeOpenTurkeySection(string(content))

	// Step 3: Build the new section with the blocked domains.
	// Each domain gets two lines: one with and one without "www.".
	var section strings.Builder
	section.WriteString(beginMarker + "\n")

	for _, line := range hostsLines(domains, redirected) {
		section.WriteString(line + "\n")
	}

	section.WriteString(endMarker + "\n")

	// Step 4: Join the original content (without our old section) with the new
	// section. We make sure there is a newline between the existing content and
	// our section to keep the file tidy and readable.
	finalContent := cleanContent
	if !strings.HasSuffix(finalContent, "\n") && finalContent != "" {
		finalContent += "\n"
	}
	finalContent += section.String()

	// Step 5: Write the file back.
	// Permission 0644 means:
	//   - Owner (root): read and write (6 = 4+2)
	//   - Group: read only (4)
	//   - Others: read only (4)
	// This is the default permission of /etc/hosts on most Linux distributions.
	if err := os.WriteFile(hostsPath, []byte(finalContent), 0644); err != nil {
		return fmt.Errorf("failed to write %s: %w", hostsPath, err)
	}

	return nil
}

// RemoveHosts removes all Open Turkey blocks from /etc/hosts.
//
// It is called when the blocking period ends or when the user disables the
// blocker. It removes ONLY the lines between our markers, preserving the rest
// of the file.
func RemoveHosts() error {
	hostsMu.Lock()
	defer hostsMu.Unlock()

	// Step 1: Read the current content.
	content, err := os.ReadFile(hostsPath)
	if err != nil {
		return fmt.Errorf("failed to read %s: %w", hostsPath, err)
	}

	// Step 2: Remove the Open Turkey section.
	cleanContent := removeOpenTurkeySection(string(content))

	// Step 3: Write the file back without our section.
	if err := os.WriteFile(hostsPath, []byte(cleanContent), 0644); err != nil {
		return fmt.Errorf("failed to write %s: %w", hostsPath, err)
	}

	return nil
}

// IsHostsApplied reports whether ALL domains in the list are blocked in
// /etc/hosts.
//
// It returns true ONLY if:
//  1. The Open Turkey BEGIN/END markers exist in the file
//  2. EVERY expected domain is present in the section (both with and without "www.")
//
// If ANY domain is missing it returns false. This matters for detecting someone
// manually editing /etc/hosts to get around the block, and for noticing that the
// redirect was switched on or off (the names then need another address).
func IsHostsApplied(domains, redirected []string) bool {
	// Try to read the file. If that fails (e.g. no permission), we treat the
	// block as NOT applied, since we have no way to confirm it.
	content, err := os.ReadFile(hostsPath)
	if err != nil {
		return false
	}

	text := string(content)

	// Check 1: Do the markers exist?
	// If not, Open Turkey never wrote to this file or someone removed our
	// section manually.
	//
	// Check 2: Extract only the content of our section.
	// We check the domains INSIDE the section rather than the whole file,
	// because the user may have their own entries for these domains outside
	// our section (unlikely, but possible).
	section, found := extractSection(text, beginMarker, endMarker)
	if !found {
		return false
	}

	// Check 3: Is every expected line present? Whole lines are compared, so
	// "facebook.com.br" never passes for "facebook.com".
	present := make(map[string]bool)
	for _, line := range strings.Split(section, "\n") {
		present[strings.TrimSpace(line)] = true
	}
	for _, line := range hostsLines(domains, redirected) {
		if !present[line] {
			return false
		}
	}
	return true
}

// hostsLines returns the section's entries: every domain with and without
// "www.", because the system treats those as DIFFERENT names.
func hostsLines(domains, redirected []string) []string {
	toRedirect := make(map[string]bool, len(redirected))
	for _, n := range redirected {
		toRedirect[n] = true
	}
	var lines []string
	for _, name := range hostNames(domains) {
		ip := "0.0.0.0"
		if toRedirect[name] {
			ip = RedirectIP
		}
		lines = append(lines, ip+" "+name)
	}
	return lines
}

// hostNames lists the names written to /etc/hosts for domains: each one as
// given plus its "www." counterpart, without duplicates.
func hostNames(domains []string) []string {
	var names []string
	seen := make(map[string]bool)
	add := func(n string) {
		if !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	for _, domain := range domains {
		// Normalize inputs like "https://example.com/" or "example.com/".
		domain = NormalizeDomain(domain)
		if domain == "" {
			continue
		}
		add(domain)
		if withoutWWW, ok := strings.CutPrefix(domain, "www."); ok {
			add(withoutWWW)
		} else {
			add("www." + domain)
		}
	}
	return names
}

// removeOpenTurkeySection removes the main Open Turkey section (markers
// included). It is used both by ApplyHosts (to clean up before rewriting)
// and by RemoveHosts. Other sections (such as the YouTube filter's) are kept.
func removeOpenTurkeySection(content string) string {
	return removeSection(content, beginMarker, endMarker)
}

// extractOpenTurkeySection returns only the content of the main section.
//
// Used by IsHostsApplied to check which domains are blocked without being
// confused by entries outside our section.
func extractOpenTurkeySection(content string) string {
	section, _ := extractSection(content, beginMarker, endMarker)
	return section
}

// removeSection removes everything between the begin and end marker lines
// (inclusive). Markers are compared as whole lines, so "# BEGIN OPEN-TURKEY"
// never matches "# BEGIN OPEN-TURKEY-FILTER".
//
// The algorithm walks the file line by line:
//   - While OUTSIDE the markers, keep the line
//   - On BEGIN, start skipping lines
//   - On END, stop skipping (and skip the END line itself too)
//   - What remains is the original system content, untouched
func removeSection(content, begin, end string) string {
	lines := strings.Split(content, "\n")
	var result []string
	inSection := false

	for _, line := range lines {
		switch strings.TrimSpace(line) {
		case begin:
			inSection = true
			continue
		case end:
			inSection = false
			continue
		}
		if !inSection {
			result = append(result, line)
		}
	}

	// Strip extra trailing blank lines to keep the file clean, and end with a
	// newline (Unix convention) if anything is left.
	finalText := strings.TrimRight(strings.Join(result, "\n"), "\n")
	if finalText != "" {
		finalText += "\n"
	}
	return finalText
}

// extractSection returns the lines between the begin and end marker lines,
// and whether a complete section (both markers) was found.
func extractSection(content, begin, end string) (string, bool) {
	var section []string
	inSection := false
	for _, line := range strings.Split(content, "\n") {
		switch strings.TrimSpace(line) {
		case begin:
			inSection = true
			continue
		case end:
			if inSection {
				return strings.Join(section, "\n"), true
			}
			continue
		}
		if inSection {
			section = append(section, line)
		}
	}
	return strings.Join(section, "\n"), false
}
