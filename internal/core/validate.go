package core

import (
	"strings"

	"github.com/brunodcdo/open-turkey/pkg/model"
)

// MinAppNameLen é o tamanho mínimo de um nome de processo bloqueado.
//
// O bloqueio de apps compara o nome com /proc/<pid>/comm (igualdade) e também
// verifica se ele aparece como SUBSTRING de qualquer argumento em
// /proc/<pid>/cmdline (ver blocker.matchesBlockedProcess). Um nome curto como
// "a" casaria com praticamente todos os processos do sistema.
const MinAppNameLen = 3

// protectedArgs são trechos de linha de comando de processos que nunca podem
// ser mortos. Se o nome a bloquear for substring de algum deles, recusamos:
// matar o daemon desligaria o bloqueio, e matar o compositor/sessão derrubaria
// a área de trabalho inteira.
var protectedArgs = []string{
	// O próprio Open Turkey (daemon roda como "open-turkey-bin daemon").
	"/usr/local/bin/open-turkey-bin",
	"/usr/local/bin/open-turkey",
	"/usr/local/bin/open-turkey-gui",
	"daemon",
	// Sessão, compositor e serviços essenciais.
	"systemd", "dbus-daemon", "dbus-broker", "sudo", "login",
	"kwin_wayland", "kwin_x11", "plasmashell", "ksmserver",
	"gnome-shell", "mutter", "xwayland", "xorg",
	"sddm", "gdm", "lightdm", "pipewire", "wireplumber",
	"bash", "zsh", "fish",
}

// validateAppName verifica se um nome de processo é seguro para bloquear.
func validateAppName(name string) error {
	n := strings.ToLower(strings.TrimSpace(name))
	if len(n) < MinAppNameLen {
		return newErr(model.ErrUnsafeAppName,
			"nome de processo '%s' é curto demais (mínimo %d caracteres): casaria com processos demais",
			name, MinAppNameLen)
	}
	for _, p := range protectedArgs {
		if strings.Contains(p, n) {
			return newErr(model.ErrUnsafeAppName,
				"nome de processo '%s' casaria com um processo essencial ('%s') e não pode ser bloqueado",
				name, p)
		}
	}
	return nil
}
