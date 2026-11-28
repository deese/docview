package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"docview/internal/catalog"
	"docview/internal/core"
)

// fakeDocsetArchive builds a minimal but valid docset .tgz with one symbol.
// Extra symbol names, if given, are indexed too.
func fakeDocsetArchive(t *testing.T, extra ...string) []byte {
	t.Helper()
	dsidx := filepath.Join(t.TempDir(), "docSet.dsidx")
	db, err := sql.Open("sqlite", dsidx)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`CREATE TABLE searchIndex(id INTEGER PRIMARY KEY, name TEXT, type TEXT, path TEXT)`,
		`INSERT INTO searchIndex(name, type, path) VALUES ('hello_world', 'Function', 'index.html#hello')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range extra {
		if _, err := db.Exec(`INSERT INTO searchIndex(name, type, path) VALUES (?, 'Function', 'index.html')`, name); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	index, err := os.ReadFile(dsidx)
	if err != nil {
		t.Fatal(err)
	}

	plist := `<?xml version="1.0"?><plist version="1.0"><dict>
<key>CFBundleName</key><string>Fake</string>
<key>dashIndexFilePath</key><string>index.html</string></dict></plist>`
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	for name, body := range map[string][]byte{
		"Fake.docset/Contents/Info.plist":                     []byte(plist),
		"Fake.docset/Contents/Resources/docSet.dsidx":         index,
		"Fake.docset/Contents/Resources/Documents/index.html": []byte("<html><head></head><body><h1 id=hello>Hello</h1></body></html>"),
	} {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestCatalogAndInstall(t *testing.T) {
	archive := fakeDocsetArchive(t)
	mux := http.NewServeMux()
	mux.HandleFunc("/index", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode([]catalog.Entry{{Name: "Fake", Title: "Fake Docs", Versions: []string{"1.0"}, Size: int64(len(archive))}})
	})
	mux.HandleFunc("/d/Fake/latest", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(archive) })
	srv := httptest.NewServer(mux)
	defer srv.Close()

	tmp := t.TempDir()
	cl := catalog.New(filepath.Join(tmp, "catalog.json"))
	cl.IndexURL, cl.DownloadURL = srv.URL+"/index", srv.URL+"/d"
	app := &App{lib: core.New(core.Config{CacheDir: filepath.Join(tmp, "cache"), Dirs: []string{filepath.Join(tmp, "lib")}, Catalog: cl})}
	t.Cleanup(func() { app.shutdown(nil) }) // Windows cannot delete open files

	items, err := app.Catalog()
	if err != nil || len(items) != 1 || items[0].Installed {
		t.Fatalf("catalog before install: %+v, %v", items, err)
	}

	if err := app.Install("Fake"); err != nil {
		t.Fatal(err)
	}
	if items, _ = app.Catalog(); !items[0].Installed {
		t.Fatal("catalog should report Fake as installed")
	}
	if err := app.Install("Fake"); err == nil {
		t.Fatal("second install must fail")
	}
	if err := app.Install("Missing"); err == nil {
		t.Fatal("unknown docset must fail")
	}

	info := app.Docsets()
	if len(info) != 1 || info[0].ID != "fake" || info[0].Title != "Fake Docs" || !info[0].Ready {
		t.Fatalf("docsets after install: %+v", info)
	}
	hits := app.Search("fk:hello", 5)
	if len(hits) != 0 {
		t.Fatalf("unknown prefix is literal and must not match: %+v", hits)
	}
	hits = app.Search("hello", 5)
	if len(hits) != 1 || hits[0].DocsetID != "fake" {
		t.Fatalf("search after install: %+v", hits)
	}

	target, err := app.Open(hits[0].DocsetID, hits[0].Path)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	docHandler{app: app}.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, strings.SplitN(target, "#", 2)[0], nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Hello") {
		t.Fatalf("installed docset not served: %d %s", rec.Code, rec.Body.String())
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "connect-src 'self'") || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("documentation pages must carry the CSP and nosniff headers, got %q", csp)
	}
}

func TestUpdateAndUninstall(t *testing.T) {
	var mu sync.Mutex
	version, archive := "1.0", fakeDocsetArchive(t)
	mux := http.NewServeMux()
	mux.HandleFunc("/index", func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		_ = json.NewEncoder(w).Encode([]catalog.Entry{{Name: "Fake", Title: "Fake Docs", Versions: []string{version}, Size: int64(len(archive))}})
	})
	mux.HandleFunc("/d/Fake/latest", func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		_, _ = w.Write(archive)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	tmp := t.TempDir()
	lib, zeal := filepath.Join(tmp, "lib"), filepath.Join(tmp, "zeal")
	cl := catalog.New(filepath.Join(tmp, "catalog.json"))
	cl.IndexURL, cl.DownloadURL, cl.TTL = srv.URL+"/index", srv.URL+"/d", 0 // always refetch the index
	app := &App{lib: core.New(core.Config{CacheDir: filepath.Join(tmp, "cache"), Dirs: []string{lib, zeal}, Catalog: cl})}
	t.Cleanup(func() { app.shutdown(nil) })

	if err := app.Install("Fake"); err != nil {
		t.Fatal(err)
	}
	if items, _ := app.Catalog(); items[0].Updatable || items[0].InstalledVersion != "1.0" {
		t.Fatalf("up-to-date docset reported as updatable: %+v", items[0])
	}

	mu.Lock()
	version, archive = "2.0", fakeDocsetArchive(t, "brand_new_symbol")
	mu.Unlock()
	items, _ := app.Catalog()
	if !items[0].Updatable || items[0].InstalledVersion != "1.0" || items[0].Version != "2.0" {
		t.Fatalf("new version not detected: %+v", items[0])
	}
	if hits := app.Search("brand_new", 5); len(hits) != 0 {
		t.Fatalf("new symbol visible before the update: %+v", hits)
	}

	if err := app.Update("Fake"); err != nil {
		t.Fatal(err)
	}
	if hits := app.Search("brand_new", 5); len(hits) != 1 {
		t.Fatalf("new symbol missing after the update: %+v", hits)
	}
	if info := app.Docsets(); len(info) != 1 || info[0].Version != "2.0" || !info[0].Removable {
		t.Fatalf("docsets after update: %+v", info)
	}
	for _, leftover := range []string{"Fake.docset.partial", "Fake.docset.old"} {
		if _, err := os.Stat(filepath.Join(lib, leftover)); err == nil {
			t.Fatalf("%s left behind", leftover)
		}
	}
	if items, _ = app.Catalog(); items[0].Updatable {
		t.Fatal("still updatable after updating")
	}

	// A failed download must leave the installed copy untouched and usable.
	srv.Close()
	if err := app.Update("Fake"); err == nil {
		t.Fatal("update without network must fail")
	}
	if hits := app.Search("hello", 5); len(hits) != 1 {
		t.Fatalf("docset unusable after a failed update: %+v", hits)
	}

	if err := app.Uninstall("fake"); err != nil {
		t.Fatal(err)
	}
	if len(app.Docsets()) != 0 || len(app.Search("hello", 5)) != 0 {
		t.Fatal("docset still present after uninstall")
	}
	if _, err := os.Stat(filepath.Join(lib, "Fake.docset")); err == nil {
		t.Fatal("docset folder not deleted")
	}
	if err := app.Uninstall("fake"); err == nil {
		t.Fatal("uninstalling an unknown docset must fail")
	}
}

func TestUninstallRefusesReadOnlyLibrary(t *testing.T) {
	tmp := t.TempDir()
	lib, zeal := filepath.Join(tmp, "lib"), filepath.Join(tmp, "zeal")
	archive := fakeDocsetArchive(t)
	if err := os.MkdirAll(zeal, 0o755); err != nil {
		t.Fatal(err)
	}
	// Unpack the archive into the "Zeal" folder by hand.
	zr, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(zr)
	for {
		h, err := tr.Next()
		if err != nil {
			break
		}
		dest := filepath.Join(zeal, filepath.FromSlash(h.Name))
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(tr)
		if err := os.WriteFile(dest, body, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	app := &App{lib: core.New(core.Config{CacheDir: filepath.Join(tmp, "cache"), Dirs: []string{lib, zeal}})}
	t.Cleanup(func() { app.shutdown(nil) })
	info := app.Docsets()
	if len(info) != 1 || info[0].Removable {
		t.Fatalf("zeal docset must be listed as not removable: %+v", info)
	}
	if err := app.Uninstall(info[0].ID); err == nil {
		t.Fatal("must refuse to uninstall a docset from the Zeal folder")
	}
	if _, err := os.Stat(filepath.Join(zeal, "Fake.docset")); err != nil {
		t.Fatal("zeal docset was touched")
	}
}
