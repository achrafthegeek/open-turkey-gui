// Package core holds Open Turkey's business rules.
//
// This logic used to live inside the Cobra commands (internal/cli). It was
// extracted here so the CLI and the daemon API (used by the GUI) enforce
// exactly the same rules:
//
//   - an empty block cannot be activated;
//   - a locked block refuses "stop" and can only be released via the typing
//     challenge;
//   - an active block that becomes empty is deactivated;
//   - after any change to active blocks, ALL layers are reapplied (or
//     removed, if nothing is active anymore).
//
// Service is safe for concurrent use: a mutex serializes operations, which
// matters in the daemon, where the API and the enforcement loop run together.
package core

import (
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
			Name:      b.Name,
			SiteCount: b.SiteCount,
			AppCount:  b.AppCount,
			Active:    b.Active,
			Locked:    b.Locked,
			LockChars: b.LockChars,
			ExpiresAt: b.ExpiresAt,
			CreatedAt: b.CreatedAt,
		})
	}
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
	return model.Block{
		BlockSummary: model.BlockSummary{
			Name:      d.Name,
			SiteCount: len(d.Sites),
			AppCount:  len(d.Apps),
			Active:    d.Active,
			Locked:    d.Locked,
			LockChars: d.LockChars,
			ExpiresAt: d.ExpiresAt,
			CreatedAt: d.CreatedAt,
		},
		Sites: nonNil(d.Sites),
		Apps:  nonNil(d.Apps),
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
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.db.CreateBlock(name)
}

// RemoveBlock deletes an inactive block.
func (s *Service) RemoveBlock(name string) error {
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
	return s.db.RemoveBlock(name)
}

// AddSites adds (normalized) domains to a block. If the block is active, the
// layers are reapplied immediately.
func (s *Service) AddSites(name string, domains []string) error {
	norm := normalizeDomains(domains)
	if len(norm) == 0 {
		return newErr(model.ErrInvalid, "no valid domain given")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.db.AddSites(name, norm); err != nil {
		return err
	}
	return s.reapplyIfActive(name)
}

// RemoveSites removes domains from a block. Allowed even on locked blocks
// (removing one site does not lift blocking for the rest).
func (s *Service) RemoveSites(name string, domains []string) error {
	norm := normalizeDomains(domains)
	if len(norm) == 0 {
		return newErr(model.ErrInvalid, "no valid domain given")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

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
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.db.AddApps(name, clean); err != nil {
		return err
	}
	return s.reapplyIfActive(name)
}

// RemoveApps removes process names from a block.
func (s *Service) RemoveApps(name string, apps []string) error {
	clean := trimNonEmpty(apps)
	if len(clean) == 0 {
		return newErr(model.ErrInvalid, "no process name given")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.db.RemoveApps(name, clean); err != nil {
		return err
	}
	return s.afterRemoval(name)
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
	if len(detail.Sites) == 0 && len(detail.Apps) == 0 {
		return newErr(model.ErrEmptyBlock,
			"block '%s' has no sites or apps configured. Add some with 'open-turkey block add-site' or 'open-turkey block add-app'", name)
	}
	if detail.Active {
		return newErr(model.ErrAlreadyActive, "block '%s' is already active", name)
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
		return newErr(model.ErrNotActive, "block '%s' is not active", name)
	}
	if detail.Locked {
		return newErr(model.ErrLocked, "block '%s' is locked. Use 'open-turkey unlock' first", name)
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
			"invalid challenge for block '%s'", name)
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
		return nil, newErr(model.ErrNotActive, "block '%s' is not active", name)
	}
	if !detail.Locked {
		return nil, newErr(model.ErrNotLocked,
			"block '%s' is not locked. Use 'open-turkey stop' to deactivate it", name)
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

	var domains, apps []string
	for _, b := range active {
		domains = append(domains, b.Sites...)
		apps = append(apps, b.Apps...)
	}
	return events, s.enf.Ensure(domains, apps)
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
	domains, err := s.db.GetAllBlockedDomains()
	if err != nil {
		return err
	}
	apps, err := s.db.GetAllBlockedApps()
	if err != nil {
		return err
	}
	active, err := s.db.GetActiveBlocks()
	if err != nil {
		return err
	}
	if len(active) == 0 {
		return s.enf.Clear()
	}
	return s.enf.Apply(domains, apps)
}

func (s *Service) reapplyIfActive(name string) error {
	active, err := s.db.IsBlockActive(name)
	if err != nil || !active {
		return err
	}
	return s.reapply()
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
	if len(detail.Sites) == 0 && len(detail.Apps) == 0 {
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
