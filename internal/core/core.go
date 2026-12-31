// Package core holds Open Turkey's business rules.
//
// This logic used to live inside the Cobra commands (internal/cli). It was
// extracted here so the CLI and the daemon API (used by the GUI) enforce
// exactly the same rules:
//
//   - an empty block cannot be activated;
//   - a locked block refuses "stop" and can only be released via the typing
//     challenge; while it is active, nothing can be removed from it either
//     (only added), so emptying it can't get around the lock;
//   - an active block that becomes empty is deactivated;
//   - after any change to active blocks, ALL layers are reapplied (or
//     removed, if nothing is active anymore).
//
// Service is safe for concurrent use: a mutex serializes operations, which
// matters in the daemon, where the API and the enforcement loop run together.
package core

import (
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/achrafthegeek/open-turkey-gui/internal/blocker"
	"github.com/achrafthegeek/open-turkey-gui/internal/db"
	"github.com/achrafthegeek/open-turkey-gui/internal/lock"
	"github.com/achrafthegeek/open-turkey-gui/pkg/model"
)

// MaxLockChars caps the challenge length to rule out absurd values.
const MaxLockChars = 100000

// Service exposes Open Turkey's operations.
type Service struct {
	db  *db.DB
	enf Enforcer
	mu  sync.Mutex

	// now lets tests control the clock.
	now func() time.Time
}

// New creates a Service on top of an already open database.
func New(database *db.DB, enf Enforcer) *Service {
	return &Service{db: database, enf: enf, now: time.Now}
}

// ============================================================================
// Queries
// ============================================================================

// Status returns every block along with its activation state.
func (s *Service) Status() (model.Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	blocks, err := s.db.ListBlocks()
	if err != nil {
		return model.Status{}, err
	}
	out := model.Status{Blocks: make([]model.BlockSummary, 0, len(blocks)), Now: s.now()}
	for _, b := range blocks {
		out.Blocks = append(out.Blocks, model.BlockSummary{
			Name:         b.Name,
			SiteCount:    b.SiteCount,
			AppCount:     b.AppCount,
			YouTubeCount: b.YouTubeCount,
			Active:       b.Active,
			Locked:       b.Locked,
			LockChars:    b.LockChars,
			ExpiresAt:    b.ExpiresAt,
			CreatedAt:    b.CreatedAt,
		})
	}
	if r, ok := s.enf.(filterReporter); ok {
		out.Filter = r.FilterStatus()
	}
	redirect, err := s.redirectStatus()
	if err != nil {
		return model.Status{}, err
	}
	out.Redirect = &redirect
	return out, nil
}

// GetBlock returns the full details of a block.
func (s *Service) GetBlock(name string) (model.Block, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.getBlock(name)
}

func (s *Service) getBlock(name string) (model.Block, error) {
	d, err := s.db.GetBlock(name)
	if err != nil {
		return model.Block{}, err
	}
	scheduleLocked, err := s.db.HasLockedSchedule(name)
	if err != nil {
		return model.Block{}, err
	}
	return model.Block{
		BlockSummary: model.BlockSummary{
			Name:         d.Name,
			SiteCount:    len(d.Sites),
			AppCount:     len(d.Apps),
			YouTubeCount: len(d.YouTube),
			Active:       d.Active,
			Locked:       d.Locked,
			LockChars:    d.LockChars,
			ExpiresAt:    d.ExpiresAt,
			CreatedAt:    d.CreatedAt,
		},
		Sites:          nonNil(d.Sites),
		Apps:           nonNil(d.Apps),
		YouTube:        nonNil(d.YouTube),
		ScheduleLocked: scheduleLocked,
	}, nil
}

// ============================================================================
// Block CRUD
// ============================================================================

// CreateBlock creates an empty block.
func (s *Service) CreateBlock(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return newErr(model.ErrInvalid, "block name cannot be empty")
	}
	if model.IsBuiltinBlock(name) {
		return newErr(model.ErrInvalid, "block names starting with ':' are reserved")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.db.CreateBlock(name)
}

// RemoveBlock deletes an inactive block.
func (s *Service) RemoveBlock(name string) error {
	if model.IsBuiltinBlock(name) {
		return newErr(model.ErrInvalid, "the built-in %s block can't be removed", model.DisplayName(name))
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	active, err := s.db.IsBlockActive(name)
	if err != nil {
		return err
	}
	if active {
		return newErr(model.ErrBlockActive,
			"cannot remove block '%s' because it is active. Stop it first", name)
	}
	if err := s.refuseIfScheduleLocked(name, "block"); err != nil {
		return err
	}
	return s.db.RemoveBlock(name)
}

// AddSites adds (normalized) domains to a block. If the block is active, the
// layers are reapplied immediately.
func (s *Service) AddSites(name string, domains []string) error {
	norm := normalizeDomains(domains)
	if len(norm) == 0 {
		return newErr(model.ErrInvalid, "no valid domain given")
	}
	if err := onlyYouTube(name); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.db.AddSites(name, norm); err != nil {
		return err
	}
	return s.reapplyIfActive(name)
}

// RemoveSites removes domains from a block. Refused while the block is
// active and locked (see refuseIfLocked).
func (s *Service) RemoveSites(name string, domains []string) error {
	norm := normalizeDomains(domains)
	if len(norm) == 0 {
		return newErr(model.ErrInvalid, "no valid domain given")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.refuseIfLocked(name, "sites"); err != nil {
		return err
	}
	if err := s.db.RemoveSites(name, norm); err != nil {
		return err
	}
	return s.afterRemoval(name)
}

// AddApps adds process names to a block.
func (s *Service) AddApps(name string, apps []string) error {
	clean := trimNonEmpty(apps)
	if len(clean) == 0 {
		return newErr(model.ErrInvalid, "no process name given")
	}
	for _, a := range clean {
		if err := validateAppName(a); err != nil {
			return err
		}
	}
	if err := onlyYouTube(name); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.db.AddApps(name, clean); err != nil {
		return err
	}
	return s.reapplyIfActive(name)
}

// RemoveApps removes process names from a block. Refused while the block
// is active and locked (see refuseIfLocked).
func (s *Service) RemoveApps(name string, apps []string) error {
	clean := trimNonEmpty(apps)
	if len(clean) == 0 {
		return newErr(model.ErrInvalid, "no process name given")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.refuseIfLocked(name, "apps"); err != nil {
		return err
	}
	if err := s.db.RemoveApps(name, clean); err != nil {
		return err
	}
	return s.afterRemoval(name)
}

// AddYouTube adds YouTube rules (model.YouTubeRules) to a block. "all" adds
// every rule. If the block is active, the filter picks them up immediately.
func (s *Service) AddYouTube(name string, rules []string) error {
	clean, err := youtubeRules(rules)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.db.AddYouTubeRules(name, clean); err != nil {
		return err
	}
	return s.reapplyIfActive(name)
}

// RemoveYouTube removes YouTube rules from a block. Refused while the block
// is active and locked (see refuseIfLocked).
func (s *Service) RemoveYouTube(name string, rules []string) error {
	clean, err := youtubeRules(rules)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.refuseIfLocked(name, "YouTube rules"); err != nil {
		return err
	}
	if err := s.db.RemoveYouTubeRules(name, clean); err != nil {
		return err
	}
	return s.afterRemoval(name)
}

// onlyYouTube refuses sites and apps on the built-in YouTube block, which is
// the standalone YouTube blocker: sites and apps belong in regular blocks.
func onlyYouTube(name string) error {
	if model.IsBuiltinBlock(name) {
		return newErr(model.ErrInvalid,
			"the %s blocker only takes YouTube rules; add websites and apps to a regular block", model.DisplayName(name))
	}
	return nil
}

// youtubeRules validates rule names ("all" expands to every rule).
func youtubeRules(in []string) ([]string, error) {
	var out []string
	for _, r := range trimNonEmpty(in) {
		r = strings.ToLower(r)
		switch {
		case r == "all":
			out = append(out, model.YouTubeRules...)
		case model.IsYouTubeRule(r):
			out = append(out, r)
		default:
			return nil, newErr(model.ErrInvalid,
				"unknown YouTube rule '%s' (valid: %s, or all)", r, strings.Join(model.YouTubeRules, ", "))
		}
	}
	if len(out) == 0 {
		return nil, newErr(model.ErrInvalid, "no YouTube rule given")
	}
	return out, nil
}

// ============================================================================
// Lifecycle: start / stop / unlock
// ============================================================================

// Start activates a block.
func (s *Service) Start(name string, opts model.StartRequest) error {
	if opts.DurationSec < 0 {
		return newErr(model.ErrInvalid, "duration cannot be negative")
	}
	lockChars := 0
	if opts.Lock {
		lockChars = opts.LockChars
		if lockChars == 0 {
			lockChars = lock.DefaultLockChars
		}
		if lockChars < 1 || lockChars > MaxLockChars {
			return newErr(model.ErrInvalid,
				"challenge length must be between 1 and %d characters", MaxLockChars)
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	detail, err := s.db.GetBlock(name)
	if err != nil {
		return err
	}
	if isEmpty(detail) {
		return newErr(model.ErrEmptyBlock,
			"block '%s' has nothing to block. Add sites, apps or YouTube rules with 'open-turkey block add-site', 'add-app' or 'add-youtube'", model.DisplayName(name))
	}
	if detail.Active {
		return newErr(model.ErrAlreadyActive, "block '%s' is already active", model.DisplayName(name))
	}

	var expiresAt *time.Time
	if opts.DurationSec > 0 {
		t := s.now().Add(time.Duration(opts.DurationSec) * time.Second)
		expiresAt = &t
	}

	if err := s.db.ActivateBlock(name, opts.Lock, lockChars, expiresAt); err != nil {
		return err
	}
	return s.reapply()
}

// Stop deactivates an active, unlocked block.
func (s *Service) Stop(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	detail, err := s.db.GetBlock(name)
	if err != nil {
		return err
	}
	if !detail.Active {
		return newErr(model.ErrNotActive, "block '%s' is not active", model.DisplayName(name))
	}
	if detail.Locked {
		return newErr(model.ErrLocked, "block '%s' is locked. Use '%s' first", model.DisplayName(name), unlockCommand(name))
	}
	if err := s.db.DeactivateBlock(name); err != nil {
		return err
	}
	return s.reapply()
}

// NewChallenge generates the typing challenge required to unlock a block.
// Its length is the one set at activation (lock_chars).
func (s *Service) NewChallenge(name string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	detail, err := s.checkLocked(name)
	if err != nil {
		return "", err
	}
	return lock.GenerateChallenge(detail.LockChars)
}

// Unlock checks the typed text against the challenge and, if it matches,
// deactivates the block. A result with OK=false is not an error: the block
// simply stays active and locked.
func (s *Service) Unlock(name, challenge, input string) (model.UnlockResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	detail, err := s.checkLocked(name)
	if err != nil {
		return model.UnlockResult{}, err
	}
	// The challenge must have the length configured at activation; this keeps
	// anyone from "unlocking" with a 1-character challenge.
	if len(challenge) != detail.LockChars {
		return model.UnlockResult{}, newErr(model.ErrChallengeFailed,
			"invalid challenge for block '%s'", model.DisplayName(name))
	}

	res := lock.Verify(challenge, input)
	if !res.OK {
		return res, nil
	}
	if err := s.db.DeactivateBlock(name); err != nil {
		return res, err
	}
	return res, s.reapply()
}

func (s *Service) checkLocked(name string) (*db.BlockDetail, error) {
	detail, err := s.db.GetBlock(name)
	if err != nil {
		return nil, err
	}
	if !detail.Active {
		return nil, newErr(model.ErrNotActive, "block '%s' is not active", model.DisplayName(name))
	}
	if !detail.Locked {
		return nil, newErr(model.ErrNotLocked,
			"block '%s' is not locked. Use 'open-turkey stop' to deactivate it", model.DisplayName(name))
	}
	return detail, nil
}

// ============================================================================
// Enforcement (daemon)
// ============================================================================

// Enforce is called by the daemon on every cycle: it processes timers and
// schedules, then makes sure every blocking layer is in place.
// It returns messages describing the automatic changes made (for logging).
func (s *Service) Enforce() ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	events, err := s.tick(s.now())
	if err != nil {
		return events, err
	}

	active, err := s.db.GetActiveBlocks()
	if err != nil {
		return events, err
	}
	if len(active) == 0 {
		// Clean state: make sure no orphaned rules are left behind.
		return events, s.enf.Clear()
	}

	spec, err := s.specOf(active)
	if err != nil {
		return events, err
	}
	return events, s.enf.Ensure(spec)
}

// Reapply rebuilds (or removes) every layer from the database.
func (s *Service) Reapply() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reapply()
}

// ============================================================================
// Helpers (call with s.mu held)
// ============================================================================

// reapply: if there are still active blocks, reapply everything with the
// remaining domains/apps; otherwise, remove the layers.
func (s *Service) reapply() error {
	active, err := s.db.GetActiveBlocks()
	if err != nil {
		return err
	}
	if len(active) == 0 {
		return s.enf.Clear()
	}
	spec, err := s.specOf(active)
	if err != nil {
		return err
	}
	return s.enf.Apply(spec)
}

// specOf merges what every active block asks to block (sorted, no duplicates)
// and adds where blocked sites should lead.
func (s *Service) specOf(active []db.ActiveBlockDetail) (Spec, error) {
	urls, random, err := s.db.RedirectConfig()
	if err != nil {
		return Spec{}, err
	}
	domains := blockedDomains(active)
	targets, _ := usableTargets(urls, domains)

	var apps, yt []string
	for _, b := range active {
		apps = append(apps, b.Apps...)
		yt = append(yt, b.YouTube...)
	}
	return Spec{
		Domains:        domains,
		Apps:           uniqueSorted(apps),
		YouTube:        uniqueSorted(yt),
		RedirectTo:     targets,
		RedirectRandom: random,
	}, nil
}

func uniqueSorted(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := slices.Clone(in)
	slices.Sort(out)
	return slices.Compact(out)
}

// isEmpty: the block has nothing to block (no sites, apps or YouTube rules).
func isEmpty(d *db.BlockDetail) bool {
	return len(d.Sites) == 0 && len(d.Apps) == 0 && len(d.YouTube) == 0
}

func (s *Service) reapplyIfActive(name string) error {
	active, err := s.db.IsBlockActive(name)
	if err != nil || !active {
		return err
	}
	return s.reapply()
}

// refuseIfLocked refuses removing items from an active, locked block.
// Otherwise the lock could be bypassed without the typing challenge: removing
// the one site you want lifts its block at once, and removing everything
// empties the block, which deactivates it. Adding stays allowed (it only
// makes the block stronger).
func (s *Service) refuseIfLocked(name, what string) error {
	detail, err := s.db.GetBlock(name)
	if err != nil {
		return err
	}
	if detail.Active && detail.Locked {
		return newErr(model.ErrLocked,
			"block '%s' is locked: its %s can't be removed until it ends or is unlocked with '%s'", model.DisplayName(name), what, unlockCommand(name))
	}
	return s.refuseIfScheduleLocked(name, what)
}

// refuseIfScheduleLocked refuses removing anything from a block (or the block
// itself) while it has a locked schedule. Otherwise the schedule could be
// emptied of meaning before its window starts, without the typing challenge.
func (s *Service) refuseIfScheduleLocked(name, what string) error {
	locked, err := s.db.HasLockedSchedule(name)
	if err != nil {
		return err
	}
	if !locked {
		return nil
	}
	if what == "block" {
		return newErr(model.ErrLocked,
			"block '%s' has a locked schedule: remove that schedule first (it takes the typing challenge)", model.DisplayName(name))
	}
	return newErr(model.ErrLocked,
		"block '%s' has a locked schedule: its %s can't be removed until that schedule is removed (it takes the typing challenge)", model.DisplayName(name), what)
}

// unlockCommand is the CLI command that unlocks the given block.
func unlockCommand(name string) string {
	if name == model.YouTubeBlock {
		return "open-turkey youtube unlock"
	}
	return "open-turkey unlock"
}

// afterRemoval: if the block is active and became empty, deactivate it (no
// "active with nothing in it"); then reapply the layers.
func (s *Service) afterRemoval(name string) error {
	detail, err := s.db.GetBlock(name)
	if err != nil {
		return err
	}
	if !detail.Active {
		return nil
	}
	if isEmpty(detail) {
		if err := s.db.DeactivateBlock(name); err != nil {
			return err
		}
	}
	return s.reapply()
}

func normalizeDomains(in []string) []string {
	out := make([]string, 0, len(in))
	for _, d := range in {
		if n := blocker.NormalizeDomain(d); n != "" {
			out = append(out, n)
		}
	}
	return out
}

func trimNonEmpty(in []string) []string {
	out := make([]string, 0, len(in))
	for _, v := range in {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func nonNil(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}
