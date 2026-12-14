package cli

import (
	"fmt"
	"os"
	"slices"
	"strconv"

	"github.com/achrafthegeek/open-turkey-gui/internal/core"
	"github.com/achrafthegeek/open-turkey-gui/internal/lock"
	"github.com/achrafthegeek/open-turkey-gui/pkg/model"
	"github.com/spf13/cobra"
)

// Schedules: the daemon activates the block automatically during the window
// and deactivates it when the window ends. Each window fires only once: if you
// unlock the block mid-window, it isn't reactivated until the next one.
//
//	open-turkey block schedule add work --days mon-fri --from 09:00 --to 17:00 --lock
//	open-turkey block schedule list
//	open-turkey block schedule remove 3
var scheduleCmd = &cobra.Command{
	Use:   "schedule",
	Short: "Manage automatic activation schedules",
}

var scheduleAddCmd = &cobra.Command{
	Use:   "add [block]",
	Short: "Schedule a block's activation",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		daysSpec, _ := cmd.Flags().GetString("days")
		from, _ := cmd.Flags().GetString("from")
		to, _ := cmd.Flags().GetString("to")
		useLock, _ := cmd.Flags().GetBool("lock")
		lockChars, _ := cmd.Flags().GetInt("lock-chars")

		days, err := core.ParseDays(daysSpec)
		if err != nil {
			return err
		}
		start, err := core.ParseClock(from)
		if err != nil {
			return err
		}
		end, err := core.ParseClock(to)
		if err != nil {
			return err
		}

		svc, closeFn, err := newService()
		if err != nil {
			return err
		}
		defer closeFn()

		sc := model.Schedule{Block: args[0], Days: days, StartMin: start, EndMin: end, Locked: useLock}
		if useLock {
			sc.LockChars = lockChars
		}
		id, err := svc.CreateSchedule(sc)
		if err != nil {
			return err
		}
		fmt.Printf("Schedule %d created: block '%s' on %s, %s–%s%s\n",
			id, model.DisplayName(args[0]), core.FormatDays(days), core.FormatClock(start), core.FormatClock(end), lockLabel(useLock, lockChars))
		return nil
	},
}

var scheduleListCmd = &cobra.Command{
	Use:   "list",
	Short: "List schedules",
	Args:  cobra.NoArgs,
	RunE: withService(func(svc *core.Service, args []string) error {
		list, err := svc.ListSchedules()
		if err != nil {
			return err
		}
		if len(list) == 0 {
			fmt.Println("No schedules yet.")
			return nil
		}
		fmt.Printf("%-4s %-20s %-16s %-13s %s\n", "ID", "BLOCK", "DAYS", "TIME", "LOCK")
		for _, s := range list {
			lockCol := "-"
			if s.Locked {
				lockCol = fmt.Sprintf("%d chars", s.LockChars)
			}
			fmt.Printf("%-4d %-20s %-16s %-13s %s\n", s.ID, model.DisplayName(s.Block), core.FormatDays(s.Days),
				core.FormatClock(s.StartMin)+"–"+core.FormatClock(s.EndMin), lockCol)
		}
		return nil
	}),
}

var scheduleRemoveCmd = &cobra.Command{
	Use:   "remove [id]",
	Short: "Remove a schedule (a locked one takes the typing challenge)",
	Args:  cobra.ExactArgs(1),
	RunE: withService(func(svc *core.Service, args []string) error {
		id, err := strconv.ParseInt(args[0], 10, 64)
		if err != nil {
			return fmt.Errorf("invalid ID '%s'", args[0])
		}
		list, err := svc.ListSchedules()
		if err != nil {
			return err
		}
		i := slices.IndexFunc(list, func(s model.Schedule) bool { return s.ID == id })
		if i < 0 || !list[i].Locked {
			if err := svc.DeleteSchedule(id); err != nil {
				return err
			}
			fmt.Printf("Schedule %d removed.\n", id)
			return nil
		}

		fmt.Printf("Schedule %d is locked. Type the text below to remove it.\n", id)
		challenge, err := svc.NewScheduleChallenge(id)
		if err != nil {
			return err
		}
		input, err := promptChallenge(challenge)
		if err != nil {
			return fmt.Errorf("running the challenge: %w", err)
		}
		res, err := svc.UnlockSchedule(id, challenge, input)
		if err != nil {
			return err
		}
		if !res.OK {
			printUnlockFailure(res)
			fmt.Println("Challenge failed. The schedule stays.")
			os.Exit(1)
		}
		fmt.Println()
		fmt.Printf("Challenge completed. Schedule %d removed.\n", id)
		return nil
	}),
}

func lockLabel(locked bool, chars int) string {
	if !locked {
		return ""
	}
	return fmt.Sprintf(" [LOCKED - %d chars]", chars)
}

func init() {
	scheduleAddCmd.Flags().String("days", "mon-fri", "Days of the week (e.g. mon-fri, mon,wed,fri, weekend, all)")
	scheduleAddCmd.Flags().String("from", "", "Start time (HH:MM)")
	scheduleAddCmd.Flags().String("to", "", "End time (HH:MM); if earlier than the start, ends the next day")
	scheduleAddCmd.Flags().Bool("lock", false, "Activate locked (deactivating before the end requires a challenge)")
	scheduleAddCmd.Flags().Int("lock-chars", lock.DefaultLockChars, "Number of characters in the challenge")
	scheduleAddCmd.MarkFlagRequired("from")
	scheduleAddCmd.MarkFlagRequired("to")

	blockCmd.AddCommand(scheduleCmd)
	scheduleCmd.AddCommand(scheduleAddCmd)
	scheduleCmd.AddCommand(scheduleListCmd)
	scheduleCmd.AddCommand(scheduleRemoveCmd)
}
