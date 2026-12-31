// Package model defines the types shared by the core (internal/core), the
// daemon API (internal/api), the public client (pkg/client) and the GUI.
//
// It lives in pkg/ (not internal/) because the GUI is a separate Go module
// (it needs CGo for Wails) and external modules cannot import internal/
// packages. This package depends only on the standard library.
package model

import "time"

// BlockSummary is the condensed view of a block (used in listings and status).
type BlockSummary struct {
	Name      string `json:"name"`
	SiteCount int    `json:"siteCount"`
	AppCount  int    `json:"appCount"`
	// YouTubeCount is how many YouTube rules (YouTubeRules) the block has.
	YouTubeCount int        `json:"youtubeCount"`
	Active       bool       `json:"active"`
	Locked       bool       `json:"locked"`
	LockChars    int        `json:"lockChars"`
	ExpiresAt    *time.Time `json:"expiresAt,omitempty"`
	CreatedAt    string     `json:"createdAt"`
}

// Block holds all of a block's details, including the full lists.
type Block struct {
	BlockSummary
	Sites []string `json:"sites"`
	Apps  []string `json:"apps"`
	// YouTube lists the YouTube parts the block hides while active.
	YouTube []string `json:"youtube"`
	// ScheduleLocked: the block has a locked schedule, so nothing can be
	// removed from it (and it can't be deleted) until that schedule is
	// removed, which takes the typing challenge.
	ScheduleLocked bool `json:"scheduleLocked,omitempty"`
}

// Status is a snapshot of all blocks.
type Status struct {
	Blocks []BlockSummary `json:"blocks"`
	Now    time.Time      `json:"now"`
	// Filter is the YouTube filter's state. Only the daemon fills it in
	// (the filter runs inside the daemon).
	Filter *FilterStatus `json:"filter,omitempty"`
	// Redirect is where blocked websites lead, and whether that is working.
	Redirect *RedirectStatus `json:"redirect,omitempty"`
}

// RedirectConfig says where the browser goes when a blocked website is
// opened. With no URLs, blocked websites just don't load.
type RedirectConfig struct {
	URLs []string `json:"urls"`
	// Random picks a random URL each time instead of going down the list.
	Random bool `json:"random"`
}

// RedirectState describes the redirect server running inside the daemon.
type RedirectState struct {
	// Active: blocked websites are being redirected right now.
	Active bool `json:"active"`
	// Error explains why the redirect could not be switched on.
	Error string `json:"error,omitempty"`
}

// RedirectStatus is the redirect's settings and state. The state is only
// known to the daemon (elsewhere it is empty).
type RedirectStatus struct {
	RedirectConfig
	RedirectState
	// Skipped are the URLs left out for now because an active block covers them.
	Skipped []string `json:"skipped"`
}

// RedirectRandomRequest switches random order on or off.
type RedirectRandomRequest struct {
	Random bool `json:"random"`
}

// YouTube rules: the parts of YouTube a block can hide. While a block with
// rules is active, the daemon's YouTube filter hides the union of the rules
// of every active block.
const (
	// YTHome hides the home page feed.
	YTHome = "home"
	// YTShorts hides Shorts everywhere and opens /shorts/ links as normal videos.
	YTShorts = "shorts"
	// YTRelated hides suggestions next to and after a video, end screens,
	// and stops autoplay from jumping to a suggestion.
	YTRelated = "related"
	// YTSubscriptions hides the subscriptions feed.
	YTSubscriptions = "subscriptions"
	// YTExplore hides Explore, Trending and the other algorithmic feeds.
	YTExplore = "explore"
	// YTSearch hides the recommendation shelves mixed into search results.
	YTSearch = "search"
	// YTComments hides comments.
	YTComments = "comments"
)

// YouTubeBlock is the built-in block behind the standalone YouTube blocker
// (the GUI's YouTube page, "open-turkey youtube …"). It exists in every
// database, holds only YouTube rules, can't be removed or renamed, and has
// everything a block has: start, timer, lock (typing challenge), schedules.
// Names starting with ':' are reserved, so it can't clash with a user block.
const YouTubeBlock = ":youtube"

// IsBuiltinBlock reports whether name is a reserved, built-in block.
func IsBuiltinBlock(name string) bool { return len(name) > 0 && name[0] == ':' }

// DisplayName is how a block is shown to people.
func DisplayName(name string) string {
	if name == YouTubeBlock {
		return "YouTube"
	}
	return name
}

// YouTubeRules lists every YouTube rule, in display order.
var YouTubeRules = []string{YTHome, YTShorts, YTRelated, YTSubscriptions, YTExplore, YTSearch, YTComments}

// IsYouTubeRule reports whether r is a known YouTube rule.
func IsYouTubeRule(r string) bool {
	for _, k := range YouTubeRules {
		if k == r {
			return true
		}
	}
	return false
}

// FilterStatus describes the YouTube filter running inside the daemon.
type FilterStatus struct {
	// Active: YouTube is currently routed through the filter.
	Active bool `json:"active"`
	// Rules are the rules being applied (union of the active blocks).
	Rules []string `json:"rules"`
	// FullyBlocked: an active block lists youtube.com as a website, so
	// YouTube is blocked outright and the filter stays off.
	FullyBlocked bool `json:"fullyBlocked,omitempty"`
	// Error explains why the filter could not be switched on.
	Error string `json:"error,omitempty"`
}

// Schedule is a recurring window during which a block is activated automatically.
//
// Days is a bitmask: bit 0 = Monday, bit 1 = Tuesday, ..., bit 6 = Sunday.
// StartMin and EndMin are minutes since midnight (local time). If EndMin is
// less than or equal to StartMin, the window crosses midnight and ends the
// next day (e.g. 22:00 → 06:00).
type Schedule struct {
	ID        int64  `json:"id"`
	Block     string `json:"block"`
	Days      int    `json:"days"`
	StartMin  int    `json:"startMin"`
	EndMin    int    `json:"endMin"`
	Locked    bool   `json:"locked"`
	LockChars int    `json:"lockChars"`
}

// Weekday masks for Schedule.Days.
const (
	Monday = 1 << iota
	Tuesday
	Wednesday
	Thursday
	Friday
	Saturday
	Sunday

	Weekdays = Monday | Tuesday | Wednesday | Thursday | Friday
	Weekend  = Saturday | Sunday
	AllDays  = Weekdays | Weekend
)

// StartRequest holds the options for activating a block.
// DurationSec = 0 means "until deactivated manually".
type StartRequest struct {
	Lock        bool `json:"lock"`
	LockChars   int  `json:"lockChars"`
	DurationSec int  `json:"durationSec"`
}

// ListRequest carries a list of domains or process names.
type ListRequest struct {
	Items []string `json:"items"`
}

// CreateBlockRequest creates a new block.
type CreateBlockRequest struct {
	Name string `json:"name"`
}

// Challenge is a typing challenge issued by the daemon to unlock a block.
type Challenge struct {
	ID        string    `json:"id"`
	Text      string    `json:"text"`
	Length    int       `json:"length"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// UnlockRequest submits the typed text for the challenge identified by ID.
type UnlockRequest struct {
	ID    string `json:"id"`
	Input string `json:"input"`
}

// UnlockResult describes the outcome of a challenge verification.
// Position is 1-based and only set when a character mismatches.
type UnlockResult struct {
	OK          bool   `json:"ok"`
	Position    int    `json:"position,omitempty"`
	Expected    string `json:"expected,omitempty"`
	Got         string `json:"got,omitempty"`
	TypedLen    int    `json:"typedLen"`
	RequiredLen int    `json:"requiredLen"`
}

// ErrorCode classifies API errors so clients (like the GUI) can show their
// own messages without depending on the message text.
type ErrorCode string

const (
	ErrNotFound        ErrorCode = "not_found"
	ErrAlreadyExists   ErrorCode = "already_exists"
	ErrAlreadyActive   ErrorCode = "already_active"
	ErrNotActive       ErrorCode = "not_active"
	ErrLocked          ErrorCode = "locked"
	ErrNotLocked       ErrorCode = "not_locked"
	ErrEmptyBlock      ErrorCode = "empty_block"
	ErrBlockActive     ErrorCode = "block_active"
	ErrInvalid         ErrorCode = "invalid"
	ErrUnsafeAppName   ErrorCode = "unsafe_app_name"
	ErrChallengeFailed ErrorCode = "challenge_failed"
	ErrInternal        ErrorCode = "internal"
)

// APIError is the JSON body of an error response.
type APIError struct {
	Code    ErrorCode `json:"code"`
	Message string    `json:"message"`
}
