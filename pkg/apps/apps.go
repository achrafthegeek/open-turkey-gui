// Package apps lista aplicativos que o usuário pode querer bloquear: processos
// em execução e aplicativos instalados (arquivos .desktop).
//
// Roda como o usuário comum (na GUI), sem privilégios. O resultado é um nome
// de processo adequado para "block add-app" — lembrando que o bloqueio compara
// com /proc/<pid>/comm (igualdade) e procura o nome como substring na linha de
// comando (/proc/<pid>/cmdline).
package apps

import (
	"bufio"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
)

// App é um candidato a bloqueio.
type App struct {
	// Process é o nome a ser bloqueado (ex.: "discord", "com.spotify.Client").
	Process string `json:"process"`
	// Label é o nome amigável (Name= do .desktop, ou o próprio processo).
	Label string `json:"label"`
	// Icon é o valor de Icon= do .desktop (nome de ícone ou caminho), se houver.
	Icon string `json:"icon,omitempty"`
	// Source é "running" ou "installed".
	Source string `json:"source"`
	// Detail traz informação extra (caminho do executável ou linha Exec=).
	Detail string `json:"detail,omitempty"`
}

// ============================================================================
// Processos em execução
// ============================================================================

// ignoredRunning são processos de infraestrutura que não faz sentido oferecer.
var ignoredRunning = map[string]bool{
	"systemd": true, "dbus-daemon": true, "dbus-broker": true, "dbus-broker-launch": true,
	"pipewire": true, "pipewire-pulse": true, "wireplumber": true, "xdg-desktop-portal": true,
	"xdg-document-portal": true, "xdg-permission-store": true, "kwin_wayland": true,
	"plasmashell": true, "ksmserver": true, "kded6": true, "kded5": true, "xwayland": true,
	"gnome-shell": true, "at-spi-bus-launcher": true, "at-spi2-registryd": true,
	"bash": true, "zsh": true, "fish": true, "sh": true, "sudo": true, "ssh-agent": true,
	"gpg-agent": true, "open-turkey-gui": true, "bwrap": true, "flatpak-session-helper": true,
}

// Running lista os processos do usuário atual, sem duplicatas.
func Running() ([]App, error) {
	return runningIn("/proc", uint32(os.Getuid()))
}

func runningIn(procDir string, uid uint32) ([]App, error) {
	entries, err := os.ReadDir(procDir)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []App
	for _, e := range entries {
		if _, err := strconv.Atoi(e.Name()); err != nil {
			continue
		}
		dir := filepath.Join(procDir, e.Name())
		var st syscall.Stat_t
		if err := syscall.Stat(dir, &st); err != nil || st.Uid != uid {
			continue
		}
		cmdline, err := os.ReadFile(filepath.Join(dir, "cmdline"))
		if err != nil || len(cmdline) == 0 {
			continue // threads de kernel não têm cmdline
		}
		commB, _ := os.ReadFile(filepath.Join(dir, "comm"))
		comm := strings.TrimSpace(string(commB))

		exe, _ := os.Readlink(filepath.Join(dir, "exe"))
		exe = strings.TrimSuffix(exe, " (deleted)")

		// Preferimos o nome do executável: o comm é truncado em 15 caracteres
		// ("telegram-deskto"). Interpretadores (python, node...) são a exceção:
		// aí o comm costuma ser mais específico.
		name := comm
		if base := filepath.Base(exe); exe != "" && !isInterpreter(base) {
			name = base
		}
		if name == "" || isBackgroundProcess(name, exe) {
			continue
		}
		key := strings.ToLower(name)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, App{Process: name, Label: name, Source: "running", Detail: exe})
	}
	sortApps(out)
	return out, nil
}

// ignoredPrefixes são famílias de serviços de sessão (KDE/GNOME/freedesktop).
var ignoredPrefixes = []string{
	"(", "kworker", "akonadi", "baloo", "kactivitymanage", "kwalletd", "kdeconnect",
	"org_kde", "xdg-", "gvfs", "at-spi", "polkit", "evolution-", "gsd-", "ibus",
	"fcitx", "kglobalaccel", "kaccess", "powerdevil", "drkonqi", "startplasma",
	"plasma-", "kscreen", "ksecretd", "obex", "geoclue", "systemd-",
}

// isBackgroundProcess filtra serviços da sessão, que ninguém quer bloquear.
func isBackgroundProcess(name, exe string) bool {
	lower := strings.ToLower(name)
	if ignoredRunning[lower] {
		return true
	}
	for _, p := range ignoredPrefixes {
		if strings.HasPrefix(lower, p) {
			return true
		}
	}
	// Executáveis auxiliares ficam em /usr/lib*/ e /usr/libexec/.
	for _, dir := range []string{"/usr/lib/", "/usr/lib64/", "/usr/libexec/", "/lib/"} {
		if strings.HasPrefix(exe, dir) {
			return true
		}
	}
	return false
}

func isInterpreter(base string) bool {
	for _, p := range []string{"python", "node", "java", "perl", "ruby", "electron", "ld-linux"} {
		if strings.HasPrefix(base, p) {
			return true
		}
	}
	return false
}

// ============================================================================
// Aplicativos instalados (.desktop)
// ============================================================================

// Installed lista aplicativos com entrada .desktop visível.
func Installed() ([]App, error) {
	return installedIn(applicationDirs())
}

// applicationDirs devolve os diretórios "applications" do XDG, em ordem de
// prioridade (o primeiro .desktop com um dado ID vence).
func applicationDirs() []string {
	home, _ := os.UserHomeDir()
	dataHome := os.Getenv("XDG_DATA_HOME")
	if dataHome == "" && home != "" {
		dataHome = filepath.Join(home, ".local/share")
	}
	dataDirs := os.Getenv("XDG_DATA_DIRS")
	if dataDirs == "" {
		dataDirs = "/usr/local/share:/usr/share"
	}

	var dirs []string
	if dataHome != "" {
		dirs = append(dirs, filepath.Join(dataHome, "applications"),
			filepath.Join(dataHome, "flatpak/exports/share/applications"))
	}
	for _, d := range strings.Split(dataDirs, ":") {
		if d != "" {
			dirs = append(dirs, filepath.Join(d, "applications"))
		}
	}
	dirs = append(dirs, "/var/lib/flatpak/exports/share/applications", "/var/lib/snapd/desktop/applications")
	return dedupe(dirs)
}

func installedIn(dirs []string) ([]App, error) {
	seenID := map[string]bool{}
	seenProc := map[string]bool{}
	var out []App
	for _, dir := range dirs {
		files, err := filepath.Glob(filepath.Join(dir, "*.desktop"))
		if err != nil {
			continue
		}
		for _, f := range files {
			id := filepath.Base(f)
			if seenID[id] {
				continue
			}
			seenID[id] = true

			entry, err := parseDesktopFile(f)
			if err != nil || !entry.visible() {
				continue
			}
			proc := ProcessFromExec(entry.exec)
			if proc == "" || seenProc[strings.ToLower(proc)] {
				continue
			}
			seenProc[strings.ToLower(proc)] = true
			label := entry.name
			if label == "" {
				label = proc
			}
			out = append(out, App{Process: proc, Label: label, Icon: entry.icon, Source: "installed", Detail: entry.exec})
		}
	}
	sortApps(out)
	return out, nil
}

type desktopEntry struct {
	name, exec, icon, typ string
	noDisplay, hidden     bool
	terminal              bool
}

func (e desktopEntry) visible() bool {
	return e.typ == "Application" && !e.noDisplay && !e.hidden && e.exec != ""
}

// parseDesktopFile lê as chaves relevantes da seção [Desktop Entry].
func parseDesktopFile(path string) (desktopEntry, error) {
	f, err := os.Open(path)
	if err != nil {
		return desktopEntry{}, err
	}
	defer f.Close()

	var e desktopEntry
	inMain := false
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") {
			inMain = line == "[Desktop Entry]"
			continue
		}
		if !inMain {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch k {
		case "Name":
			e.name = v
		case "Exec":
			e.exec = v
		case "Icon":
			e.icon = v
		case "Type":
			e.typ = v
		case "NoDisplay":
			e.noDisplay = v == "true"
		case "Hidden":
			e.hidden = v == "true"
		case "Terminal":
			e.terminal = v == "true"
		}
	}
	return e, sc.Err()
}

// ProcessFromExec deduz o nome de processo a bloquear a partir de uma linha
// Exec= de um .desktop.
//
//	"/usr/bin/discord %U"                          → "discord"
//	"env BAMF=1 /opt/foo/Foo --x"                  → "Foo"
//	"/usr/bin/flatpak run --branch=stable com.x.Y" → "com.x.Y"
//
// Para Flatpak usamos o ID do app: ele aparece na linha de comando do bwrap
// que isola o app, e matar o bwrap encerra todo o sandbox.
func ProcessFromExec(exec string) string {
	args := splitExec(exec)
	// Remove "env" e atribuições VAR=valor.
	for len(args) > 0 {
		a := args[0]
		if filepath.Base(a) == "env" || (strings.Contains(a, "=") && !strings.HasPrefix(a, "/") && !strings.HasPrefix(a, "-")) {
			args = args[1:]
			continue
		}
		break
	}
	if len(args) == 0 {
		return ""
	}
	base := filepath.Base(args[0])
	switch base {
	case "flatpak":
		seenRun := false
		for _, a := range args[1:] {
			if a == "run" {
				seenRun = true
				continue
			}
			if seenRun && !strings.HasPrefix(a, "-") {
				return a
			}
		}
		return ""
	case "sh", "bash", "zsh", "dash":
		return "" // scripts de shell: não dá para inferir com segurança
	}
	return base
}

// splitExec divide uma linha Exec= respeitando aspas e removendo os códigos
// de campo (%f, %U, ...), conforme a Desktop Entry Specification.
func splitExec(exec string) []string {
	var args []string
	var cur strings.Builder
	inQuote := false
	hasToken := false
	for i := 0; i < len(exec); i++ {
		c := exec[i]
		switch {
		case c == '"':
			inQuote = !inQuote
			hasToken = true
		case c == '\\' && inQuote && i+1 < len(exec):
			i++
			cur.WriteByte(exec[i])
		case (c == ' ' || c == '\t') && !inQuote:
			if hasToken {
				args = append(args, cur.String())
				cur.Reset()
				hasToken = false
			}
		default:
			cur.WriteByte(c)
			hasToken = true
		}
	}
	if hasToken {
		args = append(args, cur.String())
	}
	out := args[:0]
	for _, a := range args {
		if len(a) == 2 && a[0] == '%' {
			continue
		}
		out = append(out, a)
	}
	return out
}

func sortApps(a []App) {
	sort.Slice(a, func(i, j int) bool {
		return strings.ToLower(a[i].Label) < strings.ToLower(a[j].Label)
	})
}

func dedupe(in []string) []string {
	seen := map[string]bool{}
	out := in[:0]
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}
