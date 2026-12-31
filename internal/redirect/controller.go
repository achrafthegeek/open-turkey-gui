package redirect

import (
	"fmt"
	"log"
	"net"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/achrafthegeek/open-turkey-gui/internal/blocker"
	"github.com/achrafthegeek/open-turkey-gui/internal/localca"
	"github.com/achrafthegeek/open-turkey-gui/pkg/model"
)

// CALabel is the CA's common name.
const CALabel = "Open Turkey Redirect"

const (
	// retryAfterError spaces out attempts to switch on after a failure.
	retryAfterError = 30 * time.Second
	// trustCheckEvery is how often the trust layers are re-checked.
	trustCheckEvery = 30 * time.Second
)

// Controller runs the redirect server while it is needed (implements
// core.Redirector). It only exists inside the daemon.
type Controller struct {
	httpsAddr, httpAddr string
	// Replaced in tests.
	trust     func(*localca.CA) error
	isTrusted func(*localca.CA) bool
	untrust   func(string) error

	mu        sync.Mutex
	srv       *server
	ca        *localca.CA
	names     []string
	state     model.RedirectState
	nextTry   time.Time
	lastTrust time.Time
	closed    bool
}

// NewController creates a controller (off until Sync turns it on).
func NewController() *Controller {
	return &Controller{
		httpsAddr: net.JoinHostPort(blocker.RedirectIP, "443"),
		httpAddr:  net.JoinHostPort(blocker.RedirectIP, "80"),
		trust:     localca.Trust,
		isTrusted: localca.IsTrusted,
		untrust:   localca.Untrust,
	}
}

// State implements core.Redirector.
func (c *Controller) State() model.RedirectState {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
}

// Sync implements core.Redirector.
func (c *Controller) Sync(domains, targets []string, random bool) []string {
	c.mu.Lock()
	defer c.mu.Unlock()

	names := blocker.RedirectNames(domains)
	if c.closed || len(names) == 0 || len(targets) == 0 {
		c.stopLocked()
		c.state = model.RedirectState{}
		return nil
	}
	if c.srv == nil && time.Now().Before(c.nextTry) {
		return nil // keep the last error until the next attempt
	}
	if err := c.runLocked(names, targets, random); err != nil {
		if err.Error() != c.state.Error {
			log.Printf("redirect: unavailable, blocking without it: %v", err)
		}
		c.stopLocked()
		c.state = model.RedirectState{Error: err.Error()}
		c.nextTry = time.Now().Add(retryAfterError)
		return nil
	}
	c.state = model.RedirectState{Active: true}
	return names
}

func (c *Controller) runLocked(names, targets []string, random bool) error {
	started := c.srv == nil
	if started {
		ln, err := net.Listen("tcp", c.httpsAddr)
		if err != nil {
			return fmt.Errorf("can't listen on %s: %w", c.httpsAddr, err)
		}
		c.srv = newServer()
		go c.srv.serve(ln, true)
		// Plain http:// links are rare: without port 80 they just don't load.
		if ln, err := net.Listen("tcp", c.httpAddr); err != nil {
			log.Printf("redirect: http:// links won't be redirected: %v", err)
		} else {
			go c.srv.serve(ln, false)
		}
	}
	c.srv.setTargets(targets, random)

	if c.ca == nil || !slices.Equal(names, c.names) || c.ca.Expiring() {
		// The CA only covers the blocked domains, so it follows the list.
		ca, err := localca.New(CALabel, constraints(names))
		if err != nil {
			return err
		}
		c.srv.setSites(ca, names)
		c.ca, c.names = ca, slices.Clone(names)
		c.installTrust()
	} else if time.Since(c.lastTrust) > trustCheckEvery {
		c.lastTrust = time.Now()
		if !c.isTrusted(c.ca) {
			log.Println("redirect: browser trust missing, reinstalling")
			c.installTrust()
		}
	}
	if started {
		log.Printf("redirect: on (%d links)", len(targets))
	}
	return nil
}

// installTrust: partial trust (e.g. one browser's policy) still redirects in
// the others, and a browser without it shows an error page: still blocked.
func (c *Controller) installTrust() {
	c.lastTrust = time.Now()
	if err := c.trust(c.ca); err != nil {
		log.Printf("redirect: trust: %v", err)
	}
}

// constraints drops the names already covered by a parent ("www.x.com" by
// "x.com"): a CA's constraints include subdomains.
func constraints(names []string) []string {
	return slices.DeleteFunc(slices.Clone(names), func(n string) bool {
		return slices.ContainsFunc(names, func(p string) bool { return strings.HasSuffix(n, "."+p) })
	})
}

func (c *Controller) stopLocked() {
	if c.srv == nil {
		return
	}
	c.srv.close()
	if err := c.untrust(CALabel); err != nil {
		log.Printf("redirect: removing trust: %v", err)
	}
	c.srv, c.ca, c.names = nil, nil, nil
	log.Println("redirect: off")
}

// Shutdown switches the redirect off for good (the daemon is exiting) and
// reports whether it was on: the caller must then reapply the blocking layers
// so that they block plainly, without the exemptions.
func (c *Controller) Shutdown() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	wasOn := c.srv != nil
	c.closed = true
	c.stopLocked()
	c.state = model.RedirectState{}
	return wasOn
}

// Cleanup removes leftover browser trust (daemon start, systemd's
// ExecStopPost, uninstall).
func Cleanup() error { return localca.Untrust(CALabel) }
