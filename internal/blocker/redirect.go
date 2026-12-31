package blocker

// Support for redirecting blocked sites (internal/redirect). Instead of
// 0.0.0.0, a redirected name points at a local server that sends the browser
// to one of the user's own links:
//
//	# BEGIN OPEN-TURKEY
//	127.42.42.43 facebook.com
//	127.42.42.43 www.facebook.com
//	# END OPEN-TURKEY
//
// If that server isn't running, nothing answers on that address, so the site
// is still blocked.

import (
	"regexp"
	"strings"
)

// RedirectIP is where the redirect server listens. A loopback address of its
// own avoids clashing with the YouTube filter (127.42.42.42) and with
// anything serving on 127.0.0.1.
const RedirectIP = "127.42.42.43"

// The last label starts with a letter, which rules out IP addresses.
var hostNameRe = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+[a-z]([a-z0-9-]*[a-z0-9])?$`)

// RedirectNames lists the names of domains that can be redirected: those the
// hosts file covers and a certificate can be issued for. Anything else (an IP
// address, a single label) is just blocked.
func RedirectNames(domains []string) []string {
	var names []string
	for _, n := range hostNames(domains) {
		if len(n) <= 253 && hostNameRe.MatchString(n) {
			names = append(names, n)
		}
	}
	return names
}

// Covers reports whether blocking domains also blocks host (the domain itself
// or one of its subdomains).
func Covers(domains []string, host string) bool {
	host = NormalizeDomain(host)
	for _, d := range domains {
		d = stripWWWPrefix(NormalizeDomain(d))
		if d != "" && (host == d || strings.HasSuffix(host, "."+d)) {
			return true
		}
	}
	return false
}

// firefoxExceptions are the WebsiteFilter exceptions for names.
func firefoxExceptions(names []string) []string {
	out := make([]string, 0, len(names))
	for _, n := range names {
		out = append(out, "*://"+n+"/*")
	}
	return out
}

// chromiumAllowed are the URLAllowlist filters for names. The leading dot
// means "this exact host, not its subdomains"; an exact filter takes
// precedence over the blocklist's.
func chromiumAllowed(names []string) []string {
	out := make([]string, 0, len(names))
	for _, n := range names {
		out = append(out, "."+n)
	}
	return out
}
