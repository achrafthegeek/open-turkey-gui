// Package daemon implements Open Turkey's background service.
//
// The daemon runs as a systemd service (root) and has four responsibilities:
//
//  1. Enforcement: every 5 seconds it processes timers and schedules and makes
//     sure every blocking layer is in place — if someone edits /etc/hosts or
//     flushes iptables, it reapplies them. It also kills blocked apps'
//     processes on every cycle.
//  2. API: serves the GUI over HTTP/JSON on a Unix socket (see internal/api).
//  3. YouTube filter: hosts the filter (internal/ytfilter) while an active
//     block has YouTube rules.
//  4. Redirect: hosts the server (internal/redirect) that sends visits to
//     blocked sites to the user's links.
//
// SIGTERM/SIGINT trigger a graceful shutdown. Site and app blocks stay in
// place across a restart; the YouTube filter is switched off (it can't run
// without the daemon) and comes back as soon as the daemon starts again. So
// does the redirect: meanwhile, sites are blocked plainly.
package daemon

import (
	"context"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/achrafthegeek/open-turkey-gui/internal/api"
	"github.com/achrafthegeek/open-turkey-gui/internal/core"
	"github.com/achrafthegeek/open-turkey-gui/internal/db"
	"github.com/achrafthegeek/open-turkey-gui/internal/redirect"
	"github.com/achrafthegeek/open-turkey-gui/internal/ytfilter"
	"github.com/achrafthegeek/open-turkey-gui/pkg/client"
)

// Interval is the time between enforcement cycles.
const Interval = 5 * time.Second

// Options configures the daemon. Zero values correspond to normal operation
// (via systemd, as root).
type Options struct {
	// DBPath overrides the database path (default: db.DefaultDBPath).
	DBPath string
	// DryRun leaves the system untouched (hosts, iptables, browsers,
	// processes) and only logs what would be applied. Useful for GUI development.
	DryRun bool
}

// Run starts the daemon and blocks until it receives SIGTERM/SIGINT.
func Run(opts Options) error {
	dbPath := opts.DBPath
	if dbPath == "" {
		dbPath = db.DefaultDBPath
	}
	if err := os.MkdirAll(filepath.Dir(dbPath), 0755); err != nil {
		return err
	}
	database, err := db.OpenDB(dbPath)
	if err != nil {
		return err
	}
	defer database.Close()

	var enf core.Enforcer
	var filter *ytfilter.Controller
	var redirector *redirect.Controller
	if opts.DryRun {
		log.Println("daemon: --dry-run mode: no blocking layer will be changed")
		enf = &core.LogEnforcer{}
	} else {
		// Leftovers of a previous run that didn't stop cleanly (crash, kill -9).
		if err := ytfilter.Cleanup(); err != nil {
			log.Printf("daemon: YouTube filter cleanup: %v", err)
		}
		filter = ytfilter.NewController(ytfilter.DefaultAddr)
		if err := redirect.Cleanup(); err != nil {
			log.Printf("daemon: redirect cleanup: %v", err)
		}
		redirector = redirect.NewController()
		enf = core.SystemEnforcer{Filter: filter, Redirect: redirector}
	}
	svc := core.New(database, enf)

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGTERM, syscall.SIGINT)

	// The API is an extra: if the socket cannot be created, enforcement keeps
	// running anyway (only the GUI becomes unavailable).
	srv := api.New(svc)
	socket := client.SocketPath()
	if ln, err := api.Listen(socket); err != nil {
		log.Printf("daemon: API unavailable: %v", err)
	} else {
		log.Printf("daemon: API listening on %s", socket)
		go func() {
			if err := srv.Serve(ln); err != nil {
				log.Printf("daemon: API error: %v", err)
			}
		}()
		defer os.Remove(socket)
	}

	ticker := time.NewTicker(Interval)
	defer ticker.Stop()

	log.Println("daemon: starting Open Turkey enforcement loop")
	enforce(svc)

	for {
		select {
		case <-ticker.C:
			enforce(svc)
		case sig := <-sigChan:
			log.Printf("daemon: received signal (%v), shutting down gracefully...", sig)
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			srv.Shutdown(ctx)
			cancel()
			// Before the filter: reapplying would switch it back on.
			if redirector != nil && redirector.Shutdown() {
				if err := svc.Reapply(); err != nil {
					log.Printf("daemon: restoring plain blocks: %v", err)
				}
			}
			if filter != nil {
				filter.Shutdown()
			}
			return nil
		}
	}
}

// enforce runs one cycle. Errors are logged and never stop the daemon —
// resilience comes first.
func enforce(svc *core.Service) {
	events, err := svc.Enforce()
	for _, e := range events {
		log.Printf("daemon: %s", e)
	}
	if err != nil {
		log.Printf("daemon: enforcement cycle error: %v", err)
	}
}
