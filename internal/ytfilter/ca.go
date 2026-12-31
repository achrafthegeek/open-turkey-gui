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
	"crypto/tls"

	"github.com/achrafthegeek/open-turkey-gui/internal/localca"
)

// CALabel is the CA's common name. It is also how leftover trust anchors are
// found and removed after a crash.
const CALabel = "Open Turkey YouTube Filter"

// Hosts are the names routed through the filter. music.youtube.com,
// youtube-nocookie.com and the video/image CDNs are left alone.
var Hosts = []string{"youtube.com", "www.youtube.com", "m.youtube.com"}

// CA is the filter's certificate authority and the server certificate it signed.
type CA struct {
	*localca.CA
	Leaf tls.Certificate
}

// NewCA generates a fresh CA constrained to youtube.com, and a server
// certificate for Hosts signed by it.
func NewCA() (*CA, error) {
	ca, err := localca.New(CALabel, []string{"youtube.com"})
	if err != nil {
		return nil, err
	}
	leaf, err := ca.Issue(Hosts...)
	if err != nil {
		return nil, err
	}
	return &CA{CA: ca, Leaf: leaf}, nil
}
