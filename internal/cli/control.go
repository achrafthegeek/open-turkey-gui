// control.go: block control commands (start, stop, unlock, status).
//
//	open-turkey start <block> [--lock] [--lock-chars N] [--for 90m]
//	open-turkey stop <block>
//	open-turkey unlock <block>
//	open-turkey status
//
// On activation/deactivation, core (internal/core) reapplies ALL layers with
// the domains/apps of every active block. The layers are global (/etc/hosts
// has ONE Open Turkey section), so rebuilding everything is the safest option.
//
// A lock prevents "stop": the block can only be released via "unlock", which
// requires typing a long random string. This adds friction against impulse.
//
// With "--for", the block has a deadline: the daemon deactivates it on its own
// when time runs out (even if locked).
package cli

import (
	"fmt"
	"os"
	"time"

	"github.com/achrafthegeek/open-turkey-gui/internal/core"
	"github.com/achrafthegeek/open-turkey-gui/internal/lock"
	"github.com/achrafthegeek/open-turkey-gui/pkg/model"
	"github.com/spf13/cobra"
)

// Examples:
//
//	open-turkey start social
//	open-turkey start social --lock --lock-chars 500
//	open-turkey start social --for 2h
var startCmd = &cobra.Command{
	Use:   "start [block]",
	Short: "Activate a block",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		name := args[0]
		useLock, _ := cmd.Flags().GetBool("lock")
		lockChars, _ := cmd.Flags().GetInt("lock-chars")
		duration, _ := cmd.Flags().GetDuration("for")

		if duration < 0 {
			return fmt.Errorf("duration (--for) cannot be negative")
		}
		if duration > 0 && duration < time.Second {
			return fmt.Errorf("duration (--for) must be at least 1s")
		}

		svc, closeFn, err := newService()
		if err != nil {
			return err
		}
		defer closeFn()

		opts := model.StartRequest{Lock: useLock, DurationSec: int(duration / time.Second)}
		if useLock {
			opts.LockChars = lockChars
		}
		if err := svc.Start(name, opts); err != nil {
			return err
		}

		msg := fmt.Sprintf("Block '%s' activated", model.DisplayName(name))
		if useLock {
			if b, err := svc.GetBlock(name); err == nil {
				lockChars = b.LockChars
			}
			msg += fmt.Sprintf(" [LOCKED - %d chars to unlock]", lockChars)
		}
		if duration > 0 {
			msg += fmt.Sprintf(" [for %s, until %s]", duration, time.Now().Add(duration).Format("15:04"))
		}
		fmt.Println(msg)
		return nil
	},
}

// If the block is locked, "stop" is refused: use "unlock".
var stopCmd = &cobra.Command{
	Use:   "stop [block]",
	Short: "Deactivate a block",
	Args:  cobra.ExactArgs(1),
	RunE: withService(func(svc *core.Service, args []string) error {
		if err := svc.Stop(args[0]); err != nil {
			return err
		}
		fmt.Printf("Block '%s' deactivated\n", model.DisplayName(args[0]))
		return nil
	}),
}

// unlockCmd is the ONLY way to deactivate a locked block before its deadline.
// It is deliberately tedious and slow.
var unlockCmd = &cobra.Command{
	Use:   "unlock [block]",
	Short: "Unlock a locked block by completing a typing challenge",
	Args:  cobra.ExactArgs(1),
	RunE: withService(func(svc *core.Service, args []string) error {
		name := args[0]

		challenge, err := svc.NewChallenge(name)
		if err != nil {
			return err
		}

		input, err := promptChallenge(challenge)
		if err != nil {
			return fmt.Errorf("running unlock challenge: %w", err)
		}

		res, err := svc.Unlock(name, challenge, input)
		if err != nil {
			return err
		}
		if !res.OK {
			printUnlockFailure(res)
			fmt.Println("Unlock failed. The block remains active and locked.")
			os.Exit(1)
		}

		fmt.Println()
		fmt.Println("Unlock granted! Challenge completed.")
		fmt.Printf("Block '%s' unlocked and deactivated\n", model.DisplayName(name))
		return nil
	}),
}

// Sample output:
//
//	=== Open Turkey Status ===
//
//	Active blocks:
//	  social [LOCKED - 300 chars] [expires in 1h20m (15:30)]
//
//	Inactive blocks:
//	  work
//
//	Total: 2 blocks (1 active, 1 inactive)
var statusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show the status of all blocks",
	Args:  cobra.NoArgs,
	RunE: withService(func(svc *core.Service, args []string) error {
		st, err := svc.Status()
		if err != nil {
			return err
		}
		if len(st.Blocks) == 0 {
			fmt.Println("No blocks yet. Create one with 'open-turkey block create'.")
			return nil
		}

		var active, inactive []string
		for _, b := range st.Blocks {
			if b.Name == model.YouTubeBlock && !b.Active && b.YouTubeCount == 0 {
				continue // the YouTube blocker, never set up
			}
			if !b.Active {
				inactive = append(inactive, "  "+model.DisplayName(b.Name))
				continue
			}
			line := "  " + model.DisplayName(b.Name)
			if b.Locked {
				line += fmt.Sprintf(" [LOCKED - %d chars]", b.LockChars)
			}
			if b.ExpiresAt != nil {
				line += fmt.Sprintf(" [expires in %s (%s)]",
					formatRemaining(time.Until(*b.ExpiresAt)), b.ExpiresAt.Local().Format("15:04"))
			}
			active = append(active, line)
		}

		fmt.Println("=== Open Turkey Status ===")
		fmt.Println()
		printSection("Active blocks:", active)
		fmt.Println()
		printSection("Inactive blocks:", inactive)
		fmt.Println()
		fmt.Printf("Total: %d blocks (%d active, %d inactive)\n", len(st.Blocks), len(active), len(inactive))
		return nil
	}),
}

func printSection(title string, lines []string) {
	fmt.Println(title)
	if len(lines) == 0 {
		fmt.Println("  (none)")
		return
	}
	for _, l := range lines {
		fmt.Println(l)
	}
}

// expirySuffix formats " — expires in 1h20m (Jan 2 15:30)" for blocks with a
// deadline.
func expirySuffix(t *time.Time) string {
	if t == nil {
		return ""
	}
	return fmt.Sprintf(" — expires in %s (%s)", formatRemaining(time.Until(*t)), t.Local().Format("Jan 2 15:04"))
}

// formatRemaining rounds a duration for display ("1h20m", "45s").
func formatRemaining(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	if d >= time.Minute {
		d = d.Round(time.Minute)
		s := d.String() // e.g. "1h20m0s"
		return s[:len(s)-2]
	}
	return d.Round(time.Second).String()
}

func init() {
	startCmd.Flags().Bool("lock", false, "Lock the block (deactivating requires a challenge)")
	startCmd.Flags().Int("lock-chars", lock.DefaultLockChars, "Number of characters in the unlock challenge")
	startCmd.Flags().Duration("for", 0, "Deactivate automatically after this long (e.g. 25m, 2h, 1h30m)")

	rootCmd.AddCommand(startCmd)
	rootCmd.AddCommand(stopCmd)
	rootCmd.AddCommand(unlockCmd)
	rootCmd.AddCommand(statusCmd)
}
