package cli

import (
	"bufio"
	"fmt"
	"os"

	"github.com/brunodcdo/open-turkey/internal/lock"
	"github.com/brunodcdo/open-turkey/pkg/model"
)

// promptChallenge mostra o desafio no terminal e lê o texto digitado.
// (A verificação em si fica em lock.Verify, chamada pelo core.)
func promptChallenge(challenge string) (string, error) {
	fmt.Println()
	fmt.Println("=== DESAFIO DE DESBLOQUEIO ===")
	fmt.Println()
	fmt.Printf("Para desbloquear, digite EXATAMENTE o texto abaixo (%d caracteres):\n", len(challenge))
	fmt.Println()
	fmt.Println(lock.FormatChallenge(challenge, 70))
	fmt.Println()
	fmt.Print("Digite o texto acima: ")

	// bufio.Scanner lê a linha inteira (fmt.Scan pararia no primeiro espaço).
	// Aumentamos o buffer para suportar desafios grandes.
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024)
	if !scanner.Scan() {
		if err := scanner.Err(); err != nil {
			return "", fmt.Errorf("erro ao ler entrada do usuário: %w", err)
		}
		return "", fmt.Errorf("entrada vazia — nenhum texto foi digitado")
	}
	return scanner.Text(), nil
}

// printUnlockFailure explica onde o texto digitado divergiu do desafio.
func printUnlockFailure(r model.UnlockResult) {
	fmt.Println()
	fmt.Println("Texto incorreto! Desbloqueio negado.")
	switch {
	case r.Position > 0:
		fmt.Printf("Erro na posição %d: esperado '%s', digitado '%s'\n", r.Position, r.Expected, r.Got)
	case r.TypedLen < r.RequiredLen:
		fmt.Printf("Texto muito curto! Você digitou %d caracteres, mas são necessários %d.\n", r.TypedLen, r.RequiredLen)
	default:
		fmt.Printf("Texto muito longo! Você digitou %d caracteres, mas são necessários %d.\n", r.TypedLen, r.RequiredLen)
	}
}
