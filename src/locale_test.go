package main

import (
	"regexp"
	"sort"
	"testing"
)

var placeholder = regexp.MustCompile(`\{\w+\}`)

func placeholders(text string) []string {
	found := placeholder.FindAllString(text, -1)
	sort.Strings(found)
	return found
}

// Every language must offer the same keys as English, with the same {placeholders}:
// a missing key would silently show English, and a renamed placeholder would show
// raw braces.
func TestLocalesMatchEnglish(t *testing.T) {
	catalogsOnce.Do(loadCatalogs)
	reference, ok := catalogs["en"]
	if !ok {
		t.Fatal("en.json is missing: English is the reference language")
	}
	for code, messages := range catalogs {
		if code == "en" {
			continue
		}
		if messages["language.name"] == "" {
			t.Errorf("%s: language.name is empty; it is what the language picker shows", code)
		}
		for key, text := range reference {
			got, ok := messages[key]
			if !ok {
				// Plural forms differ between languages, so only a whole missing group is an error.
				if !isPluralForm(key) {
					t.Errorf("%s: missing key %q", code, key)
				}
				continue
			}
			if want, have := placeholders(text), placeholders(got); !isPluralForm(key) && !equal(want, have) {
				t.Errorf("%s: key %q has placeholders %v, English has %v", code, key, have, want)
			}
		}
		for key := range messages {
			if _, ok := reference[key]; !ok && !isPluralForm(key) {
				t.Errorf("%s: key %q does not exist in English", code, key)
			}
		}
	}
}

var pluralSuffix = regexp.MustCompile(`\.(zero|one|two|few|many|other)$`)

func isPluralForm(key string) bool { return pluralSuffix.MatchString(key) }

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestTranslateFallsBackToEnglish(t *testing.T) {
	if got := translate("es", "tray.quit"); got != "Salir" {
		t.Errorf("es tray.quit = %q", got)
	}
	if got := translate("xx", "tray.quit"); got != "Quit" {
		t.Errorf("unknown language should show English, got %q", got)
	}
	if got := translate("es", "no.such.key"); got != "no.such.key" {
		t.Errorf("unknown key should show itself, got %q", got)
	}
}
