// Package cli defines Open Turkey's command-line interface using Cobra.
//
// Cobra organizes an application into commands that can have subcommands,
// flags and arguments. For example, "open-turkey block create social" has:
//   - "open-turkey" as the root command
//   - "block" as a subcommand
//   - "create" as a sub-subcommand
//   - "social" as an argument
//
// This file defines the root command and Execute(), which starts everything.
package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

// rootCmd is the application's root command; every other command (block,
// start, ...) is attached to it. Running "open-turkey" with no arguments
// prints its help.
var rootCmd = &cobra.Command{
	Use:   "open-turkey",
	Short: "Command-line productivity blocker for Linux",
	// Errors are printed once by Execute(); without this Cobra would print
	// the message and the full usage on every error.
	SilenceUsage:  true,
	SilenceErrors: true,
}

// Execute runs the root command. It is the CLI entrypoint, called from
// main.go. If any command returns an error, it is printed to stderr and the
// process exits with status 1.
func Execute() {
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}
