package catalog

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// customServer serves a docset archive, a feed that points at it (with a dead
// mirror first), and a few things that are neither.
func customServer(t *testing.T, archive []byte) (*httptest.Server, *Client) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/Fake.tgz", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(archive) })
	mux.HandleFunc("/feed.xml", func(w http.ResponseWriter, r *http.Request) {
		base := "https://" + r.Host
		_, _ = w.Write([]byte(`<entry><version>3.1</version><url>` + base + `/gone.tgz</url><url>` + base + `/Fake.tgz</url></entry>`))
	})
	mux.HandleFunc("/page.html", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("<html>hello</html>")) })
	mux.HandleFunc("/nourl.xml", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<entry><version>1</version></entry>`))
	})
	mux.HandleFunc("/insecure.xml", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<entry><version>1</version><url>http://example.com/x.tgz</url></entry>`))
	})
	mux.HandleFunc("/downgrade", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://example.com/Fake.tgz", http.StatusFound)
	})
	srv := httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	c := New(filepath.Join(t.TempDir(), "catalog.json"))
	c.HTTP = srv.Client() // trusts the test certificate
	return srv, c
}

func TestFetchArchiveDirectly(t *testing.T) {
	srv, c := customServer(t, goodArchive(t))
	lib := filepath.Join(t.TempDir(), "lib") // does not exist yet: Fetch creates it
	var last int64
	st, err := c.Fetch(context.Background(), srv.URL+"/Fake.tgz", lib, func(done, _ int64) { last = done })
	if err != nil {
		t.Fatal(err)
	}
	if st.Name != "Fake" || st.Source.Feed || st.Source.URL != srv.URL+"/Fake.tgz" {
		t.Errorf("staged = %+v", st)
	}
	if last == 0 {
		t.Error("progress never fired")
	}
	final, err := Commit(lib, st)
	if err != nil || filepath.Base(final) != "Fake.docset" {
		t.Fatalf("Commit = %q, %v", final, err)
	}
	src, ok := ReadSource(final)
	if !ok || src.URL != srv.URL+"/Fake.tgz" {
		t.Errorf("ReadSource = %+v, %v", src, ok)
	}
	if _, err := os.Stat(filepath.Join(final, "meta.json")); err != nil {
		t.Errorf("meta.json missing: %v", err)
	}
	leftovers, _ := filepath.Glob(filepath.Join(lib, "*.partial"))
	if len(leftovers) != 0 {
		t.Errorf("staging folders left behind: %v", leftovers)
	}
}

func TestFetchFeedFallsBackToTheNextMirror(t *testing.T) {
	srv, c := customServer(t, goodArchive(t))
	lib := t.TempDir()
	st, err := c.Fetch(context.Background(), srv.URL+"/feed.xml", lib, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Source.Feed || st.Source.Version != "3.1" || st.Source.URL != srv.URL+"/feed.xml" {
		t.Errorf("source = %+v", st.Source)
	}
	final, err := Commit(lib, st)
	if err != nil {
		t.Fatal(err)
	}
	meta, _ := os.ReadFile(filepath.Join(final, "meta.json"))
	if !strings.Contains(string(meta), `"version": "3.1"`) {
		t.Errorf("meta.json lacks the feed version: %s", meta)
	}
	if v, err := c.FeedVersion(context.Background(), srv.URL+"/feed.xml"); err != nil || v != "3.1" {
		t.Errorf("FeedVersion = %q, %v", v, err)
	}
	if _, err := Commit(lib, mustFetch(t, c, srv.URL+"/Fake.tgz", lib)); err == nil {
		t.Error("committing over an installed docset must fail")
	}
}

func mustFetch(t *testing.T, c *Client, raw, lib string) *Staged {
	t.Helper()
	st, err := c.Fetch(context.Background(), raw, lib, nil)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func TestFetchRefusesWhatItShould(t *testing.T) {
	srv, c := customServer(t, goodArchive(t))
	noPlist := buildArchive(t, file{"Odd.docset/Contents/Resources/Documents/index.html", "x"})
	srvNoPlist, cNoPlist := customServer(t, noPlist)
	twoTops := buildArchive(t, file{"A.docset/Contents/Info.plist", "<plist/>"}, file{"B.docset/Contents/Info.plist", "<plist/>"})
	srvTwo, cTwo := customServer(t, twoTops)

	cases := []struct {
		name   string
		client *Client
		url    string
		want   string
	}{
		{"plain http", c, "http://example.com/Fake.tgz", "https"},
		{"credentials in the URL", c, "https://user:pw@example.com/Fake.tgz", "user name"},
		{"not a URL", c, "not a url", "valid URL"},
		{"an ordinary web page", c, srv.URL + "/page.html", "neither a docset archive"},
		{"a feed without addresses", c, srv.URL + "/nourl.xml", "no https download address"},
		{"a feed with only http addresses", c, srv.URL + "/insecure.xml", "no https download address"},
		{"a redirect down to http", c, srv.URL + "/downgrade", "refusing a redirect"},
		{"a missing file", c, srv.URL + "/missing.tgz", "404"},
		{"an archive that is not a docset", cNoPlist, srvNoPlist.URL + "/Fake.tgz", "not a docset"},
		{"an archive with two top-level folders", cTwo, srvTwo.URL + "/Fake.tgz", "more than one top-level"},
	}
	for _, tc := range cases {
		lib := t.TempDir()
		st, err := tc.client.Fetch(context.Background(), tc.url, lib, nil)
		if err == nil {
			st.Discard()
			t.Errorf("%s: accepted", tc.name)
			continue
		}
		if !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error %q does not mention %q", tc.name, err, tc.want)
		}
		if left, _ := filepath.Glob(filepath.Join(lib, "*")); len(left) != 0 {
			t.Errorf("%s: left %v in the library", tc.name, left)
		}
	}
}

func TestDocsetName(t *testing.T) {
	cases := []struct{ top, url, want string }{
		{"Fake.docset", "https://x.test/a.tgz", "Fake"},
		{"My Docs (v2).docset", "https://x.test/a.tgz", "My_Docs_v2_"},
		{"..docset", "https://x.test/Real_Name.tgz", "Real_Name"},
		{"../../evil.docset", "https://x.test/a.tgz", "evil"},
		{"", "https://x.test/path/Cool.docset.tgz", "Cool"},
	}
	for _, c := range cases {
		got, err := docsetName(c.top, c.url)
		if err != nil || got != c.want {
			t.Errorf("docsetName(%q, %q) = %q, %v; want %q", c.top, c.url, got, err, c.want)
		}
	}
	if _, err := docsetName("", "https://x.test/"); err == nil {
		t.Error("a name could not be worked out, but no error was returned")
	}
}

func TestReplaceSwapsInTheNewVersion(t *testing.T) {
	srv, c := customServer(t, goodArchive(t))
	lib := t.TempDir()
	final, err := Commit(lib, mustFetch(t, c, srv.URL+"/feed.xml", lib))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(final, "old-marker"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	released := false
	if err := Replace(final, mustFetch(t, c, srv.URL+"/feed.xml", lib), func() error { released = true; return nil }); err != nil {
		t.Fatal(err)
	}
	if !released {
		t.Error("beforeSwap did not run")
	}
	if _, err := os.Stat(filepath.Join(final, "old-marker")); err == nil {
		t.Error("the old copy is still there")
	}
	if _, ok := ReadSource(final); !ok {
		t.Error("the new copy lost its source")
	}
}
