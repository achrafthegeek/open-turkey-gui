// redirect.go: where blocked websites lead.
//
//	open-turkey redirect add https://news.ycombinator.com duolingo.com
//	open-turkey redirect random on
package cli

import (
	"fmt"
	"slices"

	"github.com/achrafthegeek/open-turkey-gui/internal/core"
	"github.com/spf13/cobra"
)

var redirectCmd = &cobra.Command{
	Use:   "redirect",
	Short: "Send blocked websites to links you pick",
	Long: "Opening a blocked website takes you to one of your own links instead of an error\n" +
		"page. The links are used in order, or at random with 'redirect random on'. With no\n" +
		"links, blocked websites just don't load.\n\n" +
		"The Open Turkey service does the redirecting: changes apply within a few seconds.",
	Example: "  open-turkey redirect add duolingo.com https://en.wikipedia.org/wiki/Special:Random\n" +
		"  open-turkey redirect random on\n" +
		"  open-turkey redirect list",
}

var redirectListCmd = &cobra.Command{
	Use:   "list",
	Short: "Show the links and the order they are used in",
	Args:  cobra.NoArgs,
	RunE: withService(func(svc *core.Service, args []string) error {
		st, err := svc.Redirect()
		if err != nil {
			return err
		}
		if len(st.URLs) == 0 {
			fmt.Println("No links yet: blocked websites just don't load. Add one with 'open-turkey redirect add <url>'.")
			return nil
		}
		order := "in order"
		if st.Random {
			order = "random"
		}
		fmt.Printf("Blocked websites lead to (%s):\n", order)
		for _, u := range st.URLs {
			note := ""
			if slices.Contains(st.Skipped, u) {
				note = "  (skipped: an active block covers it)"
			}
			fmt.Printf("  - %s%s\n", u, note)
		}
		return nil
	}),
}

var redirectAddCmd = &cobra.Command{
	Use:   "add [urls...]",
	Short: "Add links",
	Args:  cobra.MinimumNArgs(1),
	RunE: withService(func(svc *core.Service, args []string) error {
		if err := svc.AddRedirectURLs(args); err != nil {
			return err
		}
		fmt.Println("Redirect links added.")
		return nil
	}),
}

var redirectRemoveCmd = &cobra.Command{
	Use:   "remove [urls...]",
	Short: "Remove links",
	Args:  cobra.MinimumNArgs(1),
	RunE: withService(func(svc *core.Service, args []string) error {
		if err := svc.RemoveRedirectURLs(args); err != nil {
			return err
		}
		fmt.Println("Redirect links removed.")
		return nil
	}),
}

var redirectRandomCmd = &cobra.Command{
	Use:       "random [on|off]",
	Short:     "Pick a random link each time instead of going in order",
	Args:      cobra.MatchAll(cobra.ExactArgs(1), cobra.OnlyValidArgs),
	ValidArgs: []string{"on", "off"},
	RunE: withService(func(svc *core.Service, args []string) error {
		if err := svc.SetRedirectRandom(args[0] == "on"); err != nil {
			return err
		}
		fmt.Printf("Random redirect: %s.\n", args[0])
		return nil
	}),
}

func init() {
	redirectCmd.AddCommand(redirectListCmd, redirectAddCmd, redirectRemoveCmd, redirectRandomCmd)
	rootCmd.AddCommand(redirectCmd)
}
