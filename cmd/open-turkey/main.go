// Package main is the entrypoint of Open Turkey, a command-line productivity
// blocker for Linux.
//
// main is intentionally tiny: all commands, flags and logic live in internal/
// packages, which keeps them testable in isolation and prevents other modules
// from importing them by accident. main only delegates to cli.Execute(), which
// sets up and runs the Cobra root command.
package main

import (
	"github.com/achrafthegeek/open-turkey-gui/internal/cli"
)

// main runs the CLI; cli.Execute prints any error and exits with a non-zero
// status.
func main() {
	cli.Execute()
}
