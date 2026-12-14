package apps

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProcessFromExec(t *testing.T) {
	tests := map[string]string{
		"/usr/bin/discord %U": "discord",
		"discord":             "discord",
		"env BAMF_DESKTOP_FILE_HINT=x /opt/Foo/Foo --flag %F": "Foo",
		`"/opt/My App/app" --x`:                               "app",
		"/usr/bin/flatpak run --branch=stable --arch=x86_64 --command=spotify com.spotify.Client": "com.spotify.Client",
		"flatpak run com.discordapp.Discord @@u %U @@":                                            "com.discordapp.Discord",
		"sh -c 'foo bar'":                  "",
		"/snap/bin/telegram-desktop -- %u": "telegram-desktop",
		"":                                 "",
	}
	for in, want := range tests {
		if got := ProcessFromExec(in); got != want {
			t.Errorf("ProcessFromExec(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestInstalledIn(t *testing.T) {
	a := t.TempDir()
	b := t.TempDir()
	write := func(dir, name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write(a, "discord.desktop", "[Desktop Entry]\nType=Application\nName=Discord\nExec=/usr/bin/discord\nIcon=discord\n[Desktop Action new]\nName=Ignored\nExec=other\n")
	write(a, "hidden.desktop", "[Desktop Entry]\nType=Application\nName=Hidden\nExec=hidden\nNoDisplay=true\n")
	write(a, "link.desktop", "[Desktop Entry]\nType=Link\nName=Link\nURL=http://x\n")
	// Mesmo ID em diretório de menor prioridade: ignorado.
	write(b, "discord.desktop", "[Desktop Entry]\nType=Application\nName=Discord Old\nExec=/opt/old-discord\n")
	write(b, "spotify.desktop", "[Desktop Entry]\nType=Application\nName=Spotify\nExec=flatpak run com.spotify.Client\n")

	got, err := installedIn([]string{a, b, filepath.Join(a, "missing")})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %+v", got)
	}
	if got[0].Label != "Discord" || got[0].Process != "discord" || got[0].Icon != "discord" || got[0].Source != "installed" {
		t.Errorf("got[0] = %+v", got[0])
	}
	if got[1].Label != "Spotify" || got[1].Process != "com.spotify.Client" {
		t.Errorf("got[1] = %+v", got[1])
	}
}

func TestRunning(t *testing.T) {
	apps, err := Running()
	if err != nil {
		t.Fatal(err)
	}
	// O próprio binário de teste deve aparecer (roda como o usuário atual).
	self, _ := os.Executable()
	found := false
	for _, a := range apps {
		if a.Process == filepath.Base(self) {
			found = true
		}
	}
	if !found {
		t.Errorf("processo de teste %q não encontrado em %d apps", filepath.Base(self), len(apps))
	}
}
