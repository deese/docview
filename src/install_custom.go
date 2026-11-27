package main

import (
	"fmt"
	"path/filepath"
	"strings"

	"docview/internal/catalog"
	"docview/internal/docset"
)

// Docsets installed from a URL instead of the catalog. The URL points at a docset
// archive or at a Dash feed (see catalog.Fetch). Install and update progress are
// reported as "install:progress" events whose name is the URL, since the docset's
// own name is not known until the archive has been read.

// CustomUpdate is a newer version announced by the feed of an installed docset.
type CustomUpdate struct {
	ID      string `json:"id"`
	Version string `json:"version"`
}

// InstallFromURL downloads a docset from an https URL into the user library and
// makes it searchable. It returns the new docset's ID.
func (a *App) InstallFromURL(rawURL string) (string, error) {
	rawURL = strings.TrimSpace(rawURL)
	if _, err := catalog.ParseSourceURL(rawURL); err != nil {
		return "", err
	}
	if err := a.checkLibraryFree(); err != nil {
		return "", err
	}
	a.ensureLoaded()
	if _, busy := a.installing.LoadOrStore(rawURL, true); busy {
		return "", fmt.Errorf("%s is already being installed", rawURL)
	}
	defer a.installing.Delete(rawURL)

	lib := a.library() // the user library, the only folder docview writes to
	staged, err := a.catalog.Fetch(a.context(), rawURL, lib, a.installProgress(rawURL))
	if err != nil {
		return "", err
	}
	// A docset with the same ID may live in the Zeal folder or come from the
	// catalog, under another folder name: they would shadow each other.
	if a.docset(docset.Slug(staged.Name)) != nil {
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
	a.addDocset(d)
	go a.prepare(d) // pack in the background if it is tarix-packed
	return d.ID, nil
}

// customSource returns an installed, removable docset and where it came from.
func (a *App) customSource(id string) (*docset.Docset, catalog.Source, error) {
	d := a.docset(id)
	if d == nil {
		return nil, catalog.Source{}, fmt.Errorf("unknown docset %q", id)
	}
	if !a.removable(d) {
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
func (a *App) UpdateFromSource(id string) error {
	if err := a.checkLibraryFree(); err != nil {
		return err
	}
	a.ensureLoaded()
	d, src, err := a.customSource(id)
	if err != nil {
		return err
	}
	if _, busy := a.installing.LoadOrStore(src.URL, true); busy {
		return fmt.Errorf("%s is already being installed", d.Title)
	}
	defer a.installing.Delete(src.URL)

	lib := a.library()
	return a.replaceDocset(d, func(beforeSwap func() error) error {
		staged, err := a.catalog.Fetch(a.context(), src.URL, lib, a.installProgress(src.URL))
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
func (a *App) CustomUpdates() ([]CustomUpdate, error) {
	a.ensureLoaded()
	a.mu.RLock()
	type candidate struct {
		id  string
		dir string
	}
	var candidates []candidate
	for _, d := range a.docsets {
		if a.removable(d) {
			candidates = append(candidates, candidate{d.ID, d.Dir})
		}
	}
	a.mu.RUnlock()

	updates := []CustomUpdate{}
	checked := 0
	var firstErr error
	for _, c := range candidates {
		src, ok := catalog.ReadSource(c.dir)
		if !ok || !src.Feed {
			continue
		}
		version, err := a.catalog.FeedVersion(a.context(), src.URL)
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
