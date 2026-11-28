package core

import (
	"os"
	"path/filepath"

	"docview/internal/settings"
)

// Paths are the places docview keeps its files.
type Paths struct {
	Settings       string // settings.json
	DefaultLibrary string // where docsets live unless the settings say otherwise
	Cache          string // packed docsets and the catalog index
}

// DefaultPaths returns the standard locations: %APPDATA% and %LOCALAPPDATA% on
// Windows, $XDG_CONFIG_HOME (~/.config) and $XDG_CACHE_HOME (~/.cache) on Linux.
func DefaultPaths() Paths {
	cache, _ := os.UserCacheDir()
	config, _ := os.UserConfigDir()
	return Paths{
		Settings:       filepath.Join(config, "docview", "settings.json"),
		DefaultLibrary: filepath.Join(config, "docview", "docsets"),
		Cache:          filepath.Join(cache, "docview"),
	}
}

// CatalogPath is where the catalog index is cached.
func (p Paths) CatalogPath() string { return filepath.Join(p.Cache, "catalog.json") }

// LibraryDir is the docsets folder the settings ask for, or the default one.
func (p Paths) LibraryDir(s settings.Settings) string {
	if dir := s.General.DocsetsDir; dir != "" {
		return dir
	}
	return p.DefaultLibrary
}
