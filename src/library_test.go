package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"docview/internal/catalog"
	"docview/internal/core"
	"docview/internal/settings"
)

func exists(path string) bool { _, err := os.Stat(path); return err == nil }

// newLibraryApp builds an App with a fake catalog and one installed docset.
func newLibraryApp(t *testing.T) (app *App, lib string, tmp string) {
	t.Helper()
	archive := fakeDocsetArchive(t)
	mux := http.NewServeMux()
	mux.HandleFunc("/index", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode([]catalog.Entry{{Name: "Fake", Title: "Fake Docs", Versions: []string{"1.0"}, Size: int64(len(archive))}})
	})
	mux.HandleFunc("/d/Fake/latest", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(archive) })
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	tmp = t.TempDir()
	lib = filepath.Join(tmp, "lib")
	cl := catalog.New(filepath.Join(tmp, "catalog.json"))
	cl.IndexURL, cl.DownloadURL = srv.URL+"/index", srv.URL+"/d"
	app = &App{
		lib:      core.New(core.Config{CacheDir: filepath.Join(tmp, "cache"), Dirs: []string{lib}, Catalog: cl}),
		settings: settings.Default(), settingsPath: filepath.Join(tmp, "settings.json"), defaultLibrary: lib,
	}
	t.Cleanup(func() { app.shutdown(nil) })
	if err := app.Install("Fake"); err != nil {
		t.Fatal(err)
	}
	return app, lib, tmp
}

func TestChangeDocsetsDirMovesTheLibrary(t *testing.T) {
	app, lib, tmp := newLibraryApp(t)
	newLib := filepath.Join(tmp, "elsewhere")

	if err := app.ChangeDocsetsDir(newLib, true); err != nil {
		t.Fatal(err)
	}
	if got := app.DocsetsDir(); got != newLib {
		t.Fatalf("library = %q, want %q", got, newLib)
	}
	if !exists(filepath.Join(newLib, "Fake.docset")) || exists(filepath.Join(lib, "Fake.docset")) {
		t.Fatal("the docset must have moved to the new folder")
	}
	if info := app.Docsets(); len(info) != 1 || !info[0].Removable {
		t.Fatalf("the moved docset must be loaded and manageable: %+v", info)
	}
	if hits := app.Search("hello", 5); len(hits) != 1 {
		t.Fatalf("search must still work after the move: %+v", hits)
	}
	if saved, err := settings.Load(app.settingsPath); err != nil || saved.General.DocsetsDir != newLib {
		t.Fatalf("the new folder must be persisted: %+v, %v", saved.General, err)
	}

	// Back to the default without moving: the docset stays behind and is no longer listed.
	if err := app.ChangeDocsetsDir("", false); err != nil {
		t.Fatal(err)
	}
	if len(app.Docsets()) != 0 || !exists(filepath.Join(newLib, "Fake.docset")) {
		t.Fatal("without moving, the docsets stay in the old folder and are not listed")
	}
	if saved, _ := settings.Load(app.settingsPath); saved.General.DocsetsDir != "" {
		t.Fatalf("the default must be stored as empty: %q", saved.General.DocsetsDir)
	}
}

func TestChangeDocsetsDirRefusals(t *testing.T) {
	app, lib, tmp := newLibraryApp(t)
	if err := os.WriteFile(filepath.Join(tmp, "notes.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for name, dir := range map[string]string{
		"relative": "docsets",
		"inside":   filepath.Join(lib, "sub"),
		"contains": tmp,
		"a file":   filepath.Join(tmp, "notes.txt"),
	} {
		if err := app.ChangeDocsetsDir(dir, true); err == nil {
			t.Errorf("%s (%q) must be refused", name, dir)
		}
	}
	if app.DocsetsDir() != lib || len(app.Docsets()) != 1 {
		t.Fatal("a refused change must leave the library untouched")
	}

}

func TestChangeDocsetsDirFailureRestoresEverything(t *testing.T) {
	app, lib, tmp := newLibraryApp(t)
	blocker := filepath.Join(tmp, "blocker")
	if err := os.WriteFile(blocker, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	app.settingsPath = filepath.Join(blocker, "settings.json") // saving the setting will fail

	if err := app.ChangeDocsetsDir(filepath.Join(tmp, "new"), true); err == nil {
		t.Fatal("the change must fail when the setting cannot be saved")
	}
	if app.DocsetsDir() != lib || !exists(filepath.Join(lib, "Fake.docset")) || exists(filepath.Join(tmp, "new", "Fake.docset")) {
		t.Fatal("a failed change must roll the move back")
	}
	if len(app.Docsets()) != 1 {
		t.Fatalf("the docset must be loaded again after the rollback: %+v", app.Docsets())
	}
}
