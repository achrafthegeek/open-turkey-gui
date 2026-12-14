package core

import (
	"fmt"
	"strings"
	"time"

	"github.com/achrafthegeek/open-turkey-gui/internal/db"
	"github.com/achrafthegeek/open-turkey-gui/internal/lock"
	"github.com/achrafthegeek/open-turkey-gui/pkg/model"
)

// ============================================================================
// Schedules — CRUD
// ============================================================================

// ListSchedules returns every schedule.
func (s *Service) ListSchedules() ([]model.Schedule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	rows, err := s.db.ListSchedules()
	if err != nil {
		return nil, err
	}
	out := make([]model.Schedule, 0, len(rows))
	for _, r := range rows {
		out = append(out, model.Schedule{
			ID: r.ID, Block: r.BlockName, Days: r.Days,
			StartMin: r.StartMin, EndMin: r.EndMin,
			Locked: r.Locked, LockChars: r.LockChars,
		})
	}
	return out, nil
}

// CreateSchedule validates and stores a schedule. It returns the new ID.
//
// If the window is already in progress when the schedule is created, the next
// daemon cycle activates the block right away.
func (s *Service) CreateSchedule(sc model.Schedule) (int64, error) {
	if sc.Days&model.AllDays == 0 || sc.Days&^model.AllDays != 0 {
		return 0, newErr(model.ErrInvalid, "select at least one day of the week")
	}
	if sc.StartMin < 0 || sc.StartMin >= 24*60 || sc.EndMin < 0 || sc.EndMin >= 24*60 {
		return 0, newErr(model.ErrInvalid, "invalid time (use 00:00 to 23:59)")
	}
	if sc.StartMin == sc.EndMin {
		return 0, newErr(model.ErrInvalid, "start and end times cannot be the same")
	}
	if sc.Locked {
		if sc.LockChars == 0 {
			sc.LockChars = lock.DefaultLockChars
		}
		if sc.LockChars < 1 || sc.LockChars > MaxLockChars {
			return 0, newErr(model.ErrInvalid,
				"challenge length must be between 1 and %d characters", MaxLockChars)
		}
	} else {
		sc.LockChars = 0
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	return s.db.CreateSchedule(db.Schedule{
		BlockName: sc.Block, Days: sc.Days, StartMin: sc.StartMin, EndMin: sc.EndMin,
		Locked: sc.Locked, LockChars: sc.LockChars,
	})
}

// DeleteSchedule removes an unlocked schedule. It does not deactivate the
// block if the window is in progress — the block stays on until its
// already-set expiry. A locked schedule is refused: removing it takes the
// typing challenge (NewScheduleChallenge + UnlockSchedule).
func (s *Service) DeleteSchedule(id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	sc, err := s.db.GetSchedule(id)
	if err != nil {
		return err
	}
	if sc.Locked {
		return newErr(model.ErrLocked,
			"schedule %d is locked: removing it takes the typing challenge ('open-turkey block schedule remove %d' asks for it)", id, id)
	}
	return s.db.DeleteSchedule(id)
}

// NewScheduleChallenge generates the typing challenge required to remove a
// locked schedule. Its length is the schedule's lock length.
func (s *Service) NewScheduleChallenge(id int64) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	sc, err := s.lockedSchedule(id)
	if err != nil {
		return "", err
	}
	return lock.GenerateChallenge(sc.LockChars)
}

// UnlockSchedule checks the typed text against the challenge and, if it
// matches, removes the locked schedule. A result with OK=false is not an
// error: the schedule stays.
func (s *Service) UnlockSchedule(id int64, challenge, input string) (model.UnlockResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	sc, err := s.lockedSchedule(id)
	if err != nil {
		return model.UnlockResult{}, err
	}
	if len(challenge) != sc.LockChars {
		return model.UnlockResult{}, newErr(model.ErrChallengeFailed, "invalid challenge for schedule %d", id)
	}
	res := lock.Verify(challenge, input)
	if !res.OK {
		return res, nil
	}
	return res, s.db.DeleteSchedule(id)
}

func (s *Service) lockedSchedule(id int64) (db.Schedule, error) {
	sc, err := s.db.GetSchedule(id)
	if err != nil {
		return db.Schedule{}, err
	}
	if !sc.Locked {
		return db.Schedule{}, newErr(model.ErrNotLocked, "schedule %d is not locked: remove it normally", id)
	}
	return sc, nil
}

// ============================================================================
// Schedules — window computation
// ============================================================================

// dayBit converts a time.Weekday (Sunday = 0) to its model.Schedule.Days bit
// (Monday = bit 0, ..., Sunday = bit 6).
func dayBit(w time.Weekday) int {
	return 1 << ((int(w) + 6) % 7)
}

// CurrentWindow reports whether "now" falls inside one of the schedule's
// windows and, if so, returns that window's start and end.
//
// A window belongs to the day it STARTS on: a "Friday 22:00→06:00" schedule
// covers Friday 22:00 through Saturday 06:00, even if Saturday is not selected.
func CurrentWindow(days, startMin, endMin int, now time.Time) (start, end time.Time, ok bool) {
	loc := now.Location()
	crosses := endMin <= startMin

	// Check the window starting today and, if it crosses midnight, also the
	// one that started yesterday.
	for _, offset := range []int{0, -1} {
		if offset == -1 && !crosses {
			break
		}
		y, m, d := now.AddDate(0, 0, offset).Date()
		dayStart := time.Date(y, m, d, 0, 0, 0, 0, loc)
		if days&dayBit(dayStart.Weekday()) == 0 {
			continue
		}
		start = clockOn(dayStart, startMin)
		if crosses {
			end = clockOn(dayStart.AddDate(0, 0, 1), endMin)
		} else {
			end = clockOn(dayStart, endMin)
		}
		if !now.Before(start) && now.Before(end) {
			return start, end, true
		}
	}
	return time.Time{}, time.Time{}, false
}

// clockOn returns the instant "minutes" minutes after midnight on the given day.
// It uses time.Date with hour/minute (not Add) so DST transitions are honored.
func clockOn(day time.Time, minutes int) time.Time {
	y, m, d := day.Date()
	return time.Date(y, m, d, minutes/60, minutes%60, 0, 0, day.Location())
}

// windowKey uniquely identifies one occurrence of a window.
func windowKey(start time.Time) string {
	return start.Format("2006-01-02T15:04")
}

// ============================================================================
// Schedules and timers — daemon cycle
// ============================================================================

// tick processes expired timers and schedule windows. Call with s.mu held.
//
//  1. Deactivates blocks whose expiry (expires_at) has passed.
//  2. For each schedule whose window contains "now" and has not fired yet
//     in that window: activates the block until the window ends.
//     If the block is already active with an earlier expiry, extends it.
//     Each window fires only once (last_fired): if the user unlocks the
//     block mid-window, it is not re-enabled on the next cycle.
//  3. If anything changed, reapplies the layers.
func (s *Service) tick(now time.Time) ([]string, error) {
	var events []string
	changed := false

	expired, err := s.db.DeactivateExpired(now)
	if err != nil {
		return nil, err
	}
	for _, name := range expired {
		events = append(events, fmt.Sprintf("block '%s' deactivated: timer expired", model.DisplayName(name)))
		changed = true
	}

	schedules, err := s.db.ListSchedules()
	if err != nil {
		return events, err
	}
	for _, sc := range schedules {
		start, end, ok := CurrentWindow(sc.Days, sc.StartMin, sc.EndMin, now)
		if !ok {
			continue
		}
		key := windowKey(start)
		if sc.LastFired == key {
			continue
		}

		detail, err := s.db.GetBlock(sc.BlockName)
		if err != nil {
			return events, err
		}
		switch {
		case detail.Active:
			ext, err := s.db.ExtendExpiry(sc.BlockName, end)
			if err != nil {
				return events, err
			}
			if ext {
				events = append(events, fmt.Sprintf("block '%s': expiry extended to %s by schedule",
					model.DisplayName(sc.BlockName), end.Format("15:04")))
				changed = true
			}
		case isEmpty(detail):
			events = append(events, fmt.Sprintf("schedule for block '%s' skipped: block is empty", model.DisplayName(sc.BlockName)))
		default:
			endCopy := end
			if err := s.db.ActivateBlock(sc.BlockName, sc.Locked, sc.LockChars, &endCopy); err != nil {
				return events, err
			}
			events = append(events, fmt.Sprintf("block '%s' activated by schedule until %s",
				model.DisplayName(sc.BlockName), end.Format("15:04")))
			changed = true
		}

		if err := s.db.SetScheduleLastFired(sc.ID, key); err != nil {
			return events, err
		}
	}

	if changed {
		return events, s.reapply()
	}
	return events, nil
}

// ============================================================================
// Formatting (used by the CLI)
// ============================================================================

var dayNames = []string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"}

// ParseDays converts "mon-fri", "mon,wed,fri", "weekdays", "weekend" or "all"
// into a model.Schedule.Days mask.
func ParseDays(spec string) (int, error) {
	spec = strings.ToLower(strings.TrimSpace(spec))
	switch spec {
	case "all", "daily", "everyday":
		return model.AllDays, nil
	case "weekdays":
		return model.Weekdays, nil
	case "weekend":
		return model.Weekend, nil
	}
	idx := func(name string) (int, error) {
		for i, n := range dayNames {
			if name == n {
				return i, nil
			}
		}
		return 0, fmt.Errorf("invalid day '%s' (use mon, tue, wed, thu, fri, sat, sun)", name)
	}
	mask := 0
	for _, part := range strings.Split(spec, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if a, b, isRange := strings.Cut(part, "-"); isRange {
			from, err := idx(a)
			if err != nil {
				return 0, err
			}
			to, err := idx(b)
			if err != nil {
				return 0, err
			}
			for i := from; ; i = (i + 1) % 7 {
				mask |= 1 << i
				if i == to {
					break
				}
			}
			continue
		}
		i, err := idx(part)
		if err != nil {
			return 0, err
		}
		mask |= 1 << i
	}
	if mask == 0 {
		return 0, fmt.Errorf("no day given")
	}
	return mask, nil
}

// FormatDays converts a day mask into short text ("mon,wed,fri").
func FormatDays(mask int) string {
	switch mask & model.AllDays {
	case model.AllDays:
		return "all"
	case model.Weekdays:
		return "mon-fri"
	case model.Weekend:
		return "sat,sun"
	}
	var parts []string
	for i, n := range dayNames {
		if mask&(1<<i) != 0 {
			parts = append(parts, n)
		}
	}
	return strings.Join(parts, ",")
}

// ParseClock converts "HH:MM" into minutes since midnight.
func ParseClock(s string) (int, error) {
	t, err := time.Parse("15:04", strings.TrimSpace(s))
	if err != nil {
		return 0, fmt.Errorf("invalid time '%s' (use HH:MM)", s)
	}
	return t.Hour()*60 + t.Minute(), nil
}

// FormatClock converts minutes since midnight into "HH:MM".
func FormatClock(min int) string {
	return fmt.Sprintf("%02d:%02d", min/60, min%60)
}
