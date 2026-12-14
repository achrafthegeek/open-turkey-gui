package ytfilter

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// StatePath is polled by the page script. Only the filter answers it: on the
// real YouTube it is a 404, which the script reads as "filter off".
const StatePath = "/__open-turkey/state"

// maxEditBody caps the size of a response the filter will rewrite; anything
// bigger is passed through untouched.
const maxEditBody = 16 << 20

var shortsPathRe = regexp.MustCompile(`^/shorts/([A-Za-z0-9_-]{6,})`)

// Server is the filter's HTTPS server. In pass-through mode (active=false) it
// still forwards everything to YouTube but changes nothing, and tells the
// page script that the filter is off.
type Server struct {
	ca       *CA
	resolver *resolver
	proxy    *httputil.ReverseProxy
	httpSrv  *http.Server

	mu     sync.RWMutex
	active bool
	rules  []string

	lastReq atomic.Int64 // unix nanos of the last request other than StatePath
}

// NewServer creates a server presenting ca's certificate.
func NewServer(ca *CA) *Server {
	s := &Server{ca: ca, resolver: newResolver()}
	s.lastReq.Store(time.Now().UnixNano())

	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	tr := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return s.dialUpstream(ctx, dialer, addr)
		},
		TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
		ForceAttemptHTTP2:   true,
		MaxIdleConnsPerHost: 32,
		IdleConnTimeout:     90 * time.Second,
		TLSHandshakeTimeout: 10 * time.Second,
	}
	s.proxy = &httputil.ReverseProxy{
		Rewrite:        s.rewriteRequest,
		Transport:      tr,
		FlushInterval:  -1, // stream as data arrives
		ModifyResponse: s.modifyResponse,
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if !errors.Is(err, context.Canceled) {
				log.Printf("ytfilter: %s %s: %v", r.Method, r.URL.Path, err)
			}
			w.WriteHeader(http.StatusBadGateway)
		},
		ErrorLog: log.New(io.Discard, "", 0),
	}
	return s
}

// SetState switches between filtering (active) and pass-through.
func (s *Server) SetState(active bool, rules []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.active = active
	s.rules = slices.Clone(rules)
}

func (s *Server) state() (bool, []string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.active, s.rules
}

func (s *Server) has(rule string) bool {
	active, rules := s.state()
	return active && slices.Contains(rules, rule)
}

// IdleFor reports how long it has been since the last request (state polls
// excluded).
func (s *Server) IdleFor() time.Duration {
	return time.Since(time.Unix(0, s.lastReq.Load()))
}

// Listen opens the listener; Serve must be called next.
func (s *Server) Listen(addr string) (net.Listener, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	cfg := &tls.Config{
		Certificates: []tls.Certificate{s.ca.Leaf},
		NextProtos:   []string{"h2", "http/1.1"},
		MinVersion:   tls.VersionTLS12,
	}
	s.httpSrv = &http.Server{
		Handler:           s,
		TLSConfig:         cfg,
		ReadHeaderTimeout: 30 * time.Second,
		IdleTimeout:       2 * time.Minute,
		ErrorLog:          log.New(io.Discard, "", 0), // browsers drop connections all the time
	}
	return ln, nil
}

// Serve serves TLS on ln until Close.
func (s *Server) Serve(ln net.Listener) error {
	err := s.httpSrv.ServeTLS(ln, "", "")
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// Close stops the server and drops every connection.
func (s *Server) Close() error {
	if s.httpSrv == nil {
		return nil
	}
	return s.httpSrv.Close()
}

// ServeHTTP implements http.Handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	host := hostOnly(r.Host)
	if !slices.Contains(Hosts, host) {
		http.Error(w, "this server only handles YouTube", http.StatusMisdirectedRequest)
		return
	}
	if r.URL.Path == StatePath {
		s.serveState(w)
		return
	}
	s.lastReq.Store(time.Now().UnixNano())

	// A Short opened directly (link, address bar): play it as a normal video.
	if s.has("shorts") && r.Method == http.MethodGet && isDocument(r) {
		if m := shortsPathRe.FindStringSubmatch(r.URL.Path); m != nil {
			w.Header().Set("Cache-Control", "no-store")
			http.Redirect(w, r, "/watch?v="+m[1], http.StatusFound)
			return
		}
	}
	// In-app navigation to a video: the playlist (if any) is in the JSON body.
	if r.Method == http.MethodPost && r.URL.Path == "/youtubei/v1/next" && s.has("related") {
		r = withPlaylistID(r)
	}
	s.proxy.ServeHTTP(w, r)
}

type playlistKey struct{}

// withPlaylistID reads the playlistId of a /next request into the context
// (the body is put back untouched for forwarding).
func withPlaylistID(r *http.Request) *http.Request {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	r.Body.Close()
	r.Body = io.NopCloser(bytes.NewReader(body))
	if err != nil {
		return r
	}
	var req struct {
		PlaylistID string `json:"playlistId"`
	}
	json.Unmarshal(body, &req)
	return r.WithContext(context.WithValue(r.Context(), playlistKey{}, req.PlaylistID))
}

func (s *Server) serveState(w http.ResponseWriter) {
	active, rules := s.state()
	if !active {
		rules = nil
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(map[string]any{"active": active, "rules": nonNil(rules)})
}

// rewriteRequest sends the request to the real YouTube. For responses the
// filter may edit, the browser's Accept-Encoding is dropped: Go's transport
// then asks for gzip and decompresses it transparently.
func (s *Server) rewriteRequest(pr *httputil.ProxyRequest) {
	pr.Out.URL.Scheme = "https"
	pr.Out.URL.Host = hostOnly(pr.In.Host)
	pr.Out.Host = pr.In.Host
	if s.mayEdit(pr.In) {
		pr.Out.Header.Del("Accept-Encoding")
	}
}

func (s *Server) mayEdit(r *http.Request) bool {
	active, _ := s.state()
	if !active {
		return false
	}
	if r.Method == http.MethodGet && isDocument(r) {
		return true
	}
	return r.Method == http.MethodPost && r.URL.Path == "/youtubei/v1/next" && s.has("related")
}

func (s *Server) modifyResponse(resp *http.Response) error {
	// Keep browsers on this connection: no switching to QUIC behind our back.
	resp.Header.Del("Alt-Svc")

	active, rules := s.state()
	if !active || resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Encoding") != "" {
		return nil
	}
	req := resp.Request
	ct := resp.Header.Get("Content-Type")
	isHTML := strings.HasPrefix(ct, "text/html") && req.Method == http.MethodGet && isDocument(req)
	isNext := strings.HasPrefix(ct, "application/json") && req.URL.Path == "/youtubei/v1/next" &&
		slices.Contains(rules, "related")
	if !isHTML && !isNext {
		return nil
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxEditBody+1))
	resp.Body.Close()
	if err != nil {
		return err
	}
	if len(body) > maxEditBody {
		resp.Body = io.NopCloser(bytes.NewReader(body))
		return nil
	}

	if isNext {
		list, _ := req.Context().Value(playlistKey{}).(string)
		body = stripNextJSON(body, kindOfList(list))
	} else {
		if slices.Contains(rules, "related") && req.URL.Path == "/watch" {
			body = stripInitialData(body, kindOfList(req.URL.Query().Get("list")))
		}
		body = injectHTML(body, resp.Header, rules)
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	resp.ContentLength = int64(len(body))
	resp.Header.Set("Content-Length", strconv.Itoa(len(body)))
	return nil
}

// dialUpstream connects to the real YouTube, resolving without /etc/hosts.
func (s *Server) dialUpstream(ctx context.Context, d *net.Dialer, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	ips, err := s.resolver.lookup(ctx, host)
	if err != nil {
		return nil, err
	}
	var lastErr error
	for _, ip := range ips {
		if ip.IsLoopback() || ip.IsUnspecified() {
			continue // never loop back into ourselves
		}
		c, err := d.DialContext(ctx, "tcp4", net.JoinHostPort(ip.String(), port))
		if err == nil {
			return c, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no usable address for %s", host)
	}
	return nil, lastErr
}

// isDocument reports whether the request loads a page (top level or iframe).
func isDocument(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Dest") {
	case "document", "iframe":
		return true
	case "":
		return r.Header.Get("Sec-Fetch-Mode") == "navigate" ||
			strings.Contains(r.Header.Get("Accept"), "text/html")
	}
	return false
}

func hostOnly(h string) string {
	if host, _, err := net.SplitHostPort(h); err == nil {
		h = host
	}
	return strings.ToLower(strings.TrimSuffix(h, "."))
}
