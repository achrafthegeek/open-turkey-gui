package blocker

import (
	"slices"
	"testing"
)

func TestHostsLinesRedirectOnlyTheGivenNames(t *testing.T) {
	domains := []string{"x.com", "www.reddit.com", "10.0.0.1"}
	names := RedirectNames(domains)
	if want := []string{"x.com", "www.x.com", "www.reddit.com", "reddit.com"}; !slices.Equal(names, want) {
		t.Fatalf("names = %v, want %v", names, want)
	}
	want := []string{
		RedirectIP + " x.com", RedirectIP + " www.x.com",
		RedirectIP + " www.reddit.com", RedirectIP + " reddit.com",
		"0.0.0.0 10.0.0.1", "0.0.0.0 www.10.0.0.1",
	}
	got := hostsLines(domains, names)
	if !slices.Equal(got[:5], want[:5]) {
		t.Fatalf("lines = %v, want %v", got, want)
	}
	if got := hostsLines([]string{"x.com"}, nil); !slices.Equal(got, []string{"0.0.0.0 x.com", "0.0.0.0 www.x.com"}) {
		t.Fatalf("plain lines = %v", got)
	}
}

func TestRedirectNamesRefusesWhatCantBeCertified(t *testing.T) {
	// "www.com" would also yield the single label "com".
	if got := RedirectNames([]string{"www.com", "localhost", "1.2.3.4", "exa mple.com", "-a.com"}); !slices.Equal(got, []string{"www.com", "www.localhost"}) {
		t.Fatalf("names = %v", got)
	}
}

func TestCovers(t *testing.T) {
	d := []string{"www.facebook.com", "x.com"}
	for host, want := range map[string]bool{
		"facebook.com": true, "m.facebook.com": true, "X.com": true, "netflix.com": false, "github.com": false,
	} {
		if Covers(d, host) != want {
			t.Errorf("Covers(%s) != %v", host, want)
		}
	}
}
