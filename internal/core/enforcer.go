package core

import (
	"errors"
	"fmt"
	"log"

	"github.com/brunodcdo/open-turkey/internal/blocker"
)

// Enforcer abstrai as camadas de bloqueio do sistema. Existe para que o núcleo
// possa ser testado sem mexer em /etc/hosts, iptables, etc.
type Enforcer interface {
	// Apply recria todas as camadas com os domínios/apps informados e mata
	// os processos bloqueados.
	Apply(domains, apps []string) error
	// Ensure verifica cada camada e reaplica só o que estiver faltando
	// (usado pelo daemon a cada ciclo). Também mata processos bloqueados.
	Ensure(domains, apps []string) error
	// Clear remove todas as camadas (nenhum bloco ativo).
	Clear() error
}

// SystemEnforcer é a implementação real, baseada no pacote blocker.
type SystemEnforcer struct{}

// Apply implementa Enforcer.
func (SystemEnforcer) Apply(domains, apps []string) error {
	// Camada 1: /etc/hosts — redireciona domínios para 0.0.0.0.
	if err := blocker.ApplyHosts(domains); err != nil {
		return fmt.Errorf("erro ao aplicar bloqueio no /etc/hosts: %w", err)
	}
	// Camada 2: iptables — bloqueia conexões para os IPs dos sites.
	if err := blocker.ApplyFirewall(domains); err != nil {
		return fmt.Errorf("erro ao aplicar bloqueio no firewall: %w", err)
	}
	// Camada 3: políticas de navegador (Firefox/Chrome/Chromium/Brave).
	if err := blocker.ApplyBrowserPolicies(domains); err != nil {
		return fmt.Errorf("erro ao aplicar políticas de navegador: %w", err)
	}
	// Camada 4: mata processos bloqueados.
	if len(apps) > 0 {
		blocker.KillBlocked(apps)
	}
	return nil
}

// Ensure implementa Enforcer. Se uma camada falhar, as outras ainda são
// verificadas — um erro no iptables não deve impedir o bloqueio via hosts.
func (SystemEnforcer) Ensure(domains, apps []string) error {
	var errs []error

	if !blocker.IsHostsApplied(domains) {
		log.Println("daemon: /etc/hosts desatualizado, reaplicando bloqueios")
		if err := blocker.ApplyHosts(domains); err != nil {
			errs = append(errs, fmt.Errorf("/etc/hosts: %w", err))
		}
	}
	if !blocker.IsFirewallApplied() {
		log.Println("daemon: regras de firewall ausentes, reaplicando")
		if err := blocker.ApplyFirewall(domains); err != nil {
			errs = append(errs, fmt.Errorf("firewall: %w", err))
		}
	}
	if !blocker.IsBrowserPoliciesApplied(domains) {
		log.Println("daemon: políticas de navegador desatualizadas, reaplicando")
		if err := blocker.ApplyBrowserPolicies(domains); err != nil {
			errs = append(errs, fmt.Errorf("políticas de navegador: %w", err))
		}
	}
	if len(apps) > 0 {
		killed, err := blocker.KillBlocked(apps)
		if err != nil {
			errs = append(errs, fmt.Errorf("processos: %w", err))
		}
		if killed > 0 {
			log.Printf("daemon: %d processos bloqueados encerrados", killed)
		}
	}
	return errors.Join(errs...)
}

// Clear implementa Enforcer.
func (SystemEnforcer) Clear() error {
	if err := blocker.RemoveHosts(); err != nil {
		return fmt.Errorf("erro ao remover bloqueio do /etc/hosts: %w", err)
	}
	if err := blocker.RemoveFirewall(); err != nil {
		return fmt.Errorf("erro ao remover bloqueio do firewall: %w", err)
	}
	if err := blocker.RemoveBrowserPolicies(); err != nil {
		return fmt.Errorf("erro ao remover políticas de navegador: %w", err)
	}
	return nil
}

// LogEnforcer não altera o sistema: só registra o que seria aplicado.
// Usado por "open-turkey daemon --dry-run" para desenvolver a GUI sem root.
type LogEnforcer struct{ last string }

// Apply implementa Enforcer.
func (l *LogEnforcer) Apply(domains, apps []string) error {
	log.Printf("dry-run: aplicar %d domínios %v e %d apps %v", len(domains), domains, len(apps), apps)
	l.last = fmt.Sprint(domains, apps)
	return nil
}

// Ensure implementa Enforcer (registra só quando o conjunto muda).
func (l *LogEnforcer) Ensure(domains, apps []string) error {
	if s := fmt.Sprint(domains, apps); s != l.last {
		return l.Apply(domains, apps)
	}
	return nil
}

// Clear implementa Enforcer.
func (l *LogEnforcer) Clear() error {
	if l.last != "" {
		log.Printf("dry-run: remover todas as camadas")
		l.last = ""
	}
	return nil
}
