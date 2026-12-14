// Package daemon implementa o serviço em segundo plano do Open Turkey.
//
// O daemon roda como serviço systemd (root) e tem duas responsabilidades:
//
//  1. Fiscalização: a cada 5 segundos processa timers e agendamentos e garante
//     que todas as camadas de bloqueio estejam aplicadas — se alguém editar o
//     /etc/hosts ou limpar o iptables, ele reaplica. Também mata processos de
//     apps bloqueados a cada ciclo.
//  2. API: atende a GUI via HTTP/JSON num socket Unix (ver internal/api).
//
// SIGTERM/SIGINT encerram de forma limpa (graceful shutdown).
package daemon

import (
	"context"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/brunodcdo/open-turkey/internal/api"
	"github.com/brunodcdo/open-turkey/internal/core"
	"github.com/brunodcdo/open-turkey/internal/db"
	"github.com/brunodcdo/open-turkey/pkg/client"
)

// Interval é o intervalo entre ciclos de fiscalização.
const Interval = 5 * time.Second

// Options configura o daemon. Os valores zero correspondem à execução normal
// (via systemd, como root).
type Options struct {
	// DBPath sobrescreve o caminho do banco (padrão: db.DefaultDBPath).
	DBPath string
	// DryRun não toca no sistema (hosts, iptables, navegadores, processos):
	// só registra no log o que seria aplicado. Útil para desenvolver a GUI.
	DryRun bool
}

// Run inicia o daemon e bloqueia até receber SIGTERM/SIGINT.
func Run(opts Options) error {
	dbPath := opts.DBPath
	if dbPath == "" {
		dbPath = db.DefaultDBPath
	}
	if err := os.MkdirAll(filepath.Dir(dbPath), 0755); err != nil {
		return err
	}
	database, err := db.OpenDB(dbPath)
	if err != nil {
		return err
	}
	defer database.Close()

	var enf core.Enforcer = core.SystemEnforcer{}
	if opts.DryRun {
		log.Println("daemon: modo --dry-run: nenhuma camada de bloqueio será alterada")
		enf = &core.LogEnforcer{}
	}
	svc := core.New(database, enf)

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGTERM, syscall.SIGINT)

	// A API é um extra: se o socket não puder ser criado, a fiscalização
	// continua mesmo assim (só a GUI fica indisponível).
	srv := api.New(svc)
	socket := client.SocketPath()
	if ln, err := api.Listen(socket); err != nil {
		log.Printf("daemon: API indisponível: %v", err)
	} else {
		log.Printf("daemon: API escutando em %s", socket)
		go func() {
			if err := srv.Serve(ln); err != nil {
				log.Printf("daemon: erro na API: %v", err)
			}
		}()
		defer os.Remove(socket)
	}

	ticker := time.NewTicker(Interval)
	defer ticker.Stop()

	log.Println("daemon: iniciando loop de fiscalização do Open Turkey")
	enforce(svc)

	for {
		select {
		case <-ticker.C:
			enforce(svc)
		case sig := <-sigChan:
			log.Printf("daemon: sinal recebido (%v), encerrando graciosamente...", sig)
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			srv.Shutdown(ctx)
			cancel()
			return nil
		}
	}
}

// enforce executa um ciclo. Erros são logados, nunca interrompem o daemon —
// resiliência é prioridade.
func enforce(svc *core.Service) {
	events, err := svc.Enforce()
	for _, e := range events {
		log.Printf("daemon: %s", e)
	}
	if err != nil {
		log.Printf("daemon: erro no ciclo de fiscalização: %v", err)
	}
}
