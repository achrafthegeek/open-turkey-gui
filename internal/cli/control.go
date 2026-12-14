// control.go — Comandos de controle de blocos: start, stop, unlock, status.
//
//	open-turkey start <bloco> [--lock] [--lock-chars N] [--for 90m]
//	open-turkey stop <bloco>
//	open-turkey unlock <bloco>
//	open-turkey status
//
// Ao ativar/desativar, o núcleo (internal/core) reaplica TODAS as camadas com
// os domínios/apps de todos os blocos ativos — as camadas são globais (o
// /etc/hosts tem UMA seção do Open Turkey), então é mais seguro recriar tudo.
//
// O "lock" (trava) impede o "stop": o bloco só sai via "unlock", que exige
// digitar uma string aleatória enorme. Isso cria atrito contra o impulso.
//
// Com "--for", o bloco tem prazo: o daemon o desativa sozinho quando o tempo
// acaba (mesmo travado).
package cli

import (
	"fmt"
	"os"
	"time"

	"github.com/brunodcdo/open-turkey/internal/core"
	"github.com/brunodcdo/open-turkey/internal/lock"
	"github.com/brunodcdo/open-turkey/pkg/model"
	"github.com/spf13/cobra"
)

// Exemplos:
//
//	open-turkey start redes-sociais
//	open-turkey start redes-sociais --lock --lock-chars 500
//	open-turkey start redes-sociais --for 2h
var startCmd = &cobra.Command{
	Use:   "start [bloco]",
	Short: "Ativar um bloco de bloqueio",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		name := args[0]
		useLock, _ := cmd.Flags().GetBool("lock")
		lockChars, _ := cmd.Flags().GetInt("lock-chars")
		duration, _ := cmd.Flags().GetDuration("for")

		if duration < 0 {
			return fmt.Errorf("a duração (--for) não pode ser negativa")
		}
		if duration > 0 && duration < time.Second {
			return fmt.Errorf("a duração (--for) deve ser de pelo menos 1s")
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

		msg := fmt.Sprintf("Bloco '%s' ativado com sucesso", name)
		if useLock {
			if b, err := svc.GetBlock(name); err == nil {
				lockChars = b.LockChars
			}
			msg += fmt.Sprintf(" [TRAVADO - %d chars para desbloquear]", lockChars)
		}
		if duration > 0 {
			msg += fmt.Sprintf(" [por %s, até %s]", duration, time.Now().Add(duration).Format("15:04"))
		}
		fmt.Println(msg)
		return nil
	},
}

// Se o bloco estiver travado, o "stop" é recusado: use "unlock".
var stopCmd = &cobra.Command{
	Use:   "stop [bloco]",
	Short: "Desativar um bloco de bloqueio",
	Args:  cobra.ExactArgs(1),
	RunE: withService(func(svc *core.Service, args []string) error {
		if err := svc.Stop(args[0]); err != nil {
			return err
		}
		fmt.Printf("Bloco '%s' desativado com sucesso\n", args[0])
		return nil
	}),
}

// unlockCmd é a ÚNICA forma de desativar um bloco travado antes do prazo.
// Foi projetado para ser chato e demorado de propósito.
var unlockCmd = &cobra.Command{
	Use:   "unlock [bloco]",
	Short: "Desbloquear um bloco travado via desafio de digitação",
	Args:  cobra.ExactArgs(1),
	RunE: withService(func(svc *core.Service, args []string) error {
		name := args[0]

		challenge, err := svc.NewChallenge(name)
		if err != nil {
			return err
		}

		input, err := promptChallenge(challenge)
		if err != nil {
			return fmt.Errorf("erro ao executar desafio de desbloqueio: %w", err)
		}

		res, err := svc.Unlock(name, challenge, input)
		if err != nil {
			return err
		}
		if !res.OK {
			printUnlockFailure(res)
			fmt.Println("Desbloqueio falhou. O bloco permanece ativo e travado.")
			os.Exit(1)
		}

		fmt.Println()
		fmt.Println("Desbloqueio autorizado! Desafio concluído com sucesso.")
		fmt.Printf("Bloco '%s' desbloqueado e desativado com sucesso\n", name)
		return nil
	}),
}

// Exemplo de saída:
//
//	=== Status do Open Turkey ===
//
//	Blocos ativos:
//	  redes-sociais [TRAVADO - 300 chars] [expira em 1h20m (15:30)]
//
//	Blocos inativos:
//	  trabalho
//
//	Total: 2 blocos (1 ativos, 1 inativo)
var statusCmd = &cobra.Command{
	Use:   "status",
	Short: "Mostrar status de todos os blocos",
	Args:  cobra.NoArgs,
	RunE: withService(func(svc *core.Service, args []string) error {
		st, err := svc.Status()
		if err != nil {
			return err
		}
		if len(st.Blocks) == 0 {
			fmt.Println("Nenhum bloco cadastrado. Crie um com 'open-turkey block create'.")
			return nil
		}

		var ativos, inativos []string
		for _, b := range st.Blocks {
			if !b.Active {
				inativos = append(inativos, "  "+b.Name)
				continue
			}
			line := "  " + b.Name
			if b.Locked {
				line += fmt.Sprintf(" [TRAVADO - %d chars]", b.LockChars)
			}
			if b.ExpiresAt != nil {
				line += fmt.Sprintf(" [expira em %s (%s)]",
					formatRemaining(time.Until(*b.ExpiresAt)), b.ExpiresAt.Local().Format("15:04"))
			}
			ativos = append(ativos, line)
		}

		fmt.Println("=== Status do Open Turkey ===")
		fmt.Println()
		printSection("Blocos ativos:", ativos)
		fmt.Println()
		printSection("Blocos inativos:", inativos)
		fmt.Println()
		fmt.Printf("Total: %d blocos (%d ativos, %d inativo)\n", len(st.Blocks), len(ativos), len(inativos))
		return nil
	}),
}

func printSection(title string, lines []string) {
	fmt.Println(title)
	if len(lines) == 0 {
		fmt.Println("  (nenhum)")
		return
	}
	for _, l := range lines {
		fmt.Println(l)
	}
}

// expirySuffix formata " (expira às 15:30)" para blocos com prazo.
func expirySuffix(t *time.Time) string {
	if t == nil {
		return ""
	}
	return fmt.Sprintf(" — expira em %s (%s)", formatRemaining(time.Until(*t)), t.Local().Format("02/01 15:04"))
}

// formatRemaining arredonda uma duração para exibição ("1h20m", "45s").
func formatRemaining(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	if d >= time.Minute {
		d = d.Round(time.Minute)
		s := d.String() // ex.: "1h20m0s"
		return s[:len(s)-2]
	}
	return d.Round(time.Second).String()
}

func init() {
	startCmd.Flags().Bool("lock", false, "Travar o bloco (requer desafio para desativar)")
	startCmd.Flags().Int("lock-chars", lock.DefaultLockChars, "Quantidade de caracteres do desafio de desbloqueio")
	startCmd.Flags().Duration("for", 0, "Desativar automaticamente após esse tempo (ex.: 25m, 2h, 1h30m)")

	rootCmd.AddCommand(startCmd)
	rootCmd.AddCommand(stopCmd)
	rootCmd.AddCommand(unlockCmd)
	rootCmd.AddCommand(statusCmd)
}
