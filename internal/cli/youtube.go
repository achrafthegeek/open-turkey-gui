// youtube.go: YouTube rules of a block, and the YouTube filter's hidden
// maintenance commands.
//
//	open-turkey block add-youtube focus shorts home related
//	open-turkey block add-youtube focus all
//	open-turkey block remove-youtube focus comments
package cli

import (
	"errors"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/achrafthegeek/open-turkey-gui/internal/core"
	"github.com/achrafthegeek/open-turkey-gui/internal/redirect"
	"github.com/achrafthegeek/open-turkey-gui/internal/ytfilter"
	"github.com/achrafthegeek/open-turkey-gui/pkg/model"
	"github.com/spf13/cobra"
)

// youtubeRuleHelp describes each rule (same wording as the GUI).
var youtubeRuleHelp = map[string]string{
	model.YTHome:          "Home feed",
	model.YTShorts:        "Shorts (Shorts links open as normal videos)",
	model.YTRelated:       "Suggestions next to and after videos, autoplay",
	model.YTSubscriptions: "Subscriptions feed",
	model.YTExplore:       "Explore, Trending and other algorithmic feeds",
	model.YTSearch:        "Recommendations mixed into search results",
	model.YTComments:      "Comments",
}

func youtubeRulesUsage() string {
	var b strings.Builder
	b.WriteString("Rules:\n")
	for _, r := range model.YouTubeRules {
		fmt.Fprintf(&b, "  %-14s %s\n", r, youtubeRuleHelp[r])
	}
	b.WriteString("  all            every rule above\n\n")
	b.WriteString("While the block is active, the Open Turkey service filters YouTube in every\n" +
		"browser (Firefox, Chrome, Chromium, Brave) without an extension.")
	return b.String()
}

func youtubeLabels(rules []string) []string {
	out := make([]string, 0, len(rules))
	for _, r := range rules {
		out = append(out, fmt.Sprintf("%s (%s)", youtubeRuleHelp[r], r))
	}
	return out
}

var blockAddYouTubeCmd = &cobra.Command{
	Use:   "add-youtube [block] [rules...]",
	Short: "Hide parts of YouTube while a block is active",
	Long:  "Hide parts of YouTube while the block is active.\n\n" + youtubeRulesUsage(),
	Example: "  open-turkey block add-youtube focus home shorts related\n" +
		"  open-turkey block add-youtube focus all",
	Args: cobra.MinimumNArgs(2),
	RunE: withService(func(svc *core.Service, args []string) error {
		if err := svc.AddYouTube(args[0], args[1:]); err != nil {
			return err
		}
		fmt.Printf("YouTube rules added to block '%s'.\n", args[0])
		return nil
	}),
}

var blockRemoveYouTubeCmd = &cobra.Command{
	Use:   "remove-youtube [block] [rules...]",
	Short: "Stop hiding parts of YouTube (refused while the block is locked)",
	Long:  "Stop hiding parts of YouTube. Refused while the block is active and locked.\n\n" + youtubeRulesUsage(),
	Args:  cobra.MinimumNArgs(2),
	RunE: withService(func(svc *core.Service, args []string) error {
		if err := svc.RemoveYouTube(args[0], args[1:]); err != nil {
			return err
		}
		fmt.Printf("YouTube rules removed from block '%s'.\n", args[0])
		return nil
	}),
}

// filterCleanupCmd is run by systemd after the daemon stops (ExecStopPost):
// it removes the YouTube filter's hosts section, and the browser policies and
// trust anchors of the filter and the redirect, which must never outlive them.
var filterCleanupCmd = &cobra.Command{
	Use:    "filter-cleanup",
	Short:  "Remove every trace of the YouTube filter and the redirect (used by systemd)",
	Hidden: true,
	Args:   cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return errors.Join(ytfilter.Cleanup(), redirect.Cleanup())
	},
}

// youtubeFilterDevCmd runs only the filter's server, without touching
// /etc/hosts or any trust store, for working on the selectors in
// internal/ytfilter/assets against live YouTube. Point a throwaway browser
// profile at it, for example:
//
//	open-turkey youtube-filter-dev --listen 127.0.0.1:8443 --rules all
//	chromium --user-data-dir=/tmp/ot-yt --ignore-certificate-errors \
//	  --host-resolver-rules="MAP www.youtube.com 127.0.0.1:8443" https://www.youtube.com
var youtubeFilterDevCmd = &cobra.Command{
	Use:    "youtube-filter-dev",
	Short:  "Run the YouTube filter server alone (development)",
	Hidden: true,
	Args:   cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		addr, _ := cmd.Flags().GetString("listen")
		rulesFlag, _ := cmd.Flags().GetString("rules")
		caOut, _ := cmd.Flags().GetString("ca-out")

		var rules []string
		for _, r := range strings.Split(rulesFlag, ",") {
			r = strings.TrimSpace(r)
			switch {
			case r == "":
			case r == "all":
				rules = append(rules, model.YouTubeRules...)
			case model.IsYouTubeRule(r):
				rules = append(rules, r)
			default:
				return fmt.Errorf("unknown rule %q", r)
			}
		}

		ca, err := ytfilter.NewCA()
		if err != nil {
			return err
		}
		if caOut != "" {
			if err := os.WriteFile(caOut, ca.PEM(), 0644); err != nil {
				return err
			}
		}
		srv := ytfilter.NewServer(ca)
		srv.SetState(true, rules)
		ln, err := srv.Listen(addr)
		if err != nil {
			return err
		}
		log.Printf("youtube-filter-dev: https://www.youtube.com via %s, rules %v", addr, rules)
		log.Printf("youtube-filter-dev: SIGUSR1 toggles on/off (pass-through)")

		sig := make(chan os.Signal, 1)
		signal.Notify(sig, syscall.SIGUSR1, syscall.SIGINT, syscall.SIGTERM)
		go func() {
			on := true
			for s := range sig {
				if s != syscall.SIGUSR1 {
					srv.Close()
					return
				}
				on = !on
				srv.SetState(on, rules)
				log.Printf("youtube-filter-dev: active=%v", on)
			}
		}()
		return srv.Serve(ln)
	},
}

// --------------------------------------------------------------------------
// open-turkey youtube: the standalone YouTube blocker (the built-in block
// model.YouTubeBlock), with its own rules, lock and schedules.
// --------------------------------------------------------------------------

var youtubeCmd = &cobra.Command{
	Use:   "youtube",
	Short: "The standalone YouTube blocker: its rules, lock and schedules",
	Long: "The standalone YouTube blocker hides parts of YouTube on its own, separately from\n" +
		"your blocks, with its own lock and schedules. Started with --lock and no --for,\n" +
		"only the typing challenge (open-turkey youtube unlock) switches it off.\n\n" + youtubeRulesUsage(),
	Example: "  open-turkey youtube add all\n" +
		"  open-turkey youtube start --lock --lock-chars 1000\n" +
		"  open-turkey youtube schedule add --days mon-fri --from 09:00 --to 18:00 --lock\n" +
		"  open-turkey youtube unlock",
}

var youtubeStatusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show the YouTube blocker's rules and state",
	Args:  cobra.NoArgs,
	RunE: withService(func(svc *core.Service, args []string) error {
		b, err := svc.GetBlock(model.YouTubeBlock)
		if err != nil {
			return err
		}
		switch {
		case b.Active && b.Locked:
			fmt.Printf("YouTube blocker: on, LOCKED (%d characters to unlock)%s\n", b.LockChars, expirySuffix(b.ExpiresAt))
		case b.Active:
			fmt.Printf("YouTube blocker: on%s\n", expirySuffix(b.ExpiresAt))
		default:
			fmt.Println("YouTube blocker: off")
		}
		fmt.Println()
		printList("Hidden", youtubeLabels(b.YouTube))
		return nil
	}),
}

var youtubeAddCmd = &cobra.Command{
	Use:   "add [rules...]",
	Short: "Hide parts of YouTube (see 'open-turkey youtube --help' for the rules)",
	Args:  cobra.MinimumNArgs(1),
	RunE: withService(func(svc *core.Service, args []string) error {
		if err := svc.AddYouTube(model.YouTubeBlock, args); err != nil {
			return err
		}
		fmt.Println("YouTube rules added.")
		return nil
	}),
}

var youtubeRemoveCmd = &cobra.Command{
	Use:   "remove [rules...]",
	Short: "Stop hiding parts of YouTube (refused while locked)",
	Args:  cobra.MinimumNArgs(1),
	RunE: withService(func(svc *core.Service, args []string) error {
		if err := svc.RemoveYouTube(model.YouTubeBlock, args); err != nil {
			return err
		}
		fmt.Println("YouTube rules removed.")
		return nil
	}),
}

// The lifecycle commands reuse start/stop/unlock/schedule add with the
// built-in block's name (their flags have the same names).
var youtubeStartCmd = &cobra.Command{
	Use:   "start",
	Short: "Switch the YouTube blocker on (optionally locked and/or timed)",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return startCmd.RunE(cmd, []string{model.YouTubeBlock})
	},
}

var youtubeStopCmd = &cobra.Command{
	Use:   "stop",
	Short: "Switch the YouTube blocker off (only if not locked)",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return stopCmd.RunE(cmd, []string{model.YouTubeBlock})
	},
}

var youtubeUnlockCmd = &cobra.Command{
	Use:   "unlock",
	Short: "Switch a locked YouTube blocker off by typing the challenge",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return unlockCmd.RunE(cmd, []string{model.YouTubeBlock})
	},
}

var youtubeScheduleCmd = &cobra.Command{
	Use:   "schedule",
	Short: "Switch the YouTube blocker on automatically at set times",
}

var youtubeScheduleAddCmd = &cobra.Command{
	Use:   "add",
	Short: "Add a weekly window (optionally locked)",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return scheduleAddCmd.RunE(cmd, []string{model.YouTubeBlock})
	},
}

var youtubeScheduleListCmd = &cobra.Command{
	Use:   "list",
	Short: "List the YouTube blocker's schedules",
	Args:  cobra.NoArgs,
	RunE: withService(func(svc *core.Service, args []string) error {
		list, err := svc.ListSchedules()
		if err != nil {
			return err
		}
		found := false
		for _, s := range list {
			if s.Block != model.YouTubeBlock {
				continue
			}
			if !found {
				fmt.Printf("%-4s %-16s %-13s %s\n", "ID", "DAYS", "TIME", "LOCK")
				found = true
			}
			lockCol := "-"
			if s.Locked {
				lockCol = fmt.Sprintf("%d chars", s.LockChars)
			}
			fmt.Printf("%-4d %-16s %-13s %s\n", s.ID, core.FormatDays(s.Days),
				core.FormatClock(s.StartMin)+"–"+core.FormatClock(s.EndMin), lockCol)
		}
		if !found {
			fmt.Println("No YouTube schedules yet.")
		}
		return nil
	}),
}

var youtubeScheduleRemoveCmd = &cobra.Command{
	Use:   "remove [id]",
	Short: "Remove a schedule (IDs from 'open-turkey youtube schedule list')",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return scheduleRemoveCmd.RunE(cmd, args)
	},
}

func init() {
	youtubeStartCmd.Flags().AddFlagSet(startCmd.Flags())
	youtubeScheduleAddCmd.Flags().AddFlagSet(scheduleAddCmd.Flags())
	youtubeScheduleAddCmd.MarkFlagRequired("from")
	youtubeScheduleAddCmd.MarkFlagRequired("to")
	youtubeScheduleCmd.AddCommand(youtubeScheduleAddCmd, youtubeScheduleListCmd, youtubeScheduleRemoveCmd)
	youtubeCmd.AddCommand(youtubeStatusCmd, youtubeAddCmd, youtubeRemoveCmd,
		youtubeStartCmd, youtubeStopCmd, youtubeUnlockCmd, youtubeScheduleCmd)
	rootCmd.AddCommand(youtubeCmd)
}

func init() {
	blockCmd.AddCommand(blockAddYouTubeCmd)
	blockCmd.AddCommand(blockRemoveYouTubeCmd)
	rootCmd.AddCommand(filterCleanupCmd)

	youtubeFilterDevCmd.Flags().String("listen", "127.0.0.1:8443", "Address to listen on")
	youtubeFilterDevCmd.Flags().String("rules", "all", "Comma-separated rules (or all)")
	youtubeFilterDevCmd.Flags().String("ca-out", "", "Write the CA certificate (PEM) to this file")
	rootCmd.AddCommand(youtubeFilterDevCmd)
}
