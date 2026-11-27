package main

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

// context returns the Wails context once running, or a background one in tests.
func (a *App) context() context.Context {
	if a.ctx != nil {
		return a.ctx
	}
	return context.Background()
}

// Catalog lists the docsets available to install, marking the ones already
// present in any library folder.
func (a *App) Catalog() ([]CatalogItem, error) {
	a.ensureLoaded()
	entries, err := a.catalog.List(a.context())
	if err != nil {
		return nil, fmt.Errorf("load catalog: %w", err)
	}
	return a.catalogItems(entries), nil
}

// RefreshCatalog downloads a fresh catalog index, ignoring the 24 h cache, so
// new docset versions show up as updates right away. It fails when offline
// instead of quietly returning the old data.
func (a *App) RefreshCatalog() ([]CatalogItem, error) {
	a.ensureLoaded()
	entries, err := a.catalog.Refresh(a.context())
	if err != nil {
		return nil, fmt.Errorf("refresh catalog: %w", err)
	}
	return a.catalogItems(entries), nil
}

// catalogItems turns catalog entries into list rows, marking which are
// installed and which have a newer version available.
func (a *App) catalogItems(entries []catalog.Entry) []CatalogItem {
	a.mu.RLock()
	defer a.mu.RUnlock()
	items := make([]CatalogItem, 0, len(entries))
	for _, e := range entries {
		id := docset.Slug(e.Name)
		d, installed := a.byID[id]
		item := CatalogItem{
			Name: e.Name, ID: id, Title: e.Title, Version: e.Latest(), Size: e.Size,
			Installed: installed, Keywords: e.Extra.Keywords,
		}
		if installed {
			item.InstalledVersion = d.Version
			_, custom := catalog.ReadSource(d.Dir) // from a URL: its own feed updates it, not the catalog
			item.Updatable = a.removable(d) && !custom && d.Version != "" && e.Latest() != "" && d.Version != e.Latest()
		}
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool { return strings.ToLower(items[i].Title) < strings.ToLower(items[j].Title) })
	return items
}

// Install downloads a docset into the user library and makes it searchable.
// It emits "install:progress" events with bytes downloaded and the total.
func (a *App) Install(name string) error {
	if err := a.checkLibraryFree(); err != nil {
		return err
	}
	a.ensureLoaded()
	if _, busy := a.installing.LoadOrStore(name, true); busy {
		return fmt.Errorf("%s is already being installed", name)
	}
	defer a.installing.Delete(name)

	entry, err := a.catalogEntry(name)
	if err != nil {
		return err
	}

	lib := a.library() // the user library, the only folder docview writes to
	err = a.catalog.Install(a.context(), entry, lib, a.installProgress(name))
	if err != nil {
		return err
	}

	d, err := docset.Load(filepath.Join(lib, name+".docset"))
	if err != nil {
		return fmt.Errorf("installed %s but could not open it: %w", name, err)
	}
	a.addDocset(d)
	go a.prepare(d) // pack in the background if it is tarix-packed
	return nil
}

// catalogEntry finds a docset in the catalog by name.
func (a *App) catalogEntry(name string) (catalog.Entry, error) {
	entries, err := a.catalog.List(a.context())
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
func (a *App) installProgress(name string) func(done, total int64) {
	return func(done, total int64) {
		a.emit("install:progress", map[string]any{"name": name, "done": done, "total": total})
	}
}

// Update replaces an installed docset with the latest catalog version. The old
// copy keeps working until the new one is fully downloaded.
func (a *App) Update(name string) error {
	if err := a.checkLibraryFree(); err != nil {
		return err
	}
	a.ensureLoaded()
	if _, busy := a.installing.LoadOrStore(name, true); busy {
		return fmt.Errorf("%s is already being installed", name)
	}
	defer a.installing.Delete(name)

	entry, err := a.catalogEntry(name)
	if err != nil {
		return err
	}
	d := a.docset(docset.Slug(name))
	if d == nil {
		return fmt.Errorf("%s is not installed", name)
	}
	if !a.removable(d) {
		return fmt.Errorf("%s is managed by Zeal; update it there", name)
	}

	return a.replaceDocset(d, func(beforeSwap func() error) error {
		return a.catalog.Update(a.context(), entry, a.library(), a.installProgress(name), beforeSwap)
	})
}

// replaceDocset swaps the files of an installed docset for a new version. fetch
// downloads it and calls beforeSwap right before the old folder is replaced;
// until then the old copy keeps working. A background packing run is kept from
// writing into the cache during the swap, and the new version is reloaded and
// packed afterwards.
func (a *App) replaceDocset(d *docset.Docset, fetch func(beforeSwap func() error) error) error {
	// The pack lock is taken only for the swap.
	lock := a.packLock(d.ID)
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
				a.addDocset(old)
			}
		}
		return err
	}

	_ = os.RemoveAll(filepath.Join(a.cacheDir, d.ID)) // packed copy of the old version
	fresh, err := docset.Load(d.Dir)
	if err != nil {
		return fmt.Errorf("updated %s but could not open it: %w", d.Title, err)
	}
	a.addDocset(fresh)
	go a.prepare(fresh)
	return nil
}

// Uninstall removes a docset from the user library, together with its packed
// cache. Docsets that live in the Zeal folder cannot be removed.
func (a *App) Uninstall(id string) error {
	if err := a.checkLibraryFree(); err != nil {
		return err
	}
	d := a.docset(id)
	if d == nil {
		return fmt.Errorf("unknown docset %q", id)
	}
	if !a.removable(d) {
		return fmt.Errorf("%s is managed by Zeal; remove it there", d.Title)
	}

	lock := a.packLock(id) // wait for a running pack before deleting its output
	lock.Lock()
	defer lock.Unlock()

	a.dropDocset(id)
	if err := os.RemoveAll(d.Dir); err != nil {
		return fmt.Errorf("%s was unloaded but its files could not be deleted: %w", d.Title, err)
	}
	_ = os.RemoveAll(filepath.Join(a.cacheDir, id))
	return nil
}

// dropDocset closes a docset and removes it from the list and the index.
func (a *App) dropDocset(id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if d := a.byID[id]; d != nil {
		d.Close()
	}
	delete(a.byID, id)
	a.docsets = slices.DeleteFunc(a.docsets, func(d *docset.Docset) bool { return d.ID == id })
	a.index = search.NewIndex(a.docsets)
}

// addDocset registers d and rebuilds the search index. Unlike Reload it leaves
// the other docsets open, so packing already in progress is not disturbed.
func (a *App) addDocset(d *docset.Docset) {
	a.mu.Lock()
	defer a.mu.Unlock()
	replaced := false
	for i, old := range a.docsets {
		if old.ID == d.ID {
			old.Close()
			a.docsets[i] = d
			replaced = true
		}
	}
	if !replaced {
		a.docsets = append(a.docsets, d)
	}
	a.byID[d.ID] = d
	a.index = search.NewIndex(a.docsets)
}
