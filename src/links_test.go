package main

import (
	"path/filepath"
	"testing"

	"docview/internal/settings"
)

// linkApp returns an App whose openers record what they were asked to open.
func linkApp(t *testing.T, mode string) (app *App, browser, window *[]string) {
	t.Helper()
	browser, window = new([]string), new([]string)
	s := settings.Default()
	s.Links.Mode = mode
	app = &App{
		settings:      s,
		settingsPath:  filepath.Join(t.TempDir(), "settings.json"),
		openInBrowser: func(u string) error { *browser = append(*browser, u); return nil },
		openInWindow:  func(u string) error { *window = append(*window, u); return nil },
	}
	return app, browser, window
}

func TestOpenExternalFollowsTheSetting(t *testing.T) {
	cases := []struct {
		mode                 string
		wantBrowser, wantWin int
	}{
		{settings.LinkBrowser, 1, 0},
		{settings.LinkDocview, 0, 1},
		{settings.LinkAsk, 0, 0}, // it asks the interface instead of opening anything
		{"", 1, 0},               // an unset mode behaves like the old default
	}
	for _, c := range cases {
		app, browser, window := linkApp(t, c.mode)
		if err := app.OpenExternal("https://example.com/page"); err != nil {
			t.Fatalf("mode %q: %v", c.mode, err)
		}
		if len(*browser) != c.wantBrowser || len(*window) != c.wantWin {
			t.Errorf("mode %q: browser %v, window %v; want %d and %d", c.mode, *browser, *window, c.wantBrowser, c.wantWin)
		}
	}
}

func TestOpenExternalNeverOpensNonWebLinks(t *testing.T) {
	for _, mode := range []string{settings.LinkAsk, settings.LinkBrowser, settings.LinkDocview} {
		app, browser, window := linkApp(t, mode)
		for _, bad := range []string{"file:///C:/some/program.exe", "javascript:alert(1)", "custom-handler:payload", ""} {
			if err := app.OpenExternal(bad); err == nil {
				t.Errorf("mode %s: %q must be refused", mode, bad)
			}
			if err := app.OpenExternalAs(bad, settings.LinkDocview, true); err == nil {
				t.Errorf("mode %s: OpenExternalAs must refuse %q", mode, bad)
			}
		}
		if len(*browser)+len(*window) != 0 {
			t.Errorf("mode %s: nothing may be opened for a refused link", mode)
		}
	}
}

func TestOpenExternalAsAndRemember(t *testing.T) {
	app, browser, window := linkApp(t, settings.LinkAsk)

	if err := app.OpenExternalAs("https://example.com/a", settings.LinkDocview, false); err != nil {
		t.Fatal(err)
	}
	if len(*window) != 1 || len(*browser) != 0 || app.Settings().Links.Mode != settings.LinkAsk {
		t.Fatalf("without remember the setting is untouched: window %v, mode %q", *window, app.Settings().Links.Mode)
	}

	if err := app.OpenExternalAs("https://example.com/b", settings.LinkBrowser, true); err != nil {
		t.Fatal(err)
	}
	if len(*browser) != 1 || app.Settings().Links.Mode != settings.LinkBrowser {
		t.Fatalf("remember stores the choice: browser %v, mode %q", *browser, app.Settings().Links.Mode)
	}
	if saved, err := settings.Load(app.settingsPath); err != nil || saved.Links.Mode != settings.LinkBrowser {
		t.Fatalf("the remembered choice must be on disk: %+v, %v", saved.Links, err)
	}

	if err := app.OpenExternalAs("https://example.com/c", "ask", true); err == nil {
		t.Error("only browser and docview are valid answers to the question")
	}
	if len(*browser) != 1 || len(*window) != 1 {
		t.Error("an invalid handler must open nothing")
	}
}
