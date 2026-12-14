// Command open-turkey-gui is the Open Turkey graphical interface.
//
// It runs as the regular user and talks to the daemon (root) through the API
// on the Unix socket (pkg/client). It needs CGo (Wails + GTK4/WebKitGTK 6.0),
// so it is a separate Go module: the main module still builds with
// CGO_ENABLED=0.
//
// Usage:
//
//	open-turkey-gui          open the window
//	open-turkey-gui --tray   start with only the tray icon (autostart)
package main

import (
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"io/fs"
	"log"

	"github.com/achrafthegeek/open-turkey-gui/pkg/client"
	"github.com/achrafthegeek/open-turkey-gui/pkg/model"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

//go:embed all:frontend/dist
var assets embed.FS

// AppID identifies the app on Wayland/GTK and matches the .desktop file name.
const AppID = "io.github.openturkey.OpenTurkey"

func main() {
	trayOnly := flag.Bool("tray", false, "start minimized to the system tray")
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
			// Closing the window sends it to the tray; only "Quit" exits the app.
			DisableQuitOnLastWindowClosed: true,
			ApplicationID:                 AppID,
		},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: AppID,
			// Launching the app again (menu, autostart) just raises the existing window.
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
	// Closing the window only hides it; the tray icon stays available.
	win.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		win.Hide()
		e.Cancel()
	})

	gui.attach(app, win)

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}

// marshalError hands the frontend a {code, message} object in error.cause so
// the UI can show its own friendlier messages.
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
