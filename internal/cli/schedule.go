package cli

import (
	"fmt"
	"strconv"

	"github.com/brunodcdo/open-turkey/internal/core"
	"github.com/brunodcdo/open-turkey/internal/lock"
	"github.com/brunodcdo/open-turkey/pkg/model"
	"github.com/spf13/cobra"
)

// Agendamentos: o daemon ativa o bloco automaticamente durante a janela e o
// desativa ao final dela. Cada janela dispara uma única vez — se você destravar
// o bloco no meio da janela, ele não é religado até a próxima.
//
//	open-turkey block schedule add trabalho --days mon-fri --from 09:00 --to 17:00 --lock
//	open-turkey block schedule list
//	open-turkey block schedule remove 3
var scheduleCmd = &cobra.Command{
	Use:   "schedule",
	Short: "Gerenciar agendamentos de ativação automática",
}

var scheduleAddCmd = &cobra.Command{
	Use:   "add [bloco]",
	Short: "Agendar a ativação de um bloco",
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
		fmt.Printf("Agendamento %d criado: bloco '%s' em %s, %s–%s%s\n",
			id, args[0], core.FormatDays(days), core.FormatClock(start), core.FormatClock(end), lockLabel(useLock, lockChars))
		return nil
	},
}

var scheduleListCmd = &cobra.Command{
	Use:   "list",
	Short: "Listar agendamentos",
	Args:  cobra.NoArgs,
	RunE: withService(func(svc *core.Service, args []string) error {
		list, err := svc.ListSchedules()
		if err != nil {
			return err
		}
		if len(list) == 0 {
			fmt.Println("Nenhum agendamento cadastrado.")
			return nil
		}
		fmt.Printf("%-4s %-20s %-16s %-13s %s\n", "ID", "BLOCO", "DIAS", "HORÁRIO", "TRAVA")
		for _, s := range list {
			trava := "-"
			if s.Locked {
				trava = fmt.Sprintf("%d chars", s.LockChars)
			}
			fmt.Printf("%-4d %-20s %-16s %-13s %s\n", s.ID, s.Block, core.FormatDays(s.Days),
				core.FormatClock(s.StartMin)+"–"+core.FormatClock(s.EndMin), trava)
		}
		return nil
	}),
}

var scheduleRemoveCmd = &cobra.Command{
	Use:   "remove [id]",
	Short: "Remover um agendamento",
	Args:  cobra.ExactArgs(1),
	RunE: withService(func(svc *core.Service, args []string) error {
		id, err := strconv.ParseInt(args[0], 10, 64)
		if err != nil {
			return fmt.Errorf("ID inválido '%s'", args[0])
		}
		if err := svc.DeleteSchedule(id); err != nil {
			return err
		}
		fmt.Printf("Agendamento %d removido.\n", id)
		return nil
	}),
}

func lockLabel(locked bool, chars int) string {
	if !locked {
		return ""
	}
	return fmt.Sprintf(" [TRAVADO - %d chars]", chars)
}

func init() {
	scheduleAddCmd.Flags().String("days", "mon-fri", "Dias da semana (ex.: mon-fri, mon,wed,fri, weekend, all)")
	scheduleAddCmd.Flags().String("from", "", "Horário de início (HH:MM)")
	scheduleAddCmd.Flags().String("to", "", "Horário de fim (HH:MM); se menor que o início, termina no dia seguinte")
	scheduleAddCmd.Flags().Bool("lock", false, "Ativar travado (requer desafio para desativar antes do fim)")
	scheduleAddCmd.Flags().Int("lock-chars", lock.DefaultLockChars, "Quantidade de caracteres do desafio")
	scheduleAddCmd.MarkFlagRequired("from")
	scheduleAddCmd.MarkFlagRequired("to")

	blockCmd.AddCommand(scheduleCmd)
	scheduleCmd.AddCommand(scheduleAddCmd)
	scheduleCmd.AddCommand(scheduleListCmd)
	scheduleCmd.AddCommand(scheduleRemoveCmd)
}
