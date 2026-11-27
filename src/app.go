package main

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"

	"docview/internal/catalog"
	"docview/internal/docset"
	"docview/internal/search"
	"docview/internal/settings"
)

const defaultResultLimit = 60

// DocsetInfo describes an installed docset to the interface.
type DocsetInfo struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Entries  int      `json:"entries"`
	Ready    bool     `json:"ready"`
	Keywords []string `json:"keywords"`
	Landing  string   `json:"landing"`
	HasIcon  bool     `json:"hasIcon"`
	Version  string   `json:"version"`
	// Removable is true for docsets in the first library folder, the only one
	// docview may modify. NewApp configures a single folder, so today it is
	// always true; the guard protects any extra read-only folder added later.
	Removable bool `json:"removable"`
	// Source is the URL the docset was installed from, empty for catalog and
	// hand-copied docsets. SourceFeed says that URL is a feed, so updates can be found.
	Source     string `json:"source"`
	SourceFeed bool   `json:"sourceFeed"`
}

// App is the object bound to the frontend.
type App struct {
	ctx      context.Context // set once the service starts; nil in tests
	window   *application.WebviewWindow
	shell    *shell // window behavior (tray, shortcut, geometry); nil in tests
	cacheDir string
	dirs     []string

	loadMu sync.Mutex // serializes (re)loading; held while scanning docsets
	loaded bool

	mu      sync.RWMutex
	docsets []*docset.Docset
	byID    map[string]*docset.Docset
	index   *search.Index

	packLocks  sync.Map // docset ID -> *sync.Mutex, one packing run per docset
	installing sync.Map // catalog name -> true while its install runs

	catalog *catalog.Client

	// dirsMu guards dirs, which changes when the user picks another docsets
	// folder. dirs[0] is the library docview writes to.
	dirsMu         sync.RWMutex
	defaultLibrary string // where the library lives unless the settings say otherwise
	libraryBusy    atomic.Bool

	setMu        sync.RWMutex
	settings     settings.Settings
	settingsPath string

	// What actually opens a link. Tests replace them with fakes.
	openInBrowser func(url string) error
	openInWindow  func(url string) error
}

// NewApp creates the application and locates the docset library folders.
func NewApp() *App {
	cache, _ := os.UserCacheDir()   // %LOCALAPPDATA%
	config, _ := os.UserConfigDir() // %APPDATA%
	settingsPath := filepath.Join(config, "docview", "settings.json")
	prefs, err := settings.Load(settingsPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "docview:", err)
	}
	library := filepath.Join(config, "docview", "docsets")
	defaultLibrary := library
	if dir := prefs.General.DocsetsDir; dir != "" {
		library = dir
	}
	a := &App{
		openInBrowser:  openInDesktopBrowser,
		openInWindow:   openInDocviewWindow,
		defaultLibrary: defaultLibrary,
		settings:       prefs,
		settingsPath:   settingsPath,
		cacheDir:       filepath.Join(cache, "docview"),
		catalog:        catalog.New(filepath.Join(cache, "docview", "catalog.json")),
		dirs:           []string{library},
	}
	if err := a.applyNetwork(prefs.Network.Proxy); err != nil {
		fmt.Fprintln(os.Stderr, "docview:", err) // the catalog keeps its default connection
	}
	return a
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.ensureLoaded()
	go a.prepareAll() // pack tarix docsets now so the first click is instant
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

// ensureLoaded blocks until the first docset scan has finished. The frontend
// can call in before startup completes, so every query goes through it.
func (a *App) ensureLoaded() {
	a.loadMu.Lock()
	defer a.loadMu.Unlock()
	if !a.loaded {
		a.reload()
	}
}

// shutdown releases every open documentation source.
func (a *App) shutdown(_ context.Context) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, d := range a.docsets {
		d.Close()
	}
}

func (a *App) docset(id string) *docset.Docset {
	a.ensureLoaded()
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.byID[id]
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

// library is the folder docview installs docsets into.
func (a *App) library() string {
	a.dirsMu.RLock()
	defer a.dirsMu.RUnlock()
	if len(a.dirs) == 0 {
		return ""
	}
	return a.dirs[0]
}

// libraryDirs is a copy of every folder docsets are read from.
func (a *App) libraryDirs() []string {
	a.dirsMu.RLock()
	defer a.dirsMu.RUnlock()
	return slices.Clone(a.dirs)
}

// removable reports whether d lives in the user library, the only folder
// docview may modify.
func (a *App) removable(d *docset.Docset) bool {
	lib := a.library()
	return lib != "" && filepath.Clean(filepath.Dir(d.Dir)) == filepath.Clean(lib)
}

// Reload rescans the library folders and rebuilds the search index.
func (a *App) Reload() error {
	a.loadMu.Lock()
	defer a.loadMu.Unlock()
	a.reload()
	return nil
}

// reload does the scan; the caller must hold loadMu.
func (a *App) reload() {
	defer func() { a.loaded = true }()
	found, failed := docset.Discover(a.libraryDirs()...)
	for path, err := range failed {
		fmt.Fprintf(os.Stderr, "docview: skipped %s: %v\n", path, err)
	}

	byID := make(map[string]*docset.Docset, len(found))
	for _, d := range found {
		byID[d.ID] = d
	}

	a.mu.Lock()
	for _, old := range a.docsets {
		old.Close()
	}
	a.docsets, a.byID, a.index = found, byID, search.NewIndex(found)
	a.mu.Unlock()
}

// Docsets lists the installed docsets.
func (a *App) Docsets() []DocsetInfo {
	a.ensureLoaded()
	a.mu.RLock()
	defer a.mu.RUnlock()
	out := make([]DocsetInfo, 0, len(a.docsets))
	for _, d := range a.docsets {
		info := DocsetInfo{
			ID: d.ID, Title: d.Title, Entries: len(d.Entries), Ready: d.Ready(),
			Keywords: d.Keywords, Landing: d.IndexPath, HasIcon: d.Icon != "",
			Version: d.Version, Removable: a.removable(d),
		}
		if src, ok := catalog.ReadSource(d.Dir); ok {
			info.Source, info.SourceFeed = src.URL, src.Feed
		}
		out = append(out, info)
	}
	return out
}

// Search runs a fuzzy query over all installed docsets.
func (a *App) Search(query string, limit int) []search.Result {
	if limit <= 0 {
		limit = defaultResultLimit
	}
	a.ensureLoaded()
	a.mu.RLock()
	ix := a.index
	a.mu.RUnlock()
	if ix == nil {
		return nil
	}
	return ix.Search(query, limit)
}

// TypeInfo is a symbol type present in a docset with its entry count.
type TypeInfo struct {
	Type  string `json:"type"`
	Count int    `json:"count"`
}

// Types lists the symbol types of a docset, alphabetically.
func (a *App) Types(id string) []TypeInfo {
	d := a.docset(id)
	if d == nil {
		return nil
	}
	counts := map[string]int{}
	for _, e := range d.Entries {
		counts[e.Type]++
	}
	out := make([]TypeInfo, 0, len(counts))
	for t, n := range counts {
		out = append(out, TypeInfo{Type: t, Count: n})
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Type) < strings.ToLower(out[j].Type) })
	return out
}

// Entries lists every symbol of one type in a docset, alphabetically.
func (a *App) Entries(id, typ string) []search.Result {
	d := a.docset(id)
	if d == nil {
		return nil
	}
	var out []search.Result
	for _, e := range d.Entries {
		if e.Type == typ {
			out = append(out, search.Result{DocsetID: d.ID, Docset: d.Title, Name: e.Name, Type: e.Type, Path: e.Path})
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

// Open prepares the docset if needed and returns the reader URL for path.
func (a *App) Open(id, path string) (string, error) {
	d := a.docset(id)
	if d == nil {
		return "", fmt.Errorf("unknown docset %q", id)
	}
	if err := a.prepare(d); err != nil {
		return "", err
	}
	if path == "" {
		path = d.IndexPath
	}
	return docURL(id, path), nil
}

// prepare packs a tarix docset if it is not ready, emitting "pack:progress"
// events with the file count and "pack:done" when finished. Concurrent calls
// for the same docset wait for the first one instead of packing twice.
func (a *App) prepare(d *docset.Docset) error {
	if d.Ready() {
		return nil
	}
	mu := a.packLock(d.ID)
	mu.Lock()
	defer mu.Unlock()
	if d.Ready() { // another caller finished while we waited
		return nil
	}

	a.emit("pack:progress", map[string]any{"id": d.ID, "files": 0})
	err := d.EnsureDocuments(a.cacheDir, func(n int) {
		a.emit("pack:progress", map[string]any{"id": d.ID, "files": n})
	})
	a.emit("pack:done", map[string]any{"id": d.ID, "ok": err == nil})
	return err
}

// packLock returns the mutex that serializes packing and removal of one docset.
func (a *App) packLock(id string) *sync.Mutex {
	lock, _ := a.packLocks.LoadOrStore(id, &sync.Mutex{})
	return lock.(*sync.Mutex)
}

// prepareAll packs every docset that is not ready, one at a time.
func (a *App) prepareAll() {
	a.mu.RLock()
	pending := slices.Clone(a.docsets)
	a.mu.RUnlock()
	for _, d := range pending {
		if err := a.prepare(d); err != nil {
			fmt.Fprintf(os.Stderr, "docview: prepare %s: %v\n", d.ID, err)
		}
	}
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
