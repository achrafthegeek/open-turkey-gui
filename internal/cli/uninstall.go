// uninstall.go: hidden command used by "make uninstall".
package cli

import (
	"errors"
	"fmt"

	"github.com/achrafthegeek/open-turkey-gui/internal/core"
	"github.com/achrafthegeek/open-turkey-gui/internal/redirect"
	"github.com/achrafthegeek/open-turkey-gui/internal/ytfilter"
	"github.com/spf13/cobra"
)

// uninstallCheckCmd fails (non-zero exit) while any block is active or any
// schedule exists, so "make uninstall" can't be used to escape a block.
// When nothing is in place, it removes leftover blocking layers.
var uninstallCheckCmd = &cobra.Command{
	Use:    "uninstall-check",
	Short:  "Refuse uninstalling while blocking is in place (used by make uninstall)",
	Hidden: true,
	Args:   cobra.NoArgs,
	RunE: withService(func(svc *core.Service, args []string) error {
		if err := svc.PrepareUninstall(); err != nil {
			return err
		}
		if err := errors.Join(ytfilter.Cleanup(), redirect.Cleanup()); err != nil {
			return err
		}
		fmt.Println("No active blocks or schedules: blocking layers removed.")
		return nil
	}),
}

func init() {
	rootCmd.AddCommand(uninstallCheckCmd)
}
