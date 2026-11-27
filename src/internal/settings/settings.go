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
	"strings"
	"unicode"
)

// maxFontNameLen bounds a font family name. Real names are far shorter.
const maxFontNameLen = 64

// General holds the behavior preferences.
type General struct {
	// RestoreSession reopens the tabs of the previous run at startup.
	RestoreSession bool `json:"restoreSession"`
}

// FontChoice overrides the fonts of documentation pages. An empty name means
// "leave the font the docset asks for".
type FontChoice struct {
	Body string `json:"body"` // running text: paragraphs, lists, tables, headings
	Code string `json:"code"` // code: <pre>, <code> and friends
}

// Fonts holds the font overrides. A docset's own choice wins over the default,
// and the default wins over what the docset's CSS says.
type Fonts struct {
	Default   FontChoice            `json:"default"`
	PerDocset map[string]FontChoice `json:"perDocset"` // keyed by docset ID
}

// Settings is everything the Settings dialog edits.
type Settings struct {
	General General `json:"general"`
	Fonts   Fonts   `json:"fonts"`
}

// Default returns the settings of a fresh install.
func Default() Settings {
	return Settings{
		General: General{RestoreSession: true},
		Fonts:   Fonts{PerDocset: map[string]FontChoice{}},
	}
}

// Normalize cleans the settings in place and rejects values that must not be
// stored. Font names end up inside CSS, so they may only contain letters,
// digits, spaces, dots, underscores and hyphens: nothing that could close a
// string or a rule.
func (s *Settings) Normalize() error {
	clean := func(name string) (string, error) {
		name = strings.TrimSpace(name)
		if len(name) > maxFontNameLen {
			return "", fmt.Errorf("font name is longer than %d characters", maxFontNameLen)
		}
		for _, r := range name {
			if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune(" ._-", r) {
				return "", fmt.Errorf("font name %q contains the character %q, which is not allowed", name, r)
			}
		}
		return name, nil
	}
	choice := func(c FontChoice) (FontChoice, error) {
		var err error
		if c.Body, err = clean(c.Body); err != nil {
			return c, err
		}
		c.Code, err = clean(c.Code)
		return c, err
	}

	var err error
	if s.Fonts.Default, err = choice(s.Fonts.Default); err != nil {
		return err
	}
	perDocset := make(map[string]FontChoice, len(s.Fonts.PerDocset))
	for id, c := range s.Fonts.PerDocset {
		if c, err = choice(c); err != nil {
			return fmt.Errorf("docset %q: %w", id, err)
		}
		if c != (FontChoice{}) { // an entry with nothing set means "no override"
			perDocset[id] = c
		}
	}
	s.Fonts.PerDocset = perDocset
	return nil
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
	if s.Fonts.PerDocset == nil { // a file with "perDocset": null
		s.Fonts.PerDocset = map[string]FontChoice{}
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
