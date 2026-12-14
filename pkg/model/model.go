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
	Name      string     `json:"name"`
	SiteCount int        `json:"siteCount"`
	AppCount  int        `json:"appCount"`
	Active    bool       `json:"active"`
	Locked    bool       `json:"locked"`
	LockChars int        `json:"lockChars"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
	CreatedAt string     `json:"createdAt"`
}

// Block holds all of a block's details, including the full lists.
type Block struct {
	BlockSummary
	Sites []string `json:"sites"`
	Apps  []string `json:"apps"`
}

// Status is a snapshot of all blocks.
type Status struct {
	Blocks []BlockSummary `json:"blocks"`
	Now    time.Time      `json:"now"`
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
