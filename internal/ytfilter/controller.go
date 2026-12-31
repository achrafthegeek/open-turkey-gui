package ytfilter

import (
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/achrafthegeek/open-turkey-gui/internal/blocker"
	"github.com/achrafthegeek/open-turkey-gui/internal/localca"
	"github.com/achrafthegeek/open-turkey-gui/pkg/model"
)

const (
	// IP is where the filter listens. A loopback address of its own avoids
	// clashing with anything already serving on 127.0.0.1:443.
	IP = "127.42.42.42"
	// DefaultAddr is the filter's listening address.
	DefaultAddr = IP + ":443"

	// drainAfterStop: after the last block with YouTube rules stops, the
	// filter keeps forwarding (changing nothing) while browsers still hold
	// the old /etc/hosts answer in their DNS caches, then shuts down.
	drainAfterStop = 2 * time.Minute
	// retryAfterError spaces out attempts to switch on after a failure.
	retryAfterError = 30 * time.Second
	// trustCheckEvery is how often the trust layers are re-checked.
	trustCheckEvery = 30 * time.Second
)

// Controller switches the filter on and off to match the active blocks
// (implements core.YouTubeFilter). It owns the server, the CA, the trust
// layers and the filter's /etc/hosts section.
type Controller struct {
	addr string

	mu         sync.Mutex
	srv        *Server
	ca         *CA
	draining   bool
	drainTimer *time.Timer
	status     model.FilterStatus
	nextTry    time.Time
	lastTrust  time.Time
}

// NewController creates a controller listening on addr when on.
func NewController(addr string) *Controller {
	return &Controller{addr: addr, status: model.FilterStatus{Rules: []string{}}}
}

// Status implements core.YouTubeFilter.
func (c *Controller) Status() model.FilterStatus {
	c.mu.Lock()
	defer c.mu.Unlock()
	st := c.status
	st.Rules = slices.Clone(st.Rules)
	return st
}

// Sync implements core.YouTubeFilter.
func (c *Controller) Sync(rules []string, fullyBlocked bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	rules = slices.Clone(rules)
	if len(rules) == 0 || fullyBlocked {
		c.drainLocked(drainAfterStop)
		c.status = model.FilterStatus{Rules: []string{}, FullyBlocked: fullyBlocked && len(rules) > 0}
		return
	}

	if c.srv == nil {
		if time.Now().Before(c.nextTry) {
			return // keep the last error until the next attempt
		}
		if err := c.enableLocked(rules); err != nil {
			msg := err.Error()
			if msg != c.status.Error {
				log.Printf("ytfilter: could not switch on: %v", err)
			}
			c.status = model.FilterStatus{Rules: []string{}, Error: msg}
			c.nextTry = time.Now().Add(retryAfterError)
			return
		}
		log.Printf("ytfilter: on (%s)", strings.Join(rules, ", "))
	} else if c.draining {
		c.draining = false
		c.drainTimer.Stop()
		log.Printf("ytfilter: back on (%s)", strings.Join(rules, ", "))
	}

	if !slices.Equal(rules, c.status.Rules) && c.status.Active {
		log.Printf("ytfilter: rules now %s", strings.Join(rules, ", "))
	}
	c.srv.SetState(true, rules)
	c.status = model.FilterStatus{Active: true, Rules: rules}

	// Restore whatever was removed by hand (or never written).
	if time.Since(c.lastTrust) > trustCheckEvery {
		c.lastTrust = time.Now()
		if !localca.IsTrusted(c.ca.CA) {
			log.Println("ytfilter: browser trust missing, reinstalling")
			if err := localca.Trust(c.ca.CA); err != nil {
				log.Printf("ytfilter: trust: %v", err)
			}
		}
	}
	if !blocker.IsFilterHostsApplied(IP, Hosts) {
		if err := blocker.ApplyFilterHosts(IP, Hosts); err != nil {
			log.Printf("ytfilter: /etc/hosts: %v", err)
		}
	}
}

// enableLocked starts the server, then trust, then routing (in that order,
// so a browser is never sent to a filter it can't reach or doesn't trust).
func (c *Controller) enableLocked(rules []string) error {
	ca, err := NewCA()
	if err != nil {
		return err
	}
	srv := NewServer(ca)
	srv.SetState(true, rules)
	ln, err := srv.Listen(c.addr)
	if err != nil {
		return fmt.Errorf("can't listen on %s: %w", c.addr, err)
	}
	go func() {
		if err := srv.Serve(ln); err != nil {
			log.Printf("ytfilter: server: %v", err)
		}
	}()

	if err := localca.Trust(ca.CA); err != nil {
		// Partial trust (e.g. one browser's policy) still filters the others.
		log.Printf("ytfilter: trust: %v", err)
	}
	if err := blocker.ApplyFilterHosts(IP, Hosts); err != nil {
		srv.Close()
		localca.Untrust(CALabel)
		return err
	}
	c.srv, c.ca, c.draining = srv, ca, false
	c.lastTrust = time.Now()
	return nil
}

// drainLocked routes YouTube back to the real servers and, after drain,
// stops the server and removes the trust layers.
func (c *Controller) drainLocked(drain time.Duration) {
	if c.srv == nil || c.draining {
		return
	}
	if err := blocker.RemoveFilterHosts(); err != nil {
		log.Printf("ytfilter: /etc/hosts: %v", err)
	}
	c.srv.SetState(false, nil)
	c.draining = true
	log.Printf("ytfilter: off (pass-through for %s, then stopping)", drain)
	srv := c.srv
	c.drainTimer = time.AfterFunc(drain, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.draining && c.srv == srv {
			c.stopLocked()
		}
	})
}

func (c *Controller) stopLocked() {
	if c.drainTimer != nil {
		c.drainTimer.Stop()
	}
	if c.srv != nil {
		c.srv.Close()
	}
	if err := localca.Untrust(CALabel); err != nil {
		log.Printf("ytfilter: removing trust: %v", err)
	}
	c.srv, c.ca, c.draining = nil, nil, false
	log.Println("ytfilter: stopped")
}

// Shutdown switches the filter off before the daemon exits: open tabs are
// told the filter is off, connections get a moment to finish, then the
// server stops and the trust layers are removed.
func (c *Controller) Shutdown() {
	c.mu.Lock()
	if c.srv == nil {
		c.mu.Unlock()
		return
	}
	if !c.draining {
		if err := blocker.RemoveFilterHosts(); err != nil {
			log.Printf("ytfilter: /etc/hosts: %v", err)
		}
		c.srv.SetState(false, nil)
	}
	if c.drainTimer != nil {
		c.drainTimer.Stop()
	}
	c.draining = true
	srv := c.srv
	c.mu.Unlock()

	// At least two polls of the page script, then until 3 s without other
	// requests, at most 20 s (well within systemd's stop timeout).
	start := time.Now()
	for {
		el := time.Since(start)
		if el >= 20*time.Second || (el >= 2*time.Second && srv.IdleFor() >= 3*time.Second) {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.srv == srv {
		c.stopLocked()
	}
}

// Cleanup removes every trace of the filter: its /etc/hosts section, the
// browser policy files and the trust anchors. Safe to run at any time the
// filter isn't serving (daemon start, systemd's ExecStopPost, uninstall).
func Cleanup() error {
	return errors.Join(blocker.RemoveFilterHosts(), localca.Untrust(CALabel))
}
