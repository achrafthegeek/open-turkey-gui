package core

import (
	"fmt"
	"strings"

	"github.com/achrafthegeek/open-turkey-gui/pkg/model"
)

// PrepareUninstall is run by "make uninstall" before anything is removed.
//
// Uninstalling must not become a way around a block: it would stop the
// daemon and delete the binary, leaving no tool to enforce (or remove) the
// blocking. So it is refused while any block is active (locked or not) or any
// schedule exists — the user has to stop/unlock the blocks and remove the
// schedules first, through the normal friction.
//
// When nothing is in place, it removes any leftover blocking layers so the
// system is left clean.
func (s *Service) PrepareUninstall() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Timers that already ran out count as stopped, even if the daemon
	// hasn't processed them yet.
	if _, err := s.db.DeactivateExpired(s.now()); err != nil {
		return err
	}

	active, err := s.db.GetActiveBlocks()
	if err != nil {
		return err
	}
	schedules, err := s.db.ListSchedules()
	if err != nil {
		return err
	}

	var problems []string
	for _, b := range active {
		how := fmt.Sprintf("open-turkey stop '%s'", b.BlockName)
		state := "active"
		if b.Locked {
			how = fmt.Sprintf("open-turkey unlock '%s'", b.BlockName)
			state = "active and locked"
		}
		if b.BlockName == model.YouTubeBlock {
			how = "open-turkey youtube stop"
			if b.Locked {
				how = "open-turkey youtube unlock"
			}
		}
		problems = append(problems, fmt.Sprintf("  - block '%s' is %s (run: %s)", model.DisplayName(b.BlockName), state, how))
	}
	for _, sc := range schedules {
		problems = append(problems, fmt.Sprintf("  - schedule %d for block '%s' (%s %s-%s) exists (run: open-turkey block schedule remove %d)",
			sc.ID, model.DisplayName(sc.BlockName), FormatDays(sc.Days), FormatClock(sc.StartMin), FormatClock(sc.EndMin), sc.ID))
	}
	if len(problems) > 0 {
		return newErr(model.ErrBlockActive,
			"refusing to uninstall while blocking is in place:\n%s\nStop every block and remove every schedule, then run the uninstall again.",
			strings.Join(problems, "\n"))
	}

	return s.enf.Clear()
}
