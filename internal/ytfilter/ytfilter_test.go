package ytfilter

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestCAIsLimitedToYouTube(t *testing.T) {
	ca, err := NewCA()
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(ca.Cert)
	for _, h := range Hosts {
		if _, err := ca.Leaf.Leaf.Verify(x509.VerifyOptions{DNSName: h, Roots: roots}); err != nil {
			t.Errorf("%s: %v", h, err)
		}
	}

	// Even with the CA's key, a certificate for another domain is rejected.
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{
		SerialNumber: randomSerial(),
		Subject:      pkix.Name{CommonName: "www.google.com"},
		DNSNames:     []string{"www.google.com"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, ca.Cert, &key.PublicKey, ca.key)
	if err != nil {
		t.Fatal(err)
	}
	evil, _ := x509.ParseCertificate(der)
	if _, err := evil.Verify(x509.VerifyOptions{DNSName: "www.google.com", Roots: roots}); err == nil {
		t.Fatal("a certificate for google.com must not verify under the filter CA")
	}
	if !ca.Cert.PermittedDNSDomainsCritical || !ca.Cert.MaxPathLenZero {
		t.Fatal("the CA must have critical name constraints and no sub-CAs")
	}
}

const samplePage = `<!DOCTYPE html><html lang="en" darker-dark-theme><head><script data-id="_gd" nonce="htmlNonce">var a=1;</script>` +
	`<title>YouTube</title></head><body><script nonce="htmlNonce">var ytInitialData = {"contents":{"twoColumnWatchNextResults":` +
	`{"results":{"x":1},"secondaryResults":{"y":2},"autoplay":{"z":3}}},"playerOverlays":{"playerOverlayRenderer":{"endScreen":{},"autoplay":{},"keep":"</b>"}},"n":12345678901234567890};</script></body></html>`

func TestInjectUsesTheCSPNonce(t *testing.T) {
	h := http.Header{}
	h.Add("Content-Security-Policy", "require-trusted-types-for 'script'")
	h.Add("Content-Security-Policy", "base-uri 'self';script-src 'nonce-cspNonce' 'strict-dynamic'")
	out := string(injectHTML([]byte(samplePage), h, []string{"home", "shorts"}))

	head := strings.Index(out, "<head>")
	style := strings.Index(out, `<style id="open-turkey-yt">`)
	script := strings.Index(out, `<script id="open-turkey-yt-js" nonce="cspNonce">`)
	first := strings.Index(out, `<script data-id="_gd"`)
	if head < 0 || style != head+len("<head>") || script < style || first < script {
		t.Fatalf("injection misplaced:\n%.400s", out)
	}
	if !strings.Contains(out, `let rules = ["home","shorts"];`) {
		t.Fatal("rules not embedded in the script")
	}

	// Without a CSP header, the nonce of YouTube's own scripts is used.
	out = string(injectHTML([]byte(samplePage), http.Header{}, nil))
	if !strings.Contains(out, `<script id="open-turkey-yt-js" nonce="htmlNonce">`) ||
		!strings.Contains(out, `let rules = [];`) {
		t.Fatalf("fallback nonce/rules wrong:\n%.600s", out)
	}
}

func TestStripInitialData(t *testing.T) {
	out := string(stripInitialData([]byte(samplePage), noList))
	for _, gone := range []string{"secondaryResults", `"autoplay"`, "endScreen"} {
		if strings.Contains(out, gone) {
			t.Errorf("%s still present", gone)
		}
	}
	for _, kept := range []string{`"results":{"x":1}`, `12345678901234567890`, `"keep":"<\/b>"`, `;</script></body></html>`} {
		if !strings.Contains(out, kept) {
			t.Errorf("%s lost:\n%s", kept, out)
		}
	}

	// Playlists keep autoplay (the next video is the user's choice).
	out = string(stripInitialData([]byte(samplePage), userList))
	if strings.Contains(out, "secondaryResults") || !strings.Contains(out, `"autoplay":{"z":3}`) {
		t.Fatalf("playlist case wrong:\n%s", out)
	}
}

func TestMixQueueIsStripped(t *testing.T) {
	in := `{"contents":{"twoColumnWatchNextResults":{"playlist":{"p":1},"autoplay":{"a":1}}}}`
	if got := string(stripNextJSON([]byte(in), mixList)); strings.Contains(got, "playlist") || strings.Contains(got, "autoplay") {
		t.Fatalf("mix: %s", got)
	}
	if got := string(stripNextJSON([]byte(in), userList)); !strings.Contains(got, "playlist") || !strings.Contains(got, "autoplay") {
		t.Fatalf("user playlist: %s", got)
	}
	if kindOfList("RDlTRiuFIWV54") != mixList || kindOfList("PLx") != userList || kindOfList("") != noList {
		t.Fatal("kindOfList")
	}
}

func TestStripNextContinuations(t *testing.T) {
	in := `{"onResponseReceivedEndpoints":[` +
		`{"appendContinuationItemsAction":{"targetId":"watch-next-feed","continuationItems":[{"v":1}]}},` +
		`{"reloadContinuationItemsCommand":{"targetId":"comments-section","continuationItems":[{"c":1}]}}]}`
	var v map[string]any
	json.Unmarshal(stripNextJSON([]byte(in), noList), &v)
	eps := v["onResponseReceivedEndpoints"].([]any)
	related := eps[0].(map[string]any)["appendContinuationItemsAction"].(map[string]any)["continuationItems"].([]any)
	comments := eps[1].(map[string]any)["reloadContinuationItemsCommand"].(map[string]any)["continuationItems"].([]any)
	if len(related) != 0 || len(comments) != 1 {
		t.Fatalf("related=%v comments=%v", related, comments)
	}
	// Unparseable bodies pass through untouched.
	if got := string(stripNextJSON([]byte("not json"), noList)); got != "not json" {
		t.Fatal(got)
	}
}

func TestDNSRoundTrip(t *testing.T) {
	q, err := buildQuery(0x1234, "www.youtube.com")
	if err != nil {
		t.Fatal(err)
	}
	// Build an answer: CNAME then A, with name compression.
	resp := append([]byte{}, q...)
	binary.BigEndian.PutUint16(resp[2:], 0x8180)
	binary.BigEndian.PutUint16(resp[6:], 2)
	cname := []byte{0xc0, 12, 0, 5, 0, 1, 0, 0, 1, 0, 0, 4, 1, 'x', 0xc0, 12}
	a := []byte{0xc0, 12, 0, 1, 0, 1, 0, 0, 0, 60, 0, 4, 142, 250, 1, 2}
	resp = append(append(resp, cname...), a...)
	ips, ttl, id, err := parseResponse(resp)
	if err != nil || id != 0x1234 || len(ips) != 1 || !ips[0].Equal(net.IPv4(142, 250, 1, 2)) || ttl != time.Minute {
		t.Fatalf("ips=%v ttl=%v id=%x err=%v", ips, ttl, id, err)
	}
}

func TestUpstreamServersSkipLoopback(t *testing.T) {
	for _, s := range upstreamServers() {
		if ip := net.ParseIP(s); ip == nil || ip.IsLoopback() {
			t.Fatalf("bad upstream %q (would answer from /etc/hosts)", s)
		}
	}
}

func TestParseAnchorList(t *testing.T) {
	out := []byte("pkcs11:id=%01;type=cert\n    type: certificate\n    label: ISRG Root X1\n    trust: anchor\n\n" +
		"pkcs11:id=%02;type=cert\n    type: certificate\n    label: Open Turkey YouTube Filter\n    trust: anchor\n")
	got := parseAnchorList(out)
	if len(got) != 1 || got[0] != "pkcs11:id=%02;type=cert" {
		t.Fatalf("got %v", got)
	}
}

// TestServer runs the filter against a fake YouTube.
func TestServer(t *testing.T) {
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Alt-Svc", `h3=":443"`)
		w.Header().Add("Content-Security-Policy", "script-src 'nonce-up' 'strict-dynamic'")
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			io.WriteString(w, "<html><head><title>t</title></head><body>feed</body></html>")
		default:
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"path":"`+r.URL.Path+`"}`)
		}
	}))
	defer upstream.Close()

	ca, err := NewCA()
	if err != nil {
		t.Fatal(err)
	}
	srv := NewServer(ca)
	// Send every upstream request to the fake YouTube.
	upURL, _ := url.Parse(upstream.URL)
	srv.proxy.Transport = &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, upURL.Host)
		},
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
	}
	ln, err := srv.Listen("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go srv.Serve(ln)
	defer srv.Close()

	roots := x509.NewCertPool()
	roots.AddCert(ca.Cert)
	client := &http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, network, ln.Addr().String())
			},
			TLSClientConfig:   &tls.Config{RootCAs: roots},
			ForceAttemptHTTP2: true,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	get := func(path string, doc bool) (*http.Response, string) {
		t.Helper()
		req, _ := http.NewRequest("GET", "https://www.youtube.com"+path, nil)
		if doc {
			req.Header.Set("Sec-Fetch-Dest", "document")
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp, string(b)
	}

	srv.SetState(true, []string{"home", "shorts"})

	resp, body := get(StatePath, false)
	if !strings.Contains(body, `"active":true`) || !strings.Contains(body, `"rules":["home","shorts"]`) {
		t.Fatalf("state: %s", body)
	}
	if resp.ProtoMajor != 2 {
		t.Errorf("want HTTP/2, got %s", resp.Proto)
	}

	resp, body = get("/", true)
	if !strings.Contains(body, `<head><style id="open-turkey-yt">`) || !strings.Contains(body, `nonce="up"`) {
		t.Fatalf("not injected: %.300s", body)
	}
	if resp.Header.Get("Alt-Svc") != "" {
		t.Error("Alt-Svc must be stripped")
	}

	resp, _ = get("/shorts/abcDEF12345", true)
	if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != "/watch?v=abcDEF12345" {
		t.Fatalf("shorts redirect: %d %s", resp.StatusCode, resp.Header.Get("Location"))
	}
	// Non-document requests are forwarded untouched.
	if _, body = get("/youtubei/v1/browse", false); body != `{"path":"/youtubei/v1/browse"}` {
		t.Fatalf("api passthrough: %s", body)
	}

	// Pass-through: nothing injected, no redirect, the page script is told "off".
	srv.SetState(false, nil)
	if _, body = get(StatePath, false); !strings.Contains(body, `"active":false`) {
		t.Fatalf("state off: %s", body)
	}
	if _, body = get("/", true); strings.Contains(body, "open-turkey") {
		t.Fatal("injected while off")
	}
	if resp, _ = get("/shorts/abcDEF12345", true); resp.StatusCode == http.StatusFound {
		t.Fatal("redirected while off")
	}

	// Other hosts are refused.
	req, _ := http.NewRequest("GET", "https://www.google.com/", nil)
	if resp, err := client.Do(req); err == nil {
		resp.Body.Close()
		t.Fatal("a non-YouTube name must fail certificate verification")
	}
}
