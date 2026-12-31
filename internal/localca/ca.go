// Package localca makes the short-lived certificate authorities (CAs) behind
// Open Turkey's local HTTPS servers — the YouTube filter (internal/ytfilter)
// and the redirect server (internal/redirect) — and makes browsers trust them
// while they run.
//
// Every CA is name-constrained: browsers refuse anything it signs for a domain
// outside its list. Private keys only ever exist in memory.
package localca

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"time"
)

// validity bounds how long a leaked CA certificate could matter (its key is
// in memory only, so in practice it dies with the process).
const validity = 7 * 24 * time.Hour

// CA is a certificate authority limited to a few domains.
type CA struct {
	Cert *x509.Certificate
	DER  []byte

	label   string
	domains []string
	key     *ecdsa.PrivateKey // memory only
}

// New generates a CA constrained to domains (and their subdomains). label is
// its common name, and how leftover trust anchors are found after a crash.
func New(label string, domains []string) (*CA, error) {
	if len(domains) == 0 {
		// No constraint would mean a CA valid for every site.
		return nil, errors.New("a local CA needs at least one domain")
	}
	now := time.Now()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	tpl := &x509.Certificate{
		SerialNumber:          randomSerial(),
		Subject:               pkix.Name{CommonName: label, Organization: []string{"Open Turkey"}},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(validity),
		IsCA:                  true,
		BasicConstraintsValid: true,
		MaxPathLenZero:        true, // cannot sign other CAs
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		// Enforced by every browser.
		PermittedDNSDomainsCritical: true,
		PermittedDNSDomains:         domains,
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		return nil, fmt.Errorf("failed to create the CA %q: %w", label, err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	return &CA{Cert: cert, DER: der, label: label, domains: slices.Clone(domains), key: key}, nil
}

// Issue signs a server certificate for names.
func (c *CA) Issue(names ...string) (tls.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	tpl := &x509.Certificate{
		SerialNumber: randomSerial(),
		DNSNames:     names,
		NotBefore:    c.Cert.NotBefore,
		NotAfter:     c.Cert.NotAfter.Add(-time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	if len(names) > 0 && len(names[0]) <= 64 { // the limit for a common name
		tpl.Subject.CommonName = names[0]
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, c.Cert, &key.PublicKey, c.key)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("failed to create a server certificate: %w", err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{Certificate: [][]byte{der, c.DER}, PrivateKey: key, Leaf: leaf}, nil
}

// Expiring reports whether the CA must be replaced soon.
func (c *CA) Expiring() bool {
	return time.Until(c.Cert.NotAfter) < 24*time.Hour
}

// PEM returns the CA certificate (public part only) in PEM form.
func (c *CA) PEM() []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.DER})
}

func randomSerial() *big.Int {
	n, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 126))
	if err != nil {
		return big.NewInt(time.Now().UnixNano())
	}
	return n
}
