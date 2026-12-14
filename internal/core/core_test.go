package core

import (
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/achrafthegeek/open-turkey-gui/internal/db"
	"github.com/achrafthegeek/open-turkey-gui/pkg/model"
)

// fakeEnforcer records the last applied state instead of touching the system.
type fakeEnforcer struct {
	domains, apps, youtube []string
	applied                bool
	applies                int
	clears                 int
	ensures                int
}

func (f *fakeEnforcer) Apply(s Spec) error {
	f.domains, f.apps, f.youtube, f.applied = s.Domains, s.Apps, s.YouTube, true
	f.applies++
	return nil
}
func (f *fakeEnforcer) Ensure(s Spec) error {
	f.domains, f.apps, f.youtube, f.applied = s.Domains, s.Apps, s.YouTube, true
	f.ensures++
	return nil
}
func (f *fakeEnforcer) Clear() error {
	f.domains, f.apps, f.youtube, f.applied = nil, nil, nil, false
	f.clears++
	return nil
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func newTestService(t *testing.T) (*Service, *fakeEnforcer, *clock) {
	t.Helper()
	database, err := db.OpenDB(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	enf := &fakeEnforcer{}
	svc := New(database, enf)
	c := &clock{t: time.Date(2026, 12, 14, 10, 0, 0, 0, time.Local)} // Monday
	svc.now = c.now
	return svc, enf, c
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func wantCode(t *testing.T, err error, code model.ErrorCode) {
	t.Helper()
	if got := CodeOf(err); got != code {
		t.Fatalf("err = %v (code %q), want code %q", err, got, code)
	}
}

func TestStartStop(t *testing.T) {
	svc, enf, _ := newTestService(t)
	must(t, svc.CreateBlock("social"))
	wantCode(t, svc.CreateBlock("social"), model.ErrAlreadyExists)

	wantCode(t, svc.Start("social", model.StartRequest{}), model.ErrEmptyBlock)
	wantCode(t, svc.Start("nope", model.StartRequest{}), model.ErrNotFound)

	must(t, svc.AddSites("social", []string{"https://www.YouTube.com/watch?v=1", "reddit.com"}))
	must(t, svc.AddApps("social", []string{"discord"}))
	b, err := svc.GetBlock("social")
	must(t, err)
	if !reflect.DeepEqual(b.Sites, []string{"reddit.com", "www.youtube.com"}) {
		t.Fatalf("sites = %v", b.Sites)
	}
	if enf.applies != 0 {
		t.Fatal("inactive block should not apply layers")
	}

	must(t, svc.Start("social", model.StartRequest{}))
	if !enf.applied || len(enf.domains) != 2 || len(enf.apps) != 1 {
		t.Fatalf("enforcer = %+v", enf)
	}
	wantCode(t, svc.Start("social", model.StartRequest{}), model.ErrAlreadyActive)
	wantCode(t, svc.RemoveBlock("social"), model.ErrBlockActive)

	// Adding a site to an active block reapplies immediately.
	must(t, svc.AddSites("social", []string{"x.com"}))
	if len(enf.domains) != 3 {
		t.Fatalf("domains after add = %v", enf.domains)
	}

	must(t, svc.Stop("social"))
	if enf.applied {
		t.Fatal("layers should have been removed")
	}
	wantCode(t, svc.Stop("social"), model.ErrNotActive)
	must(t, svc.RemoveBlock("social"))
}

func TestLockAndUnlock(t *testing.T) {
	svc, enf, _ := newTestService(t)
	must(t, svc.CreateBlock("b"))
	must(t, svc.AddSites("b", []string{"example.com"}))

	_, err := svc.NewChallenge("b")
	wantCode(t, err, model.ErrNotActive)

	must(t, svc.Start("b", model.StartRequest{Lock: true, LockChars: 10}))
	wantCode(t, svc.Stop("b"), model.ErrLocked)

	ch, err := svc.NewChallenge("b")
	must(t, err)
	if len(ch) != 10 {
		t.Fatalf("len(challenge) = %d", len(ch))
	}

	// A challenge of the wrong length is rejected.
	_, err = svc.Unlock("b", "x", "x")
	wantCode(t, err, model.ErrChallengeFailed)

	res, err := svc.Unlock("b", ch, "wrong")
	must(t, err)
	if res.OK {
		t.Fatal("unlock with wrong text should fail")
	}
	if st, _ := svc.GetBlock("b"); !st.Active || !st.Locked {
		t.Fatal("block should remain active and locked")
	}

	res, err = svc.Unlock("b", ch, ch)
	must(t, err)
	if !res.OK {
		t.Fatalf("correct unlock failed: %+v", res)
	}
	if st, _ := svc.GetBlock("b"); st.Active {
		t.Fatal("block should be inactive")
	}
	if enf.applied {
		t.Fatal("layers should have been removed")
	}

	// Lock without lockChars uses the default.
	must(t, svc.Start("b", model.StartRequest{Lock: true}))
	if st, _ := svc.GetBlock("b"); st.LockChars != 300 {
		t.Fatalf("lockChars = %d", st.LockChars)
	}
	_, err = svc.NewChallenge("nope")
	wantCode(t, err, model.ErrNotFound)
}

func TestRemoveLastItemDeactivates(t *testing.T) {
	svc, enf, _ := newTestService(t)
	must(t, svc.CreateBlock("b"))
	must(t, svc.AddSites("b", []string{"a.com"}))
	// Unlocked: on a locked block, removals are refused (TestLockedBlockRefusesRemovals).
	must(t, svc.Start("b", model.StartRequest{}))

	wantCode(t, svc.RemoveSites("b", []string{"missing.com"}), model.ErrNotFound)
	must(t, svc.RemoveSites("b", []string{"a.com"}))
	if st, _ := svc.GetBlock("b"); st.Active {
		t.Fatal("empty block should be deactivated")
	}
	if enf.applied {
		t.Fatal("layers should have been removed")
	}
}

func TestTimerExpires(t *testing.T) {
	svc, enf, c := newTestService(t)
	must(t, svc.CreateBlock("b"))
	must(t, svc.AddSites("b", []string{"a.com"}))
	wantCode(t, svc.Start("b", model.StartRequest{DurationSec: -1}), model.ErrInvalid)
	must(t, svc.Start("b", model.StartRequest{DurationSec: 60}))

	st, _ := svc.GetBlock("b")
	if st.ExpiresAt == nil || !st.ExpiresAt.Equal(c.t.Add(time.Minute)) {
		t.Fatalf("expiresAt = %v", st.ExpiresAt)
	}

	c.t = c.t.Add(30 * time.Second)
	ev, err := svc.Enforce()
	must(t, err)
	if len(ev) != 0 || !enf.applied {
		t.Fatalf("before expiry: events=%v applied=%v", ev, enf.applied)
	}

	c.t = c.t.Add(31 * time.Second)
	ev, err = svc.Enforce()
	must(t, err)
	if len(ev) != 1 {
		t.Fatalf("events = %v", ev)
	}
	if st, _ := svc.GetBlock("b"); st.Active {
		t.Fatal("block should have expired")
	}
	if enf.applied {
		t.Fatal("layers should have been removed")
	}
}

func TestScheduleActivatesOncePerWindow(t *testing.T) {
	svc, enf, c := newTestService(t)
	must(t, svc.CreateBlock("work"))
	must(t, svc.AddSites("work", []string{"a.com"}))

	_, err := svc.CreateSchedule(model.Schedule{Block: "work", Days: 0, StartMin: 0, EndMin: 60})
	wantCode(t, err, model.ErrInvalid)
	_, err = svc.CreateSchedule(model.Schedule{Block: "work", Days: model.Monday, StartMin: 60, EndMin: 60})
	wantCode(t, err, model.ErrInvalid)
	_, err = svc.CreateSchedule(model.Schedule{Block: "nope", Days: model.Monday, StartMin: 0, EndMin: 60})
	wantCode(t, err, model.ErrNotFound)

	// Monday 09:00–17:00; the clock is at Monday 10:00.
	id, err := svc.CreateSchedule(model.Schedule{
		Block: "work", Days: model.Weekdays, StartMin: 9 * 60, EndMin: 17 * 60, Locked: true,
	})
	must(t, err)

	_, err = svc.Enforce()
	must(t, err)
	st, _ := svc.GetBlock("work")
	if !st.Active || !st.Locked || st.LockChars != 300 {
		t.Fatalf("block should be active and locked: %+v", st)
	}
	wantEnd := time.Date(2026, 12, 14, 17, 0, 0, 0, time.Local)
	if st.ExpiresAt == nil || !st.ExpiresAt.Equal(wantEnd) {
		t.Fatalf("expiresAt = %v, want %v", st.ExpiresAt, wantEnd)
	}
	if !enf.applied {
		t.Fatal("layers should be applied")
	}

	// User unlocks mid-window: it must not re-enable.
	ch, _ := svc.NewChallenge("work")
	if _, err := svc.Unlock("work", ch, ch); err != nil {
		t.Fatal(err)
	}
	c.t = c.t.Add(time.Minute)
	_, err = svc.Enforce()
	must(t, err)
	if st, _ := svc.GetBlock("work"); st.Active {
		t.Fatal("schedule should not re-enable within the same window")
	}

	// Window ends, and on Tuesday 09:00 it fires again.
	c.t = time.Date(2026, 12, 15, 9, 0, 0, 0, time.Local)
	_, err = svc.Enforce()
	must(t, err)
	if st, _ := svc.GetBlock("work"); !st.Active {
		t.Fatal("schedule should activate in the next window")
	}

	scs, err := svc.ListSchedules()
	must(t, err)
	if len(scs) != 1 || scs[0].ID != id || scs[0].Days != model.Weekdays {
		t.Fatalf("schedules = %+v", scs)
	}
	wantCode(t, svc.DeleteSchedule(id), model.ErrLocked)
	ch, err2 := svc.NewScheduleChallenge(id)
	must(t, err2)
	if res, err := svc.UnlockSchedule(id, ch, ch); err != nil || !res.OK {
		t.Fatalf("unlock schedule = %+v, %v", res, err)
	}
	wantCode(t, svc.DeleteSchedule(id), model.ErrNotFound)
}

func TestScheduleExtendsTimer(t *testing.T) {
	svc, _, c := newTestService(t)
	must(t, svc.CreateBlock("b"))
	must(t, svc.AddSites("b", []string{"a.com"}))
	must(t, svc.Start("b", model.StartRequest{DurationSec: 600}))

	_, err := svc.CreateSchedule(model.Schedule{Block: "b", Days: model.AllDays, StartMin: 9 * 60, EndMin: 12 * 60})
	must(t, err)
	_, err = svc.Enforce()
	must(t, err)
	st, _ := svc.GetBlock("b")
	want := time.Date(c.t.Year(), c.t.Month(), c.t.Day(), 12, 0, 0, 0, time.Local)
	if st.ExpiresAt == nil || !st.ExpiresAt.Equal(want) {
		t.Fatalf("expiresAt = %v, want %v", st.ExpiresAt, want)
	}
}

func TestCurrentWindow(t *testing.T) {
	loc := time.Local
	fri := time.Date(2026, 12, 18, 0, 0, 0, 0, loc) // Friday
	at := func(day time.Time, h, m int) time.Time {
		return time.Date(day.Year(), day.Month(), day.Day(), h, m, 0, 0, loc)
	}
	sat := fri.AddDate(0, 0, 1)

	tests := []struct {
		name               string
		days, start, end   int
		now                time.Time
		ok                 bool
		wantStart, wantEnd time.Time
	}{
		{"inside", model.Friday, 9 * 60, 17 * 60, at(fri, 10, 0), true, at(fri, 9, 0), at(fri, 17, 0)},
		{"start inclusive", model.Friday, 9 * 60, 17 * 60, at(fri, 9, 0), true, at(fri, 9, 0), at(fri, 17, 0)},
		{"end exclusive", model.Friday, 9 * 60, 17 * 60, at(fri, 17, 0), false, time.Time{}, time.Time{}},
		{"wrong day", model.Monday, 9 * 60, 17 * 60, at(fri, 10, 0), false, time.Time{}, time.Time{}},
		{"midnight before", model.Friday, 22 * 60, 6 * 60, at(fri, 23, 0), true, at(fri, 22, 0), at(sat, 6, 0)},
		{"midnight after", model.Friday, 22 * 60, 6 * 60, at(sat, 5, 59), true, at(fri, 22, 0), at(sat, 6, 0)},
		{"midnight outside", model.Friday, 22 * 60, 6 * 60, at(sat, 6, 0), false, time.Time{}, time.Time{}},
		{"saturday not selected", model.Friday, 22 * 60, 6 * 60, at(sat, 23, 0), false, time.Time{}, time.Time{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, e, ok := CurrentWindow(tt.days, tt.start, tt.end, tt.now)
			if ok != tt.ok || !s.Equal(tt.wantStart) || !e.Equal(tt.wantEnd) {
				t.Fatalf("got (%v, %v, %v), want (%v, %v, %v)", s, e, ok, tt.wantStart, tt.wantEnd, tt.ok)
			}
		})
	}
}

func TestParseDays(t *testing.T) {
	tests := map[string]int{
		"mon-fri":     model.Weekdays,
		"weekend":     model.Weekend,
		"all":         model.AllDays,
		"mon,wed,fri": model.Monday | model.Wednesday | model.Friday,
		"fri-mon":     model.Friday | model.Saturday | model.Sunday | model.Monday,
		"Sun":         model.Sunday,
	}
	for in, want := range tests {
		got, err := ParseDays(in)
		if err != nil || got != want {
			t.Errorf("ParseDays(%q) = %b, %v; want %b", in, got, err, want)
		}
	}
	if _, err := ParseDays("funday"); err == nil {
		t.Error("expected error for invalid day")
	}
	if FormatDays(model.Weekdays) != "mon-fri" || FormatDays(model.Monday|model.Friday) != "mon,fri" {
		t.Error("unexpected FormatDays")
	}
}

func TestValidateAppName(t *testing.T) {
	for _, bad := range []string{"", "a", "vi", "turkey", "open-turkey-bin", "daemon", "plasma", "shell", "kwin"} {
		if validateAppName(bad) == nil {
			t.Errorf("validateAppName(%q) should fail", bad)
		}
	}
	for _, ok := range []string{"discord", "telegram-desktop", "steam", "com.discordapp.Discord", "vlc"} {
		if err := validateAppName(ok); err != nil {
			t.Errorf("validateAppName(%q) = %v", ok, err)
		}
	}
}

func TestYouTubeOnlyBlockStartsAndMerges(t *testing.T) {
	svc, enf, _ := newTestService(t)
	must(t, svc.CreateBlock("yt"))
	must(t, svc.AddYouTube("yt", []string{"Shorts", "home"}))
	must(t, svc.Start("yt", model.StartRequest{}))
	if !reflect.DeepEqual(enf.youtube, []string{"home", "shorts"}) {
		t.Fatalf("youtube = %v", enf.youtube)
	}

	// A second active block adds its rules (union, no duplicates).
	must(t, svc.CreateBlock("more"))
	must(t, svc.AddYouTube("more", []string{"shorts", "comments"}))
	must(t, svc.Start("more", model.StartRequest{}))
	if !reflect.DeepEqual(enf.youtube, []string{"comments", "home", "shorts"}) {
		t.Fatalf("youtube = %v", enf.youtube)
	}

	// Adding a rule to an active block applies at once.
	must(t, svc.AddYouTube("yt", []string{"related"}))
	if !reflect.DeepEqual(enf.youtube, []string{"comments", "home", "related", "shorts"}) {
		t.Fatalf("youtube = %v", enf.youtube)
	}

	b, err := svc.GetBlock("yt")
	must(t, err)
	if b.YouTubeCount != 3 || len(b.YouTube) != 3 {
		t.Fatalf("block = %+v", b)
	}
}

func TestYouTubeRuleValidation(t *testing.T) {
	svc, _, _ := newTestService(t)
	must(t, svc.CreateBlock("yt"))
	if err := svc.AddYouTube("yt", []string{"cats"}); CodeOf(err) != model.ErrInvalid {
		t.Fatalf("unknown rule: %v", err)
	}
	must(t, svc.AddYouTube("yt", []string{"all"}))
	b, err := svc.GetBlock("yt")
	must(t, err)
	if len(b.YouTube) != len(model.YouTubeRules) {
		t.Fatalf("all: %v", b.YouTube)
	}
}

func TestYouTubeRemovalRefusedWhileLocked(t *testing.T) {
	svc, enf, _ := newTestService(t)
	must(t, svc.CreateBlock("yt"))
	must(t, svc.AddYouTube("yt", []string{"home", "shorts"}))
	must(t, svc.Start("yt", model.StartRequest{Lock: true, LockChars: 10}))

	if err := svc.RemoveYouTube("yt", []string{"shorts"}); CodeOf(err) != model.ErrLocked {
		t.Fatalf("want locked, got %v", err)
	}
	// Adding more is always allowed.
	must(t, svc.AddYouTube("yt", []string{"comments"}))
	if !reflect.DeepEqual(enf.youtube, []string{"comments", "home", "shorts"}) {
		t.Fatalf("youtube = %v", enf.youtube)
	}
}

func TestRemovingLastYouTubeRuleDeactivates(t *testing.T) {
	svc, enf, _ := newTestService(t)
	must(t, svc.CreateBlock("yt"))
	must(t, svc.AddYouTube("yt", []string{"home"}))
	must(t, svc.Start("yt", model.StartRequest{}))
	must(t, svc.RemoveYouTube("yt", []string{"home"}))
	b, err := svc.GetBlock("yt")
	must(t, err)
	if b.Active || enf.applied {
		t.Fatalf("an empty block must be deactivated: %+v, applied=%v", b, enf.applied)
	}
}

func TestSpecYouTubeFullyBlocked(t *testing.T) {
	for _, tc := range []struct {
		domains []string
		want    bool
	}{
		{[]string{"reddit.com"}, false},
		{[]string{"youtube.com"}, true},
		{[]string{"https://www.youtube.com/"}, true},
		{[]string{"music.youtube.com"}, false},
	} {
		if got := (Spec{Domains: tc.domains}).YouTubeFullyBlocked(); got != tc.want {
			t.Errorf("%v: got %v", tc.domains, got)
		}
	}
}

// A locked block must not be weakened by editing it: removing items would
// otherwise lift blocks (or empty and deactivate the block) without the
// typing challenge.
func TestLockedBlockRefusesRemovals(t *testing.T) {
	svc, enf, c := newTestService(t)
	must(t, svc.CreateBlock("b"))
	must(t, svc.AddSites("b", []string{"reddit.com", "x.com"}))
	must(t, svc.AddApps("b", []string{"discord"}))
	must(t, svc.AddYouTube("b", []string{"home"}))
	must(t, svc.Start("b", model.StartRequest{Lock: true, LockChars: 10, DurationSec: 3600}))

	wantCode(t, svc.RemoveSites("b", []string{"reddit.com"}), model.ErrLocked)
	wantCode(t, svc.RemoveSites("b", []string{"reddit.com", "x.com"}), model.ErrLocked)
	wantCode(t, svc.RemoveApps("b", []string{"discord"}), model.ErrLocked)
	wantCode(t, svc.RemoveYouTube("b", []string{"home"}), model.ErrLocked)
	if !reflect.DeepEqual(enf.domains, []string{"reddit.com", "x.com"}) {
		t.Fatalf("domains = %v", enf.domains)
	}
	if b, _ := svc.GetBlock("b"); !b.Active || !b.Locked || len(b.Sites) != 2 || len(b.Apps) != 1 {
		t.Fatalf("block changed: %+v", b)
	}

	// Adding is still allowed.
	must(t, svc.AddSites("b", []string{"youtube.com"}))

	// Once the timer runs out, the block can be edited again.
	c.t = c.t.Add(2 * time.Hour)
	if _, err := svc.Enforce(); err != nil {
		t.Fatal(err)
	}
	must(t, svc.RemoveSites("b", []string{"reddit.com"}))

	// An active but unlocked block can be edited too.
	must(t, svc.Start("b", model.StartRequest{}))
	must(t, svc.RemoveApps("b", []string{"discord"}))
}

func TestBuiltinYouTubeBlock(t *testing.T) {
	svc, enf, c := newTestService(t)
	yt := model.YouTubeBlock

	wantCode(t, svc.CreateBlock(":mine"), model.ErrInvalid)
	wantCode(t, svc.RemoveBlock(yt), model.ErrInvalid)
	wantCode(t, svc.AddSites(yt, []string{"reddit.com"}), model.ErrInvalid)
	wantCode(t, svc.AddApps(yt, []string{"discord"}), model.ErrInvalid)
	wantCode(t, svc.Start(yt, model.StartRequest{}), model.ErrEmptyBlock)

	// Locked with no timer: only the typing challenge ends it.
	must(t, svc.AddYouTube(yt, []string{"home", "shorts"}))
	must(t, svc.Start(yt, model.StartRequest{Lock: true, LockChars: 10}))
	if !reflect.DeepEqual(enf.youtube, []string{"home", "shorts"}) {
		t.Fatalf("youtube = %v", enf.youtube)
	}
	wantCode(t, svc.Stop(yt), model.ErrLocked)
	wantCode(t, svc.RemoveYouTube(yt, []string{"home"}), model.ErrLocked)
	c.t = c.t.Add(30 * 24 * time.Hour)
	if _, err := svc.Enforce(); err != nil {
		t.Fatal(err)
	}
	if b, _ := svc.GetBlock(yt); !b.Active || !b.Locked {
		t.Fatal("a locked block without a timer must stay on")
	}
	ch, err := svc.NewChallenge(yt)
	must(t, err)
	res, err := svc.Unlock(yt, ch, ch)
	if err != nil || !res.OK {
		t.Fatalf("unlock: %+v %v", res, err)
	}
	if enf.applied {
		t.Fatal("layers should be cleared after unlocking")
	}
}

// Schedules must fire for blocks that only have YouTube rules.
func TestScheduleStartsYouTubeOnlyBlock(t *testing.T) {
	svc, enf, c := newTestService(t)
	must(t, svc.AddYouTube(model.YouTubeBlock, []string{"home"}))
	// The test clock is Monday 10:00.
	_, err := svc.CreateSchedule(model.Schedule{Block: model.YouTubeBlock, Days: model.Monday,
		StartMin: 9 * 60, EndMin: 12 * 60, Locked: true, LockChars: 20})
	must(t, err)
	if _, err := svc.Enforce(); err != nil {
		t.Fatal(err)
	}
	b, _ := svc.GetBlock(model.YouTubeBlock)
	if !b.Active || !b.Locked || !reflect.DeepEqual(enf.youtube, []string{"home"}) {
		t.Fatalf("schedule didn't start the YouTube block: %+v, %v", b, enf.youtube)
	}
	c.t = c.t.Add(3 * time.Hour)
	if _, err := svc.Enforce(); err != nil {
		t.Fatal(err)
	}
	if b, _ := svc.GetBlock(model.YouTubeBlock); b.Active {
		t.Fatal("the block should end with the window")
	}
}

func TestLockedSchedule(t *testing.T) {
	svc, _, _ := newTestService(t)
	must(t, svc.CreateBlock("b"))
	must(t, svc.AddSites("b", []string{"reddit.com", "x.com"}))
	must(t, svc.AddYouTube("b", []string{"home"}))
	free, err := svc.CreateSchedule(model.Schedule{Block: "b", Days: model.Saturday, StartMin: 60, EndMin: 120})
	must(t, err)
	locked, err := svc.CreateSchedule(model.Schedule{Block: "b", Days: model.Sunday, StartMin: 60, EndMin: 120,
		Locked: true, LockChars: 12})
	must(t, err)

	// The block can't be emptied or deleted while it has a locked schedule.
	wantCode(t, svc.RemoveSites("b", []string{"reddit.com"}), model.ErrLocked)
	wantCode(t, svc.RemoveYouTube("b", []string{"home"}), model.ErrLocked)
	wantCode(t, svc.RemoveBlock("b"), model.ErrLocked)
	must(t, svc.AddSites("b", []string{"youtube.com"}))
	if b, _ := svc.GetBlock("b"); !b.ScheduleLocked {
		t.Fatal("GetBlock doesn't report the locked schedule")
	}

	// An unlocked schedule is removed normally; a locked one only by challenge.
	must(t, svc.DeleteSchedule(free))
	wantCode(t, svc.DeleteSchedule(locked), model.ErrLocked)
	_, err = svc.NewScheduleChallenge(free)
	wantCode(t, err, model.ErrNotFound)

	ch, err := svc.NewScheduleChallenge(locked)
	must(t, err)
	if len(ch) != 12 {
		t.Fatalf("challenge length = %d", len(ch))
	}
	if _, err := svc.UnlockSchedule(locked, "short", "short"); err == nil {
		t.Fatal("a challenge of the wrong length was accepted")
	}
	res, err := svc.UnlockSchedule(locked, ch, "wrong")
	must(t, err)
	if res.OK {
		t.Fatal("wrong input accepted")
	}
	if list, _ := svc.ListSchedules(); len(list) != 1 {
		t.Fatalf("schedule removed by a failed attempt: %+v", list)
	}
	res, err = svc.UnlockSchedule(locked, ch, ch)
	must(t, err)
	if !res.OK {
		t.Fatalf("right input refused: %+v", res)
	}
	if list, _ := svc.ListSchedules(); len(list) != 0 {
		t.Fatalf("schedules left: %+v", list)
	}

	// With the locked schedule gone, the block can be edited again.
	must(t, svc.RemoveSites("b", []string{"reddit.com"}))
	must(t, svc.RemoveBlock("b"))
}
