package main

import (
	"embed"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"docview/internal/settings"
)

//go:embed all:frontend/dist
var assets embed.FS

// nativeDarkEnabled reports whether Chromium's own dark mode is on for this run,
// the default when Windows is in dark mode. A CSS inversion filter does the same
// job for documentation pages but forces grayscale text anti-aliasing instead of
// ClearType. Setting DOCVIEW_NATIVE_DARK=0 falls back to the filter, in case the
// native mode misbehaves on some docset.
//
// Chromium applies it to the whole window, interface included, and it cannot be
// switched off for a light theme (neither CSS nor a switch is read after
// startup): with Windows in light mode it would darken the light palette into
// grays that belong to no theme. So it is only on when Windows is dark at
// startup, and decided once so the flag and the interface always agree.
var nativeDarkEnabled = sync.OnceValue(func() bool {
	return os.Getenv("DOCVIEW_NATIVE_DARK") != "0" && systemIsDark()
})

// browserArgs lists the extra Chromium switches for WebView2: the dark mode
// one when enabled, plus anything in extra (DOCVIEW_BROWSER_ARGS, separated by
// spaces) so other switches can be tried without rebuilding.
func browserArgs(nativeDark bool, extra string) []string {
	var args []string
	if nativeDark {
		args = append(args, "--blink-settings=forceDarkModeEnabled=true")
	}
	return append(args, strings.Fields(extra)...)
}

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
		Windows: application.WindowsOptions{
			AdditionalBrowserArgs: browserArgs(nativeDarkEnabled(), os.Getenv("DOCVIEW_BROWSER_ARGS")),
		},
		// A second launch (for example `docview py:split`) reuses this window.
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID:               "7c1f4a52-9d3e-4b8a-a6f0-2e5d8c91b347",
			OnSecondInstanceLaunch: app.handleSecondInstance,
		},
	})

	statePath := filepath.Join(filepath.Dir(app.settingsPath), "window.json")
	state, hasState := settings.LoadWindowState(statePath)
	prefs := app.Settings().General
	app.window = wails.Window.NewWithOptions(windowOptions(pointOnMonitor, prefs, state, hasState))

	app.shell = newShell(wails, app.window, statePath, func() settings.General { return app.Settings().General })
	app.window.RegisterHook(events.Common.WindowClosing, app.shell.onClosing)
	if err := app.shell.apply(prefs); err != nil {
		fmt.Fprintln(os.Stderr, "docview:", err) // e.g. the shortcut is taken; the app still starts
	}

	if err := wails.Run(); err != nil {
		log.Fatal(err)
	}
}
