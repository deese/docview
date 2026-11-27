package main

import (
	"embed"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	app := NewApp()

	err := wails.Run(&options.App{
		Title:     "Docview",
		Width:     1280,
		Height:    820,
		MinWidth:  720,
		MinHeight: 480,
		Frameless: true,
		AssetServer: &assetserver.Options{
			Assets:  assets,
			Handler: docHandler{app: app},
		},
		// A second launch (for example `docview py:split`) reuses this window.
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId:               "7c1f4a52-9d3e-4b8a-a6f0-2e5d8c91b347",
			OnSecondInstanceLaunch: app.handleSecondInstance,
		},
		BackgroundColour: &options.RGBA{R: 20, G: 23, B: 27, A: 255},
		OnStartup:        app.startup,
		OnShutdown:       app.shutdown,
		Bind:             []interface{}{app},
		Windows: &windows.Options{
			Theme: windows.SystemDefault,
		},
	})
	if err != nil {
		println("Error:", err.Error())
	}
}
