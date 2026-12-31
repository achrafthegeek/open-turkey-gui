// Package db provides the SQLite data-access layer for Open Turkey.
//
// We use the "modernc.org/sqlite" driver because it is a pure Go
// implementation: it needs neither CGo nor C libraries installed on the
// system. That makes cross-compiling and distributing the final binary easy.
package db

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	// Pure Go SQLite driver. The blank import (_) means we never call this
	// package directly — importing it registers it as a database/sql driver.
	// This is a common Go pattern.
	_ "modernc.org/sqlite"
)

// DefaultDBPath is the default location of the database file.
// /var/lib/ is the standard Linux directory for persistent application data
// (per the Filesystem Hierarchy Standard — FHS).
const DefaultDBPath = "/var/lib/open-turkey/open-turkey.db"

// timeFormat is the format used to store timestamps (always in UTC) in the
// TEXT columns we added (expires_at). It sorts lexicographically, so "<="
// comparisons in SQL work correctly.
const timeFormat = "2006-01-02 15:04:05"

// --------------------------------------------------------------------------
// Classified errors
// --------------------------------------------------------------------------

// ErrNotFound and ErrConflict let the upper layers (core, API) classify
// errors with errors.Is without depending on the message text.
var (
	ErrNotFound = errors.New("not found")
	ErrConflict = errors.New("conflict")
)

// kindError keeps the original, user-facing message (printed by the CLI)
// and exposes the category via Unwrap().
type kindError struct {
	kind error
	msg  string
}

func (e *kindError) Error() string { return e.msg }
func (e *kindError) Unwrap() error { return e.kind }

func notFoundf(format string, args ...any) error {
	return &kindError{kind: ErrNotFound, msg: fmt.Sprintf(format, args...)}
}

func conflictf(format string, args ...any) error {
	return &kindError{kind: ErrConflict, msg: fmt.Sprintf(format, args...)}
}

// --------------------------------------------------------------------------
// Types — the data that flows between the database and the app
// --------------------------------------------------------------------------

// DB wraps the database connection.
// We wrap it instead of exposing *sql.DB directly to control which
// operations are allowed and keep the public interface clean.
type DB struct {
	conn *sql.DB
}

// Block represents a block in the overview listing.
// SiteCount and AppCount avoid loading every domain/app just to count them.
type Block struct {
	ID        int
	Name      string
	SiteCount int
	AppCount  int
	// YouTubeCount is the number of YouTube rules (see model.YouTubeRules).
	YouTubeCount int
	CreatedAt    string
	Active       bool
	Locked       bool
	LockChars    int
	ExpiresAt    *time.Time
}

// BlockDetail holds everything about a single block, including the full
// lists of blocked sites and apps.
type BlockDetail struct {
	ID        int
	Name      string
	Sites     []string
	Apps      []string
	YouTube   []string // YouTube rules (see model.YouTubeRules)
	Active    bool
	Locked    bool
	LockChars int
	ExpiresAt *time.Time // nil = no deadline (active until manually stopped)
	CreatedAt string
}

// ActiveBlockDetail represents a currently active block.
// The daemon uses it to know what to block.
type ActiveBlockDetail struct {
	BlockName string
	Sites     []string
	Apps      []string
	YouTube   []string
	Locked    bool
	LockChars int
	ExpiresAt *time.Time
}

// Schedule is a recurring window during which a block is activated
// automatically. See model.Schedule for the semantics of Days/StartMin/EndMin.
type Schedule struct {
	ID        int64
	BlockName string
	Days      int
	StartMin  int
	EndMin    int
	Locked    bool
	LockChars int
	LastFired string // key of the last fired window (prevents re-activating after an unlock)
}

// --------------------------------------------------------------------------
// Migrations (database schema)
// --------------------------------------------------------------------------

// migrations holds the SQL that creates the base tables.
// Everything lives in a single string because it is simple and direct.
//
// Schema design decisions:
//   - blocks: the central table. "name" is UNIQUE to prevent duplicate blocks.
//   - sites: domains belonging to a block. ON DELETE CASCADE ensures that
//     deleting a block automatically removes its sites.
//   - apps: processes belonging to a block. Same CASCADE logic.
//   - active_blocks: records which blocks are currently active.
//     "locked" indicates the user locked the block (it can't be stopped easily).
//     "lock_chars" stores how many random characters the user must type to
//     unlock it (a friction mechanism against impulsive deactivation).
//     block_id is UNIQUE because a block can only be active once.
const migrations = `
CREATE TABLE IF NOT EXISTS blocks (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    name       TEXT UNIQUE NOT NULL,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS sites (
    id       INTEGER PRIMARY KEY AUTOINCREMENT,
    block_id INTEGER NOT NULL,
    domain   TEXT NOT NULL,
    FOREIGN KEY (block_id) REFERENCES blocks(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS apps (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    block_id     INTEGER NOT NULL,
    process_name TEXT NOT NULL,
    FOREIGN KEY (block_id) REFERENCES blocks(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS active_blocks (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    block_id     INTEGER UNIQUE NOT NULL,
    locked       BOOLEAN NOT NULL DEFAULT 0,
    lock_chars   INTEGER NOT NULL DEFAULT 0,
    activated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (block_id) REFERENCES blocks(id) ON DELETE CASCADE
);
`

// --------------------------------------------------------------------------
// Opening and closing the database
// --------------------------------------------------------------------------

// OpenDB opens (or creates) the SQLite database at the given path.
//
// Important steps performed here:
//  1. Open the connection with the "sqlite" driver (registered by modernc.org/sqlite).
//  2. Enable foreign keys — SQLite does NOT enforce foreign keys by default!
//     Without this PRAGMA, ON DELETE CASCADE would not work.
//  3. Enable WAL (Write-Ahead Logging) mode — this allows concurrent reads
//     and writes without locking. It is much better than the default
//     (rollback journal) mode for apps that read and write at the same time
//     (e.g. daemon + CLI).
//  4. Run the migrations to make sure the tables exist.
func OpenDB(dbPath string) (*DB, error) {
	// "sqlite" is the driver name registered by modernc.org/sqlite.
	// dbPath is the path of the .db file on disk.
	conn, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("failed to open database at '%s': %w", dbPath, err)
	}

	// Check that the connection actually works.
	// sql.Open() doesn't really connect — it only validates its arguments.
	// Ping() forces a real connection.
	if err := conn.Ping(); err != nil {
		conn.Close()
		return nil, fmt.Errorf("failed to connect to database: %w", err)
	}

	// Enable foreign keys. Without this, SQLite ignores FOREIGN KEY and
	// CASCADE does nothing. This is one of SQLite's most common gotchas.
	if _, err := conn.Exec("PRAGMA foreign_keys = ON"); err != nil {
		conn.Close()
		return nil, fmt.Errorf("failed to enable foreign keys: %w", err)
	}

	// WAL (Write-Ahead Logging) lets reads proceed while a write is in
	// progress. In the default (rollback journal) mode, the database is
	// locked entirely during writes.
	if _, err := conn.Exec("PRAGMA journal_mode = WAL"); err != nil {
		conn.Close()
		return nil, fmt.Errorf("failed to enable WAL mode: %w", err)
	}

	// Run the migrations to create the tables if they don't exist.
	// "IF NOT EXISTS" makes running this multiple times safe (idempotent).
	if _, err := conn.Exec(migrations); err != nil {
		conn.Close()
		return nil, fmt.Errorf("failed to create database tables: %w", err)
	}

	d := &DB{conn: conn}
	if err := d.migrate(); err != nil {
		conn.Close()
		return nil, err
	}

	return d, nil
}

// Close closes the database connection.
// Always call Close() when you are done with the database (defer db.Close()).
func (d *DB) Close() error {
	if err := d.conn.Close(); err != nil {
		return fmt.Errorf("failed to close database: %w", err)
	}
	return nil
}

// --------------------------------------------------------------------------
// Block CRUD
// --------------------------------------------------------------------------

// CreateBlock creates a new block with the given name.
// The name must be unique — if it already exists, the database returns an error.
func (d *DB) CreateBlock(name string) error {
	_, err := d.conn.Exec("INSERT INTO blocks (name) VALUES (?)", name)
	if err != nil {
		// Turn a UNIQUE constraint violation into a clearer message.
		if strings.Contains(err.Error(), "UNIQUE") {
			return conflictf("a block named '%s' already exists", name)
		}
		return fmt.Errorf("failed to create block '%s': %w", name, err)
	}
	return nil
}

// AddSites adds a list of domains to an existing block.
//
// A transaction (tx) ensures that either ALL domains are inserted or NONE
// are. This avoids inconsistent state — e.g. if the third domain fails, the
// first two are rolled back.
func (d *DB) AddSites(blockName string, domains []string) error {
	// First, look up the block ID by name.
	blockID, err := d.getBlockID(blockName)
	if err != nil {
		return err
	}

	tx, err := d.conn.Begin()
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	// defer tx.Rollback() is safe even after tx.Commit() has been called:
	// if Commit() succeeded, Rollback() is simply a no-op.
	defer tx.Rollback()

	// Prepare the statement once and reuse it for every domain, which is
	// more efficient than running a separate INSERT for each one.
	stmt, err := tx.Prepare("INSERT INTO sites (block_id, domain) VALUES (?, ?)")
	if err != nil {
		return fmt.Errorf("failed to prepare site insert: %w", err)
	}
	defer stmt.Close()

	for _, domain := range domains {
		if _, err := stmt.Exec(blockID, domain); err != nil {
			return fmt.Errorf("failed to add domain '%s' to block '%s': %w", domain, blockName, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to save sites for block '%s': %w", blockName, err)
	}

	return nil
}

// AddApps adds a list of process names to an existing block.
// The logic mirrors AddSites — a transaction is used for the same reason.
func (d *DB) AddApps(blockName string, processNames []string) error {
	blockID, err := d.getBlockID(blockName)
	if err != nil {
		return err
	}

	tx, err := d.conn.Begin()
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare("INSERT INTO apps (block_id, process_name) VALUES (?, ?)")
	if err != nil {
		return fmt.Errorf("failed to prepare app insert: %w", err)
	}
	defer stmt.Close()

	for _, name := range processNames {
		if _, err := stmt.Exec(blockID, name); err != nil {
			return fmt.Errorf("failed to add process '%s' to block '%s': %w", name, blockName, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to save apps for block '%s': %w", blockName, err)
	}

	return nil
}

// RemoveSites removes a list of domains from an existing block.
//
// The whole operation runs in a transaction: if any domain is not in the
// block, a not-found error is returned and nothing is removed.
func (d *DB) RemoveSites(blockName string, domains []string) error {
	blockID, err := d.getBlockID(blockName)
	if err != nil {
		return err
	}

	tx, err := d.conn.Begin()
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare("DELETE FROM sites WHERE block_id = ? AND domain = ?")
	if err != nil {
		return fmt.Errorf("failed to prepare site removal: %w", err)
	}
	defer stmt.Close()

	for _, domain := range domains {
		result, err := stmt.Exec(blockID, domain)
		if err != nil {
			return fmt.Errorf("failed to remove domain '%s' from block '%s': %w", domain, blockName, err)
		}
		rowsAffected, err := result.RowsAffected()
		if err != nil {
			return fmt.Errorf("failed to verify removal of domain '%s': %w", domain, err)
		}
		if rowsAffected == 0 {
			return notFoundf("domain '%s' not found in block '%s'", domain, blockName)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to save site removal for block '%s': %w", blockName, err)
	}

	return nil
}

// RemoveApps removes a list of process names from an existing block.
//
// The whole operation runs in a transaction: if any process is not in the
// block, a not-found error is returned and nothing is removed.
func (d *DB) RemoveApps(blockName string, processNames []string) error {
	blockID, err := d.getBlockID(blockName)
	if err != nil {
		return err
	}

	tx, err := d.conn.Begin()
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare("DELETE FROM apps WHERE block_id = ? AND process_name = ?")
	if err != nil {
		return fmt.Errorf("failed to prepare app removal: %w", err)
	}
	defer stmt.Close()

	for _, name := range processNames {
		result, err := stmt.Exec(blockID, name)
		if err != nil {
			return fmt.Errorf("failed to remove process '%s' from block '%s': %w", name, blockName, err)
		}
		rowsAffected, err := result.RowsAffected()
		if err != nil {
			return fmt.Errorf("failed to verify removal of process '%s': %w", name, err)
		}
		if rowsAffected == 0 {
			return notFoundf("process '%s' not found in block '%s'", name, blockName)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to save app removal for block '%s': %w", blockName, err)
	}

	return nil
}

// ListBlocks returns every block along with its site and app counts.
//
// LEFT JOIN + COUNT(DISTINCT ...) fetches everything in a single query.
// LEFT JOIN makes blocks without sites or apps show up too (with count 0).
// DISTINCT prevents double counting caused by the multiple joins.
func (d *DB) ListBlocks() ([]Block, error) {
	query := `
		SELECT
			b.id,
			b.name,
			COUNT(DISTINCT s.id) AS site_count,
			COUNT(DISTINCT a.id) AS app_count,
			COUNT(DISTINCT y.id) AS youtube_count,
			b.created_at,
			CASE WHEN ab.id IS NOT NULL THEN 1 ELSE 0 END AS active,
			COALESCE(ab.locked, 0) AS locked,
			COALESCE(ab.lock_chars, 0) AS lock_chars,
			ab.expires_at
		FROM blocks b
		LEFT JOIN sites s ON s.block_id = b.id
		LEFT JOIN apps  a ON a.block_id = b.id
		LEFT JOIN youtube_rules y ON y.block_id = b.id
		LEFT JOIN active_blocks ab ON ab.block_id = b.id
		GROUP BY b.id
		ORDER BY b.name
	`

	rows, err := d.conn.Query(query)
	if err != nil {
		return nil, fmt.Errorf("failed to list blocks: %w", err)
	}
	// defer rows.Close() is required to release the cursor's resources.
	// Without it, the connection can stay "stuck" and cause deadlocks.
	defer rows.Close()

	var blocks []Block
	for rows.Next() {
		var b Block
		if err := rows.Scan(&b.ID, &b.Name, &b.SiteCount, &b.AppCount, &b.YouTubeCount, &b.CreatedAt,
			&b.Active, &b.Locked, &b.LockChars, scanTime(&b.ExpiresAt)); err != nil {
			return nil, fmt.Errorf("failed to read block row: %w", err)
		}
		blocks = append(blocks, b)
	}

	// rows.Err() reports any error that happened during iteration, which
	// rows.Next() alone doesn't surface (I/O errors, etc.).
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to iterate blocks: %w", err)
	}

	return blocks, nil
}

// GetBlock returns the full details of a block: sites, apps, activation state.
func (d *DB) GetBlock(name string) (*BlockDetail, error) {
	// Fetch the block's basic data plus activation info (if any).
	// LEFT JOIN with active_blocks because the block may not be active.
	var detail BlockDetail
	err := d.conn.QueryRow(`
		SELECT
			b.id,
			b.name,
			b.created_at,
			CASE WHEN ab.id IS NOT NULL THEN 1 ELSE 0 END AS active,
			COALESCE(ab.locked, 0) AS locked,
			COALESCE(ab.lock_chars, 0) AS lock_chars,
			ab.expires_at
		FROM blocks b
		LEFT JOIN active_blocks ab ON ab.block_id = b.id
		WHERE b.name = ?
	`, name).Scan(
		&detail.ID,
		&detail.Name,
		&detail.CreatedAt,
		&detail.Active,
		&detail.Locked,
		&detail.LockChars,
		scanTime(&detail.ExpiresAt),
	)
	if err == sql.ErrNoRows {
		return nil, notFoundf("block '%s' not found", name)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to look up block '%s': %w", name, err)
	}

	detail.Sites, err = d.getBlockSites(detail.ID)
	if err != nil {
		return nil, err
	}

	detail.Apps, err = d.getBlockApps(detail.ID)
	if err != nil {
		return nil, err
	}

	detail.YouTube, err = d.getBlockYouTube(detail.ID)
	if err != nil {
		return nil, err
	}

	return &detail, nil
}

// RemoveBlock deletes a block by name.
// Removing an active block is refused — the user must stop it first. This
// prevents accidental removal while the block is in effect.
func (d *DB) RemoveBlock(name string) error {
	active, err := d.IsBlockActive(name)
	if err != nil {
		return err
	}
	if active {
		return conflictf("cannot remove block '%s' because it is active. Stop it first", name)
	}

	result, err := d.conn.Exec("DELETE FROM blocks WHERE name = ?", name)
	if err != nil {
		return fmt.Errorf("failed to remove block '%s': %w", name, err)
	}

	// Check whether a row was actually deleted.
	// RowsAffected() == 0 means the block didn't exist.
	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to verify removal of block '%s': %w", name, err)
	}
	if rowsAffected == 0 {
		return notFoundf("block '%s' not found", name)
	}

	return nil
}

// --------------------------------------------------------------------------
// Activating and deactivating blocks
// --------------------------------------------------------------------------

// ActivateBlock marks a block as active, so the daemon starts blocking its
// sites and apps.
//
// Parameters:
//   - locked: if true, the block cannot be deactivated easily.
//   - lockChars: how many random characters the user must type to unlock.
//     More characters means more friction to deactivate.
//   - expiresAt: when the daemon should deactivate the block automatically.
//     nil = no deadline.
func (d *DB) ActivateBlock(name string, locked bool, lockChars int, expiresAt *time.Time) error {
	blockID, err := d.getBlockID(name)
	if err != nil {
		return err
	}

	_, err = d.conn.Exec(
		"INSERT INTO active_blocks (block_id, locked, lock_chars, expires_at) VALUES (?, ?, ?, ?)",
		blockID, locked, lockChars, formatTime(expiresAt),
	)
	if err != nil {
		// If the block is already active, the UNIQUE block_id constraint fails.
		if strings.Contains(err.Error(), "UNIQUE") {
			return conflictf("block '%s' is already active", name)
		}
		return fmt.Errorf("failed to activate block '%s': %w", name, err)
	}

	return nil
}

// DeactivateBlock removes the block from the active blocks table.
// Returns an error if the block is not active.
func (d *DB) DeactivateBlock(name string) error {
	blockID, err := d.getBlockID(name)
	if err != nil {
		return err
	}

	result, err := d.conn.Exec("DELETE FROM active_blocks WHERE block_id = ?", blockID)
	if err != nil {
		return fmt.Errorf("failed to deactivate block '%s': %w", name, err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to verify deactivation of block '%s': %w", name, err)
	}
	if rowsAffected == 0 {
		return conflictf("block '%s' is not active", name)
	}

	return nil
}

// IsBlockActive reports whether a block is currently active.
func (d *DB) IsBlockActive(name string) (bool, error) {
	var count int
	err := d.conn.QueryRow(`
		SELECT COUNT(*) FROM active_blocks ab
		JOIN blocks b ON b.id = ab.block_id
		WHERE b.name = ?
	`, name).Scan(&count)
	if err != nil {
		return false, fmt.Errorf("failed to check whether block '%s' is active: %w", name, err)
	}
	return count > 0, nil
}

// IsBlockLocked reports whether an active block is locked.
// If the block is not active, it returns false (not locked).
func (d *DB) IsBlockLocked(name string) (bool, error) {
	var locked bool
	err := d.conn.QueryRow(`
		SELECT COALESCE(ab.locked, 0) FROM active_blocks ab
		JOIN blocks b ON b.id = ab.block_id
		WHERE b.name = ?
	`, name).Scan(&locked)
	if err == sql.ErrNoRows {
		// Not active means not locked.
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("failed to check whether block '%s' is locked: %w", name, err)
	}
	return locked, nil
}

// --------------------------------------------------------------------------
// Daemon queries (active blocks)
// --------------------------------------------------------------------------

// GetActiveBlocks returns every active block with its sites and apps.
// The daemon uses it to know what to block.
func (d *DB) GetActiveBlocks() ([]ActiveBlockDetail, error) {
	rows, err := d.conn.Query(`
		SELECT b.id, b.name, ab.locked, ab.lock_chars, ab.expires_at
		FROM active_blocks ab
		JOIN blocks b ON b.id = ab.block_id
	`)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch active blocks: %w", err)
	}
	defer rows.Close()

	var activeBlocks []ActiveBlockDetail
	for rows.Next() {
		var blockID int
		var abd ActiveBlockDetail

		if err := rows.Scan(&blockID, &abd.BlockName, &abd.Locked, &abd.LockChars, scanTime(&abd.ExpiresAt)); err != nil {
			return nil, fmt.Errorf("failed to read active block: %w", err)
		}

		// For each active block, fetch its sites and apps.
		abd.Sites, err = d.getBlockSites(blockID)
		if err != nil {
			return nil, err
		}

		abd.Apps, err = d.getBlockApps(blockID)
		if err != nil {
			return nil, err
		}

		abd.YouTube, err = d.getBlockYouTube(blockID)
		if err != nil {
			return nil, err
		}

		activeBlocks = append(activeBlocks, abd)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to iterate active blocks: %w", err)
	}

	return activeBlocks, nil
}

// GetAllBlockedDomains returns every domain from every active block.
// The daemon uses it to update /etc/hosts and the firewall.
// The list is flat because the daemon doesn't need to know which block each
// domain belongs to — only the complete list.
func (d *DB) GetAllBlockedDomains() ([]string, error) {
	rows, err := d.conn.Query(`
		SELECT DISTINCT s.domain
		FROM sites s
		JOIN active_blocks ab ON ab.block_id = s.block_id
		ORDER BY s.domain
	`)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch blocked domains: %w", err)
	}
	defer rows.Close()

	var domains []string
	for rows.Next() {
		var domain string
		if err := rows.Scan(&domain); err != nil {
			return nil, fmt.Errorf("failed to read blocked domain: %w", err)
		}
		domains = append(domains, domain)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to iterate blocked domains: %w", err)
	}

	return domains, nil
}

// GetAllBlockedApps returns every process name from every active block.
// The daemon uses it to kill the processes the user wants blocked.
func (d *DB) GetAllBlockedApps() ([]string, error) {
	rows, err := d.conn.Query(`
		SELECT DISTINCT a.process_name
		FROM apps a
		JOIN active_blocks ab ON ab.block_id = a.block_id
		ORDER BY a.process_name
	`)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch blocked apps: %w", err)
	}
	defer rows.Close()

	var apps []string
	for rows.Next() {
		var app string
		if err := rows.Scan(&app); err != nil {
			return nil, fmt.Errorf("failed to read blocked app: %w", err)
		}
		apps = append(apps, app)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to iterate blocked apps: %w", err)
	}

	return apps, nil
}

// DeactivateExpired deactivates every block whose deadline (expires_at) has
// passed. Returns the names of the deactivated blocks. Called by the daemon
// on every cycle.
func (d *DB) DeactivateExpired(now time.Time) ([]string, error) {
	cutoff := now.UTC().Format(timeFormat)

	rows, err := d.conn.Query(`
		SELECT b.name FROM active_blocks ab
		JOIN blocks b ON b.id = ab.block_id
		WHERE ab.expires_at IS NOT NULL AND ab.expires_at <= ?
	`, cutoff)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch expired blocks: %w", err)
	}
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return nil, fmt.Errorf("failed to read expired block: %w", err)
		}
		names = append(names, n)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to iterate expired blocks: %w", err)
	}
	if len(names) == 0 {
		return nil, nil
	}

	if _, err := d.conn.Exec(
		"DELETE FROM active_blocks WHERE expires_at IS NOT NULL AND expires_at <= ?", cutoff,
	); err != nil {
		return nil, fmt.Errorf("failed to deactivate expired blocks: %w", err)
	}
	return names, nil
}

// ExtendExpiry pushes an active block's deadline out to "until" if the
// current deadline is earlier. Blocks without a deadline (expires_at NULL)
// are left untouched — they already stay active indefinitely. Returns true
// if anything changed.
func (d *DB) ExtendExpiry(name string, until time.Time) (bool, error) {
	blockID, err := d.getBlockID(name)
	if err != nil {
		return false, err
	}
	t := until.UTC().Format(timeFormat)
	res, err := d.conn.Exec(`
		UPDATE active_blocks SET expires_at = ?
		WHERE block_id = ? AND expires_at IS NOT NULL AND expires_at < ?
	`, t, blockID, t)
	if err != nil {
		return false, fmt.Errorf("failed to extend deadline of block '%s': %w", name, err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// --------------------------------------------------------------------------
// Schedules
// --------------------------------------------------------------------------

// CreateSchedule creates a schedule for the given block and returns its ID.
func (d *DB) CreateSchedule(s Schedule) (int64, error) {
	blockID, err := d.getBlockID(s.BlockName)
	if err != nil {
		return 0, err
	}
	res, err := d.conn.Exec(`
		INSERT INTO schedules (block_id, days, start_min, end_min, locked, lock_chars)
		VALUES (?, ?, ?, ?, ?, ?)
	`, blockID, s.Days, s.StartMin, s.EndMin, s.Locked, s.LockChars)
	if err != nil {
		return 0, fmt.Errorf("failed to create schedule: %w", err)
	}
	return res.LastInsertId()
}

// ListSchedules returns every schedule, ordered by block and start time.
func (d *DB) ListSchedules() ([]Schedule, error) {
	rows, err := d.conn.Query(`
		SELECT s.id, b.name, s.days, s.start_min, s.end_min, s.locked, s.lock_chars,
		       COALESCE(s.last_fired, '')
		FROM schedules s
		JOIN blocks b ON b.id = s.block_id
		ORDER BY b.name, s.start_min, s.id
	`)
	if err != nil {
		return nil, fmt.Errorf("failed to list schedules: %w", err)
	}
	defer rows.Close()

	var out []Schedule
	for rows.Next() {
		var s Schedule
		if err := rows.Scan(&s.ID, &s.BlockName, &s.Days, &s.StartMin, &s.EndMin,
			&s.Locked, &s.LockChars, &s.LastFired); err != nil {
			return nil, fmt.Errorf("failed to read schedule: %w", err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to iterate schedules: %w", err)
	}
	return out, nil
}

// GetSchedule returns one schedule by ID.
func (d *DB) GetSchedule(id int64) (Schedule, error) {
	var s Schedule
	err := d.conn.QueryRow(`
		SELECT s.id, b.name, s.days, s.start_min, s.end_min, s.locked, s.lock_chars,
		       COALESCE(s.last_fired, '')
		FROM schedules s
		JOIN blocks b ON b.id = s.block_id
		WHERE s.id = ?
	`, id).Scan(&s.ID, &s.BlockName, &s.Days, &s.StartMin, &s.EndMin,
		&s.Locked, &s.LockChars, &s.LastFired)
	if errors.Is(err, sql.ErrNoRows) {
		return Schedule{}, notFoundf("schedule %d not found", id)
	}
	if err != nil {
		return Schedule{}, fmt.Errorf("failed to read schedule %d: %w", id, err)
	}
	return s, nil
}

// HasLockedSchedule reports whether the block has at least one locked schedule.
func (d *DB) HasLockedSchedule(name string) (bool, error) {
	var n int
	err := d.conn.QueryRow(`
		SELECT COUNT(*) FROM schedules s
		JOIN blocks b ON b.id = s.block_id
		WHERE b.name = ? AND s.locked
	`, name).Scan(&n)
	if err != nil {
		return false, fmt.Errorf("failed to read schedules of block '%s': %w", name, err)
	}
	return n > 0, nil
}

// DeleteSchedule removes a schedule by ID.
func (d *DB) DeleteSchedule(id int64) error {
	res, err := d.conn.Exec("DELETE FROM schedules WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("failed to remove schedule %d: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return notFoundf("schedule %d not found", id)
	}
	return nil
}

// SetScheduleLastFired records which window of the schedule has already fired.
func (d *DB) SetScheduleLastFired(id int64, key string) error {
	if _, err := d.conn.Exec("UPDATE schedules SET last_fired = ? WHERE id = ?", key, id); err != nil {
		return fmt.Errorf("failed to update schedule %d: %w", id, err)
	}
	return nil
}

// --------------------------------------------------------------------------
// Data maintenance
// --------------------------------------------------------------------------

// SiteRow is a row of the sites table (ID + domain).
type SiteRow struct {
	ID     int
	Domain string
}

// GetAllSitesRaw returns every site from every block (ID + domain).
// Used to migrate/normalize existing data.
func (d *DB) GetAllSitesRaw() ([]SiteRow, error) {
	rows, err := d.conn.Query("SELECT id, domain FROM sites")
	if err != nil {
		return nil, fmt.Errorf("failed to fetch sites: %w", err)
	}
	defer rows.Close()

	var sites []SiteRow
	for rows.Next() {
		var s SiteRow
		if err := rows.Scan(&s.ID, &s.Domain); err != nil {
			return nil, fmt.Errorf("failed to read site: %w", err)
		}
		sites = append(sites, s)
	}
	return sites, rows.Err()
}

// UpdateSiteDomain updates a site's domain by ID.
func (d *DB) UpdateSiteDomain(id int, domain string) error {
	_, err := d.conn.Exec("UPDATE sites SET domain = ? WHERE id = ?", domain, id)
	return err
}

// --------------------------------------------------------------------------
// Versioned migrations
// --------------------------------------------------------------------------

// migrate applies schema changes made after the initial version.
// PRAGMA user_version tracks what has already been applied: databases
// created before this mechanism existed have user_version = 0.
func (d *DB) migrate() error {
	var version int
	if err := d.conn.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("failed to read database version: %w", err)
	}

	if version < 1 {
		// v1: timers (expires_at) and schedules.
		has, err := d.hasColumn("active_blocks", "expires_at")
		if err != nil {
			return err
		}
		if !has {
			if _, err := d.conn.Exec("ALTER TABLE active_blocks ADD COLUMN expires_at TEXT"); err != nil {
				return fmt.Errorf("failed to add column expires_at: %w", err)
			}
		}
		if _, err := d.conn.Exec(`
			CREATE TABLE IF NOT EXISTS schedules (
			    id         INTEGER PRIMARY KEY AUTOINCREMENT,
			    block_id   INTEGER NOT NULL,
			    days       INTEGER NOT NULL,
			    start_min  INTEGER NOT NULL,
			    end_min    INTEGER NOT NULL,
			    locked     BOOLEAN NOT NULL DEFAULT 0,
			    lock_chars INTEGER NOT NULL DEFAULT 0,
			    last_fired TEXT,
			    FOREIGN KEY (block_id) REFERENCES blocks(id) ON DELETE CASCADE
			)
		`); err != nil {
			return fmt.Errorf("failed to create schedules table: %w", err)
		}
		if _, err := d.conn.Exec("PRAGMA user_version = 1"); err != nil {
			return fmt.Errorf("failed to write database version: %w", err)
		}
	}

	if version < 2 {
		// v2: YouTube rules (the parts of YouTube a block hides; see
		// model.YouTubeRules). UNIQUE so adding a rule twice is harmless.
		if _, err := d.conn.Exec(`
			CREATE TABLE IF NOT EXISTS youtube_rules (
			    id       INTEGER PRIMARY KEY AUTOINCREMENT,
			    block_id INTEGER NOT NULL,
			    rule     TEXT NOT NULL,
			    UNIQUE (block_id, rule),
			    FOREIGN KEY (block_id) REFERENCES blocks(id) ON DELETE CASCADE
			)
		`); err != nil {
			return fmt.Errorf("failed to create youtube_rules table: %w", err)
		}
		if _, err := d.conn.Exec("PRAGMA user_version = 2"); err != nil {
			return fmt.Errorf("failed to write database version: %w", err)
		}
	}

	if version < 3 {
		// v3: the built-in block behind the standalone YouTube blocker
		// (model.YouTubeBlock). Reserved names start with ':'.
		if _, err := d.conn.Exec("INSERT OR IGNORE INTO blocks (name) VALUES (':youtube')"); err != nil {
			return fmt.Errorf("failed to create the YouTube block: %w", err)
		}
		if _, err := d.conn.Exec("PRAGMA user_version = 3"); err != nil {
			return fmt.Errorf("failed to write database version: %w", err)
		}
	}

	if version < 4 {
		// v4: where blocked websites redirect to (model.RedirectConfig).
		// redirect_settings always holds exactly one row.
		if _, err := d.conn.Exec(`
			CREATE TABLE IF NOT EXISTS redirect_urls (
			    id  INTEGER PRIMARY KEY AUTOINCREMENT,
			    url TEXT UNIQUE NOT NULL
			);
			CREATE TABLE IF NOT EXISTS redirect_settings (
			    id     INTEGER PRIMARY KEY CHECK (id = 1),
			    random BOOLEAN NOT NULL DEFAULT 0
			);
			INSERT OR IGNORE INTO redirect_settings (id) VALUES (1);
		`); err != nil {
			return fmt.Errorf("failed to create the redirect tables: %w", err)
		}
		if _, err := d.conn.Exec("PRAGMA user_version = 4"); err != nil {
			return fmt.Errorf("failed to write database version: %w", err)
		}
	}
	return nil
}

// hasColumn reports whether a table has the given column.
func (d *DB) hasColumn(table, column string) (bool, error) {
	rows, err := d.conn.Query("SELECT name FROM pragma_table_info(?)", table)
	if err != nil {
		return false, fmt.Errorf("failed to inspect table %s: %w", table, err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return false, err
		}
		if name == column {
			return true, nil
		}
	}
	return false, rows.Err()
}

// --------------------------------------------------------------------------
// Timestamps
// --------------------------------------------------------------------------

// formatTime converts a *time.Time into the value stored in the database
// (NULL if nil).
func formatTime(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.UTC().Format(timeFormat)
}

// nullTimeScanner is a sql.Scanner that reads a TEXT (or NULL) column into a
// *time.Time (nil when the column is NULL).
type nullTimeScanner struct{ dst **time.Time }

// scanTime returns the Scan destination for an optional timestamp column.
func scanTime(dst **time.Time) *nullTimeScanner { return &nullTimeScanner{dst: dst} }

// Scan implements sql.Scanner.
func (p *nullTimeScanner) Scan(src any) error {
	if src == nil {
		*p.dst = nil
		return nil
	}
	var str string
	switch v := src.(type) {
	case string:
		str = v
	case []byte:
		str = string(v)
	case time.Time:
		t := v.UTC()
		*p.dst = &t
		return nil
	default:
		return fmt.Errorf("unexpected type for timestamp: %T", src)
	}
	t, err := time.ParseInLocation(timeFormat, str, time.UTC)
	if err != nil {
		return fmt.Errorf("invalid timestamp '%s': %w", str, err)
	}
	*p.dst = &t
	return nil
}

// --------------------------------------------------------------------------
// Private helpers
// --------------------------------------------------------------------------

// getBlockID looks up a block's ID by name.
// Many functions use it to convert the name (which the user provides) into
// the ID (which the database uses internally).
func (d *DB) getBlockID(name string) (int, error) {
	var id int
	err := d.conn.QueryRow("SELECT id FROM blocks WHERE name = ?", name).Scan(&id)
	if err == sql.ErrNoRows {
		return 0, notFoundf("block '%s' not found", name)
	}
	if err != nil {
		return 0, fmt.Errorf("failed to look up block '%s': %w", name, err)
	}
	return id, nil
}

// getBlockSites returns every domain of a block, by ID.
func (d *DB) getBlockSites(blockID int) ([]string, error) {
	rows, err := d.conn.Query("SELECT domain FROM sites WHERE block_id = ? ORDER BY domain", blockID)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch block sites: %w", err)
	}
	defer rows.Close()

	var sites []string
	for rows.Next() {
		var site string
		if err := rows.Scan(&site); err != nil {
			return nil, fmt.Errorf("failed to read site: %w", err)
		}
		sites = append(sites, site)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to iterate sites: %w", err)
	}

	return sites, nil
}

// getBlockApps returns every process name of a block, by ID.
func (d *DB) getBlockApps(blockID int) ([]string, error) {
	rows, err := d.conn.Query("SELECT process_name FROM apps WHERE block_id = ? ORDER BY process_name", blockID)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch block apps: %w", err)
	}
	defer rows.Close()

	var apps []string
	for rows.Next() {
		var app string
		if err := rows.Scan(&app); err != nil {
			return nil, fmt.Errorf("failed to read app: %w", err)
		}
		apps = append(apps, app)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to iterate apps: %w", err)
	}

	return apps, nil
}

// --------------------------------------------------------------------------
// YouTube rules
// --------------------------------------------------------------------------

// AddYouTubeRules adds YouTube rules to a block. Rules the block already has
// are ignored (adding is idempotent, which suits on/off switches).
func (d *DB) AddYouTubeRules(blockName string, rules []string) error {
	blockID, err := d.getBlockID(blockName)
	if err != nil {
		return err
	}
	tx, err := d.conn.Begin()
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback()

	for _, r := range rules {
		if _, err := tx.Exec("INSERT OR IGNORE INTO youtube_rules (block_id, rule) VALUES (?, ?)", blockID, r); err != nil {
			return fmt.Errorf("failed to add YouTube rule '%s' to block '%s': %w", r, blockName, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to save YouTube rules for block '%s': %w", blockName, err)
	}
	return nil
}

// RemoveYouTubeRules removes YouTube rules from a block. Rules the block
// doesn't have are ignored.
func (d *DB) RemoveYouTubeRules(blockName string, rules []string) error {
	blockID, err := d.getBlockID(blockName)
	if err != nil {
		return err
	}
	tx, err := d.conn.Begin()
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback()

	for _, r := range rules {
		if _, err := tx.Exec("DELETE FROM youtube_rules WHERE block_id = ? AND rule = ?", blockID, r); err != nil {
			return fmt.Errorf("failed to remove YouTube rule '%s' from block '%s': %w", r, blockName, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to save YouTube rules for block '%s': %w", blockName, err)
	}
	return nil
}

// getBlockYouTube returns the YouTube rules of a block, by ID.
func (d *DB) getBlockYouTube(blockID int) ([]string, error) {
	rows, err := d.conn.Query("SELECT rule FROM youtube_rules WHERE block_id = ? ORDER BY rule", blockID)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch block YouTube rules: %w", err)
	}
	defer rows.Close()

	var rules []string
	for rows.Next() {
		var r string
		if err := rows.Scan(&r); err != nil {
			return nil, fmt.Errorf("failed to read YouTube rule: %w", err)
		}
		rules = append(rules, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to iterate YouTube rules: %w", err)
	}
	return rules, nil
}
