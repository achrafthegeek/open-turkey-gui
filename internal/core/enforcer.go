package core

import (
	"errors"
	"fmt"
	"log"
	"strings"

	"github.com/achrafthegeek/open-turkey-gui/internal/blocker"
	"github.com/achrafthegeek/open-turkey-gui/pkg/model"
)

// Spec is everything the active blocks ask to block, merged.
type Spec struct {
	Domains []string
	Apps    []string
	// YouTube holds the YouTube rules (model.YouTubeRules) to apply.
	YouTube []string
	// RedirectTo are the URLs blocked sites lead to (none = they just don't
	// load), in order or picked at random.
	RedirectTo     []string
	RedirectRandom bool
}

// YouTubeFullyBlocked reports whether the domains block YouTube outright.
// The YouTube filter then stays off: a full block wins over hiding parts.
func (s Spec) YouTubeFullyBlocked() bool {
	for _, d := range s.Domains {
		d = strings.TrimPrefix(blocker.NormalizeDomain(d), "www.")
		if d == "youtube.com" {
			return true
		}
	}
	return false
}

// Enforcer abstracts the system's blocking layers. It exists so the core can
// be tested without touching /etc/hosts, iptables, etc.
type Enforcer interface {
	// Apply rebuilds every layer from the spec and kills the blocked processes.
	Apply(spec Spec) error
	// Ensure checks each layer and reapplies only what is missing (used by
	// the daemon on every cycle). It also kills blocked processes.
	Ensure(spec Spec) error
	// Clear removes every layer (no active block).
	Clear() error
}

// YouTubeFilter is the YouTube filter as seen by the enforcer (implemented
// by ytfilter.Controller). It only exists inside the daemon, which is the
// process that can host the filter.
type YouTubeFilter interface {
	// Sync makes the filter match the rules: on with these rules, or off when
	// rules is empty or YouTube is fully blocked. Errors are recorded in the
	// status (and logged) rather than returned to the caller.
	Sync(rules []string, fullyBlocked bool)
	// Status describes the filter's current state.
	Status() model.FilterStatus
}

// filterReporter is implemented by enforcers that can describe the YouTube
// filter (used by Service.Status).
type filterReporter interface {
	FilterStatus() *model.FilterStatus
}

// Redirector is the redirect server as seen by the enforcer (implemented by
// redirect.Controller). Like the YouTube filter, it only exists in the daemon.
type Redirector interface {
	// Sync makes the server send visits to domains to targets, or stops it
	// when either is empty. It returns the names the server now answers for;
	// none if it is off or failed, and then sites are blocked plainly.
	Sync(domains, targets []string, random bool) []string
	// State describes the server's current state.
	State() model.RedirectState
}

// redirectReporter is implemented by enforcers that can redirect. The state
// is nil if this process doesn't run the redirect server.
type redirectReporter interface {
	RedirectState() *model.RedirectState
}

// SystemEnforcer is the real implementation, backed by the blocker package.
//
// Filter and Redirect are set only in the daemon. Elsewhere (the CLI), YouTube
// rules are saved but applied by the daemon on its next cycle, and sites are
// blocked plainly until the daemon adds the redirect, also on its next cycle.
type SystemEnforcer struct {
	Filter   YouTubeFilter
	Redirect Redirector
}

// RedirectState implements redirectReporter.
func (e SystemEnforcer) RedirectState() *model.RedirectState {
	if e.Redirect == nil {
		return nil
	}
	st := e.Redirect.State()
	return &st
}

// syncRedirect returns the names to point at the redirect server.
func (e SystemEnforcer) syncRedirect(spec Spec) []string {
	if e.Redirect == nil {
		return nil
	}
	return e.Redirect.Sync(spec.Domains, spec.RedirectTo, spec.RedirectRandom)
}

// FilterStatus implements filterReporter.
func (e SystemEnforcer) FilterStatus() *model.FilterStatus {
	if e.Filter == nil {
		return nil
	}
	st := e.Filter.Status()
	return &st
}

func (e SystemEnforcer) syncFilter(spec Spec) {
	if e.Filter != nil {
		e.Filter.Sync(spec.YouTube, spec.YouTubeFullyBlocked())
	}
}

// Apply implements Enforcer.
func (e SystemEnforcer) Apply(spec Spec) error {
	domains, apps := spec.Domains, spec.Apps
	// The redirect server comes first: names are only sent to it once it answers.
	redirected := e.syncRedirect(spec)
	// Layer 1: /etc/hosts — points domains at 0.0.0.0 (or the redirect server).
	if err := blocker.ApplyHosts(domains, redirected); err != nil {
		return fmt.Errorf("failed to apply /etc/hosts blocking: %w", err)
	}
	// Layer 2: iptables — blocks connections to the sites' IPs.
	if err := blocker.ApplyFirewall(domains); err != nil {
		return fmt.Errorf("failed to apply firewall blocking: %w", err)
	}
	// Layer 3: browser policies (Firefox/Chrome/Chromium/Brave).
	if err := blocker.ApplyBrowserPolicies(domains, redirected); err != nil {
		return fmt.Errorf("failed to apply browser policies: %w", err)
	}
	// Layer 4: kill blocked processes.
	if len(apps) > 0 {
		blocker.KillBlocked(apps)
	}
	// Layer 5: the YouTube filter.
	e.syncFilter(spec)
	return nil
}

// Ensure implements Enforcer. If one layer fails, the others are still
// checked — an iptables error must not prevent blocking via hosts.
func (e SystemEnforcer) Ensure(spec Spec) error {
	domains, apps := spec.Domains, spec.Apps
	var errs []error
	redirected := e.syncRedirect(spec)

	if !blocker.IsHostsApplied(domains, redirected) {
		log.Println("daemon: /etc/hosts out of date, reapplying blocks")
		if err := blocker.ApplyHosts(domains, redirected); err != nil {
			errs = append(errs, fmt.Errorf("/etc/hosts: %w", err))
		}
	}
	if !blocker.IsFirewallApplied() {
		log.Println("daemon: firewall rules missing, reapplying")
		if err := blocker.ApplyFirewall(domains); err != nil {
			errs = append(errs, fmt.Errorf("firewall: %w", err))
		}
	}
	if !blocker.IsBrowserPoliciesApplied(domains, redirected) {
		log.Println("daemon: browser policies out of date, reapplying")
		if err := blocker.ApplyBrowserPolicies(domains, redirected); err != nil {
			errs = append(errs, fmt.Errorf("browser policies: %w", err))
		}
	}
	if len(apps) > 0 {
		killed, err := blocker.KillBlocked(apps)
		if err != nil {
			errs = append(errs, fmt.Errorf("processes: %w", err))
		}
		if killed > 0 {
			log.Printf("daemon: killed %d blocked processes", killed)
		}
	}
	e.syncFilter(spec)
	return errors.Join(errs...)
}

// Clear implements Enforcer.
func (e SystemEnforcer) Clear() error {
	e.syncFilter(Spec{})
	e.syncRedirect(Spec{})
	if err := blocker.RemoveHosts(); err != nil {
		return fmt.Errorf("failed to remove /etc/hosts blocking: %w", err)
	}
	if err := blocker.RemoveFirewall(); err != nil {
		return fmt.Errorf("failed to remove firewall blocking: %w", err)
	}
	if err := blocker.RemoveBrowserPolicies(); err != nil {
		return fmt.Errorf("failed to remove browser policies: %w", err)
	}
	return nil
}

// LogEnforcer does not touch the system: it only logs what would be applied.
// Used by "open-turkey daemon --dry-run" to develop the GUI without root.
type LogEnforcer struct {
	last string
	spec Spec
}

// FilterStatus implements filterReporter: the filter is reported as on
// whenever it would be, so the GUI can be developed against --dry-run.
func (l *LogEnforcer) FilterStatus() *model.FilterStatus {
	st := model.FilterStatus{Rules: []string{}}
	if l.spec.YouTubeFullyBlocked() {
		st.FullyBlocked = len(l.spec.YouTube) > 0
	} else if len(l.spec.YouTube) > 0 {
		st.Active, st.Rules = true, l.spec.YouTube
	}
	return &st
}

// RedirectState implements redirectReporter (on whenever it would be).
func (l *LogEnforcer) RedirectState() *model.RedirectState {
	return &model.RedirectState{Active: len(l.spec.Domains) > 0 && len(l.spec.RedirectTo) > 0}
}

// Apply implements Enforcer.
func (l *LogEnforcer) Apply(spec Spec) error {
	log.Printf("dry-run: apply %d domains %v, %d apps %v, YouTube rules %v, redirect to %v (random: %v)",
		len(spec.Domains), spec.Domains, len(spec.Apps), spec.Apps, spec.YouTube, spec.RedirectTo, spec.RedirectRandom)
	l.last = fmt.Sprint(spec)
	l.spec = spec
	return nil
}

// Ensure implements Enforcer (logs only when the set changes).
func (l *LogEnforcer) Ensure(spec Spec) error {
	if s := fmt.Sprint(spec); s != l.last {
		return l.Apply(spec)
	}
	return nil
}

// Clear implements Enforcer.
func (l *LogEnforcer) Clear() error {
	if l.last != "" {
		log.Printf("dry-run: remove all layers")
		l.last = ""
	}
	l.spec = Spec{}
	return nil
}
