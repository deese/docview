package main

import (
	"embed"
	"io/fs"
	"log"
	"net/http"

	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	app := NewApp()

	frontend, err := fs.Sub(assets, "frontend/dist")
	if err != nil {
		log.Fatal(err)
	}

	wails := application.New(application.Options{
		Name:        "Docview",
		Description: "Offline documentation browser for Dash docsets",
		Services:    []application.Service{application.NewService(app)},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(frontend),
			// Documentation pages, icons and reader assets are served by docHandler;
			// everything else falls through to the embedded frontend.
			Middleware: func(next http.Handler) http.Handler { return docHandler{app: app, next: next} },
		},
		// A second launch (for example `docview py:split`) reuses this window.
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID:               "7c1f4a52-9d3e-4b8a-a6f0-2e5d8c91b347",
			OnSecondInstanceLaunch: app.handleSecondInstance,
		},
	})

	app.window = wails.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "Docview",
		Width:            1280,
		Height:           820,
		MinWidth:         720,
		MinHeight:        480,
		Frameless:        true,
		BackgroundColour: application.NewRGB(20, 23, 27),
		URL:              "/",
		Windows:          application.WindowsWindow{Theme: application.SystemDefault},
	})

	if err := wails.Run(); err != nil {
		log.Fatal(err)
	}
}
