// Command open-turkey-gui é a interface gráfica do Open Turkey.
//
// Roda como o usuário comum e conversa com o daemon (root) pela API no socket
// Unix (pkg/client). Precisa de CGo (Wails + GTK4/WebKitGTK 6.0), por isso é um
// módulo Go separado: o módulo principal continua compilando com CGO_ENABLED=0.
//
// Uso:
//
//	open-turkey-gui          abre a janela
//	open-turkey-gui --tray   inicia só com o ícone na bandeja (autostart)
package main

import (
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"io/fs"
	"log"

	"github.com/brunodcdo/open-turkey/pkg/client"
	"github.com/brunodcdo/open-turkey/pkg/model"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

//go:embed all:frontend/dist
var assets embed.FS

// AppID identifica o app no Wayland/GTK e casa com o nome do arquivo .desktop.
const AppID = "io.github.openturkey.OpenTurkey"

func main() {
	trayOnly := flag.Bool("tray", false, "iniciar minimizado na bandeja do sistema")
	flag.Parse()

	dist, err := fs.Sub(assets, "frontend/dist")
	if err != nil {
		log.Fatal(err)
	}

	gui := NewGUI(client.New(""))

	app := application.New(application.Options{
		Name:        "Open Turkey",
		Description: "Website and app blocker for Linux",
		Icon:        appIconPNG(),
		Services:    []application.Service{application.NewService(gui)},
		Assets:      application.AssetOptions{Handler: application.AssetFileServerFS(dist)},
		Linux: application.LinuxOptions{
			// A janela fecha para a bandeja; só "Quit" encerra o app.
			DisableQuitOnLastWindowClosed: true,
			ApplicationID:                 AppID,
		},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: AppID,
			// Abrir o app de novo (menu, autostart) só traz a janela existente.
			OnSecondInstanceLaunch: func(application.SecondInstanceData) { gui.ShowWindow() },
		},
		MarshalError: marshalError,
	})

	win := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:             "main",
		Title:            "Open Turkey",
		Width:            1000,
		Height:           700,
		MinWidth:         760,
		MinHeight:        520,
		URL:              "/",
		Hidden:           *trayOnly,
		BackgroundColour: application.NewRGB(0x16, 0x17, 0x1b),
	})
	// Fechar a janela só a esconde: o ícone da bandeja continua disponível.
	win.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		win.Hide()
		e.Cancel()
	})

	gui.attach(app, win)

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}

// marshalError entrega ao frontend um objeto {code, message} em error.cause,
// para que a interface mostre mensagens próprias em inglês.
func marshalError(err error) []byte {
	out := model.APIError{Code: model.ErrInternal, Message: err.Error()}
	var ce *client.Error
	switch {
	case errors.As(err, &ce):
		out.Code, out.Message = ce.Code, ce.Message
	case errors.Is(err, client.ErrUnavailable):
		out.Code = "unavailable"
	}
	b, _ := json.Marshal(out)
	return b
}
