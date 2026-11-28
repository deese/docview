package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"docview/internal/catalog"
	"docview/internal/core"
)

func TestInstallFromURLFeedAndUpdate(t *testing.T) {
	var mu sync.Mutex
	version, archive := "1.0", fakeDocsetArchive(t)
	mux := http.NewServeMux()
	mux.HandleFunc("/fake.xml", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		_, _ = w.Write([]byte(`<entry><version>` + version + `</version><url>https://` + r.Host + `/Fake.tgz</url></entry>`))
	})
	mux.HandleFunc("/Fake.tgz", func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		_, _ = w.Write(archive)
	})
	srv := httptest.NewTLSServer(mux)
	defer srv.Close()

	tmp := t.TempDir()
	cl := catalog.New(filepath.Join(tmp, "catalog.json"))
	cl.HTTP = srv.Client()
	app := &App{lib: core.New(core.Config{CacheDir: filepath.Join(tmp, "cache"), Dirs: []string{filepath.Join(tmp, "lib")}, Catalog: cl})}
	t.Cleanup(func() { app.shutdown(nil) })

	if _, err := app.InstallFromURL("http://example.com/x.tgz"); err == nil {
		t.Fatal("a plain http address must be refused before any download")
	}
	feedURL := srv.URL + "/fake.xml"
	id, err := app.InstallFromURL(feedURL)
	if err != nil || id != "fake" {
		t.Fatalf("InstallFromURL = %q, %v", id, err)
	}
	info := app.Docsets()
	if len(info) != 1 || info[0].Source != feedURL || !info[0].SourceFeed || info[0].Version != "1.0" || !info[0].Ready {
		t.Fatalf("docsets after install: %+v", info)
	}
	if hits := app.Search("hello", 5); len(hits) != 1 || hits[0].DocsetID != "fake" {
		t.Fatalf("search after install: %+v", hits)
	}
	if _, err := app.InstallFromURL(feedURL); err == nil {
		t.Fatal("installing the same docset twice must fail")
	}

	if up, err := app.CustomUpdates(); err != nil || len(up) != 0 {
		t.Fatalf("CustomUpdates when current = %+v, %v", up, err)
	}
	mu.Lock()
	version, archive = "2.0", fakeDocsetArchive(t, "brand_new_symbol")
	mu.Unlock()
	up, err := app.CustomUpdates()
	if err != nil || len(up) != 1 || up[0].ID != "fake" || up[0].Version != "2.0" {
		t.Fatalf("CustomUpdates after a new version = %+v, %v", up, err)
	}
	if err := app.UpdateFromSource("fake"); err != nil {
		t.Fatal(err)
	}
	if info = app.Docsets(); len(info) != 1 || info[0].Version != "2.0" {
		t.Fatalf("docsets after update: %+v", info)
	}
	if hits := app.Search("brand_new", 5); len(hits) != 1 {
		t.Fatalf("the update's new symbol is not searchable: %+v", hits)
	}
	if up, _ = app.CustomUpdates(); len(up) != 0 {
		t.Fatalf("still reported as outdated after updating: %+v", up)
	}
	if err := app.Uninstall("fake"); err != nil || len(app.Docsets()) != 0 {
		t.Fatalf("uninstall: %v, %+v", err, app.Docsets())
	}
}

func TestInstallFromURLArchiveAndGuards(t *testing.T) {
	mux := http.NewServeMux()
	archive := fakeDocsetArchive(t)
	mux.HandleFunc("/Fake.tgz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(archive) })
	srv := httptest.NewTLSServer(mux)
	defer srv.Close()

	tmp := t.TempDir()
	cl := catalog.New(filepath.Join(tmp, "catalog.json"))
	cl.HTTP = srv.Client()
	app := &App{lib: core.New(core.Config{CacheDir: filepath.Join(tmp, "cache"), Dirs: []string{filepath.Join(tmp, "lib"), filepath.Join(tmp, "zeal")}, Catalog: cl})}
	t.Cleanup(func() { app.shutdown(nil) })

	id, err := app.InstallFromURL(srv.URL + "/Fake.tgz")
	if err != nil {
		t.Fatal(err)
	}
	if info := app.Docsets(); len(info) != 1 || info[0].SourceFeed {
		t.Fatalf("a plain archive has no feed to follow: %+v", info)
	}
	if up, err := app.CustomUpdates(); err != nil || len(up) != 0 {
		t.Fatalf("CustomUpdates with no feed = %+v, %v", up, err)
	}
	if err := app.UpdateFromSource(id); err != nil {
		t.Fatalf("re-downloading from the archive URL should work: %v", err)
	}
	if err := app.UpdateFromSource("nope"); err == nil || !strings.Contains(err.Error(), "unknown docset") {
		t.Errorf("UpdateFromSource(unknown) = %v", err)
	}
}
