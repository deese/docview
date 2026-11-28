package main

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"

	"docview/internal/catalog"
	"docview/internal/core"
	"docview/internal/docset"
	"docview/internal/search"
	"docview/internal/settings"
)

// DocsetInfo describes an installed docset to the interface.
type DocsetInfo core.DocsetInfo

// TypeInfo is a symbol type present in a docset with its entry count.
type TypeInfo core.TypeInfo

// App is the object bound to the frontend. The docset library itself lives in
// core.Library, shared with the terminal interface; App adds the window, the
// settings and the Wails events.
type App struct {
	ctx    context.Context // set once the service starts; nil in tests
	window *application.WebviewWindow
	shell  *shell // window behavior (tray, shortcut, geometry); nil in tests
	lib    *core.Library

	defaultLibrary string // where the library lives unless the settings say otherwise

	setMu        sync.RWMutex
	settings     settings.Settings
	settingsPath string

	// What actually opens a link. Tests replace them with fakes.
	openInBrowser func(url string) error
	openInWindow  func(url string) error
}

// mapSlice converts every element of in, keeping nil as nil.
func mapSlice[S, T any](in []S, conv func(S) T) []T {
	if in == nil {
		return nil
	}
	out := make([]T, len(in))
	for i, v := range in {
		out[i] = conv(v)
	}
	return out
}

// NewApp creates the application and locates the docset library folders.
func NewApp() *App {
	paths := core.DefaultPaths()
	prefs, err := settings.Load(paths.Settings)
	if err != nil {
		fmt.Fprintln(os.Stderr, "docview:", err)
	}
	a := &App{
		openInBrowser:  openInDesktopBrowser,
		openInWindow:   openInDocviewWindow,
		defaultLibrary: paths.DefaultLibrary,
		settings:       prefs,
		settingsPath:   paths.Settings,
	}
	a.lib = core.New(core.Config{
		CacheDir: paths.Cache,
		Dirs:     []string{paths.LibraryDir(prefs)},
		Catalog:  catalog.New(paths.CatalogPath()),
		Emit:     a.emit,
	})
	if err := a.applyNetwork(prefs.Network.Proxy); err != nil {
		fmt.Fprintln(os.Stderr, "docview:", err) // the catalog keeps its default connection
	}
	return a
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.lib.SetContext(ctx)
	a.lib.EnsureLoaded()
	go a.lib.PrepareAll() // pack tarix docsets now so the first click is instant
}

// ServiceStartup is called by Wails when the application starts.
func (a *App) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	a.startup(ctx)
	return nil
}

// ServiceShutdown is called by Wails when the application exits.
func (a *App) ServiceShutdown() error {
	a.shutdown(nil)
	return nil
}

// shutdown releases every open documentation source.
func (a *App) shutdown(_ context.Context) {
	a.lib.Close()
}

func (a *App) docset(id string) *docset.Docset {
	return a.lib.Docset(id)
}

// queryFromArgs builds the startup search from command-line words, ignoring
// flags (the Wails dev server passes some of its own).
func queryFromArgs(args []string) string {
	words := make([]string, 0, len(args))
	for _, arg := range args {
		if !strings.HasPrefix(arg, "-") {
			words = append(words, arg)
		}
	}
	return strings.TrimSpace(strings.Join(words, " "))
}

// Settings returns the user's current preferences.
func (a *App) Settings() settings.Settings {
	a.setMu.RLock()
	defer a.setMu.RUnlock()
	return a.settings
}

// SaveSettings stores new preferences. They are written to disk before they
// take effect, so a failed save leaves the previous ones in place.
func (a *App) SaveSettings(s settings.Settings) error {
	if err := s.Normalize(); err != nil {
		return fmt.Errorf("invalid settings: %w", err)
	}
	a.setMu.Lock()
	defer a.setMu.Unlock()
	old := a.settings
	// Apply to the running app first: that is what can fail (an unreadable
	// proxy password, a shortcut another program owns), and a failure must leave
	// the app and the file as they were.
	if err := a.applyNetwork(s.Network.Proxy); err != nil {
		return err
	}
	if a.shell != nil {
		if err := a.shell.apply(s.General); err != nil {
			_ = a.applyNetwork(old.Network.Proxy)
			return err
		}
	}
	if err := settings.Save(a.settingsPath, s); err != nil {
		_ = a.applyNetwork(old.Network.Proxy) // put everything back as it was
		if a.shell != nil {
			_ = a.shell.apply(old.General)
		}
		return fmt.Errorf("save settings: %w", err)
	}
	a.settings = s
	return nil
}

// CloseWindow is the close button of the custom title bar. It quits, or hides
// the window in the tray when the preferences say so.
func (a *App) CloseWindow() {
	if a.shell != nil {
		a.shell.closeRequested()
	}
}

// NativeDark reports whether Chromium's own dark mode is on for this run, which
// darkens the whole window, in which case documentation pages must not also be
// inverted with CSS (see nativeDarkEnabled).
func (a *App) NativeDark() bool { return nativeDarkEnabled() }

// StartupQuery returns the search given on the command line, for example
// `docview py:split`, or "" when there is none.
func (a *App) StartupQuery() string { return queryFromArgs(os.Args[1:]) }

// handleSecondInstance runs when docview is launched again while already open:
// it brings the existing window forward and passes on the command-line query.
func (a *App) handleSecondInstance(data application.SecondInstanceData) {
	if a.window == nil {
		return
	}
	a.window.Restore()
	a.window.Focus()
	// Unlike Wails v2, Args includes the executable path as its first element.
	if len(data.Args) > 1 {
		if q := queryFromArgs(data.Args[1:]); q != "" {
			a.emit("open:query", q)
		}
	}
}

// Reload rescans the library folders and rebuilds the search index.
func (a *App) Reload() error {
	a.lib.Reload()
	return nil
}

// Docsets lists the installed docsets.
func (a *App) Docsets() []DocsetInfo {
	return mapSlice(a.lib.Docsets(), func(d core.DocsetInfo) DocsetInfo { return DocsetInfo(d) })
}

// Search runs a fuzzy query over all installed docsets.
func (a *App) Search(query string, limit int) []search.Result {
	return a.lib.Search(query, limit)
}

// Types lists the symbol types of a docset, alphabetically.
func (a *App) Types(id string) []TypeInfo {
	return mapSlice(a.lib.Types(id), func(t core.TypeInfo) TypeInfo { return TypeInfo(t) })
}

// Entries lists every symbol of one type in a docset, alphabetically.
func (a *App) Entries(id, typ string) []search.Result {
	return a.lib.Entries(id, typ)
}

// Open prepares the docset if needed and returns the reader URL for path.
func (a *App) Open(id, path string) (string, error) {
	d := a.lib.Docset(id)
	if d == nil {
		return "", fmt.Errorf("unknown docset %q", id)
	}
	if err := a.lib.Prepare(d); err != nil {
		return "", err
	}
	if path == "" {
		path = d.IndexPath
	}
	return docURL(id, path), nil
}

// emit sends an event to the frontend; it is a no-op without the Wails
// runtime (tests).
func (a *App) emit(name string, data any) {
	if a.ctx != nil {
		application.Get().Event.Emit(name, data)
	}
}

// externalURL returns rawURL normalized when it is a plain http(s) link.
func externalURL(rawURL string) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", fmt.Errorf("invalid URL: %w", err)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("refusing to open %q: only http and https links are allowed", u.Scheme+":")
	}
	return u.String(), nil
}
