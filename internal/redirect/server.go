// Package redirect sends the browser from a blocked website to one of the
// links the user picked, instead of an error page.
//
// It is a local HTTP(S) server. While sites are blocked and there are links to
// go to, the daemon points the blocked names at it in /etc/hosts
// (blocker.RedirectIP) and exempts those exact names from the browser
// policies. HTTPS works through a short-lived CA that is limited to the
// blocked domains (see internal/localca). Nothing is ever forwarded to the
// blocked site, and requests aren't logged.
package redirect

import (
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/achrafthegeek/open-turkey-gui/internal/localca"
)

// server answers for the blocked names.
type server struct {
	mu      sync.Mutex
	ca      *localca.CA
	names   map[string]bool
	certs   map[string]*tls.Certificate // issued on demand, one per name
	targets []string
	random  bool
	next    int // position in targets, when not random
	last    string

	httpSrv *http.Server
}

func newServer() *server {
	s := &server{}
	s.httpSrv = &http.Server{
		Handler:           s,
		TLSConfig:         &tls.Config{GetCertificate: s.certificate, MinVersion: tls.VersionTLS12},
		ReadHeaderTimeout: 10 * time.Second,
		ErrorLog:          log.New(io.Discard, "", 0), // browsers drop connections all the time
	}
	// A kept connection would outlive the block: the browser would still be
	// redirected after the site is allowed again.
	s.httpSrv.SetKeepAlivesEnabled(false)
	return s
}

// setSites changes the names the server answers for, and the CA that vouches
// for them.
func (s *server) setSites(ca *localca.CA, names []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ca = ca
	s.names = make(map[string]bool, len(names))
	for _, n := range names {
		s.names[n] = true
	}
	s.certs = map[string]*tls.Certificate{}
}

func (s *server) setTargets(targets []string, random bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.targets, s.random = slices.Clone(targets), random
}

func (s *server) certificate(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	name := strings.ToLower(strings.TrimSuffix(hello.ServerName, "."))
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.names[name] {
		return nil, fmt.Errorf("%q is not redirected", name)
	}
	if c := s.certs[name]; c != nil {
		return c, nil
	}
	c, err := s.ca.Issue(name)
	if err != nil {
		return nil, err
	}
	s.certs[name] = &c
	return &c, nil
}

// pick chooses where to go: the next link in order, or a random one (never
// the same twice in a row when there is a choice).
func (s *server) pick() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.targets) == 0 {
		return ""
	}
	if !s.random {
		t := s.targets[s.next%len(s.targets)]
		s.next = (s.next + 1) % len(s.targets)
		s.last = t
		return t
	}
	pool := s.targets
	if len(pool) > 1 {
		pool = slices.DeleteFunc(slices.Clone(pool), func(t string) bool { return t == s.last })
	}
	s.last = pool[rand.IntN(len(pool))]
	return s.last
}

func (s *server) answersFor(host string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.names[host]
}

// ServeHTTP implements http.Handler.
func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store") // the site must work again after the block
	if !s.answersFor(r.Host) {
		http.Error(w, "unknown site", http.StatusMisdirectedRequest)
		return
	}
	if !isPageVisit(r) {
		http.Error(w, "blocked by Open Turkey", http.StatusForbidden)
		return
	}
	target := s.pick()
	if target == "" {
		http.Error(w, "blocked by Open Turkey", http.StatusForbidden)
		return
	}
	code := http.StatusFound
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		code = http.StatusSeeOther // don't resend a form to the new page
	}
	http.Redirect(w, r, target, code)
}

// isPageVisit reports whether the user is opening a page in a tab. Images,
// scripts, API calls, embedded frames and speculative loads are refused
// instead: redirecting them is useless and would use up links from the list.
func isPageVisit(r *http.Request) bool {
	if strings.Contains(r.Header.Get("Sec-Purpose"), "prefetch") {
		return false
	}
	if dest := r.Header.Get("Sec-Fetch-Dest"); dest != "" {
		return dest == "document"
	}
	// Browsers don't send Sec-Fetch-* over plain HTTP.
	return strings.Contains(r.Header.Get("Accept"), "text/html")
}

// serve handles connections on ln until close.
func (s *server) serve(ln net.Listener, useTLS bool) {
	var err error
	if useTLS {
		err = s.httpSrv.ServeTLS(ln, "", "")
	} else {
		err = s.httpSrv.Serve(ln)
	}
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Printf("redirect: server: %v", err)
	}
}

func (s *server) close() { s.httpSrv.Close() }
