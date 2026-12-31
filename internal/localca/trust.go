package localca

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
	"slices"
	"strings"
	"sync"
)

// chromiumPolicies are the managed-policy files that hold the CAs for the
// Chromium family. Separate from open-turkey.json (the site blocks) so that
// each can come and go on its own. CACertificatesWithConstraints (Chrome 132+)
// is read without a browser restart.
//
// All CAs share one file: when two files set the same policy, Chromium keeps
// only one of them.
var chromiumPolicies = []string{
	"/etc/chromium/policies/managed/open-turkey-filter.json",
	"/etc/opt/chrome/policies/managed/open-turkey-filter.json",
	"/etc/brave/policies/managed/open-turkey-filter.json",
}

// trusted are the CAs this process has installed (at most one per label).
var (
	trustMu sync.Mutex
	trusted []*CA
)

func chromiumPolicy(cas []*CA) map[string]any {
	list := make([]any, 0, len(cas))
	for _, ca := range cas {
		list = append(list, map[string]any{
			"certificate": base64.StdEncoding.EncodeToString(ca.DER),
			"constraints": map[string]any{"permitted_dns_names": ca.domains},
		})
	}
	return map[string]any{"CACertificatesWithConstraints": list}
}

// Trust makes the browsers trust ca, replacing any previous CA with the same
// label: Chromium-family policies and a p11-kit anchor (Firefox reads the
// system store through p11-kit-trust). A missing `trust` tool is not an error:
// Firefox then shows a certificate error on the affected sites (fails closed).
func Trust(ca *CA) error {
	trustMu.Lock()
	defer trustMu.Unlock()

	forget(ca.label)
	trusted = append(trusted, ca)
	return errors.Join(writePolicies(), removeAnchors(ca.label), storeAnchor(ca))
}

// IsTrusted reports whether every policy file holds ca and its anchor is
// present (so the daemon can restore them if they were removed by hand).
func IsTrusted(ca *CA) bool {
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
	uris, err := anchorURIs(ca.label)
	return err == nil && len(uris) > 0
}

// Untrust removes the CA with this label from the policy files, and every
// anchor ever stored under it (so it also works after a crash).
func Untrust(label string) error {
	trustMu.Lock()
	defer trustMu.Unlock()

	forget(label)
	return errors.Join(writePolicies(), removeAnchors(label))
}

func forget(label string) {
	trusted = slices.DeleteFunc(trusted, func(c *CA) bool { return c.label == label })
}

// writePolicies writes the trusted CAs to the policy files, or deletes the
// files when there are none.
func writePolicies() error {
	var errs []error
	if len(trusted) == 0 {
		for _, p := range chromiumPolicies {
			if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
				errs = append(errs, err)
			}
		}
		return errors.Join(errs...)
	}
	data, err := json.MarshalIndent(chromiumPolicy(trusted), "", "  ")
	if err != nil {
		return err
	}
	for _, p := range chromiumPolicies {
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			errs = append(errs, err)
			continue
		}
		if err := os.WriteFile(p, append(data, '\n'), 0644); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func removeAnchors(label string) error {
	if !haveTrustTool() {
		return nil
	}
	uris, err := anchorURIs(label)
	if err != nil {
		return err
	}
	var errs []error
	for _, u := range uris {
		if out, err := exec.Command("trust", "anchor", "--remove", u).CombinedOutput(); err != nil {
			errs = append(errs, fmt.Errorf("trust anchor --remove: %v: %s", err, strings.TrimSpace(string(out))))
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
	f, err := os.CreateTemp("", "open-turkey-ca-*.pem")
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

// anchorURIs lists the PKCS#11 URIs of the anchors with this label.
func anchorURIs(label string) ([]string, error) {
	out, err := exec.Command("trust", "list", "--filter=ca-anchors").Output()
	if err != nil {
		return nil, fmt.Errorf("trust list: %w", err)
	}
	return parseAnchorList(out, label), nil
}

// parseAnchorList reads `trust list` output:
//
//	pkcs11:id=%89...;type=cert
//	    type: certificate
//	    label: Open Turkey YouTube Filter
func parseAnchorList(out []byte, label string) []string {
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
			if strings.TrimPrefix(l, "label: ") == label {
				uris = append(uris, cur)
			}
			cur = ""
		}
	}
	return uris
}
