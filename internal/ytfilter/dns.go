package ytfilter

// The filter must reach the REAL YouTube while /etc/hosts points YouTube at
// the filter itself. Go's resolver (and systemd-resolved's stub on
// 127.0.0.53) read /etc/hosts, so the filter sends its own DNS queries
// straight to the upstream name servers.

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"sync"
	"time"
)

// fallbackServers are used when no usable upstream name server is configured.
var fallbackServers = []string{"1.1.1.1", "8.8.8.8"}

// upstreamServers lists name servers that don't answer from /etc/hosts:
// systemd-resolved's upstream list, then non-loopback entries of
// /etc/resolv.conf, then public resolvers.
func upstreamServers() []string {
	var out []string
	seen := map[string]bool{}
	for _, path := range []string{"/run/systemd/resolve/resolv.conf", "/etc/resolv.conf"} {
		for _, s := range readNameservers(path) {
			ip := net.ParseIP(s)
			if ip == nil || ip.IsLoopback() || seen[s] {
				continue
			}
			seen[s] = true
			out = append(out, s)
		}
	}
	for _, s := range fallbackServers {
		if !seen[s] {
			out = append(out, s)
		}
	}
	return out
}

func readNameservers(path string) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) >= 2 && fields[0] == "nameserver" {
			// Strip an IPv6 zone ("fe80::1%eth0").
			out = append(out, strings.SplitN(fields[1], "%", 2)[0])
		}
	}
	return out
}

// resolver is a tiny DNS client (A records over UDP) with a cache.
type resolver struct {
	servers func() []string
	timeout time.Duration

	mu    sync.Mutex
	cache map[string]cached
}

type cached struct {
	ips     []net.IP
	expires time.Time
}

func newResolver() *resolver {
	return &resolver{servers: upstreamServers, timeout: 2 * time.Second, cache: map[string]cached{}}
}

// lookup returns the IPv4 addresses of host, bypassing /etc/hosts.
func (r *resolver) lookup(ctx context.Context, host string) ([]net.IP, error) {
	r.mu.Lock()
	if c, ok := r.cache[host]; ok && time.Now().Before(c.expires) {
		r.mu.Unlock()
		return c.ips, nil
	}
	r.mu.Unlock()

	var lastErr error
	for _, s := range r.servers() {
		ips, ttl, err := r.query(ctx, s, host)
		if err != nil {
			lastErr = err
			continue
		}
		ttl = min(max(ttl, 30*time.Second), 10*time.Minute)
		r.mu.Lock()
		r.cache[host] = cached{ips: ips, expires: time.Now().Add(ttl)}
		r.mu.Unlock()
		return ips, nil
	}
	if lastErr == nil {
		lastErr = errors.New("no name server")
	}
	return nil, fmt.Errorf("failed to resolve %s: %w", host, lastErr)
}

func (r *resolver) query(ctx context.Context, server, host string) ([]net.IP, time.Duration, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	var d net.Dialer
	conn, err := d.DialContext(ctx, "udp", net.JoinHostPort(server, "53"))
	if err != nil {
		return nil, 0, err
	}
	defer conn.Close()
	if dl, ok := ctx.Deadline(); ok {
		conn.SetDeadline(dl)
	}

	var idb [2]byte
	rand.Read(idb[:])
	id := binary.BigEndian.Uint16(idb[:])
	q, err := buildQuery(id, host)
	if err != nil {
		return nil, 0, err
	}
	if _, err := conn.Write(q); err != nil {
		return nil, 0, err
	}
	buf := make([]byte, 1500)
	for {
		n, err := conn.Read(buf)
		if err != nil {
			return nil, 0, err
		}
		ips, ttl, rid, err := parseResponse(buf[:n])
		if err != nil {
			return nil, 0, err
		}
		if rid != id {
			continue // stray packet
		}
		if len(ips) == 0 {
			return nil, 0, fmt.Errorf("no A record for %s from %s", host, server)
		}
		return ips, ttl, nil
	}
}

// buildQuery encodes a DNS query for the A record of host (RFC 1035).
func buildQuery(id uint16, host string) ([]byte, error) {
	b := make([]byte, 12, 64)
	binary.BigEndian.PutUint16(b[0:], id)
	binary.BigEndian.PutUint16(b[2:], 0x0100) // recursion desired
	binary.BigEndian.PutUint16(b[4:], 1)      // one question
	for _, label := range strings.Split(strings.TrimSuffix(host, "."), ".") {
		if len(label) == 0 || len(label) > 63 {
			return nil, fmt.Errorf("invalid host name %q", host)
		}
		b = append(b, byte(len(label)))
		b = append(b, label...)
	}
	b = append(b, 0, 0, 1, 0, 1) // root, QTYPE=A, QCLASS=IN
	return b, nil
}

// parseResponse extracts the A records (following CNAMEs within the answer),
// the smallest TTL and the message ID.
func parseResponse(m []byte) ([]net.IP, time.Duration, uint16, error) {
	if len(m) < 12 {
		return nil, 0, 0, errors.New("short DNS response")
	}
	id := binary.BigEndian.Uint16(m[0:])
	flags := binary.BigEndian.Uint16(m[2:])
	if flags&0x8000 == 0 {
		return nil, 0, id, errors.New("not a DNS response")
	}
	if rcode := flags & 0x000f; rcode != 0 {
		return nil, 0, id, fmt.Errorf("DNS error code %d", rcode)
	}
	qd := int(binary.BigEndian.Uint16(m[4:]))
	an := int(binary.BigEndian.Uint16(m[6:]))
	off := 12
	var err error
	for i := 0; i < qd; i++ {
		if off, err = skipName(m, off); err != nil {
			return nil, 0, id, err
		}
		off += 4
	}
	var ips []net.IP
	minTTL := time.Duration(0)
	for i := 0; i < an; i++ {
		if off, err = skipName(m, off); err != nil {
			return nil, 0, id, err
		}
		if off+10 > len(m) {
			return nil, 0, id, errors.New("truncated DNS answer")
		}
		typ := binary.BigEndian.Uint16(m[off:])
		ttl := time.Duration(binary.BigEndian.Uint32(m[off+4:])) * time.Second
		rdlen := int(binary.BigEndian.Uint16(m[off+8:]))
		off += 10
		if off+rdlen > len(m) {
			return nil, 0, id, errors.New("truncated DNS record")
		}
		if typ == 1 && rdlen == 4 {
			ips = append(ips, net.IPv4(m[off], m[off+1], m[off+2], m[off+3]))
			if minTTL == 0 || ttl < minTTL {
				minTTL = ttl
			}
		}
		off += rdlen
	}
	return ips, minTTL, id, nil
}

func skipName(m []byte, off int) (int, error) {
	for {
		if off >= len(m) {
			return 0, errors.New("truncated DNS name")
		}
		l := int(m[off])
		switch {
		case l == 0:
			return off + 1, nil
		case l&0xc0 == 0xc0: // compression pointer
			return off + 2, nil
		default:
			off += 1 + l
		}
	}
}
