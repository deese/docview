package catalog

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type file struct{ name, body string }

func buildArchive(t *testing.T, files ...file) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	for _, f := range files {
		if err := tw.WriteHeader(&tar.Header{Name: f.name, Mode: 0o644, Size: int64(len(f.body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(f.body)); err != nil {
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

func fakeServer(t *testing.T, archive []byte, hits *atomic.Int32) *httptest.Server {
	t.Helper()
	entries := []Entry{{Name: "Fake", Title: "Fake Docs", Versions: []string{"2.0", "1.0"}, Size: int64(len(archive))}}
	mux := http.NewServeMux()
	mux.HandleFunc("/index", func(w http.ResponseWriter, r *http.Request) {
		if hits != nil {
			hits.Add(1)
		}
		_ = json.NewEncoder(w).Encode(entries)
	})
	mux.HandleFunc("/d/Fake/latest", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(archive)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func newClient(t *testing.T, srv *httptest.Server) *Client {
	c := New(filepath.Join(t.TempDir(), "catalog.json"))
	c.IndexURL = srv.URL + "/index"
	c.DownloadURL = srv.URL + "/d"
	return c
}

func goodArchive(t *testing.T) []byte {
	return buildArchive(t,
		file{"Fake.docset/Contents/Info.plist", "<plist/>"},
		file{"Fake.docset/Contents/Resources/Documents/index.html", "<h1>hi</h1>"},
	)
}

// onePixelPNG is a valid 1x1 PNG, base64 encoded like the catalog's icon fields.
const onePixelPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg=="

func TestInstallWritesIconsFromIndex(t *testing.T) {
	entry := Entry{Name: "Fake", Title: "Fake Docs", Versions: []string{"1.0"}, Icon: onePixelPNG, Icon2x: "not base64 at all!"}
	dir := t.TempDir()
	if err := writeIcons(dir, entry); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "icon.png"))
	if err != nil || !bytes.HasPrefix(raw, pngMagic) {
		t.Fatalf("icon.png not written as a PNG: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "icon@2x.png")); err == nil {
		t.Fatal("an invalid icon must be skipped, not written")
	}

	// An icon that came inside the archive is never overwritten.
	own := t.TempDir()
	if err := os.WriteFile(filepath.Join(own, "icon.png"), []byte("shipped by the docset"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeIcons(own, entry); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(own, "icon.png")); string(got) != "shipped by the docset" {
		t.Fatalf("archive icon was overwritten: %q", got)
	}
}

func TestInstallEndToEndHasIcon(t *testing.T) {
	archive := goodArchive(t)
	mux := http.NewServeMux()
	mux.HandleFunc("/d/Fake/latest", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(archive) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := newClient(t, srv)

	lib := t.TempDir()
	e := Entry{Name: "Fake", Title: "Fake Docs", Versions: []string{"1.0"}, Icon: onePixelPNG, Icon2x: onePixelPNG}
	if err := c.Install(context.Background(), e, lib, nil); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"icon.png", "icon@2x.png", "meta.json"} {
		if _, err := os.Stat(filepath.Join(lib, "Fake.docset", name)); err != nil {
			t.Fatalf("%s missing after install: %v", name, err)
		}
	}
}

func TestRefreshBypassesCache(t *testing.T) {
	var hits atomic.Int32
	srv := fakeServer(t, goodArchive(t), &hits)
	c := newClient(t, srv)
	ctx := context.Background()

	for range 2 {
		if _, err := c.List(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if hits.Load() != 1 {
		t.Fatalf("List should hit the network once and then use the cache, got %d", hits.Load())
	}
	if _, err := c.Refresh(ctx); err != nil || hits.Load() != 2 {
		t.Fatalf("Refresh must refetch despite a fresh cache: hits=%d err=%v", hits.Load(), err)
	}

	// Offline: List falls back to the stale cache, Refresh reports the failure.
	srv.Close()
	c.TTL = 0
	if _, err := c.List(ctx); err != nil {
		t.Fatalf("List should fall back to the cached index: %v", err)
	}
	if _, err := c.Refresh(ctx); err == nil {
		t.Fatal("Refresh must fail when the network is down")
	}
}

func TestListCachesAndFallsBack(t *testing.T) {
	var hits atomic.Int32
	srv := fakeServer(t, goodArchive(t), &hits)
	c := newClient(t, srv)

	for i := 0; i < 2; i++ {
		got, err := c.List(context.Background())
		if err != nil || len(got) != 1 || got[0].Latest() != "2.0" {
			t.Fatalf("List #%d = %+v, %v", i, got, err)
		}
	}
	if hits.Load() != 1 {
		t.Fatalf("fresh cache should avoid refetching, got %d fetches", hits.Load())
	}

	// Expired cache plus a dead server: the stale copy keeps the catalog usable.
	c.TTL = 0
	srv.Close()
	if got, err := c.List(context.Background()); err != nil || len(got) != 1 {
		t.Fatalf("expected stale fallback, got %+v, %v", got, err)
	}
}

func TestInstall(t *testing.T) {
	srv := fakeServer(t, goodArchive(t), nil)
	c := newClient(t, srv)
	lib := t.TempDir()
	entry := Entry{Name: "Fake", Title: "Fake Docs", Versions: []string{"2.0"}}

	var last int64
	if err := c.Install(context.Background(), entry, lib, func(done, _ int64) { last = done }); err != nil {
		t.Fatal(err)
	}
	if last == 0 {
		t.Error("progress callback never fired")
	}
	for _, p := range []string{"Contents/Info.plist", "Contents/Resources/Documents/index.html", "meta.json"} {
		if _, err := os.Stat(filepath.Join(lib, "Fake.docset", filepath.FromSlash(p))); err != nil {
			t.Errorf("missing %s: %v", p, err)
		}
	}
	meta, _ := os.ReadFile(filepath.Join(lib, "Fake.docset", "meta.json"))
	if !strings.Contains(string(meta), `"version": "2.0"`) || !strings.Contains(string(meta), "Fake Docs") {
		t.Errorf("unexpected meta.json: %s", meta)
	}
	if _, err := os.Stat(filepath.Join(lib, "Fake.docset.partial")); err == nil {
		t.Error("partial folder left behind")
	}
	if err := c.Install(context.Background(), entry, lib, nil); err == nil {
		t.Error("reinstalling must fail instead of overwriting")
	}
}

func TestInstallRejectsEscapingPaths(t *testing.T) {
	evil := buildArchive(t,
		file{"Fake.docset/Contents/Info.plist", "<plist/>"},
		file{"Fake.docset/a/../../../evil.txt", "pwned"},
	)
	srv := fakeServer(t, evil, nil)
	c := newClient(t, srv)
	lib := t.TempDir()

	err := c.Install(context.Background(), Entry{Name: "Fake"}, lib, nil)
	if err == nil {
		t.Fatal("archive with escaping path must be rejected")
	}
	if _, statErr := os.Stat(filepath.Join(filepath.Dir(lib), "evil.txt")); statErr == nil {
		t.Fatal("file was written outside the library")
	}
	if entries, _ := os.ReadDir(lib); len(entries) != 0 {
		t.Fatalf("failed install left files behind: %v", entries)
	}
}

func TestInstallRejectsBadNamesAndNonDocsets(t *testing.T) {
	srv := fakeServer(t, buildArchive(t, file{"Fake.docset/readme.txt", "x"}), nil)
	c := newClient(t, srv)
	lib := t.TempDir()

	for _, name := range []string{"../x", "a/b", "", "-rf", "a b"} {
		if err := c.Install(context.Background(), Entry{Name: name}, lib, nil); err == nil {
			t.Errorf("name %q should be rejected", name)
		}
	}
	if err := c.Install(context.Background(), Entry{Name: "Fake"}, lib, nil); err == nil {
		t.Error("archive without Info.plist should be rejected")
	}
	if entries, _ := os.ReadDir(lib); len(entries) != 0 {
		t.Fatalf("rejected install left files behind: %v", entries)
	}
}

func TestInstallCancel(t *testing.T) {
	srv := fakeServer(t, goodArchive(t), nil)
	c := newClient(t, srv)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := c.Install(ctx, Entry{Name: "Fake"}, t.TempDir(), nil); err == nil {
		t.Fatal("cancelled context must abort the install")
	}
}

// TestRealCatalog hits the live Zeal API and installs the smallest docset. It
// is skipped unless DOCVIEW_NET=1 so the normal suite stays offline.
func TestRealCatalog(t *testing.T) {
	if os.Getenv("DOCVIEW_NET") != "1" {
		t.Skip("set DOCVIEW_NET=1 to run against the live catalog")
	}
	c := New(filepath.Join(t.TempDir(), "catalog.json"))
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	entries, err := c.List(ctx)
	if err != nil || len(entries) < 100 {
		t.Fatalf("catalog: %d entries, %v", len(entries), err)
	}
	var bash Entry
	for _, e := range entries {
		if e.Name == "Bash" {
			bash = e
		}
	}
	if bash.Name == "" {
		t.Fatal("Bash not in catalog")
	}
	lib := t.TempDir()
	if err := c.Install(ctx, bash, lib, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(lib, "Bash.docset", "Contents", "Info.plist")); err != nil {
		t.Fatal(err)
	}
}

func TestProbeAndSetTransport(t *testing.T) {
	var hits atomic.Int32
	srv := fakeServer(t, goodArchive(t), &hits)
	c := newClient(t, srv)

	took, err := c.Probe(context.Background())
	if err != nil || took < 0 || hits.Load() != 1 {
		t.Fatalf("Probe against a healthy catalog: %v, %v, hits=%d", took, err, hits.Load())
	}

	// A transport swapped in later is used by the next request.
	var used atomic.Int32
	c.SetTransport(roundTripFunc(func(r *http.Request) (*http.Response, error) {
		used.Add(1)
		return http.DefaultTransport.RoundTrip(r)
	}))
	if _, err := c.Probe(context.Background()); err != nil || used.Load() != 1 {
		t.Fatalf("the new transport must carry the request: used=%d, %v", used.Load(), err)
	}

	for status, want := range map[int]string{407: "407", 500: "500"} {
		bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
		defer bad.Close()
		c.IndexURL = bad.URL
		if _, err := c.Probe(context.Background()); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("status %d: expected an error mentioning %s, got %v", status, want, err)
		}
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRenameRetryRecoversFromTransientDenial(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("retries only apply on Windows")
	}
	oldFn, oldDelay := renameFn, renameDelay
	t.Cleanup(func() { renameFn, renameDelay = oldFn, oldDelay })
	renameDelay = time.Millisecond
	calls := 0
	renameFn = func(string, string) error {
		calls++
		if calls < 3 {
			return &os.LinkError{Op: "rename", Err: fs.ErrPermission}
		}
		return nil
	}
	if err := renameRetry("a", "b"); err != nil {
		t.Fatalf("renameRetry: %v", err)
	}
	if calls != 3 {
		t.Fatalf("calls = %d, want 3", calls)
	}
}
