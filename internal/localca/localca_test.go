package localca

import (
	"crypto/x509"
	"encoding/json"
	"strings"
	"testing"
)

func TestCAIsLimitedToItsDomains(t *testing.T) {
	ca, err := New("Test CA", []string{"facebook.com", "x.com"})
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(ca.Cert)
	for name, ok := range map[string]bool{
		"facebook.com": true, "www.facebook.com": true, "x.com": true,
		"google.com": false, "notx.com": false,
	} {
		c, err := ca.Issue(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Leaf.Verify(x509.VerifyOptions{DNSName: name, Roots: roots}); (err == nil) != ok {
			t.Errorf("%s: err = %v, want ok = %v", name, err, ok)
		}
	}
	if _, err := New("Unlimited", nil); err == nil {
		t.Error("a CA without constraints must be refused")
	}
}

func TestPolicyHoldsEveryCA(t *testing.T) {
	a, _ := New("A", []string{"youtube.com"})
	b, _ := New("B", []string{"x.com"})
	out, err := json.Marshal(chromiumPolicy([]*CA{a, b}))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"permitted_dns_names":["youtube.com"]`, `"permitted_dns_names":["x.com"]`} {
		if !strings.Contains(string(out), want) {
			t.Errorf("%s missing in %s", want, out)
		}
	}
}

func TestParseAnchorList(t *testing.T) {
	out := []byte("pkcs11:id=%01;type=cert\n    type: certificate\n    label: ISRG Root X1\n    trust: anchor\n\n" +
		"pkcs11:id=%02;type=cert\n    type: certificate\n    label: Open Turkey YouTube Filter\n    trust: anchor\n\n" +
		"pkcs11:id=%03;type=cert\n    type: certificate\n    label: Open Turkey Redirect\n    trust: anchor\n")
	got := parseAnchorList(out, "Open Turkey YouTube Filter")
	if len(got) != 1 || got[0] != "pkcs11:id=%02;type=cert" {
		t.Fatalf("got %v", got)
	}
}
