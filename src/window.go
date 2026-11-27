package main

import (
	_ "embed"
	"fmt"
	"os"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"

	"docview/internal/settings"
)

//go:embed build/appicon.png
var trayIcon []byte

const (
	defaultWidth  = 1280
	defaultHeight = 820
	minWidth      = 720
	minHeight     = 480
)

// windowOptions builds the main window's options: the defaults, then the
// remembered size, position and maximized state, then the start-minimized
// preference. onScreen tells whether a point is on a connected monitor, so a
// remembered position that is not (a display was unplugged) is dropped.
func windowOptions(onScreen func(x, y int) bool, g settings.General, state settings.WindowState, hasState bool) application.WebviewWindowOptions {
	opts := application.WebviewWindowOptions{
		Title:            "Docview",
		Width:            defaultWidth,
		Height:           defaultHeight,
		MinWidth:         minWidth,
		MinHeight:        minHeight,
		Frameless:        true,
		BackgroundColour: application.NewRGB(20, 23, 27),
		URL:              "/",
		Windows:          application.WindowsWindow{Theme: application.SystemDefault},
	}
	if hasState && state.Width >= minWidth && state.Height >= minHeight {
		opts.Width, opts.Height = state.Width, state.Height
		// A point just inside the title bar: enough of the window to grab it.
		if onScreen(state.X+100, state.Y+10) {
			opts.InitialPosition = application.WindowXY
			opts.X, opts.Y = state.X, state.Y
		}
		if state.Maximised {
			opts.StartState = application.WindowStateMaximised
		}
	}
	if g.StartMinimized {
		if g.Tray {
			opts.Hidden = true // the tray icon is the way back
		} else {
			opts.StartState = application.WindowStateMinimised
		}
	}
	return opts
}

// shell owns what belongs to the native window rather than to the page: where
// it sits, the tray icon, the global shortcut and what closing means.
type shell struct {
	app       *application.App
	window    *application.WebviewWindow
	statePath string
	current   func() settings.General // the live preferences

	mu       sync.Mutex
	tray     *application.SystemTray
	trayLang string // the language the tray menu is in
	shortcut string // the accelerator registered right now, if any
	quitting bool
}

func newShell(app *application.App, window *application.WebviewWindow, statePath string, current func() settings.General) *shell {
	return &shell{app: app, window: window, statePath: statePath, current: current}
}

// apply makes the running window match the preferences. The shortcut goes first
// because it can fail (another program may own it) and nothing else should
// change if it does.
func (s *shell) apply(g settings.General) error {
	if err := s.setShortcut(g.GlobalShortcut); err != nil {
		return err
	}
	s.setTray(g.Tray, g.Language)
	return nil
}

func (s *shell) setShortcut(accelerator string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if accelerator == s.shortcut {
		return nil
	}
	if accelerator != "" {
		if err := s.app.GlobalShortcut.Register(accelerator, s.toggle); err != nil {
			return fmt.Errorf("shortcut %q is not available: %w", accelerator, err)
		}
	}
	if s.shortcut != "" {
		_ = s.app.GlobalShortcut.Unregister(s.shortcut)
	}
	s.shortcut = accelerator
	return nil
}

func (s *shell) setTray(on bool, lang string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case on && s.tray == nil:
		tray := s.app.SystemTray.New()
		tray.SetIcon(trayIcon)
		tray.SetTooltip("Docview")
		tray.OnClick(s.toggle)
		tray.SetMenu(s.trayMenu(lang))
		s.tray = tray
		s.trayLang = lang
	case on && s.trayLang != lang:
		s.tray.SetMenu(s.trayMenu(lang))
		s.trayLang = lang
	case !on && s.tray != nil:
		s.tray.Destroy()
		s.tray = nil
	}
}

func (s *shell) trayMenu(lang string) *application.Menu {
	menu := s.app.NewMenu()
	menu.Add(translate(lang, "tray.show")).OnClick(func(*application.Context) { s.show() })
	menu.AddSeparator()
	menu.Add(translate(lang, "tray.quit")).OnClick(func(*application.Context) { s.quit() })
	return menu
}

func (s *shell) show() {
	s.window.Show()
	if s.window.IsMinimised() {
		s.window.UnMinimise()
	}
	s.window.Focus()
}

// toggle hides the window if it is on screen and shows it otherwise.
func (s *shell) toggle() {
	if s.window.IsVisible() && !s.window.IsMinimised() {
		s.saveGeometry()
		s.window.Hide()
		return
	}
	s.show()
}

// closeRequested is the close button of the custom title bar.
func (s *shell) closeRequested() {
	s.saveGeometry()
	if g := s.current(); g.Tray && g.CloseToTray {
		s.window.Hide()
		return
	}
	s.quit()
}

// onClosing handles the window being closed from outside the page (Alt+F4, the
// taskbar). With CloseToTray on it hides instead of closing.
func (s *shell) onClosing(e *application.WindowEvent) {
	s.mu.Lock()
	quitting := s.quitting
	s.mu.Unlock()
	if quitting {
		return
	}
	s.saveGeometry()
	if g := s.current(); g.Tray && g.CloseToTray {
		e.Cancel()
		s.window.Hide()
	}
}

func (s *shell) quit() {
	s.mu.Lock()
	s.quitting = true
	s.mu.Unlock()
	s.saveGeometry()
	s.app.Quit()
}

// saveGeometry remembers the window's size and position. A minimized or hidden
// window reports meaningless coordinates, so it is skipped. A maximized one only
// records that fact and keeps the last normal size and position.
func (s *shell) saveGeometry() {
	if s.window.IsMinimised() || !s.window.IsVisible() {
		return
	}
	state, _ := settings.LoadWindowState(s.statePath)
	if s.window.IsMaximised() && state.Width > 0 {
		state.Maximised = true
	} else {
		x, y := s.window.Position()
		w, h := s.window.Size()
		state = settings.WindowState{X: x, Y: y, Width: w, Height: h, Maximised: s.window.IsMaximised()}
	}
	if err := settings.SaveWindowState(s.statePath, state); err != nil {
		fmt.Fprintln(os.Stderr, "docview: remember window:", err)
	}
}
