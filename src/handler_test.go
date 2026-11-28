package main

import (
	"bytes"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"docview/internal/core"
	"docview/internal/docset"
)

func TestServeIcon(t *testing.T) {
	icon := filepath.Join(t.TempDir(), "icon.png")
	var pngBytes bytes.Buffer
	if err := png.Encode(&pngBytes, image.NewNRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(icon, pngBytes.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	app := &App{lib: core.FromDocsets(&docset.Docset{ID: "with", Icon: icon}, &docset.Docset{ID: "without"})}
	h := docHandler{app: app}

	cases := map[string]int{"/_icon/with": 200, "/_icon/without": 404, "/_icon/unknown": 404}
	for url, want := range cases {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, appOrigin+url, nil))
		if rec.Code != want {
			t.Fatalf("%s: got %d, want %d", url, rec.Code, want)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, appOrigin+"/_icon/with", nil))
	if rec.Header().Get("Content-Type") != "image/png" || !bytes.Equal(rec.Body.Bytes(), pngBytes.Bytes()) {
		t.Fatalf("unexpected icon response: %q (%d bytes)", rec.Header().Get("Content-Type"), rec.Body.Len())
	}
}

func TestInjectReader(t *testing.T) {
	got := string(injectReader([]byte("<html><HEAD><title>x</title></HEAD><body></body></html>")))
	if !strings.Contains(got, `reader.css"><script src="/_dv/reader.js"></script></HEAD>`) {
		t.Fatalf("tags not injected before </head>: %s", got)
	}
	if got := string(injectReader([]byte("<p>bare</p>"))); !strings.HasPrefix(got, "<link") {
		t.Fatalf("tags not prepended to head-less page: %s", got)
	}
}

func TestDocURL(t *testing.T) {
	if got := docURL("py", "library/a b.html#str.split"); got != docsOrigin+"/d/py/library/a%20b.html#str.split" {
		t.Fatalf("unexpected URL %s", got)
	}
}

// TestServeTerraform exercises Open, packing and the HTTP handler end to end
// against a locally installed Zeal docset; skipped when it is absent.
func TestServeTerraform(t *testing.T) {
	zeal := filepath.Join(os.Getenv("LOCALAPPDATA"), "Zeal", "Zeal", "docsets")
	if _, err := os.Stat(filepath.Join(zeal, "Terraform_Contrib.docset")); err != nil {
		t.Skip("Terraform_Contrib.docset not installed")
	}
	app := &App{lib: core.New(core.Config{CacheDir: t.TempDir(), Dirs: []string{zeal}})}
	t.Cleanup(func() { app.shutdown(nil) }) // runs before TempDir removal; Windows cannot delete open files
	if err := app.Reload(); err != nil {
		t.Fatal(err)
	}
	if got := app.Search("aws_s3_bucket", 5); len(got) == 0 {
		t.Fatal("search returned nothing")
	}

	hit := app.Search("tf:aws_s3_bucket", 1)
	if len(hit) != 1 {
		t.Fatalf("scoped search failed: %+v", hit)
	}
	// Background packing and a user click on the same docset must not race:
	// Open waits for the running pack instead of starting a second one.
	done := make(chan struct{})
	go func() { app.lib.PrepareAll(); close(done) }()
	target, err := app.Open(hit[0].DocsetID, hit[0].Path)
	if err != nil {
		t.Fatal(err)
	}
	<-done
	if !app.docset(hit[0].DocsetID).Ready() {
		t.Fatal("docset should be ready after Open and prepareAll")
	}
	h := docHandler{app: app}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, strings.SplitN(target, "#", 2)[0], nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "/_dv/reader.js") {
		t.Fatalf("doc not served with reader: %d (%s)", rec.Code, target)
	}

	for _, bad := range []string{"/d/terraform-contrib/../../etc/passwd", "/d/terraform-contrib/nope.html", "/d/unknown/x.html"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, docsOrigin+bad, nil))
		if rec.Code == 200 {
			t.Fatalf("%s must not be served", bad)
		}
	}
}

func TestFromOwnOrigin(t *testing.T) {
	cases := []struct {
		name    string
		headers map[string]string
		want    bool
	}{
		{"the app's own page", map[string]string{"Sec-Fetch-Site": "same-origin", "Origin": appOrigin}, true},
		{"navigation typed by the user", map[string]string{"Sec-Fetch-Site": "none"}, true},
		{"no browser headers at all", nil, true},
		{"another site", map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": "http://127.0.0.1:8123"}, false},
		{"a sibling subdomain", map[string]string{"Sec-Fetch-Site": "same-site"}, false},
		{"foreign origin without fetch metadata", map[string]string{"Origin": "https://evil.example"}, false},
		{"origin with a different scheme", map[string]string{"Origin": "https://wails.localhost"}, false},
		{"opaque origin of a sandboxed page", map[string]string{"Origin": "null"}, false},
	}
	for _, c := range cases {
		req := httptest.NewRequest(http.MethodPost, "/wails/runtime", nil)
		for k, v := range c.headers {
			req.Header.Set(k, v)
		}
		if got := fromOwnOrigin(req); got != c.want {
			t.Errorf("%s: fromOwnOrigin = %v, want %v", c.name, got, c.want)
		}
	}
}

// reached records whether the request got past the origin check.
type reached struct{ hit bool }

func (r *reached) ServeHTTP(http.ResponseWriter, *http.Request) { r.hit = true }

func TestWailsCallsFromOtherSitesAreRefused(t *testing.T) {
	serve := func(path string, headers map[string]string) (code int, passed bool) {
		next := &reached{}
		req := httptest.NewRequest(http.MethodPost, appOrigin+path, strings.NewReader(`{"object":0}`))
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		docHandler{app: &App{}, next: next}.ServeHTTP(rec, req)
		return rec.Code, next.hit
	}
	cross := map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": "http://127.0.0.1:8123"}
	own := map[string]string{"Sec-Fetch-Site": "same-origin", "Origin": appOrigin}

	if code, passed := serve("/wails/runtime", cross); code != http.StatusForbidden || passed {
		t.Errorf("a cross-site call into Go must be refused: %d, reached=%v", code, passed)
	}
	if code, passed := serve("/wails/runtime.js", cross); code != http.StatusForbidden || passed {
		t.Errorf("another site must not even load the runtime: %d, reached=%v", code, passed)
	}
	if _, passed := serve("/wails/runtime", own); !passed {
		t.Error("the app's own calls must go through")
	}
	if _, passed := serve("/index.html", cross); !passed {
		t.Error("only /wails/ is gated; ordinary assets are not")
	}
}

// servedBy runs a request through the handler and reports the status and
// whether it reached the embedded frontend (the "next" handler).
func servedBy(h docHandler, method, rawURL string, headers map[string]string) (code int, reachedFrontend bool, body string) {
	next := &reached{}
	h.next = next
	req := httptest.NewRequest(method, rawURL, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code, next.hit, rec.Body.String()
}

func TestDocumentationAndAppLiveOnDifferentOrigins(t *testing.T) {
	app, _, _ := newLibraryApp(t)
	target, err := app.Open("fake", "index.html")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(target, docsOrigin+"/d/fake/") {
		t.Fatalf("Open must hand out URLs on the documentation origin, got %s", target)
	}
	h := docHandler{app: app}
	page := strings.SplitN(target, "#", 2)[0]
	asApp := func(rawURL string) string { return appOrigin + strings.TrimPrefix(rawURL, docsOrigin) }

	// The documentation origin serves pages and reader assets, and nothing else.
	if code, _, body := servedBy(h, http.MethodGet, page, nil); code != 200 || !strings.Contains(body, "Hello") {
		t.Fatalf("a page on the documentation origin: %d", code)
	}
	if code, _, _ := servedBy(h, http.MethodGet, docsOrigin+"/_dv/reader.js", nil); code != 200 {
		t.Fatalf("the reader must be served to documentation pages: %d", code)
	}
	for _, path := range []string{"/", "/index.html", "/assets/app.js", "/_icon/fake", "/wails/runtime.js", "/wails/runtime"} {
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			if code, front, _ := servedBy(h, method, docsOrigin+path, nil); code != http.StatusNotFound || front {
				t.Errorf("%s %s on the documentation origin must be a 404 that never reaches the app: %d, frontend=%v", method, path, code, front)
			}
		}
	}

	// The app origin serves the app, not the documentation.
	if code, front, _ := servedBy(h, http.MethodGet, appOrigin+"/", nil); code != 200 || !front {
		t.Errorf("the app's own page must reach the frontend: %d, frontend=%v", code, front)
	}
	for _, rawURL := range []string{asApp(page), appOrigin + "/_dv/reader.js"} {
		if code, front, _ := servedBy(h, http.MethodGet, rawURL, nil); code != http.StatusNotFound || front {
			t.Errorf("%s must not be served on the app origin: %d, frontend=%v", rawURL, code, front)
		}
	}
}

func TestUnknownHostsAreRefused(t *testing.T) {
	h := docHandler{app: &App{}}
	// Wails delivers every host that starts with "wails.localhost", so these reach us.
	for _, host := range []string{"wails.localhost.example.com", "wails.localhost.evil.localhost", "wails.localhostx", "example.com", "docs.localhost", "wails.localhost.docs.localhost"} {
		for _, path := range []string{"/", "/wails/runtime", "/d/fake/index.html", "/_dv/reader.js"} {
			if code, front, _ := servedBy(h, http.MethodGet, "http://"+host+path, nil); code != http.StatusMisdirectedRequest || front {
				t.Errorf("host %s %s must be refused: %d, frontend=%v", host, path, code, front)
			}
		}
	}
	// A port or a trailing dot does not change which host it is.
	if code, front, _ := servedBy(h, http.MethodGet, "http://WAILS.localhost:80/", nil); code != 200 || !front {
		t.Errorf("the app host with a port and capitals is still the app: %d, frontend=%v", code, front)
	}
	if code, _, _ := servedBy(h, http.MethodGet, "http://"+docsHost+"./x", nil); code == http.StatusMisdirectedRequest {
		t.Error("a trailing dot must not make the documentation host unknown")
	}
}

func TestDocumentationCannotReachTheBridgeEvenWithTheRightHeaders(t *testing.T) {
	h := docHandler{app: &App{}}
	// A documentation page cannot forge Origin or Sec-Fetch-Site, but suppose the
	// request claimed to come from the app: on the documentation host it still
	// must not reach Go.
	forged := map[string]string{"Origin": appOrigin, "Sec-Fetch-Site": "same-origin"}
	if code, front, _ := servedBy(h, http.MethodPost, docsOrigin+"/wails/runtime", forged); code != http.StatusNotFound || front {
		t.Fatalf("the bridge does not exist on the documentation origin: %d, frontend=%v", code, front)
	}
}

func TestReaderTalksToTheRightOrigin(t *testing.T) {
	js, err := readerAssets.ReadFile("reader/reader.js")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(js), `"`+appOrigin+`"`) {
		t.Fatalf("reader.js must use %q as the app origin; if the constant in handler.go changed, change it there too", appOrigin)
	}
	if strings.Contains(string(js), `, "*")`) {
		t.Error("reader.js must never post a message to every origin")
	}
}
