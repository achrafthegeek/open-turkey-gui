package ytfilter

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// chromiumPolicies are the filter's own managed-policy files for the
// Chromium family. Separate from open-turkey.json (the site blocks) so that
// each can come and go on its own. CACertificatesWithConstraints (Chrome 132+)
// is read without a browser restart and trusts the CA for youtube.com only.
var chromiumPolicies = []string{
	"/etc/chromium/policies/managed/open-turkey-filter.json",
	"/etc/opt/chrome/policies/managed/open-turkey-filter.json",
	"/etc/brave/policies/managed/open-turkey-filter.json",
}

func chromiumPolicy(ca *CA) map[string]any {
	return map[string]any{
		"CACertificatesWithConstraints": []any{map[string]any{
			"certificate": base64.StdEncoding.EncodeToString(ca.DER),
			"constraints": map[string]any{"permitted_dns_names": []string{"youtube.com"}},
		}},
	}
}

// installTrust makes the browsers trust ca: Chromium-family policies and a
// p11-kit anchor (Firefox reads the system store through p11-kit-trust).
// A missing `trust` tool is not an error: Firefox then shows a certificate
// error on YouTube while the filter is on (fails closed).
func installTrust(ca *CA) error {
	var errs []error
	data, _ := json.MarshalIndent(chromiumPolicy(ca), "", "  ")
	for _, p := range chromiumPolicies {
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			errs = append(errs, err)
			continue
		}
		if err := os.WriteFile(p, append(data, '\n'), 0644); err != nil {
			errs = append(errs, err)
		}
	}
	if err := storeAnchor(ca); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// trustApplied reports whether every policy file holds ca and the anchor is
// present (so the daemon can restore them if they were removed by hand).
func trustApplied(ca *CA) bool {
	want := base64.StdEncoding.EncodeToString(ca.DER)
	for _, p := range chromiumPolicies {
		b, err := os.ReadFile(p)
		if err != nil || !bytes.Contains(b, []byte(want)) {
			return false
		}
	}
	if !haveTrustTool() {
		return true
	}
	uris, err := anchorURIs()
	return err == nil && len(uris) > 0
}

// removeTrust deletes the policy files and every anchor the filter ever
// stored (found by label, so it also works after a crash).
func removeTrust() error {
	var errs []error
	for _, p := range chromiumPolicies {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			errs = append(errs, err)
		}
	}
	if haveTrustTool() {
		uris, err := anchorURIs()
		if err != nil {
			errs = append(errs, err)
		}
		for _, u := range uris {
			if out, err := exec.Command("trust", "anchor", "--remove", u).CombinedOutput(); err != nil {
				errs = append(errs, fmt.Errorf("trust anchor --remove: %v: %s", err, strings.TrimSpace(string(out))))
			}
		}
	}
	return errors.Join(errs...)
}

func haveTrustTool() bool {
	_, err := exec.LookPath("trust")
	return err == nil
}

func storeAnchor(ca *CA) error {
	if !haveTrustTool() {
		return nil
	}
	f, err := os.CreateTemp("", "open-turkey-youtube-*.pem")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(ca.PEM()); err != nil {
		f.Close()
		return err
	}
	f.Close()
	if out, err := exec.Command("trust", "anchor", "--store", f.Name()).CombinedOutput(); err != nil {
		return fmt.Errorf("trust anchor --store: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// anchorURIs lists the PKCS#11 URIs of the anchors labelled CALabel.
func anchorURIs() ([]string, error) {
	out, err := exec.Command("trust", "list", "--filter=ca-anchors").Output()
	if err != nil {
		return nil, fmt.Errorf("trust list: %w", err)
	}
	return parseAnchorList(out), nil
}

// parseAnchorList reads `trust list` output:
//
//	pkcs11:id=%89...;type=cert
//	    type: certificate
//	    label: Open Turkey YouTube Filter
func parseAnchorList(out []byte) []string {
	var uris []string
	cur := ""
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "pkcs11:") {
			cur = strings.TrimSpace(line)
			continue
		}
		if l := strings.TrimSpace(line); strings.HasPrefix(l, "label: ") && cur != "" {
			if strings.TrimPrefix(l, "label: ") == CALabel {
				uris = append(uris, cur)
			}
			cur = ""
		}
	}
	return uris
}
