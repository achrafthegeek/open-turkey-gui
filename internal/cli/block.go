// This file defines the CLI commands that manage blocks.
//
// A "block" is a named group of sites and apps that are blocked together.
// For example, a "social" block might contain the domains facebook.com and
// instagram.com and the processes discord and telegram.
//
// These commands are a thin layer over the core package, which holds the
// business rules (the same ones used by the daemon API / GUI):
//  1. Open the service (newService)
//  2. Call the matching core operation
//  3. Print the result (errors are printed by Execute, in root.go)
//
// All subcommands live under "open-turkey block":
//   - open-turkey block create [name]
//   - open-turkey block add-site [block] [domains...]
//   - open-turkey block remove-site [block] [domains...]
//   - open-turkey block add-app [block] [processes...]
//   - open-turkey block remove-app [block] [processes...]
//   - open-turkey block add-youtube|remove-youtube [block] [rules...] (see youtube.go)
//   - open-turkey block list
//   - open-turkey block info [name]
//   - open-turkey block remove [name]
//   - open-turkey block schedule add|list|remove (see schedule.go)
package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/achrafthegeek/open-turkey-gui/internal/core"
	"github.com/achrafthegeek/open-turkey-gui/internal/db"
	"github.com/achrafthegeek/open-turkey-gui/pkg/model"
	"github.com/spf13/cobra"
)

// --------------------------------------------------------------------------
// Opening the database and the service
// --------------------------------------------------------------------------

// openDB opens the SQLite database, creating its parent directory if needed
// (SQLite creates the .db file but not directories).
func openDB() (*db.DB, error) {
	dir := filepath.Dir(db.DefaultDBPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, fmt.Errorf("creating database directory '%s': %w", dir, err)
	}
	return db.OpenDB(db.DefaultDBPath)
}

// newService opens the database and returns the core service wired to the
// real blocking layers. closeFn must be called when done (defer).
//
// The CLI talks to the database directly (not to the daemon API) on purpose,
// so it keeps working even when the daemon is stopped.
func newService() (svc *core.Service, closeFn func(), err error) {
	database, err := openDB()
	if err != nil {
		return nil, nil, err
	}
	return core.New(database, core.SystemEnforcer{}), func() { database.Close() }, nil
}

// withService is a shortcut for commands that only need the service.
func withService(fn func(svc *core.Service, args []string) error) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		svc, closeFn, err := newService()
		if err != nil {
			return err
		}
		defer closeFn()
		return fn(svc, args)
	}
}

// --------------------------------------------------------------------------
// Parent command: block
// --------------------------------------------------------------------------

var blockCmd = &cobra.Command{
	Use:   "block",
	Short: "Manage blocks of sites and apps",
}

// Usage: open-turkey block create social
var blockCreateCmd = &cobra.Command{
	Use:   "create [name]",
	Short: "Create a new block",
	Args:  cobra.ExactArgs(1),
	RunE: withService(func(svc *core.Service, args []string) error {
		if err := svc.CreateBlock(args[0]); err != nil {
			return err
		}
		fmt.Printf("Block '%s' created.\n", args[0])
		return nil
	}),
}

// Usage: open-turkey block add-site social facebook.com instagram.com
// Domains are normalized (full URLs are reduced to their host).
var blockAddSiteCmd = &cobra.Command{
	Use:   "add-site [block] [domains...]",
	Short: "Add sites to a block",
	Args:  cobra.MinimumNArgs(2),
	RunE: withService(func(svc *core.Service, args []string) error {
		if err := svc.AddSites(args[0], args[1:]); err != nil {
			return err
		}
		fmt.Printf("Sites added to block '%s'.\n", args[0])
		return nil
	}),
}

// Usage: open-turkey block remove-site social facebook.com
// Refused while the block is active and locked. An active block left empty
// is deactivated.
var blockRemoveSiteCmd = &cobra.Command{
	Use:   "remove-site [block] [domains...]",
	Short: "Remove sites from a block (refused while the block is locked)",
	Args:  cobra.MinimumNArgs(2),
	RunE: withService(func(svc *core.Service, args []string) error {
		if err := svc.RemoveSites(args[0], args[1:]); err != nil {
			return err
		}
		fmt.Printf("Sites removed from block '%s'.\n", args[0])
		return nil
	}),
}

// Usage: open-turkey block add-app social discord telegram
var blockAddAppCmd = &cobra.Command{
	Use:   "add-app [block] [processes...]",
	Short: "Add apps to a block",
	Args:  cobra.MinimumNArgs(2),
	RunE: withService(func(svc *core.Service, args []string) error {
		if err := svc.AddApps(args[0], args[1:]); err != nil {
			return err
		}
		fmt.Printf("Apps added to block '%s'.\n", args[0])
		return nil
	}),
}

// Usage: open-turkey block remove-app social discord
var blockRemoveAppCmd = &cobra.Command{
	Use:   "remove-app [block] [processes...]",
	Short: "Remove apps from a block (refused while the block is locked)",
	Args:  cobra.MinimumNArgs(2),
	RunE: withService(func(svc *core.Service, args []string) error {
		if err := svc.RemoveApps(args[0], args[1:]); err != nil {
			return err
		}
		fmt.Printf("Apps removed from block '%s'.\n", args[0])
		return nil
	}),
}

// Usage: open-turkey block list
var blockListCmd = &cobra.Command{
	Use:   "list",
	Short: "List all blocks",
	Args:  cobra.NoArgs,
	RunE: withService(func(svc *core.Service, args []string) error {
		st, err := svc.Status()
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(st.Blocks, func(b model.BlockSummary) bool { return !model.IsBuiltinBlock(b.Name) }) {
			fmt.Println("No blocks yet.")
			return nil
		}
		fmt.Printf("%-20s %-6s %-6s %-8s %s\n", "BLOCK", "SITES", "APPS", "YOUTUBE", "CREATED")
		for _, b := range st.Blocks {
			if model.IsBuiltinBlock(b.Name) {
				continue // see "open-turkey youtube"
			}
			fmt.Printf("%-20s %-6d %-6d %-8d %s\n", b.Name, b.SiteCount, b.AppCount, b.YouTubeCount, b.CreatedAt)
		}
		return nil
	}),
}

// Usage: open-turkey block info social
var blockInfoCmd = &cobra.Command{
	Use:   "info [name]",
	Short: "Show block details",
	Args:  cobra.ExactArgs(1),
	RunE: withService(func(svc *core.Service, args []string) error {
		b, err := svc.GetBlock(args[0])
		if err != nil {
			return err
		}
		fmt.Printf("Block: %s\n", b.Name)
		fmt.Printf("Created: %s\n", b.CreatedAt)

		switch {
		case b.Active && b.Locked:
			fmt.Printf("Status: Active (Locked - %d characters)%s\n", b.LockChars, expirySuffix(b.ExpiresAt))
		case b.Active:
			fmt.Printf("Status: Active%s\n", expirySuffix(b.ExpiresAt))
		default:
			fmt.Printf("Status: Inactive\n")
		}

		fmt.Println()
		printList("Blocked sites", b.Sites)
		fmt.Println()
		printList("Blocked apps", b.Apps)
		fmt.Println()
		printList("Hidden on YouTube", youtubeLabels(b.YouTube))
		return nil
	}),
}

// Usage: open-turkey block remove social (the block must be inactive)
var blockRemoveCmd = &cobra.Command{
	Use:   "remove [name]",
	Short: "Remove a block",
	Args:  cobra.ExactArgs(1),
	RunE: withService(func(svc *core.Service, args []string) error {
		if err := svc.RemoveBlock(args[0]); err != nil {
			return err
		}
		fmt.Printf("Block '%s' removed.\n", args[0])
		return nil
	}),
}

func printList(title string, items []string) {
	if len(items) == 0 {
		fmt.Printf("%s: none\n", title)
		return
	}
	fmt.Printf("%s:\n", title)
	for _, it := range items {
		fmt.Printf("  - %s\n", it)
	}
}

func init() {
	rootCmd.AddCommand(blockCmd)
	blockCmd.AddCommand(blockCreateCmd)
	blockCmd.AddCommand(blockAddSiteCmd)
	blockCmd.AddCommand(blockRemoveSiteCmd)
	blockCmd.AddCommand(blockAddAppCmd)
	blockCmd.AddCommand(blockRemoveAppCmd)
	blockCmd.AddCommand(blockListCmd)
	blockCmd.AddCommand(blockInfoCmd)
	blockCmd.AddCommand(blockRemoveCmd)
}
