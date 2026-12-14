package blocker

// The YouTube filter (internal/ytfilter) has its own /etc/hosts section,
// separate from the main one, which points YouTube's names at the local
// filter instead of at 0.0.0.0:
//
//	# BEGIN OPEN-TURKEY-FILTER
//	127.42.42.42 youtube.com
//	127.42.42.42 www.youtube.com
//	127.42.42.42 m.youtube.com
//	# END OPEN-TURKEY-FILTER
//
// Keeping it separate means the main section can be rewritten (sites added or
// removed) without touching the filter, and the filter can be switched off
// without touching the site blocks.

import (
	"fmt"
	"os"
	"strings"
)

const (
	filterBeginMarker = "# BEGIN OPEN-TURKEY-FILTER"
	filterEndMarker   = "# END OPEN-TURKEY-FILTER"
)

// ApplyFilterHosts points every name at ip in the filter's section.
func ApplyFilterHosts(ip string, names []string) error {
	hostsMu.Lock()
	defer hostsMu.Unlock()
	return applyFilterHostsAt(hostsPath, ip, names)
}

// RemoveFilterHosts removes the filter's section (and nothing else).
func RemoveFilterHosts() error {
	hostsMu.Lock()
	defer hostsMu.Unlock()
	return removeFilterHostsAt(hostsPath)
}

// IsFilterHostsApplied reports whether the filter's section holds exactly
// the expected entries.
func IsFilterHostsApplied(ip string, names []string) bool {
	content, err := os.ReadFile(hostsPath)
	if err != nil {
		return false
	}
	return filterSectionMatches(string(content), ip, names)
}

func filterSection(ip string, names []string) string {
	var b strings.Builder
	b.WriteString(filterBeginMarker + "\n")
	for _, n := range names {
		fmt.Fprintf(&b, "%s %s\n", ip, n)
	}
	b.WriteString(filterEndMarker + "\n")
	return b.String()
}

func applyFilterHostsAt(path, ip string, names []string) error {
	content, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("failed to read %s: %w", path, err)
	}
	out := removeSection(string(content), filterBeginMarker, filterEndMarker)
	if out != "" && !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	out += filterSection(ip, names)
	if err := os.WriteFile(path, []byte(out), 0644); err != nil {
		return fmt.Errorf("failed to write %s: %w", path, err)
	}
	return nil
}

func removeFilterHostsAt(path string) error {
	content, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("failed to read %s: %w", path, err)
	}
	if _, found := extractSection(string(content), filterBeginMarker, filterEndMarker); !found &&
		!strings.Contains(string(content), filterBeginMarker) {
		return nil // nothing of ours: don't rewrite the file
	}
	out := removeSection(string(content), filterBeginMarker, filterEndMarker)
	if err := os.WriteFile(path, []byte(out), 0644); err != nil {
		return fmt.Errorf("failed to write %s: %w", path, err)
	}
	return nil
}

func filterSectionMatches(content, ip string, names []string) bool {
	section, found := extractSection(content, filterBeginMarker, filterEndMarker)
	if !found {
		return false
	}
	want := strings.TrimSuffix(filterSection(ip, names), "\n")
	want = strings.TrimPrefix(want, filterBeginMarker+"\n")
	want = strings.TrimSuffix(want, filterEndMarker)
	return strings.TrimSpace(section) == strings.TrimSpace(want)
}
