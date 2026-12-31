package redirect

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http"
	"slices"
	"testing"

	"github.com/achrafthegeek/open-turkey-gui/internal/localca"
)

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().String()
}

// newTest returns a controller that leaves the system's trust stores alone.
func newTest(t *testing.T) (*Controller, *int) {
	trusted := 0
	c := &Controller{
		httpsAddr: freeAddr(t), httpAddr: freeAddr(t),
		trust:     func(*localca.CA) error { trusted++; return nil },
		isTrusted: func(*localca.CA) bool { return true },
		untrust:   func(string) error { return nil },
	}
	t.Cleanup(func() { c.Shutdown() })
	return c, &trusted
}

// visit opens url like a browser tab would (or as dest, e.g. "image") and
// returns the status and Location.
func visit(t *testing.T, c *Controller, method, url, dest string) (int, string, error) {
	t.Helper()
	roots := x509.NewCertPool()
	if c.ca != nil {
		roots.AddCert(c.ca.Cert)
	}
	hc := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			DisableKeepAlives: true,
			ForceAttemptHTTP2: true,
			TLSClientConfig:   &tls.Config{RootCAs: roots},
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				to := c.httpsAddr
				if _, port, _ := net.SplitHostPort(addr); port == "80" {
					to = c.httpAddr
				}
				return (&net.Dialer{}).DialContext(ctx, network, to)
			},
		},
	}
	req, _ := http.NewRequest(method, url, nil)
	if dest != "" {
		req.Header.Set("Sec-Fetch-Dest", dest)
	} else {
		req.Header.Set("Accept", "text/html,*/*")
	}
	res, err := hc.Do(req)
	if err != nil {
		return 0, "", err
	}
	res.Body.Close()
	return res.StatusCode, res.Header.Get("Location"), nil
}

func TestRedirect(t *testing.T) {
	c, trusted := newTest(t)
	targets := []string{"https://a.org", "https://b.org/x?y=1"}
	names := c.Sync([]string{"facebook.com"}, targets, false)
	if !slices.Equal(names, []string{"facebook.com", "www.facebook.com"}) || !c.State().Active {
		t.Fatalf("names = %v, state = %+v", names, c.State())
	}

	// In order, over HTTPS and HTTP, wrapping around.
	for i, u := range []string{"https://facebook.com/feed", "http://www.facebook.com/", "https://www.facebook.com/"} {
		dest := "document"
		if u[:5] == "http:" {
			dest = ""
		}
		code, loc, err := visit(t, c, "GET", u, dest)
		if err != nil || code != http.StatusFound || loc != targets[i%2] {
			t.Fatalf("%s: %d %q %v, want %q", u, code, loc, err, targets[i%2])
		}
	}
	// Anything but a page is refused, and doesn't use up a link.
	if code, loc, err := visit(t, c, "GET", "https://facebook.com/x.png", "image"); err != nil || code != http.StatusForbidden || loc != "" {
		t.Fatalf("image: %d %q %v", code, loc, err)
	}
	if code, loc, _ := visit(t, c, "POST", "https://facebook.com/login", "document"); code != http.StatusSeeOther || loc != targets[1] {
		t.Fatalf("POST: %d %q", code, loc)
	}
	// A site that isn't blocked gets no certificate.
	if _, _, err := visit(t, c, "GET", "https://example.com/", "document"); err == nil {
		t.Fatal("example.com must not be answered")
	}

	// The CA follows the list of sites, and only that.
	c.Sync([]string{"facebook.com"}, targets[:1], true)
	if *trusted != 1 {
		t.Fatalf("CA installed %d times, want 1", *trusted)
	}
	c.Sync([]string{"facebook.com", "x.com"}, targets, false)
	if code, _, err := visit(t, c, "GET", "https://x.com/", "document"); err != nil || code != http.StatusFound || *trusted != 2 {
		t.Fatalf("x.com: %d %v (CA installed %d times)", code, err, *trusted)
	}

	// No links, or no sites: off.
	if names := c.Sync([]string{"facebook.com"}, nil, false); names != nil || c.State().Active {
		t.Fatalf("still on without links: %v", names)
	}
	if _, _, err := visit(t, c, "GET", "http://facebook.com/", ""); err == nil {
		t.Fatal("the server must be stopped")
	}
	// Off for good after Shutdown.
	c.Sync([]string{"facebook.com"}, targets, false)
	if !c.Shutdown() || c.Sync([]string{"facebook.com"}, targets, false) != nil {
		t.Fatal("must stay off after Shutdown")
	}
}

func TestFallsBackWhenThePortIsTaken(t *testing.T) {
	c, _ := newTest(t)
	ln, err := net.Listen("tcp", c.httpsAddr)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	if names := c.Sync([]string{"facebook.com"}, []string{"https://a.org"}, false); names != nil {
		t.Fatalf("names = %v, want none", names)
	}
	if st := c.State(); st.Active || st.Error == "" {
		t.Fatalf("state = %+v", st)
	}
}

func TestRandomPick(t *testing.T) {
	s := newServer()
	targets := []string{"a", "b", "c"}
	s.setTargets(targets, true)
	seen, last := map[string]bool{}, ""
	for range 200 {
		p := s.pick()
		if p == last {
			t.Fatalf("%q twice in a row", p)
		}
		seen[p], last = true, p
	}
	if len(seen) != 3 {
		t.Fatalf("only saw %v", seen)
	}
	s.setTargets(targets[:1], true)
	if s.pick() != "a" || s.pick() != "a" {
		t.Fatal("a single link must keep working")
	}
}
