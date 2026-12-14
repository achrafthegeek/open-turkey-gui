package blocker

import (
	"reflect"
	"testing"
)

// TestNormalizeDomain covers normalizing varied inputs into the canonical host
// that feeds block-pattern generation. These are pure-logic cases — no I/O, no
// root — and apply to every browser, Brave included, since they all derive from
// the same patterns.
func TestNormalizeDomain(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  string
	}{
		{"plain domain", "facebook.com", "facebook.com"},
		{"uppercase becomes lowercase", "Facebook.COM", "facebook.com"},
		{"surrounding whitespace", "  facebook.com  ", "facebook.com"},
		{"full url extracts the host", "https://www.facebook.com/feed", "www.facebook.com"},
		{"path without scheme is dropped", "example.com/foo/bar", "example.com"},
		{"port is removed", "example.com:443", "example.com"},
		{"url with port extracts host without port", "https://example.com:8080/x", "example.com"},
		{"trailing dot is removed", "example.com.", "example.com"},
		{"empty string", "", ""},
		{"whitespace only", "   ", ""},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := NormalizeDomain(c.input)
			if got != c.want {
				t.Errorf("NormalizeDomain(%q) = %q; want %q", c.input, got, c.want)
			}
		})
	}
}

// TestFirefoxPatterns validates the *://.../* match patterns for Firefox's
// WebsiteFilter: two patterns per domain (root and subdomain wildcard), the
// collapsing of the "www." prefix, deduplication and sorted output.
func TestFirefoxPatterns(t *testing.T) {
	cases := []struct {
		name    string
		domains []string
		want    []string
	}{
		{
			name:    "root domain yields both patterns",
			domains: []string{"facebook.com"},
			want:    []string{"*://*.facebook.com/*", "*://facebook.com/*"},
		},
		{
			name:    "www prefix collapses into the wildcard without www",
			domains: []string{"www.facebook.com"},
			want:    []string{"*://*.facebook.com/*", "*://www.facebook.com/*"},
		},
		{
			name:    "root and www share and dedupe the wildcard",
			domains: []string{"facebook.com", "www.facebook.com"},
			want:    []string{"*://*.facebook.com/*", "*://facebook.com/*", "*://www.facebook.com/*"},
		},
		{
			name:    "repeated domain does not duplicate patterns",
			domains: []string{"facebook.com", "facebook.com"},
			want:    []string{"*://*.facebook.com/*", "*://facebook.com/*"},
		},
		{
			name:    "www on single-label domain does not become a TLD wildcard",
			domains: []string{"www.com"},
			want:    []string{"*://*.www.com/*", "*://www.com/*"},
		},
		{
			name:    "empty inputs are ignored",
			domains: []string{"", "   "},
			want:    []string{},
		},
		{
			name:    "no domains yields empty list",
			domains: nil,
			want:    []string{},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := firefoxPatterns(c.domains)
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("firefoxPatterns(%v) = %v; want %v", c.domains, got, c.want)
			}
		})
	}
}

// TestChromiumFilters validates the URLBlocklist filters (Chromium/Chrome/
// Brave): one bare filter per domain, "www." prefix removed, deduplication and
// sorting. The "uol.com.br" case is the regression test for the bug that let
// Folha (folha.uol.com.br, a subdomain) through — the bare filter "uol.com.br"
// covers every subdomain in the browser, no wildcard needed.
func TestChromiumFilters(t *testing.T) {
	cases := []struct {
		name    string
		domains []string
		want    []string
	}{
		{
			name:    "root domain becomes bare filter",
			domains: []string{"facebook.com"},
			want:    []string{"facebook.com"},
		},
		{
			name:    "www prefix is removed (bare covers subdomains)",
			domains: []string{"www.facebook.com"},
			want:    []string{"facebook.com"},
		},
		{
			name:    "root and www dedupe into the same bare filter",
			domains: []string{"facebook.com", "www.facebook.com"},
			want:    []string{"facebook.com"},
		},
		{
			name:    "folha regression: blocking uol.com.br covers the subdomain",
			domains: []string{"uol.com.br"},
			want:    []string{"uol.com.br"},
		},
		{
			name:    "full url is normalized to the bare host",
			domains: []string{"https://www.uol.com.br/folha"},
			want:    []string{"uol.com.br"},
		},
		{
			name:    "www on single-label domain does not become the whole TLD",
			domains: []string{"www.com"},
			want:    []string{"www.com"},
		},
		{
			name:    "multiple domains come out sorted",
			domains: []string{"reddit.com", "globo.com"},
			want:    []string{"globo.com", "reddit.com"},
		},
		{
			name:    "empty inputs are ignored",
			domains: []string{"", "   "},
			want:    []string{},
		},
		{
			name:    "no domains yields empty list",
			domains: nil,
			want:    []string{},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := chromiumFilters(c.domains)
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("chromiumFilters(%v) = %v; want %v", c.domains, got, c.want)
			}
		})
	}
}
