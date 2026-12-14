package core

import (
	"errors"
	"fmt"
	"log"

	"github.com/achrafthegeek/open-turkey-gui/internal/blocker"
)

// Enforcer abstracts the system's blocking layers. It exists so the core can
// be tested without touching /etc/hosts, iptables, etc.
type Enforcer interface {
	// Apply rebuilds every layer with the given domains/apps and kills the
	// blocked processes.
	Apply(domains, apps []string) error
	// Ensure checks each layer and reapplies only what is missing (used by
	// the daemon on every cycle). It also kills blocked processes.
	Ensure(domains, apps []string) error
	// Clear removes every layer (no active block).
	Clear() error
}

// SystemEnforcer is the real implementation, backed by the blocker package.
type SystemEnforcer struct{}

// Apply implements Enforcer.
func (SystemEnforcer) Apply(domains, apps []string) error {
	// Layer 1: /etc/hosts — redirects domains to 0.0.0.0.
	if err := blocker.ApplyHosts(domains); err != nil {
		return fmt.Errorf("failed to apply /etc/hosts blocking: %w", err)
	}
	// Layer 2: iptables — blocks connections to the sites' IPs.
	if err := blocker.ApplyFirewall(domains); err != nil {
		return fmt.Errorf("failed to apply firewall blocking: %w", err)
	}
	// Layer 3: browser policies (Firefox/Chrome/Chromium/Brave).
	if err := blocker.ApplyBrowserPolicies(domains); err != nil {
		return fmt.Errorf("failed to apply browser policies: %w", err)
	}
	// Layer 4: kill blocked processes.
	if len(apps) > 0 {
		blocker.KillBlocked(apps)
	}
	return nil
}

// Ensure implements Enforcer. If one layer fails, the others are still
// checked — an iptables error must not prevent blocking via hosts.
func (SystemEnforcer) Ensure(domains, apps []string) error {
	var errs []error

	if !blocker.IsHostsApplied(domains) {
		log.Println("daemon: /etc/hosts out of date, reapplying blocks")
		if err := blocker.ApplyHosts(domains); err != nil {
			errs = append(errs, fmt.Errorf("/etc/hosts: %w", err))
		}
	}
	if !blocker.IsFirewallApplied() {
		log.Println("daemon: firewall rules missing, reapplying")
		if err := blocker.ApplyFirewall(domains); err != nil {
			errs = append(errs, fmt.Errorf("firewall: %w", err))
		}
	}
	if !blocker.IsBrowserPoliciesApplied(domains) {
		log.Println("daemon: browser policies out of date, reapplying")
		if err := blocker.ApplyBrowserPolicies(domains); err != nil {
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
	return errors.Join(errs...)
}

// Clear implements Enforcer.
func (SystemEnforcer) Clear() error {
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
type LogEnforcer struct{ last string }

// Apply implements Enforcer.
func (l *LogEnforcer) Apply(domains, apps []string) error {
	log.Printf("dry-run: apply %d domains %v and %d apps %v", len(domains), domains, len(apps), apps)
	l.last = fmt.Sprint(domains, apps)
	return nil
}

// Ensure implements Enforcer (logs only when the set changes).
func (l *LogEnforcer) Ensure(domains, apps []string) error {
	if s := fmt.Sprint(domains, apps); s != l.last {
		return l.Apply(domains, apps)
	}
	return nil
}

// Clear implements Enforcer.
func (l *LogEnforcer) Clear() error {
	if l.last != "" {
		log.Printf("dry-run: remove all layers")
		l.last = ""
	}
	return nil
}
