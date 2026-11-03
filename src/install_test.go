package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"docview/internal/catalog"
)

// fakeDocsetArchive builds a minimal but valid docset .tgz with one symbol.
func fakeDocsetArchive(t *testing.T) []byte {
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
	app := &App{cacheDir: filepath.Join(tmp, "cache"), dirs: []string{filepath.Join(tmp, "lib")}, catalog: cl}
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
}
