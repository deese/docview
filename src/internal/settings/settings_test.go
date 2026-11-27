package settings

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestLoadMissingFileGivesDefaults(t *testing.T) {
	got, err := Load(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil || !reflect.DeepEqual(got, Default()) {
		t.Fatalf("Load(missing) = %+v, %v; want defaults and no error", got, err)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "settings.json") // Save creates the folder
	want := Default()
	want.General.RestoreSession = false
	if err := Save(path, want); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("round trip = %+v, %v; want %+v", got, err, want)
	}
	if _, err := os.Stat(path + ".tmp"); err == nil {
		t.Fatal("temporary file left behind")
	}
}

func TestLoadKeepsDefaultsForMissingFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"unknownFromAFutureVersion": 1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || !got.General.RestoreSession {
		t.Fatalf("a file without our fields must keep the defaults: %+v, %v", got, err)
	}
}

func TestLoadCorruptFileFallsBackAndKeepsACopy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{not json`), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err == nil {
		t.Fatal("a corrupt file must be reported")
	}
	if !reflect.DeepEqual(got, Default()) {
		t.Fatalf("corrupt file must give the defaults, got %+v", got)
	}
	kept, readErr := os.ReadFile(path + ".bad")
	if readErr != nil || string(kept) != `{not json` {
		t.Fatalf("the corrupt file must be kept aside intact: %q, %v", kept, readErr)
	}
	if _, statErr := os.Stat(path); statErr == nil {
		t.Fatal("the corrupt file should have been moved, not copied")
	}
}

func TestNormalizeAcceptsRealFontNames(t *testing.T) {
	for _, name := range []string{"Consolas", "Segoe UI Variable", "Cascadia Code NF", "JetBrains Mono", "Noto Sans CJK JP", "ＭＳ ゴシック", "Fira_Code-2.0"} {
		s := Default()
		s.Fonts.Default.Code = "  " + name + " "
		if err := s.Normalize(); err != nil || s.Fonts.Default.Code != name {
			t.Errorf("Normalize(%q): got %q, err %v; want it accepted and trimmed", name, s.Fonts.Default.Code, err)
		}
	}
}

func TestNormalizeRejectsCSSInjection(t *testing.T) {
	for _, name := range []string{
		`Arial"; } body { display: none`, `Arial'`, "Arial;", "a{b}", `a\b`, "a<b>", "a/*", "url(x)", "a\nb",
		strings.Repeat("x", 65), // one over the limit
	} {
		s := Default()
		s.Fonts.Default.Body = name
		if err := s.Normalize(); err == nil {
			t.Errorf("Normalize accepted the unsafe font name %q", name)
		}
	}
	// The same check applies to per-docset overrides.
	s := Default()
	s.Fonts.PerDocset["python-3"] = FontChoice{Code: `x"; y`}
	if err := s.Normalize(); err == nil {
		t.Error("a per-docset font name must be validated too")
	}
}

func TestNormalizeDropsEmptyOverrides(t *testing.T) {
	s := Default()
	s.Fonts.PerDocset["a"] = FontChoice{Body: " ", Code: ""}
	s.Fonts.PerDocset["b"] = FontChoice{Code: "Consolas"}
	if err := s.Normalize(); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Fonts.PerDocset["a"]; ok || s.Fonts.PerDocset["b"].Code != "Consolas" || len(s.Fonts.PerDocset) != 1 {
		t.Fatalf("empty overrides must be dropped and real ones kept: %+v", s.Fonts.PerDocset)
	}
}

func TestLoadNullPerDocsetBecomesEmptyMap(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"fonts": {"perDocset": null}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || got.Fonts.PerDocset == nil {
		t.Fatalf("PerDocset must never be nil after Load: %+v, %v", got.Fonts, err)
	}
}
