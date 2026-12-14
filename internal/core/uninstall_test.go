package core

import (
	"strings"
	"testing"
	"time"

	"github.com/achrafthegeek/open-turkey-gui/pkg/model"
)

func TestPrepareUninstall(t *testing.T) {
	svc, enf, c := newTestService(t)
	must(t, svc.CreateBlock("social"))
	must(t, svc.AddSites("social", []string{"a.com"}))

	// Nothing in place: allowed, and leftover layers are removed.
	must(t, svc.PrepareUninstall())
	if enf.clears != 1 {
		t.Fatalf("clears = %d, want 1", enf.clears)
	}

	// Active (unlocked) block: refused.
	must(t, svc.Start("social", model.StartRequest{}))
	err := svc.PrepareUninstall()
	wantCode(t, err, model.ErrBlockActive)
	if !strings.Contains(err.Error(), "open-turkey stop 'social'") {
		t.Fatalf("message should say how to stop the block: %v", err)
	}
	if !enf.applied {
		t.Fatal("a refused uninstall must not remove the layers")
	}

	// Locked block: refused, pointing to unlock.
	must(t, svc.Stop("social"))
	must(t, svc.Start("social", model.StartRequest{Lock: true, LockChars: 5, DurationSec: 60}))
	err = svc.PrepareUninstall()
	wantCode(t, err, model.ErrBlockActive)
	if !strings.Contains(err.Error(), "open-turkey unlock 'social'") {
		t.Fatalf("message should point to unlock: %v", err)
	}

	// A timer that already ran out counts as stopped.
	c.t = c.t.Add(61 * time.Second)
	must(t, svc.PrepareUninstall())

	// A schedule (even outside its window) also blocks the uninstall.
	id, err := svc.CreateSchedule(model.Schedule{Block: "social", Days: model.Saturday, StartMin: 60, EndMin: 120})
	must(t, err)
	err = svc.PrepareUninstall()
	wantCode(t, err, model.ErrBlockActive)
	if !strings.Contains(err.Error(), "block schedule remove") {
		t.Fatalf("message should say how to remove the schedule: %v", err)
	}
	must(t, svc.DeleteSchedule(id))
	must(t, svc.PrepareUninstall())
}
