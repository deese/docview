package main

import (
	"docview/internal/core"
)

// CatalogItem is a docset offered for installation.
type CatalogItem core.CatalogItem

// CustomUpdate is a newer version announced by the feed of an installed docset.
type CustomUpdate core.CustomUpdate

func catalogItems(items []core.CatalogItem, err error) ([]CatalogItem, error) {
	return mapSlice(items, func(c core.CatalogItem) CatalogItem { return CatalogItem(c) }), err
}

// Catalog lists the docsets available to install, marking the ones already
// present in any library folder.
func (a *App) Catalog() ([]CatalogItem, error) { return catalogItems(a.lib.Catalog()) }

// RefreshCatalog downloads a fresh catalog index, ignoring the 24 h cache, so
// new docset versions show up as updates right away. It fails when offline
// instead of quietly returning the old data.
func (a *App) RefreshCatalog() ([]CatalogItem, error) { return catalogItems(a.lib.RefreshCatalog()) }

// Install downloads a docset into the user library and makes it searchable.
// It emits "install:progress" events with bytes downloaded and the total.
func (a *App) Install(name string) error { return a.lib.Install(name) }

// Update replaces an installed docset with the latest catalog version. The old
// copy keeps working until the new one is fully downloaded.
func (a *App) Update(name string) error { return a.lib.Update(name) }

// Uninstall removes a docset from the user library, together with its packed
// cache. Docsets that live in the Zeal folder cannot be removed.
func (a *App) Uninstall(id string) error { return a.lib.Uninstall(id) }

// InstallFromURL downloads a docset from an https URL (an archive or a Dash
// feed) into the user library and makes it searchable. It returns the new
// docset's ID. Progress is reported as "install:progress" events named by the URL.
func (a *App) InstallFromURL(rawURL string) (string, error) { return a.lib.InstallFromURL(rawURL) }

// UpdateFromSource downloads the current version of a docset from the URL it was
// installed from and replaces the installed copy.
func (a *App) UpdateFromSource(id string) error { return a.lib.UpdateFromSource(id) }

// CustomUpdates asks the feed of every docset installed from one whether it
// announces a newer version.
func (a *App) CustomUpdates() ([]CustomUpdate, error) {
	updates, err := a.lib.CustomUpdates()
	return mapSlice(updates, func(u core.CustomUpdate) CustomUpdate { return CustomUpdate(u) }), err
}
