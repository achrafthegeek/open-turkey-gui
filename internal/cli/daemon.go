// daemon.go: the command that starts the Open Turkey daemon.
//
// WHY A DAEMON?
// -------------
// Without a background process the block would be trivial to bypass. The user
// could:
//   - Edit /etc/hosts by hand to remove our entries
//   - Flush the iptables rules with "iptables -F"
//   - Delete the browser policy files
//   - Simply reboot to clear everything
//
// The daemon continuously monitors all of these and reapplies the blocking
// layers if it detects that someone (or a system update) removed them.
//
// HOW IS IT RUN?
// --------------
// Users normally do NOT call this command directly. systemd runs it through a
// unit file in /etc/systemd/system/.
//
// Manual run (for debugging):
//
//	sudo open-turkey daemon
//
// Via systemd (the intended way):
//
//	sudo systemctl start open-turkey
//	sudo systemctl enable open-turkey   # start automatically at boot
package cli

import (
	"github.com/achrafthegeek/open-turkey-gui/internal/daemon"
	"github.com/spf13/cobra"
)

// daemonCmd starts the Open Turkey daemon.
//
// The daemon loops forever, monitoring and reapplying the blocks, until it
// receives SIGTERM/SIGINT or is killed. All of its logic lives in
// internal/daemon; this command is just the bridge from Cobra.
var daemonCmd = &cobra.Command{
	Use:   "daemon",
	Short: "Run the Open Turkey daemon (meant for systemd)",
	RunE: func(cmd *cobra.Command, args []string) error {
		// daemon.Run blocks until the daemon shuts down (signal or fatal error).
		dbPath, _ := cmd.Flags().GetString("db")
		dryRun, _ := cmd.Flags().GetBool("dry-run")
		return daemon.Run(daemon.Options{DBPath: dbPath, DryRun: dryRun})
	},
}

func init() {
	daemonCmd.Flags().String("db", "", "Alternative database path (development)")
	daemonCmd.Flags().Bool("dry-run", false, "Don't modify the system; only log what would be applied (development)")
	daemonCmd.Flags().MarkHidden("db")
	daemonCmd.Flags().MarkHidden("dry-run")
	rootCmd.AddCommand(daemonCmd)
}
