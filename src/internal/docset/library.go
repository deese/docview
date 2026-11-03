package docset

import (
	"os"
	"path/filepath"
	"strings"
)

// Discover loads every *.docset bundle found directly inside dirs. When two
// bundles share an ID the first directory wins. Bundles that fail to load are
// reported in failed (keyed by path) and skipped.
func Discover(dirs ...string) (found []*Docset, failed map[string]error) {
	failed = map[string]error{}
	seen := map[string]bool{}
	for _, dir := range dirs {
		items, err := os.ReadDir(dir)
		if err != nil {
			continue // a missing library folder is normal
		}
		for _, it := range items {
			if !it.IsDir() || !strings.HasSuffix(strings.ToLower(it.Name()), ".docset") {
				continue
			}
			path := filepath.Join(dir, it.Name())
			d, err := Load(path)
			if err != nil {
				failed[path] = err
				continue
			}
			if seen[d.ID] {
				d.Close()
				continue
			}
			seen[d.ID] = true
			found = append(found, d)
		}
	}
	return found, failed
}

// Close releases the documentation source, if open.
func (d *Docset) Close() {
	d.srcMu.Lock()
	defer d.srcMu.Unlock()
	if d.source != nil {
		_ = d.source.Close()
		d.source = nil
	}
}
