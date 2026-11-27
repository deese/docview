package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"docview/internal/settings"
)

func TestQueryFromArgs(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{nil, ""},
		{[]string{"py:split"}, "py:split"},
		{[]string{"py:class:Session"}, "py:class:Session"},
		{[]string{"go:", "Println"}, "go: Println"},
		{[]string{"-assetdir", "x", "tf:aws"}, "x tf:aws"}, // flags dropped, their values are not
		{[]string{"  ", "--verbose"}, ""},
	}
	for _, c := range cases {
		if got := queryFromArgs(c.args); got != c.want {
			t.Errorf("queryFromArgs(%q) = %q, want %q", c.args, got, c.want)
		}
	}
}

func TestBrowserArgs(t *testing.T) {
	cases := []struct {
		nativeDark bool
		extra      string
		want       []string
	}{
		{false, "", nil},
		{false, "  ", nil},
		{true, "", []string{"--blink-settings=forceDarkModeEnabled=true"}},
		{false, "--a --b=1", []string{"--a", "--b=1"}},
		{true, "--a", []string{"--blink-settings=forceDarkModeEnabled=true", "--a"}},
	}
	for _, c := range cases {
		if got := browserArgs(c.nativeDark, c.extra); !slices.Equal(got, c.want) {
			t.Errorf("browserArgs(%v, %q) = %q, want %q", c.nativeDark, c.extra, got, c.want)
		}
	}
}

func TestExternalURL(t *testing.T) {
	ok := map[string]string{
		"https://example.com/a?b=1#c": "https://example.com/a?b=1#c",
		"HTTP://Example.com":          "http://Example.com",
	}
	for in, want := range ok {
		if got, err := externalURL(in); err != nil || got != want {
			t.Errorf("externalURL(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	// Only plain web links pass; every other scheme must be refused.
	for _, in := range []string{
		"", "example.com", "file:///C:/some/program.exe", "javascript:alert(1)",
		"custom-handler:payload", "mailto:a@b.c", "https://", "http:///nohost", "//example.com",
	} {
		if got, err := externalURL(in); err == nil {
			t.Errorf("externalURL(%q) = %q, want an error", in, got)
		}
	}
}

func TestSettingsPersistAcrossRestarts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	loaded, err := settings.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	app := &App{settings: loaded, settingsPath: path}
	if !app.Settings().General.RestoreSession {
		t.Fatal("a fresh install must restore the session")
	}

	next := app.Settings()
	next.General.RestoreSession = false
	if err := app.SaveSettings(next); err != nil {
		t.Fatal(err)
	}
	if app.Settings().General.RestoreSession {
		t.Fatal("SaveSettings must apply the new value")
	}

	reloaded, err := settings.Load(path) // what the next launch would read
	if err != nil || reloaded.General.RestoreSession {
		t.Fatalf("the change must survive a restart: %+v, %v", reloaded, err)
	}
}

func TestSaveSettingsFailureKeepsPreviousValues(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "file")
	if err := os.WriteFile(blocker, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	// A path below a regular file cannot be created, so the save must fail.
	app := &App{settings: settings.Default(), settingsPath: filepath.Join(blocker, "settings.json")}
	next := settings.Default()
	next.General.RestoreSession = false
	if err := app.SaveSettings(next); err == nil {
		t.Fatal("expected the save to fail")
	}
	if !app.Settings().General.RestoreSession {
		t.Fatal("a failed save must not change the live settings")
	}
}
