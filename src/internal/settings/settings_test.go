package settings

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadMissingFileGivesDefaults(t *testing.T) {
	got, err := Load(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil || got != Default() {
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
	if err != nil || got != want {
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
	if got != Default() {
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
