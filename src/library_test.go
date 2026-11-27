package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"docview/internal/catalog"
	"docview/internal/settings"
)

// makeDocsets creates "<name>.docset" folders with one file each, plus a stray
// file that is not a docset.
func makeDocsets(t *testing.T, dir string, names ...string) {
	t.Helper()
	for _, name := range names {
		path := filepath.Join(dir, name+".docset", "Contents")
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "data.txt"), []byte("content of "+name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("not a docset"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func noProgress(int, int, string) {}

func exists(path string) bool { _, err := os.Stat(path); return err == nil }

func TestRelocateByRename(t *testing.T) {
	src, dst := filepath.Join(t.TempDir(), "old"), filepath.Join(t.TempDir(), "new")
	makeDocsets(t, src, "a", "b")

	var seen []string
	r, err := relocate(src, dst, func(done, total int, name string) { seen = append(seen, name) })
	if err != nil {
		t.Fatal(err)
	}
	if err := r.commit(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a", "b"} {
		got, err := os.ReadFile(filepath.Join(dst, name+".docset", "Contents", "data.txt"))
		if err != nil || string(got) != "content of "+name {
			t.Errorf("%s was not moved intact: %q, %v", name, got, err)
		}
		if exists(filepath.Join(src, name+".docset")) {
			t.Errorf("%s is still in the old folder", name)
		}
	}
	if !exists(filepath.Join(src, "notes.txt")) || exists(filepath.Join(dst, "notes.txt")) {
		t.Error("files that are not docsets must stay where they are")
	}
	if len(seen) != 3 { // a, b, and the final report
		t.Errorf("progress reported %v", seen)
	}
}

func TestRelocateFallsBackToCopyAndKeepsOriginalsUntilCommit(t *testing.T) {
	src, dst := filepath.Join(t.TempDir(), "old"), filepath.Join(t.TempDir(), "new")
	makeDocsets(t, src, "a")
	renameFn = func(string, string) error { return errors.New("cross-device link") }
	t.Cleanup(func() { renameFn = os.Rename })

	r, err := relocate(src, dst, noProgress)
	if err != nil {
		t.Fatal(err)
	}
	if !exists(filepath.Join(src, "a.docset")) || !exists(filepath.Join(dst, "a.docset", "Contents", "data.txt")) {
		t.Fatal("after a copy both the original and the copy must exist until commit")
	}
	if exists(filepath.Join(dst, "a.docset.partial")) {
		t.Error("the temporary copy folder must be gone")
	}
	if err := r.commit(); err != nil {
		t.Fatal(err)
	}
	if exists(filepath.Join(src, "a.docset")) {
		t.Error("commit must remove the original of a copied docset")
	}
}

func TestRelocateRefusesToOverwrite(t *testing.T) {
	src, dst := filepath.Join(t.TempDir(), "old"), filepath.Join(t.TempDir(), "new")
	makeDocsets(t, src, "a", "b")
	makeDocsets(t, dst, "b") // already there
	if _, err := relocate(src, dst, noProgress); err == nil || !strings.Contains(err.Error(), "b.docset") {
		t.Fatalf("expected a refusal naming b.docset, got %v", err)
	}
	if !exists(filepath.Join(src, "a.docset")) || exists(filepath.Join(dst, "a.docset")) {
		t.Error("nothing may be moved when the move is refused")
	}
}

func TestRelocateRollsBackWhenALaterDocsetFails(t *testing.T) {
	src, dst := filepath.Join(t.TempDir(), "old"), filepath.Join(t.TempDir(), "new")
	makeDocsets(t, src, "first", "second")
	// "first" renames fine; "second" cannot be renamed and then cannot be copied either.
	renameFn = func(from, to string) error {
		if strings.Contains(from, "second") {
			return errors.New("cross-device link")
		}
		return os.Rename(from, to)
	}
	copyFn = func(string, string) error { return errors.New("disk full") }
	t.Cleanup(func() { renameFn, copyFn = os.Rename, copyTree })

	if _, err := relocate(src, dst, noProgress); err == nil || !strings.Contains(err.Error(), "disk full") {
		t.Fatalf("expected the copy failure, got %v", err)
	}
	for _, name := range []string{"first", "second"} {
		if !exists(filepath.Join(src, name+".docset", "Contents", "data.txt")) {
			t.Errorf("%s must be back in the old folder", name)
		}
		if exists(filepath.Join(dst, name+".docset")) {
			t.Errorf("%s must not be left in the new folder", name)
		}
	}
}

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
		cacheDir: filepath.Join(tmp, "cache"), dirs: []string{lib}, defaultLibrary: lib, catalog: cl,
		settings: settings.Default(), settingsPath: filepath.Join(tmp, "settings.json"),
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

	app.installing.Store("Other", true) // an install is running
	if err := app.ChangeDocsetsDir(filepath.Join(tmp, "x"), true); err == nil || !strings.Contains(err.Error(), "install") {
		t.Fatalf("a change during an install must be refused, got %v", err)
	}
	app.installing.Delete("Other")

	app.libraryBusy.Store(true) // a change is running: installs and uninstalls wait
	if err := app.Uninstall("fake"); err == nil {
		t.Error("uninstall must wait while the library is being changed")
	}
	app.libraryBusy.Store(false)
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
