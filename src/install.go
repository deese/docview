package main

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"docview/internal/docset"
	"docview/internal/search"
)

// CatalogItem is a docset offered for installation.
type CatalogItem struct {
	Name      string   `json:"name"`
	Title     string   `json:"title"`
	Version   string   `json:"version"`
	Size      int64    `json:"size"`
	Installed bool     `json:"installed"`
	Keywords  []string `json:"keywords"`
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

	a.mu.RLock()
	defer a.mu.RUnlock()
	items := make([]CatalogItem, 0, len(entries))
	for _, e := range entries {
		_, installed := a.byID[docset.Slug(e.Name)]
		items = append(items, CatalogItem{
			Name: e.Name, Title: e.Title, Version: e.Latest(), Size: e.Size,
			Installed: installed, Keywords: e.Extra.Keywords,
		})
	}
	sort.Slice(items, func(i, j int) bool { return strings.ToLower(items[i].Title) < strings.ToLower(items[j].Title) })
	return items, nil
}

// Install downloads a docset into the user library and makes it searchable.
// It emits "install:progress" events with bytes downloaded and the total.
func (a *App) Install(name string) error {
	a.ensureLoaded()
	if _, busy := a.installing.LoadOrStore(name, true); busy {
		return fmt.Errorf("%s is already being installed", name)
	}
	defer a.installing.Delete(name)

	entries, err := a.catalog.List(a.context())
	if err != nil {
		return fmt.Errorf("load catalog: %w", err)
	}
	idx := -1
	for i, e := range entries {
		if e.Name == name {
			idx = i
		}
	}
	if idx < 0 {
		return fmt.Errorf("%q is not in the catalog", name)
	}

	lib := a.dirs[0] // the user library; the Zeal folder is read-only for us
	err = a.catalog.Install(a.context(), entries[idx], lib, func(done, total int64) {
		a.emit("install:progress", map[string]any{"name": name, "done": done, "total": total})
	})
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
