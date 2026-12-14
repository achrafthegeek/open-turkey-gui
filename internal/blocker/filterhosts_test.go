package blocker

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFilterHostsSectionIsIndependent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hosts")
	base := "127.0.0.1 localhost\n" +
		beginMarker + "\n0.0.0.0 reddit.com\n0.0.0.0 www.reddit.com\n" + endMarker + "\n"
	if err := os.WriteFile(path, []byte(base), 0644); err != nil {
		t.Fatal(err)
	}
	names := []string{"youtube.com", "www.youtube.com"}

	if err := applyFilterHostsAt(path, "127.42.42.42", names); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	if !filterSectionMatches(string(got), "127.42.42.42", names) {
		t.Fatalf("filter section not found:\n%s", got)
	}
	if filterSectionMatches(string(got), "127.42.42.42", names[:1]) {
		t.Fatal("a different set of names must not match")
	}
	// The main section is untouched and still parsed on its own.
	main, ok := extractSection(string(got), beginMarker, endMarker)
	if !ok || !strings.Contains(main, "0.0.0.0 reddit.com") || strings.Contains(main, "youtube") {
		t.Fatalf("main section changed: %q", main)
	}

	// Applying twice keeps a single section.
	if err := applyFilterHostsAt(path, "127.42.42.42", names); err != nil {
		t.Fatal(err)
	}
	got, _ = os.ReadFile(path)
	if n := strings.Count(string(got), filterBeginMarker); n != 1 {
		t.Fatalf("want 1 filter section, got %d", n)
	}

	// Removing the main section keeps the filter's, and vice versa.
	if s := removeOpenTurkeySection(string(got)); !filterSectionMatches(s, "127.42.42.42", names) {
		t.Fatalf("removing the main section removed the filter's:\n%s", s)
	}
	if err := removeFilterHostsAt(path); err != nil {
		t.Fatal(err)
	}
	got, _ = os.ReadFile(path)
	if string(got) != base {
		t.Fatalf("after removal want\n%q\ngot\n%q", base, got)
	}
}

func TestMainMarkerDoesNotMatchFilterMarker(t *testing.T) {
	content := "127.0.0.1 localhost\n" + filterSection("127.42.42.42", []string{"youtube.com"})
	if _, ok := extractSection(content, beginMarker, endMarker); ok {
		t.Fatal("the filter's section must not count as the main section")
	}
}
