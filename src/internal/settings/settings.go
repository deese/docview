// Package settings keeps the user's preferences in a JSON file that Go reads
// at startup, before the interface exists. Preferences that only the interface
// needs (bookmarks, open tabs, zoom) stay in the webview's localStorage.
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// General holds the behavior preferences.
type General struct {
	// RestoreSession reopens the tabs of the previous run at startup.
	RestoreSession bool `json:"restoreSession"`
}

// Settings is everything the Settings dialog edits.
type Settings struct {
	General General `json:"general"`
}

// Default returns the settings of a fresh install.
func Default() Settings {
	return Settings{General: General{RestoreSession: true}}
}

// Load reads the settings file. Fields missing from the file keep their
// default, so a file written by an older version is still valid. A missing
// file yields the defaults and no error. An unreadable or invalid file also
// yields the defaults, but is moved to path+".bad" first so the next save does
// not silently destroy what the user had; the returned error says what happened.
func Load(path string) (Settings, error) {
	s := Default()
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return Default(), fmt.Errorf("read settings: %w", err)
	}
	if err := json.Unmarshal(data, &s); err != nil {
		bad := path + ".bad"
		moveErr := os.Rename(path, bad)
		if moveErr != nil {
			return Default(), fmt.Errorf("settings file is invalid (%v) and could not be set aside: %w", err, moveErr)
		}
		return Default(), fmt.Errorf("settings file is invalid (%v); kept as %s and using defaults", err, bad)
	}
	return s, nil
}

// Save writes the settings atomically: a crash mid-write leaves the previous
// file intact.
func Save(path string, s Settings) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
