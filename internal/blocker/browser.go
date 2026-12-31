// =============================================================================
// Package blocker — Open Turkey browser policy module
// =============================================================================
//
// This file implements site blocking using the "enterprise policies" of the
// Firefox and Chromium/Chrome browsers.
//
// WHAT ARE BROWSER POLICIES?
// --------------------------
// Browsers like Firefox and Chrome are built to be deployed in large companies,
// where IT administrators need to control what employees can and cannot do. To
// support that, they read "policies" — JSON files that live in system
// directories and are picked up by the browser automatically.
//
// Among other things, these policies can:
//   - Block access to specific sites (what we care about!)
//   - Disable extension installation
//   - Force proxy settings
//   - Disable private/incognito browsing
//
// WHY IS THIS SO EFFECTIVE?
// -------------------------
// Unlike extensions or browser settings, policies are enforced from the
// OPERATING SYSTEM. The user CANNOT disable them from inside the browser. It
// doesn't matter whether they open the settings, use private mode, or try any
// other trick — policies are law.
//
// Removing a policy requires root access to edit/delete the JSON file. In Open
// Turkey's case that means the block can only be lifted by the program's daemon
// (which runs as root), not by a user trying to get around it.
//
// HOW DOES IT WORK IN PRACTICE?
// -----------------------------
//  1. We create JSON files in the system policy directories
//  2. The browser picks these files up automatically (at startup AND while
//     running — no restart needed!)
//  3. The "WebsiteFilter" (Firefox) or "URLBlocklist" (Chromium) policy blocks
//     the URL patterns we specify
//  4. The browser shows an error page saying the site was blocked by the
//     organization's policy
//
// NO EXTENSION REQUIRED!
// ----------------------
// Many site blockers rely on browser extensions, which the user can simply
// disable. Here we use an operating-system-level mechanism — far more robust.
//
// DIFFERENCES BETWEEN FIREFOX AND CHROMIUM:
// -----------------------------------------
// Firefox:
//   - File: /etc/firefox/policies/policies.json
//   - Format: { "policies": { "WebsiteFilter": { "Block": [...] } } }
//   - The file is SHARED — other policies may live in the same file. So we
//     have to MERGE our rules with the existing ones without deleting anything
//     that isn't ours.
//
// Chromium/Chrome:
//   - File: /etc/chromium/policies/managed/open-turkey.json
//   - Format: { "URLBlocklist": [...] }
//   - Chromium reads EVERY .json file in the managed/ directory, so we can
//     create a separate file of our own (open-turkey.json). That's much
//     simpler — no merging to worry about.
//   - Google Chrome uses a different directory:
//     /etc/opt/chrome/policies/managed/open-turkey.json
//   - Brave, also Chromium-based, uses its own directory:
//     /etc/brave/policies/managed/open-turkey.json
//     (older versions read /etc/chromium/, already covered by the file above).
//
// =============================================================================
package blocker

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Policy file paths for each browser.
//
// Firefox uses a single shared policies.json file.
// Chromium and Chrome use directories where each .json file is a separate
// policy — which is why we create "open-turkey.json", a file of our own.
const (
	// firefoxPolicyPath is the Firefox policy file.
	// Firefox looks for this file automatically at startup. If it doesn't
	// exist, Firefox just carries on without policies — so creating/removing
	// this file breaks nothing.
	firefoxPolicyPath = "/etc/firefox/policies/policies.json"

	// chromiumPolicyPath is the Chromium policy file.
	// Chromium reads every .json in /etc/chromium/policies/managed/, so our
	// file coexists peacefully with any others that may be there.
	chromiumPolicyPath = "/etc/chromium/policies/managed/open-turkey.json"

	// chromePolicyPath is the Google Chrome policy file.
	// Chrome uses a different directory from Chromium despite sharing the same
	// codebase, because the Chrome package installs its files under
	// /etc/opt/chrome/ instead of /etc/chromium/.
	chromePolicyPath = "/etc/opt/chrome/policies/managed/open-turkey.json"

	// bravePolicyPath is the Brave policy file.
	// Brave is Chromium-based and uses the same format (URLBlocklist), but moved
	// to its own directory under /etc/brave/. Older Brave versions read
	// /etc/chromium/policies/managed/, which is already covered by the Chromium
	// file above — so adding this path is enough.
	bravePolicyPath = "/etc/brave/policies/managed/open-turkey.json"
)

// =============================================================================
// Public functions — the interface used by the rest of Open Turkey
// =============================================================================

// ApplyBrowserPolicies creates the blocking policies for every browser.
//
// WARNING — Firefox and Chromium use DIFFERENT pattern formats, and treating
// them as the same has already caused a production bug (subdomains like
// folha.uol.com.br got through Brave/Chrome). That's why we generate TWO sets:
//
//   - Firefox (WebsiteFilter): match patterns in the "*://*.domain.com/*" style.
//     The asterisk in the scheme covers http/https, "*." covers subdomains and
//     "/*" covers any path. See firefoxPatterns.
//
//   - Chromium/Chrome/Brave (URLBlocklist): the format is
//     "[scheme://][.]host[:port][/path][@query]" and does NOT accept wildcards
//     like "*://*.host/*" — malformed filters are silently dropped. Here a plain
//     "domain.com" filter already matches the root domain AND all subdomains
//     AND all paths. See chromiumFilters.
//     Ref.: https://www.chromium.org/administrators/url-blocklist-filter-format/
//
// Names listed in redirected (see RedirectNames) are exempted, exactly as named
// (their subdomains stay blocked): the browser would otherwise show its own
// error page and never reach the local redirect server.
func ApplyBrowserPolicies(domains, redirected []string) error {
	// Step 1: Build the patterns/filters — one set per format.
	ffPatterns := firefoxPatterns(domains)
	crFilters := chromiumFilters(domains)
	ffExceptions := firefoxExceptions(redirected)
	crAllowed := chromiumAllowed(redirected)

	// Step 2: Apply the Firefox policy.
	// Firefox uses its own format with "WebsiteFilter" inside "policies".
	// Since the file may already exist with other policies, we merge.
	if err := applyFirefoxPolicy(ffPatterns, ffExceptions); err != nil {
		return fmt.Errorf("failed to apply Firefox policy: %w", err)
	}

	// Step 3: Apply the Chromium policy.
	// Chromium uses "URLBlocklist" and accepts one file per policy.
	if err := applyChromiumPolicy(chromiumPolicyPath, crFilters, crAllowed); err != nil {
		return fmt.Errorf("failed to apply Chromium policy: %w", err)
	}

	// Step 4: Apply the Google Chrome policy.
	// Chrome uses the same format as Chromium, in a different directory.
	if err := applyChromiumPolicy(chromePolicyPath, crFilters, crAllowed); err != nil {
		return fmt.Errorf("failed to apply Google Chrome policy: %w", err)
	}

	// Step 5: Apply the Brave policy.
	// Brave also uses the Chromium format, under /etc/brave/.
	if err := applyChromiumPolicy(bravePolicyPath, crFilters, crAllowed); err != nil {
		return fmt.Errorf("failed to apply Brave policy: %w", err)
	}

	return nil
}

// RemoveBrowserPolicies removes the blocking policies from every browser.
//
// The removal strategy differs per browser:
//
// Firefox: policies.json may contain OTHER policies besides ours, so we can NOT
// just delete the file. Instead:
//   - If the file only holds our WebsiteFilter policy: delete the file
//   - If it has other policies too: remove only WebsiteFilter
//
// Chromium/Chrome: since we use a separate file (open-turkey.json), deleting it
// is enough. Other policy files in the same directory are unaffected.
func RemoveBrowserPolicies() error {
	// Step 1: Remove the Firefox policy (careful not to delete other policies
	// that may live in the same file).
	if err := removeFirefoxPolicy(); err != nil {
		return fmt.Errorf("failed to remove Firefox policy: %w", err)
	}

	// Step 2: Remove the Chromium policy.
	// We simply delete our file. If it doesn't exist, that's fine.
	if err := removePolicyFile(chromiumPolicyPath); err != nil {
		return fmt.Errorf("failed to remove Chromium policy: %w", err)
	}

	// Step 3: Remove the Google Chrome policy.
	if err := removePolicyFile(chromePolicyPath); err != nil {
		return fmt.Errorf("failed to remove Google Chrome policy: %w", err)
	}

	// Step 4: Remove the Brave policy.
	if err := removePolicyFile(bravePolicyPath); err != nil {
		return fmt.Errorf("failed to remove Brave policy: %w", err)
	}

	return nil
}

// IsBrowserPoliciesApplied reports whether the blocking policies are active for
// EVERY browser that has a policy directory on the system.
//
// The check is strict: it returns true ONLY if all expected domains are present
// in ALL applicable policy files. If any installed browser lacks the correct
// policy, it returns false.
//
// This matters for detecting someone manually editing the policy files to get
// around the block.
func IsBrowserPoliciesApplied(domains, redirected []string) bool {
	// Build the expected patterns/filters — one set per format, exactly as
	// ApplyBrowserPolicies writes them. Checking Chromium against the Firefox
	// format (or vice versa) would make the daemon think the policy always
	// diverges and needlessly reapply it every 5s.
	ffPatterns := firefoxPatterns(domains)
	crFilters := chromiumFilters(domains)
	ffExceptions := firefoxExceptions(redirected)
	crAllowed := chromiumAllowed(redirected)

	if len(ffPatterns) == 0 || len(crFilters) == 0 {
		return false
	}

	// Firefox check:
	// Only check if the Firefox policy directory exists, which indicates
	// Firefox is installed on the system.
	firefoxDir := filepath.Dir(firefoxPolicyPath)
	if dirExists(firefoxDir) {
		if !checkFirefoxPolicy(ffPatterns, ffExceptions) {
			return false
		}
	}

	// Chromium check:
	// Same reasoning — only check if the parent directory exists.
	chromiumDir := filepath.Dir(chromiumPolicyPath)
	if dirExists(chromiumDir) {
		if !checkChromiumPolicy(chromiumPolicyPath, crFilters, crAllowed) {
			return false
		}
	}

	// Google Chrome check:
	chromeDir := filepath.Dir(chromePolicyPath)
	if dirExists(chromeDir) {
		if !checkChromiumPolicy(chromePolicyPath, crFilters, crAllowed) {
			return false
		}
	}

	// Brave check:
	braveDir := filepath.Dir(bravePolicyPath)
	if dirExists(braveDir) {
		if !checkChromiumPolicy(bravePolicyPath, crFilters, crAllowed) {
			return false
		}
	}

	return true
}

// =============================================================================
// Helpers — URL pattern generation
// =============================================================================

// stripWWWPrefix removes a leading "www." from a host, but only when what's left
// is a domain with at least two labels. Without this guard, a single-label host
// like "www.com" (a real registrable domain) would become "com" — and the bare
// Chromium filter / Firefox wildcard "*://*.com/*" would then match ALL of
// ".com".
func stripWWWPrefix(host string) string {
	withoutWWW := strings.TrimPrefix(host, "www.")
	if strings.Contains(withoutWWW, ".") {
		return withoutWWW
	}
	return host
}

// firefoxPatterns converts domains into match patterns for Firefox's
// WebsiteFilter policy.
//
// For each domain it generates two patterns:
//   - *://*.domain.com/*  → subdomains (www, m, app, etc.)
//   - *://domain.com/*    → root domain
//
// The *://.../* format is what Firefox's WebsiteFilter expects:
//   - *://  → any scheme (http, https, etc.)
//   - *.    → any subdomain
//   - /*    → any path within the site
//
// IMPORTANT: this format does NOT work for the Chromium/Chrome/Brave
// URLBlocklist (which drops these wildcards) — for that family, use
// chromiumFilters.
func firefoxPatterns(domains []string) []string {
	set := make(map[string]bool)

	for _, domain := range domains {
		host := NormalizeDomain(domain)
		if host == "" {
			continue
		}

		// Pattern 1: block the exact host (e.g. *://facebook.com/*).
		set[fmt.Sprintf("*://%s/*", host)] = true

		// Pattern 2: block subdomains. If the host starts with "www.", build
		// the wildcard on the host without www (avoids "*.www.*").
		base := stripWWWPrefix(host)
		set[fmt.Sprintf("*://*.%s/*", base)] = true
	}

	patterns := make([]string, 0, len(set))
	for p := range set {
		patterns = append(patterns, p)
	}
	sort.Strings(patterns)
	return patterns
}

// chromiumFilters converts domains into URLBlocklist-format filters, used by
// Chromium, Google Chrome and Brave.
//
// URLBlocklist does NOT use match patterns like Firefox. The format is
// "[scheme://][.]host[:port][/path][@query]" and a plain filter such as
// "uol.com.br" already matches the root domain AND all subdomains (www, m,
// folha, ...) AND all paths. Wildcards like "*://*.host/*" are INVALID and the
// browser silently drops them — that was the bug that let subdomains (e.g.
// folha.uol.com.br) through even with uol.com.br blocked.
// Ref.: https://www.chromium.org/administrators/url-blocklist-filter-format/
//
// So we generate ONE filter per domain, always the base host: we strip any
// "www." prefix because the bare filter already covers root and subdomains,
// and a leading "." would restrict exactly what we want to catch.
func chromiumFilters(domains []string) []string {
	set := make(map[string]bool)

	for _, domain := range domains {
		host := NormalizeDomain(domain)
		if host == "" {
			continue
		}

		// The bare filter "domain.com" already covers "www.domain.com" and
		// other subdomains, so we normalize by stripping "www." from the input.
		host = stripWWWPrefix(host)

		set[host] = true
	}

	filters := make([]string, 0, len(set))
	for f := range set {
		filters = append(filters, f)
	}
	sort.Strings(filters)
	return filters
}

// NormalizeDomain reduces a user-supplied entry (bare domain, URL, host:port,
// with stray whitespace or a trailing dot) to a lowercase host name. It returns
// "" if nothing usable is left.
func NormalizeDomain(input string) string {
	s := strings.TrimSpace(strings.ToLower(input))
	if s == "" {
		return ""
	}

	// If it's a full URL, extract the host.
	if strings.Contains(s, "://") {
		u, err := url.Parse(s)
		if err == nil && u != nil && u.Host != "" {
			s = u.Host
		}
	}

	// Strip any path (e.g. "example.com/foo").
	if i := strings.IndexByte(s, '/'); i >= 0 {
		s = s[:i]
	}

	// Strip the port (e.g. "example.com:443").
	if i := strings.LastIndexByte(s, ':'); i >= 0 && !strings.Contains(s, "]") {
		s = s[:i]
	}

	s = strings.TrimSpace(strings.TrimSuffix(s, "."))
	if s == "" {
		return ""
	}

	return s
}

// =============================================================================
// Helpers — Firefox
// =============================================================================

// applyFirefoxPolicy creates or updates the Firefox policy file.
//
// Firefox's policies.json has a nested structure:
//
//	{
//	    "policies": {
//	        "WebsiteFilter": {
//	            "Block": [
//	                "*://*.facebook.com/*",
//	                "*://facebook.com/*"
//	            ]
//	        },
//	        ... (other policies may live here)
//	    }
//	}
//
// If the file already exists we read the existing JSON, preserve every other
// policy and replace the "Block" array with our patterns. If it doesn't exist,
// we create it from scratch.
func applyFirefoxPolicy(patterns, exceptions []string) error {
	// Step 1: Create the policy directory if needed.
	// os.MkdirAll creates every directory in the path, like "mkdir -p". If
	// they already exist it does nothing (idempotent).
	// Permission 0755: owner can do everything (7), group and others can read
	// and enter (5).
	dir := filepath.Dir(firefoxPolicyPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("failed to create directory %s: %w", dir, err)
	}

	// Step 2: Try to read the existing file.
	// If it exists, load its content to preserve any other configured
	// policies. Otherwise start with an empty map.
	root := make(map[string]interface{})

	existing, err := os.ReadFile(firefoxPolicyPath)
	if err == nil && len(existing) > 0 {
		// The file exists and has content — decode the JSON.
		// json.Unmarshal turns the JSON text into a Go map.
		if err := json.Unmarshal(existing, &root); err != nil {
			// The JSON is malformed. We'd rather not lose data, but we still
			// have to apply our policy, so we discard it and start from
			// scratch.
			root = make(map[string]interface{})
		}
	}

	// Step 3: Descend into the "policies" level of the map.
	// If "policies" doesn't exist yet, create an empty map.
	policies, ok := root["policies"].(map[string]interface{})
	if !ok {
		// "policies" is missing or not a map — start from scratch.
		policies = make(map[string]interface{})
	}

	// Step 4: Descend into "WebsiteFilter" inside "policies".
	websiteFilter, ok := policies["WebsiteFilter"].(map[string]interface{})
	if !ok {
		websiteFilter = make(map[string]interface{})
	}

	// Step 5: Set the "Block" array to reflect EXACTLY the current state.
	// We don't merge here, since merging would prevent removals (Firefox would
	// keep blocking old patterns even after the user removes a domain).
	finalBlocks := make([]string, 0, len(patterns))
	for _, p := range patterns {
		finalBlocks = append(finalBlocks, p)
	}

	// Step 6: Reassemble the JSON structure and write the file.
	websiteFilter["Block"] = finalBlocks
	if len(exceptions) > 0 {
		websiteFilter["Exceptions"] = exceptions
	} else {
		delete(websiteFilter, "Exceptions")
	}
	policies["WebsiteFilter"] = websiteFilter
	root["policies"] = policies

	return writeJSON(firefoxPolicyPath, root)
}

// removeFirefoxPolicy removes the Firefox blocking policy.
//
// There are two cases:
//   - If policies.json ONLY contains our WebsiteFilter policy: delete the
//     whole file (full cleanup).
//   - If it has OTHER policies besides ours: remove only WebsiteFilter and
//     write the file back with the rest preserved.
//
// This matters so we don't wipe settings the system administrator may have
// configured independently of Open Turkey.
func removeFirefoxPolicy() error {
	// Step 1: Try to read the existing file.
	// If it doesn't exist, there's nothing to remove — success!
	content, err := os.ReadFile(firefoxPolicyPath)
	if err != nil {
		// "File not found" is fine.
		// Any other error (permissions, etc.) is a real problem.
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("failed to read %s: %w", firefoxPolicyPath, err)
	}

	// Step 2: Decode the existing JSON.
	var root map[string]interface{}
	if err := json.Unmarshal(content, &root); err != nil {
		// Malformed JSON — we can just delete the file, since it holds no
		// valid data anyway.
		return os.Remove(firefoxPolicyPath)
	}

	// Step 3: Check whether "policies" exists.
	policies, ok := root["policies"].(map[string]interface{})
	if !ok {
		// Without "policies", the file has none of our rules. Nothing to do.
		return nil
	}

	// Step 4: Remove WebsiteFilter.
	delete(policies, "WebsiteFilter")

	// Step 5: Decide whether to delete the file or write it without
	// WebsiteFilter. If "policies" is empty after removing WebsiteFilter, the
	// file serves no purpose anymore — we can delete it.
	if len(policies) == 0 {
		// The file only had our policy — delete it.
		if err := os.Remove(firefoxPolicyPath); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("failed to remove %s: %w", firefoxPolicyPath, err)
		}
		return nil
	}

	// Other policies remain — write the file back without WebsiteFilter.
	root["policies"] = policies
	return writeJSON(firefoxPolicyPath, root)
}

// checkFirefoxPolicy reports whether the WebsiteFilter.Block array in the
// Firefox policy file contains EXACTLY the expected patterns.
//
// Since ApplyBrowserPolicies overwrites Block entirely, the correct state is set
// equality: no missing patterns and no extra ones. Any divergence in either
// direction (including extra/tampered entries) returns false so the daemon
// reapplies.
func checkFirefoxPolicy(wantPatterns, wantExceptions []string) bool {
	// Read and decode the policy file.
	content, err := os.ReadFile(firefoxPolicyPath)
	if err != nil {
		return false
	}

	var root map[string]interface{}
	if err := json.Unmarshal(content, &root); err != nil {
		return false
	}

	// Descend into policies → WebsiteFilter → Block.
	policies, ok := root["policies"].(map[string]interface{})
	if !ok {
		return false
	}

	websiteFilter, ok := policies["WebsiteFilter"].(map[string]interface{})
	if !ok {
		return false
	}

	existingBlocks := stringsFromInterface(websiteFilter["Block"])

	return sameSet(existingBlocks, wantPatterns) &&
		sameSet(stringsFromInterface(websiteFilter["Exceptions"]), wantExceptions)
}

// =============================================================================
// Helpers — Chromium / Google Chrome
// =============================================================================

// applyChromiumPolicy creates the policy file for Chromium, Chrome or Brave
// (same URLBlocklist format, different directories).
//
// The format is simpler than Firefox's — one bare filter per domain, which
// already covers root, subdomains and paths (see chromiumFilters):
//
//	{
//	    "URLBlocklist": [
//	        "facebook.com"
//	    ]
//	}
//
// Since we use a separate file (open-turkey.json), there's no merging to worry
// about — we simply overwrite the file.
//
// The path parameter lets this function be reused for Chromium, Chrome and
// Brave, which use different directories but the same format.
func applyChromiumPolicy(path string, patterns, allowed []string) error {
	// Step 1: Create the policy directory if needed.
	// If the parent directory doesn't exist, the browser is probably not
	// installed. We create it anyway — if the user installs the browser later,
	// the policy will already be waiting.
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("failed to create directory %s: %w", dir, err)
	}

	// Step 2: Build the policy structure.
	// Chromium reads the "URLBlocklist" key directly — no nested "policies"
	// structure like Firefox.
	policy := map[string]interface{}{
		"URLBlocklist": patterns,
	}
	if len(allowed) > 0 {
		policy["URLAllowlist"] = allowed
	}

	return writeJSON(path, policy)
}

// checkChromiumPolicy reports whether the URLBlocklist array in a
// Chromium/Chrome/Brave policy file contains EXACTLY the expected filters.
//
// open-turkey.json is a file of our own, overwritten entirely on every
// ApplyBrowserPolicies. So the correct state is set equality: any divergence
// (missing filter OR extra/tampered entry) returns false so the daemon
// reapplies.
func checkChromiumPolicy(path string, wantPatterns, wantAllowed []string) bool {
	content, err := os.ReadFile(path)
	if err != nil {
		return false
	}

	var policy map[string]interface{}
	if err := json.Unmarshal(content, &policy); err != nil {
		return false
	}

	existingBlocks := stringsFromInterface(policy["URLBlocklist"])

	return sameSet(existingBlocks, wantPatterns) &&
		sameSet(stringsFromInterface(policy["URLAllowlist"]), wantAllowed)
}

// =============================================================================
// Generic helpers
// =============================================================================

// removePolicyFile deletes a policy file from the system.
//
// Used to remove the Chromium/Chrome/Brave files, which belong exclusively to
// Open Turkey (open-turkey.json) and can simply be deleted.
//
// If the file is already gone it returns nil — the function is idempotent
// (calling it many times has the same effect as calling it once). That helps
// robustness: if the program crashes, we can retry the removal safely.
func removePolicyFile(path string) error {
	err := os.Remove(path)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("failed to remove %s: %w", path, err)
	}
	return nil
}

// writeJSON serializes a Go value to indented JSON and writes it to a file.
//
// It uses json.MarshalIndent with a 2-space indent to produce readable JSON:
//   - System administrators may want to inspect these files
//   - Minified JSON is hard to read and debug
//   - 2 spaces is the most common convention for config files
//
// Permission 0644:
//   - Owner (root): read and write (6 = 4+2)
//   - Group: read only (4)
//   - Others: read only (4)
//
// Every user must be able to read the file (the browser runs as a regular user,
// not root), but only root may modify it.
func writeJSON(path string, data interface{}) error {
	// json.MarshalIndent turns the Go structure into a JSON string.
	// The first argument ("") is the per-line prefix, the second ("  ") the
	// indent — 2 spaces.
	jsonBytes, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to serialize JSON: %w", err)
	}

	// Add a trailing newline. Unix convention: text files should end with a
	// newline so tools like "cat" display them correctly.
	jsonBytes = append(jsonBytes, '\n')

	if err := os.WriteFile(path, jsonBytes, 0644); err != nil {
		return fmt.Errorf("failed to write %s: %w", path, err)
	}

	return nil
}

// stringsFromInterface converts an interface{} value (possibly a decoded JSON
// array) into a Go string slice.
//
// When generic JSON is decoded with json.Unmarshal into a
// map[string]interface{}, arrays become []interface{} (not []string), and each
// element must be converted to string individually.
//
// Example: the JSON ["a", "b"] decodes to []interface{}{"a", "b"} and this
// function turns it into []string{"a", "b"}.
//
// If the value isn't an array, or an element isn't a string, it is simply
// skipped (we return whatever we managed to convert).
func stringsFromInterface(value interface{}) []string {
	// Try converting to []interface{} — the type json.Unmarshal uses for JSON
	// arrays.
	array, ok := value.([]interface{})
	if !ok {
		return nil
	}

	var result []string
	for _, item := range array {
		// Convert each item to string; skip non-strings (e.g. numbers).
		if str, ok := item.(string); ok {
			result = append(result, str)
		}
	}

	return result
}

// sameSet reports whether both slices contain the SAME set of strings,
// ignoring order and duplicates. Since the expected values already come
// deduplicated and sorted from the generators, it's enough to compare the size
// of the existing set with the number of expected values and confirm every
// expected value is present.
func sameSet(existing, want []string) bool {
	existingSet := make(map[string]bool, len(existing))
	for _, e := range existing {
		existingSet[e] = true
	}

	if len(existingSet) != len(want) {
		return false
	}

	for _, w := range want {
		if !existingSet[w] {
			return false
		}
	}

	return true
}

// dirExists reports whether a directory exists on the filesystem.
//
// Used to decide whether a browser is "installed" — if its policy directory
// exists, we assume the browser is present. The heuristic isn't perfect (the
// directory may exist without the browser, or the browser may be installed
// without the directory), but it's good enough for our purpose.
//
// Important detail for anyone touching this: after the first start, the
// Chromium-family directories (Chromium, Chrome, Brave) exist even without the
// browser installed, because applyChromiumPolicy deliberately creates them with
// os.MkdirAll — so the policy is ready if the user installs the browser later.
// This does NOT weaken IsBrowserPoliciesApplied: since apply also writes the
// file, the directory's presence goes hand in hand with the correct file's
// presence, and the only way to get "directory exists but file
// missing/divergent" is tampering — exactly what the daemon must detect and
// reapply.
func dirExists(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	return info.IsDir()
}
