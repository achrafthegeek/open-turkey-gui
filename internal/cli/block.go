// Este arquivo define os comandos CLI para gerenciar blocos no Open Turkey.
//
// Um "bloco" é um grupo nomeado de sites e aplicativos que o usuário deseja
// bloquear juntos. Por exemplo, um bloco "redes-sociais" pode conter os
// domínios facebook.com, instagram.com e os processos discord, telegram.
//
// Os comandos aqui são uma camada fina sobre o pacote core, que concentra as
// regras de negócio (as mesmas usadas pela API do daemon / GUI):
//  1. Abre o serviço (newService)
//  2. Chama a operação correspondente no core
//  3. Exibe o resultado (erros são exibidos por Execute, em root.go)
//
// Todos os subcomandos ficam sob "open-turkey block":
//   - open-turkey block create [nome]
//   - open-turkey block add-site [bloco] [domínios...]
//   - open-turkey block remove-site [bloco] [domínios...]
//   - open-turkey block add-app [bloco] [processos...]
//   - open-turkey block remove-app [bloco] [processos...]
//   - open-turkey block list
//   - open-turkey block info [nome]
//   - open-turkey block remove [nome]
//   - open-turkey block schedule add|list|remove (ver schedule.go)
package cli

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/brunodcdo/open-turkey/internal/core"
	"github.com/brunodcdo/open-turkey/internal/db"
	"github.com/spf13/cobra"
)

// --------------------------------------------------------------------------
// Abertura do banco e do serviço
// --------------------------------------------------------------------------

// openDB abre a conexão com o banco de dados SQLite, criando o diretório pai
// caso não exista (o SQLite cria o arquivo .db, mas não diretórios).
func openDB() (*db.DB, error) {
	dir := filepath.Dir(db.DefaultDBPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, fmt.Errorf("erro ao criar diretório do banco de dados '%s': %w", dir, err)
	}
	return db.OpenDB(db.DefaultDBPath)
}

// newService abre o banco e devolve o serviço do núcleo com as camadas reais
// de bloqueio. A função close deve ser chamada ao final (defer).
//
// O CLI fala direto com o banco (e não com a API do daemon) de propósito:
// assim ele continua funcionando mesmo se o daemon estiver parado.
func newService() (svc *core.Service, closeFn func(), err error) {
	database, err := openDB()
	if err != nil {
		return nil, nil, err
	}
	return core.New(database, core.SystemEnforcer{}), func() { database.Close() }, nil
}

// withService é um atalho para comandos que só precisam do serviço.
func withService(fn func(svc *core.Service, args []string) error) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		svc, closeFn, err := newService()
		if err != nil {
			return err
		}
		defer closeFn()
		return fn(svc, args)
	}
}

// --------------------------------------------------------------------------
// Comando pai: block
// --------------------------------------------------------------------------

var blockCmd = &cobra.Command{
	Use:   "block",
	Short: "Gerenciar blocos de sites e aplicativos",
}

// Uso: open-turkey block create redes-sociais
var blockCreateCmd = &cobra.Command{
	Use:   "create [nome]",
	Short: "Criar um novo bloco",
	Args:  cobra.ExactArgs(1),
	RunE: withService(func(svc *core.Service, args []string) error {
		if err := svc.CreateBlock(args[0]); err != nil {
			return err
		}
		fmt.Printf("Bloco '%s' criado com sucesso.\n", args[0])
		return nil
	}),
}

// Uso: open-turkey block add-site redes-sociais facebook.com instagram.com
// Os domínios são normalizados (URLs completas viram só o host).
var blockAddSiteCmd = &cobra.Command{
	Use:   "add-site [bloco] [domínios...]",
	Short: "Adicionar sites a um bloco",
	Args:  cobra.MinimumNArgs(2),
	RunE: withService(func(svc *core.Service, args []string) error {
		if err := svc.AddSites(args[0], args[1:]); err != nil {
			return err
		}
		fmt.Printf("Sites adicionados ao bloco '%s' com sucesso.\n", args[0])
		return nil
	}),
}

// Uso: open-turkey block remove-site redes-sociais facebook.com
// Permitido mesmo em blocos travados. Se o bloco ativo ficar vazio, é desativado.
var blockRemoveSiteCmd = &cobra.Command{
	Use:   "remove-site [bloco] [domínios...]",
	Short: "Remover sites de um bloco",
	Args:  cobra.MinimumNArgs(2),
	RunE: withService(func(svc *core.Service, args []string) error {
		if err := svc.RemoveSites(args[0], args[1:]); err != nil {
			return err
		}
		fmt.Printf("Sites removidos do bloco '%s' com sucesso.\n", args[0])
		return nil
	}),
}

// Uso: open-turkey block add-app redes-sociais discord telegram
var blockAddAppCmd = &cobra.Command{
	Use:   "add-app [bloco] [processos...]",
	Short: "Adicionar aplicativos a um bloco",
	Args:  cobra.MinimumNArgs(2),
	RunE: withService(func(svc *core.Service, args []string) error {
		if err := svc.AddApps(args[0], args[1:]); err != nil {
			return err
		}
		fmt.Printf("Aplicativos adicionados ao bloco '%s' com sucesso.\n", args[0])
		return nil
	}),
}

// Uso: open-turkey block remove-app redes-sociais discord
var blockRemoveAppCmd = &cobra.Command{
	Use:   "remove-app [bloco] [processos...]",
	Short: "Remover aplicativos de um bloco",
	Args:  cobra.MinimumNArgs(2),
	RunE: withService(func(svc *core.Service, args []string) error {
		if err := svc.RemoveApps(args[0], args[1:]); err != nil {
			return err
		}
		fmt.Printf("Aplicativos removidos do bloco '%s' com sucesso.\n", args[0])
		return nil
	}),
}

// Uso: open-turkey block list
var blockListCmd = &cobra.Command{
	Use:   "list",
	Short: "Listar todos os blocos",
	Args:  cobra.NoArgs,
	RunE: withService(func(svc *core.Service, args []string) error {
		st, err := svc.Status()
		if err != nil {
			return err
		}
		if len(st.Blocks) == 0 {
			fmt.Println("Nenhum bloco cadastrado.")
			return nil
		}
		fmt.Printf("%-20s %-6s %-6s %s\n", "BLOCO", "SITES", "APPS", "CRIADO EM")
		for _, b := range st.Blocks {
			fmt.Printf("%-20s %-6d %-6d %s\n", b.Name, b.SiteCount, b.AppCount, b.CreatedAt)
		}
		return nil
	}),
}

// Uso: open-turkey block info redes-sociais
var blockInfoCmd = &cobra.Command{
	Use:   "info [nome]",
	Short: "Mostrar detalhes de um bloco",
	Args:  cobra.ExactArgs(1),
	RunE: withService(func(svc *core.Service, args []string) error {
		b, err := svc.GetBlock(args[0])
		if err != nil {
			return err
		}
		fmt.Printf("Bloco: %s\n", b.Name)
		fmt.Printf("Criado em: %s\n", b.CreatedAt)

		switch {
		case b.Active && b.Locked:
			fmt.Printf("Status: Ativo (Travado - %d caracteres)%s\n", b.LockChars, expirySuffix(b.ExpiresAt))
		case b.Active:
			fmt.Printf("Status: Ativo%s\n", expirySuffix(b.ExpiresAt))
		default:
			fmt.Printf("Status: Inativo\n")
		}

		fmt.Println()
		printList("Sites bloqueados", b.Sites)
		fmt.Println()
		printList("Aplicativos bloqueados", b.Apps)
		return nil
	}),
}

// Uso: open-turkey block remove redes-sociais (o bloco precisa estar inativo)
var blockRemoveCmd = &cobra.Command{
	Use:   "remove [nome]",
	Short: "Remover um bloco",
	Args:  cobra.ExactArgs(1),
	RunE: withService(func(svc *core.Service, args []string) error {
		if err := svc.RemoveBlock(args[0]); err != nil {
			return err
		}
		fmt.Printf("Bloco '%s' removido com sucesso.\n", args[0])
		return nil
	}),
}

func printList(title string, items []string) {
	if len(items) == 0 {
		fmt.Printf("%s: nenhum\n", title)
		return
	}
	fmt.Printf("%s:\n", title)
	for _, it := range items {
		fmt.Printf("  - %s\n", it)
	}
}

func init() {
	rootCmd.AddCommand(blockCmd)
	blockCmd.AddCommand(blockCreateCmd)
	blockCmd.AddCommand(blockAddSiteCmd)
	blockCmd.AddCommand(blockRemoveSiteCmd)
	blockCmd.AddCommand(blockAddAppCmd)
	blockCmd.AddCommand(blockRemoveAppCmd)
	blockCmd.AddCommand(blockListCmd)
	blockCmd.AddCommand(blockInfoCmd)
	blockCmd.AddCommand(blockRemoveCmd)
}
