// Package core holds the docset library shared by the desktop app and the
// terminal interface: loading docsets, searching them, preparing tarix-packed
// ones, and installing, updating and removing them. It knows nothing about any
// user interface; progress is reported through Config.Emit.
package core

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"docview/internal/catalog"
	"docview/internal/docset"
	"docview/internal/search"
)

// DefaultResultLimit is the number of search results returned when none is given.
const DefaultResultLimit = 60

// Config describes where a Library keeps its files.
type Config struct {
	CacheDir string   // packed tarix docsets
	Dirs     []string // library folders; Dirs[0] is the one docview writes to
	Catalog  *catalog.Client
	// Emit receives progress events ("pack:progress", "pack:done",
	// "install:progress", "library:move"). It may be nil.
	Emit func(event string, data any)
}

// Library is the set of installed docsets and the operations on them. It is
// safe for concurrent use.
type Library struct {
	ctx      context.Context
	emitFn   func(event string, data any)
	cacheDir string

	loadMu sync.Mutex // serializes (re)loading; held while scanning docsets
	loaded bool

	mu      sync.RWMutex
	docsets []*docset.Docset
	byID    map[string]*docset.Docset
	index   *search.Index

	packLocks  sync.Map // docset ID -> *sync.Mutex, one packing run per docset
	installing sync.Map // catalog name or URL -> true while its install runs

	catalog *catalog.Client

	// dirsMu guards dirs, which changes when the user picks another docsets
	// folder. dirs[0] is the library docview writes to.
	dirsMu      sync.RWMutex
	dirs        []string
	libraryBusy atomic.Bool
}

// New creates a Library. Nothing is read from disk until it is first used.
func New(cfg Config) *Library {
	return &Library{
		emitFn:   cfg.Emit,
		cacheDir: cfg.CacheDir,
		dirs:     slices.Clone(cfg.Dirs),
		catalog:  cfg.Catalog,
	}
}

// FromDocsets creates a Library already holding docsets, without scanning any
// folder. It is meant for tests.
func FromDocsets(docsets ...*docset.Docset) *Library {
	l := &Library{loaded: true}
	l.setDocsets(docsets)
	return l
}

// DocsetInfo describes an installed docset to an interface.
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
	// docview may modify. The apps configure a single folder, so today it is
	// always true; the guard protects any extra read-only folder added later.
	Removable bool `json:"removable"`
	// Source is the URL the docset was installed from, empty for catalog and
	// hand-copied docsets. SourceFeed says that URL is a feed, so updates can be found.
	Source     string `json:"source"`
	SourceFeed bool   `json:"sourceFeed"`
}

// TypeInfo is a symbol type present in a docset with its entry count.
type TypeInfo struct {
	Type  string `json:"type"`
	Count int    `json:"count"`
}

// SetContext sets the context network operations run under.
func (l *Library) SetContext(ctx context.Context) { l.ctx = ctx }

// Context returns the context set with SetContext, or a background one.
func (l *Library) Context() context.Context {
	if l.ctx != nil {
		return l.ctx
	}
	return context.Background()
}

// Client is the catalog client used for downloads. It may be nil.
func (l *Library) Client() *catalog.Client { return l.catalog }

// emit forwards a progress event to Config.Emit, if set.
func (l *Library) emit(event string, data any) {
	if l.emitFn != nil {
		l.emitFn(event, data)
	}
}

// EnsureLoaded blocks until the first docset scan has finished. Every query
// goes through it, so callers may use the Library before loading it.
func (l *Library) EnsureLoaded() {
	l.loadMu.Lock()
	defer l.loadMu.Unlock()
	if !l.loaded {
		l.reload()
	}
}

// Close releases every open documentation source.
func (l *Library) Close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, d := range l.docsets {
		d.Close()
	}
}

// Docset returns an installed docset by ID, or nil.
func (l *Library) Docset(id string) *docset.Docset {
	l.EnsureLoaded()
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.byID[id]
}

// Dir is the folder docview installs docsets into.
func (l *Library) Dir() string {
	l.dirsMu.RLock()
	defer l.dirsMu.RUnlock()
	if len(l.dirs) == 0 {
		return ""
	}
	return l.dirs[0]
}

// Dirs is a copy of every folder docsets are read from.
func (l *Library) Dirs() []string {
	l.dirsMu.RLock()
	defer l.dirsMu.RUnlock()
	return slices.Clone(l.dirs)
}

func (l *Library) setDir(dir string) {
	l.dirsMu.Lock()
	defer l.dirsMu.Unlock()
	l.dirs = []string{dir}
}

// Removable reports whether d lives in the user library, the only folder
// docview may modify.
func (l *Library) Removable(d *docset.Docset) bool {
	lib := l.Dir()
	return lib != "" && filepath.Clean(filepath.Dir(d.Dir)) == filepath.Clean(lib)
}

// Reload rescans the library folders and rebuilds the search index.
func (l *Library) Reload() {
	l.loadMu.Lock()
	defer l.loadMu.Unlock()
	l.reload()
}

// reload does the scan; the caller must hold loadMu.
func (l *Library) reload() {
	defer func() { l.loaded = true }()
	found, failed := docset.Discover(l.Dirs()...)
	for path, err := range failed {
		fmt.Fprintf(os.Stderr, "docview: skipped %s: %v\n", path, err)
	}
	l.setDocsets(found)
}

// setDocsets closes the loaded docsets and replaces them, rebuilding the index.
func (l *Library) setDocsets(found []*docset.Docset) {
	byID := make(map[string]*docset.Docset, len(found))
	for _, d := range found {
		byID[d.ID] = d
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, old := range l.docsets {
		old.Close()
	}
	l.docsets, l.byID, l.index = found, byID, search.NewIndex(found)
}

// Docsets lists the installed docsets.
func (l *Library) Docsets() []DocsetInfo {
	l.EnsureLoaded()
	l.mu.RLock()
	defer l.mu.RUnlock()
	out := make([]DocsetInfo, 0, len(l.docsets))
	for _, d := range l.docsets {
		info := DocsetInfo{
			ID: d.ID, Title: d.Title, Entries: len(d.Entries), Ready: d.Ready(),
			Keywords: d.Keywords, Landing: d.IndexPath, HasIcon: d.Icon != "",
			Version: d.Version, Removable: l.Removable(d),
		}
		if src, ok := catalog.ReadSource(d.Dir); ok {
			info.Source, info.SourceFeed = src.URL, src.Feed
		}
		out = append(out, info)
	}
	return out
}

// Search runs a fuzzy query over all installed docsets.
func (l *Library) Search(query string, limit int) []search.Result {
	if limit <= 0 {
		limit = DefaultResultLimit
	}
	l.EnsureLoaded()
	l.mu.RLock()
	ix := l.index
	l.mu.RUnlock()
	if ix == nil {
		return nil
	}
	return ix.Search(query, limit)
}

// Types lists the symbol types of a docset, alphabetically.
func (l *Library) Types(id string) []TypeInfo {
	d := l.Docset(id)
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
func (l *Library) Entries(id, typ string) []search.Result {
	d := l.Docset(id)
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

// Prepare packs a tarix docset if it is not ready, emitting "pack:progress"
// events with the file count and "pack:done" when finished. Concurrent calls
// for the same docset wait for the first one instead of packing twice.
func (l *Library) Prepare(d *docset.Docset) error {
	if d.Ready() {
		return nil
	}
	mu := l.packLock(d.ID)
	mu.Lock()
	defer mu.Unlock()
	if d.Ready() { // another caller finished while we waited
		return nil
	}

	l.emit("pack:progress", map[string]any{"id": d.ID, "files": 0})
	err := d.EnsureDocuments(l.cacheDir, func(n int) {
		l.emit("pack:progress", map[string]any{"id": d.ID, "files": n})
	})
	l.emit("pack:done", map[string]any{"id": d.ID, "ok": err == nil})
	return err
}

// packLock returns the mutex that serializes packing and removal of one docset.
func (l *Library) packLock(id string) *sync.Mutex {
	lock, _ := l.packLocks.LoadOrStore(id, &sync.Mutex{})
	return lock.(*sync.Mutex)
}

// PrepareAll packs every docset that is not ready, one at a time.
func (l *Library) PrepareAll() {
	l.EnsureLoaded()
	l.mu.RLock()
	pending := slices.Clone(l.docsets)
	l.mu.RUnlock()
	for _, d := range pending {
		if err := l.Prepare(d); err != nil {
			fmt.Fprintf(os.Stderr, "docview: prepare %s: %v\n", d.ID, err)
		}
	}
}

// Read prepares a docset if needed and returns one of its files. path is
// relative to the document root; an anchor ("#...") is ignored, and "" means
// the landing page.
func (l *Library) Read(id, path string) ([]byte, error) {
	d := l.Docset(id)
	if d == nil {
		return nil, fmt.Errorf("unknown docset %q", id)
	}
	if err := l.Prepare(d); err != nil {
		return nil, err
	}
	page, _, _ := strings.Cut(path, "#")
	if page == "" {
		page, _, _ = strings.Cut(d.IndexPath, "#")
	}
	return d.Read(page)
}
