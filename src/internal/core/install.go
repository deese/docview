package core

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"docview/internal/catalog"
	"docview/internal/docset"
	"docview/internal/search"
)

// CatalogItem is a docset offered for installation.
type CatalogItem struct {
	Name      string   `json:"name"`
	ID        string   `json:"id"` // the docset ID it gets once installed
	Title     string   `json:"title"`
	Version   string   `json:"version"`
	Size      int64    `json:"size"`
	Installed bool     `json:"installed"`
	Keywords  []string `json:"keywords"`
	// InstalledVersion is the version on disk, when known. Updatable is set
	// only for copies docview can replace (user library, version recorded).
	InstalledVersion string `json:"installedVersion"`
	Updatable        bool   `json:"updatable"`
}

// CustomUpdate is a newer version announced by the feed of an installed docset.
type CustomUpdate struct {
	ID      string `json:"id"`
	Version string `json:"version"`
}

// Catalog lists the docsets available to install, marking the ones already
// present in any library folder.
func (l *Library) Catalog() ([]CatalogItem, error) {
	l.EnsureLoaded()
	entries, err := l.catalog.List(l.Context())
	if err != nil {
		return nil, fmt.Errorf("load catalog: %w", err)
	}
	return l.catalogItems(entries), nil
}

// RefreshCatalog downloads a fresh catalog index, ignoring the 24 h cache, so
// new docset versions show up as updates right away. It fails when offline
// instead of quietly returning the old data.
func (l *Library) RefreshCatalog() ([]CatalogItem, error) {
	l.EnsureLoaded()
	entries, err := l.catalog.Refresh(l.Context())
	if err != nil {
		return nil, fmt.Errorf("refresh catalog: %w", err)
	}
	return l.catalogItems(entries), nil
}

// catalogItems turns catalog entries into list rows, marking which are
// installed and which have a newer version available.
func (l *Library) catalogItems(entries []catalog.Entry) []CatalogItem {
	l.mu.RLock()
	defer l.mu.RUnlock()
	items := make([]CatalogItem, 0, len(entries))
	for _, e := range entries {
		id := docset.Slug(e.Name)
		d, installed := l.byID[id]
		item := CatalogItem{
			Name: e.Name, ID: id, Title: e.Title, Version: e.Latest(), Size: e.Size,
			Installed: installed, Keywords: e.Extra.Keywords,
		}
		if installed {
			item.InstalledVersion = d.Version
			_, custom := catalog.ReadSource(d.Dir) // from a URL: its own feed updates it, not the catalog
			item.Updatable = l.Removable(d) && !custom && d.Version != "" && e.Latest() != "" && d.Version != e.Latest()
		}
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool { return strings.ToLower(items[i].Title) < strings.ToLower(items[j].Title) })
	return items
}

// claim marks key (a catalog name or a URL) as being installed. It returns
// false when another install of the same key is running.
func (l *Library) claim(key string) bool {
	_, busy := l.installing.LoadOrStore(key, true)
	return !busy
}

// Install downloads a docset into the user library and makes it searchable.
// It emits "install:progress" events with bytes downloaded and the total.
func (l *Library) Install(name string) error {
	if err := l.checkFree(); err != nil {
		return err
	}
	l.EnsureLoaded()
	if !l.claim(name) {
		return fmt.Errorf("%s is already being installed", name)
	}
	defer l.installing.Delete(name)

	entry, err := l.catalogEntry(name)
	if err != nil {
		return err
	}

	lib := l.Dir() // the user library, the only folder docview writes to
	if err := l.catalog.Install(l.installContext(name), entry, lib, l.installProgress(name)); err != nil {
		return err
	}

	d, err := docset.Load(filepath.Join(lib, name+".docset"))
	if err != nil {
		return fmt.Errorf("installed %s but could not open it: %w", name, err)
	}
	l.addDocset(d)
	go l.Prepare(d) // pack in the background if it is tarix-packed
	return nil
}

// catalogEntry finds a docset in the catalog by name.
func (l *Library) catalogEntry(name string) (catalog.Entry, error) {
	entries, err := l.catalog.List(l.Context())
	if err != nil {
		return catalog.Entry{}, fmt.Errorf("load catalog: %w", err)
	}
	for _, e := range entries {
		if e.Name == name {
			return e, nil
		}
	}
	return catalog.Entry{}, fmt.Errorf("%q is not in the catalog", name)
}

// installProgress returns a callback that emits "install:progress" events.
func (l *Library) installProgress(name string) func(done, total int64) {
	return func(done, total int64) {
		l.emit("install:progress", map[string]any{"name": name, "done": done, "total": total})
	}
}

// installContext is the context of a download. While a web gateway scans the
// file it emits "install:progress" events with "scan" set to the seconds waited
// (0 when the scan is over), so the interface can say why nothing moves.
func (l *Library) installContext(name string) context.Context {
	return catalog.WithScanStatus(l.Context(), func(seconds int) {
		l.emit("install:progress", map[string]any{"name": name, "done": int64(0), "total": int64(0), "scan": seconds})
	})
}

// Update replaces an installed docset with the latest catalog version. The old
// copy keeps working until the new one is fully downloaded.
func (l *Library) Update(name string) error {
	if err := l.checkFree(); err != nil {
		return err
	}
	l.EnsureLoaded()
	if !l.claim(name) {
		return fmt.Errorf("%s is already being installed", name)
	}
	defer l.installing.Delete(name)

	entry, err := l.catalogEntry(name)
	if err != nil {
		return err
	}
	d := l.Docset(docset.Slug(name))
	if d == nil {
		return fmt.Errorf("%s is not installed", name)
	}
	if !l.Removable(d) {
		return fmt.Errorf("%s is managed by Zeal; update it there", name)
	}

	return l.replaceDocset(d, func(beforeSwap func() error) error {
		return l.catalog.Update(l.installContext(name), entry, l.Dir(), l.installProgress(name), beforeSwap)
	})
}

// replaceDocset swaps the files of an installed docset for a new version. fetch
// downloads it and calls beforeSwap right before the old folder is replaced;
// until then the old copy keeps working. A background packing run is kept from
// writing into the cache during the swap, and the new version is reloaded and
// packed afterwards.
func (l *Library) replaceDocset(d *docset.Docset, fetch func(beforeSwap func() error) error) error {
	// The pack lock is taken only for the swap.
	lock := l.packLock(d.ID)
	locked := false
	defer func() {
		if locked {
			lock.Unlock()
		}
	}()
	err := fetch(func() error {
		lock.Lock()
		locked = true
		d.Close()
		return nil
	})
	if err != nil {
		if locked { // the old folder was restored; reopen it
			if old, loadErr := docset.Load(d.Dir); loadErr == nil {
				l.addDocset(old)
			}
		}
		return err
	}

	_ = os.RemoveAll(filepath.Join(l.cacheDir, d.ID)) // packed copy of the old version
	fresh, err := docset.Load(d.Dir)
	if err != nil {
		return fmt.Errorf("updated %s but could not open it: %w", d.Title, err)
	}
	l.addDocset(fresh)
	go l.Prepare(fresh)
	return nil
}

// Uninstall removes a docset from the user library, together with its packed
// cache. Docsets that live in the Zeal folder cannot be removed.
func (l *Library) Uninstall(id string) error {
	if err := l.checkFree(); err != nil {
		return err
	}
	d := l.Docset(id)
	if d == nil {
		return fmt.Errorf("unknown docset %q", id)
	}
	if !l.Removable(d) {
		return fmt.Errorf("%s is managed by Zeal; remove it there", d.Title)
	}

	lock := l.packLock(id) // wait for a running pack before deleting its output
	lock.Lock()
	defer lock.Unlock()

	l.dropDocset(id)
	if err := os.RemoveAll(d.Dir); err != nil {
		return fmt.Errorf("%s was unloaded but its files could not be deleted: %w", d.Title, err)
	}
	_ = os.RemoveAll(filepath.Join(l.cacheDir, id))
	return nil
}

// dropDocset closes a docset and removes it from the list and the index.
func (l *Library) dropDocset(id string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if d := l.byID[id]; d != nil {
		d.Close()
	}
	delete(l.byID, id)
	l.docsets = slices.DeleteFunc(l.docsets, func(d *docset.Docset) bool { return d.ID == id })
	l.index = search.NewIndex(l.docsets)
}

// addDocset registers d and rebuilds the search index. Unlike Reload it leaves
// the other docsets open, so packing already in progress is not disturbed.
func (l *Library) addDocset(d *docset.Docset) {
	l.mu.Lock()
	defer l.mu.Unlock()
	replaced := false
	for i, old := range l.docsets {
		if old.ID == d.ID {
			old.Close()
			l.docsets[i] = d
			replaced = true
		}
	}
	if !replaced {
		l.docsets = append(l.docsets, d)
	}
	if l.byID == nil {
		l.byID = map[string]*docset.Docset{}
	}
	l.byID[d.ID] = d
	l.index = search.NewIndex(l.docsets)
}

// Docsets installed from a URL instead of the catalog. The URL points at a docset
// archive or at a Dash feed (see catalog.Fetch). Install and update progress are
// reported as "install:progress" events whose name is the URL, since the docset's
// own name is not known until the archive has been read.

// InstallFromURL downloads a docset from an https URL into the user library and
// makes it searchable. It returns the new docset's ID.
func (l *Library) InstallFromURL(rawURL string) (string, error) {
	rawURL = strings.TrimSpace(rawURL)
	if _, err := catalog.ParseSourceURL(rawURL); err != nil {
		return "", err
	}
	if err := l.checkFree(); err != nil {
		return "", err
	}
	l.EnsureLoaded()
	if !l.claim(rawURL) {
		return "", fmt.Errorf("%s is already being installed", rawURL)
	}
	defer l.installing.Delete(rawURL)

	lib := l.Dir() // the user library, the only folder docview writes to
	staged, err := l.catalog.Fetch(l.installContext(rawURL), rawURL, lib, l.installProgress(rawURL))
	if err != nil {
		return "", err
	}
	// A docset with the same ID may live in the Zeal folder or come from the
	// catalog, under another folder name: they would shadow each other.
	if l.Docset(docset.Slug(staged.Name)) != nil {
		staged.Discard()
		return "", fmt.Errorf("a docset named %s is already installed", staged.Name)
	}
	final, err := catalog.Commit(lib, staged)
	if err != nil {
		return "", err
	}
	d, err := docset.Load(final)
	if err != nil {
		return "", fmt.Errorf("installed %s but could not open it: %w", staged.Name, err)
	}
	l.addDocset(d)
	go l.Prepare(d) // pack in the background if it is tarix-packed
	return d.ID, nil
}

// customSource returns an installed, removable docset and where it came from.
func (l *Library) customSource(id string) (*docset.Docset, catalog.Source, error) {
	d := l.Docset(id)
	if d == nil {
		return nil, catalog.Source{}, fmt.Errorf("unknown docset %q", id)
	}
	if !l.Removable(d) {
		return nil, catalog.Source{}, fmt.Errorf("%s is managed by Zeal; update it there", d.Title)
	}
	src, ok := catalog.ReadSource(d.Dir)
	if !ok {
		return nil, catalog.Source{}, fmt.Errorf("%s was not installed from a URL", d.Title)
	}
	return d, src, nil
}

// UpdateFromSource downloads the current version of a docset from the URL it was
// installed from and replaces the installed copy. The old copy keeps working
// until the new one has been downloaded.
func (l *Library) UpdateFromSource(id string) error {
	if err := l.checkFree(); err != nil {
		return err
	}
	l.EnsureLoaded()
	d, src, err := l.customSource(id)
	if err != nil {
		return err
	}
	if !l.claim(src.URL) {
		return fmt.Errorf("%s is already being installed", d.Title)
	}
	defer l.installing.Delete(src.URL)

	lib := l.Dir()
	return l.replaceDocset(d, func(beforeSwap func() error) error {
		staged, err := l.catalog.Fetch(l.installContext(src.URL), src.URL, lib, l.installProgress(src.URL))
		if err != nil {
			return err
		}
		return catalog.Replace(d.Dir, staged, beforeSwap)
	})
}

// CustomUpdates asks the feed of every docset installed from one whether it
// announces a newer version. Docsets installed from a plain archive have no way
// to say, so they are skipped. A feed that cannot be reached is skipped too, and
// is an error only when no feed could be read at all.
func (l *Library) CustomUpdates() ([]CustomUpdate, error) {
	l.EnsureLoaded()
	l.mu.RLock()
	type candidate struct {
		id  string
		dir string
	}
	var candidates []candidate
	for _, d := range l.docsets {
		if l.Removable(d) {
			candidates = append(candidates, candidate{d.ID, d.Dir})
		}
	}
	l.mu.RUnlock()

	updates := []CustomUpdate{}
	checked := 0
	var firstErr error
	for _, c := range candidates {
		src, ok := catalog.ReadSource(c.dir)
		if !ok || !src.Feed {
			continue
		}
		version, err := l.catalog.FeedVersion(l.Context(), src.URL)
		if err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("%s: %w", filepath.Base(c.dir), err)
			}
			continue
		}
		checked++
		if version != "" && version != src.Version {
			updates = append(updates, CustomUpdate{ID: c.id, Version: version})
		}
	}
	if checked == 0 && firstErr != nil {
		return nil, firstErr
	}
	return updates, nil
}
