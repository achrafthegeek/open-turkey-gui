// Package ytfilter is the YouTube filter: a local HTTPS server that sits
// between the browser and YouTube and hides the parts the active blocks ask
// for (home feed, Shorts, suggestions…), in every browser, with no extension.
//
// How it works, while at least one active block has YouTube rules:
//
//  1. An in-memory certificate authority (CA) is generated. It is
//     name-constrained to youtube.com: browsers refuse anything it signs for
//     any other domain. Its private key never touches the disk, and a new one
//     is made every time the filter starts.
//  2. The browsers trust it temporarily: a managed policy
//     (CACertificatesWithConstraints) for Chrome/Chromium/Brave, and a p11-kit
//     anchor in the system store (read by Firefox through p11-kit-trust).
//  3. A section of /etc/hosts points youtube.com, www.youtube.com and
//     m.youtube.com at the filter (127.42.42.42:443). The filter forwards
//     every request to the real YouTube, and adds a small style sheet and
//     script to its pages. Videos (googlevideo.com) and images (ytimg.com)
//     never go through it.
//  4. The script asks the filter every second whether it is still on and
//     which rules apply, so open tabs follow changes within about a second,
//     including the filter being switched off.
//
// Nothing is written to any browser profile: removing the policy files and the
// anchor (done when the filter stops, by systemd's ExecStopPost after a crash,
// and at daemon start) leaves the browsers exactly as they were.
package ytfilter

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"time"
)

// CALabel is the CA's common name. It is also how leftover trust anchors are
// found and removed after a crash.
const CALabel = "Open Turkey YouTube Filter"

// Hosts are the names routed through the filter. music.youtube.com,
// youtube-nocookie.com and the video/image CDNs are left alone.
var Hosts = []string{"youtube.com", "www.youtube.com", "m.youtube.com"}

// caValidity bounds how long a leaked CA certificate could matter (its key is
// in memory only, so in practice it dies with the process).
const caValidity = 7 * 24 * time.Hour

// CA is the filter's certificate authority and the server certificate it signed.
type CA struct {
	Cert *x509.Certificate
	DER  []byte
	Leaf tls.Certificate

	key *ecdsa.PrivateKey // memory only
}

// NewCA generates a fresh CA constrained to youtube.com, and a server
// certificate for Hosts signed by it.
func NewCA() (*CA, error) {
	now := time.Now()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	caTpl := &x509.Certificate{
		SerialNumber:          randomSerial(),
		Subject:               pkix.Name{CommonName: CALabel, Organization: []string{"Open Turkey"}},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(caValidity),
		IsCA:                  true,
		BasicConstraintsValid: true,
		MaxPathLenZero:        true, // cannot sign other CAs
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		// Only youtube.com and its subdomains, enforced by every browser.
		PermittedDNSDomainsCritical: true,
		PermittedDNSDomains:         []string{"youtube.com"},
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTpl, caTpl, &caKey.PublicKey, caKey)
	if err != nil {
		return nil, fmt.Errorf("failed to create the filter CA: %w", err)
	}
	caCert, err := x509.ParseCertificate(caDER)
	if err != nil {
		return nil, err
	}

	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	leafTpl := &x509.Certificate{
		SerialNumber: randomSerial(),
		Subject:      pkix.Name{CommonName: "www.youtube.com"},
		DNSNames:     Hosts,
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(caValidity - time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTpl, caCert, &leafKey.PublicKey, caKey)
	if err != nil {
		return nil, fmt.Errorf("failed to create the filter certificate: %w", err)
	}
	leafCert, err := x509.ParseCertificate(leafDER)
	if err != nil {
		return nil, err
	}
	return &CA{
		Cert: caCert,
		DER:  caDER,
		Leaf: tls.Certificate{
			Certificate: [][]byte{leafDER, caDER},
			PrivateKey:  leafKey,
			Leaf:        leafCert,
		},
		key: caKey,
	}, nil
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
