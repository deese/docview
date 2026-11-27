package main

import (
	"embed"
	"encoding/json"
	"path"
	"strings"
	"sync"

	"docview/internal/settings"
)

// The interface strings live in frontend/src/locales, one JSON file per language,
// and Go reads the same files for the few native strings it owns (the tray menu).
//
//go:embed frontend/src/locales/*.json
var localeFiles embed.FS

var (
	catalogsOnce sync.Once
	catalogs     map[string]map[string]string
)

func loadCatalogs() {
	catalogs = map[string]map[string]string{}
	entries, err := localeFiles.ReadDir("frontend/src/locales")
	if err != nil {
		return
	}
	for _, e := range entries {
		raw, err := localeFiles.ReadFile(path.Join("frontend/src/locales", e.Name()))
		if err != nil {
			continue
		}
		messages := map[string]string{}
		if json.Unmarshal(raw, &messages) != nil {
			continue
		}
		catalogs[strings.TrimSuffix(e.Name(), ".json")] = messages
	}
}

// translate returns the text of a key in a language. A key the language has not
// translated shows in English, and an unknown key shows as itself.
func translate(lang, key string) string {
	catalogsOnce.Do(loadCatalogs)
	if text, ok := catalogs[lang][key]; ok && text != "" {
		return text
	}
	if text, ok := catalogs[settings.DefaultLanguage][key]; ok {
		return text
	}
	return key
}
