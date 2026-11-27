package main

import (
	"bytes"
	"embed"
	"errors"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strings"

	"docview/internal/docset"
)

//go:embed reader/reader.css reader/reader.js
var readerAssets embed.FS

const (
	docPrefix  = "/d/"
	iconPrefix = "/_icon/"
	// wailsPrefix is where Wails serves its runtime and receives calls to Go.
	wailsPrefix = "/wails/"
	// appOrigin is the origin the app's own pages are served from.
	appOrigin = "http://wails.localhost"
	// docCSP keeps documentation pages offline: they may run their own scripts
	// and styles but cannot contact other hosts, load remote scripts, or submit
	// forms elsewhere. This blocks tracking and exfiltration; it does not stop
	// a page from reaching the app shell, which shares its origin.
	docCSP = "default-src 'self' data: blob:; script-src 'self' 'unsafe-inline' 'unsafe-eval'; " +
		"style-src 'self' 'unsafe-inline'; connect-src 'self'; object-src 'none'; " +
		"base-uri 'self'; form-action 'self'"
	readerPrefix = "/_dv/"
	injectedTags = `<link rel="stylesheet" href="/_dv/reader.css"><script src="/_dv/reader.js"></script>`
)

// docHandler serves documentation pages from the loaded docsets and the
// reader assets injected into them.
type docHandler struct {
	app  *App
	next http.Handler // the embedded frontend; nil in tests
}

func (h docHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Calls from the page into Go arrive as requests under /wails/. The webview
	// can also show other sites (a link opened in a docview window), and a page
	// from another origin could otherwise run bound methods with a "simple"
	// cross-origin POST, which needs no CORS preflight.
	if strings.HasPrefix(r.URL.Path, wailsPrefix) && !fromOwnOrigin(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	switch {
	case strings.HasPrefix(r.URL.Path, readerPrefix):
		h.serveReaderAsset(w, r)
	case strings.HasPrefix(r.URL.Path, docPrefix):
		h.serveDoc(w, r)
	case strings.HasPrefix(r.URL.Path, iconPrefix):
		h.serveIcon(w, r)
	case h.next != nil:
		h.next.ServeHTTP(w, r)
	default:
		http.NotFound(w, r)
	}
}

// fromOwnOrigin reports whether a request came from this app's own pages. The
// browser sets Sec-Fetch-Site and Origin and a page cannot forge them, so a
// request from another site is recognized whatever its content. Requests that
// carry neither (not made by a page) are let through.
func fromOwnOrigin(r *http.Request) bool {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" && origin != appOrigin {
		return false
	}
	return true
}

// serveIcon serves the icon bundled with a docset, addressed by docset ID.
func (h docHandler) serveIcon(w http.ResponseWriter, r *http.Request) {
	ds := h.app.docset(strings.TrimPrefix(r.URL.Path, iconPrefix))
	if ds == nil || ds.Icon == "" {
		http.NotFound(w, r)
		return
	}
	data, err := ds.IconPNG()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "max-age=3600")
	_, _ = w.Write(data)
}

func (h docHandler) serveReaderAsset(w http.ResponseWriter, r *http.Request) {
	name := path.Base(r.URL.Path)
	if name != "reader.css" && name != "reader.js" {
		http.NotFound(w, r)
		return
	}
	data, err := readerAssets.ReadFile("reader/" + name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", mime.TypeByExtension(path.Ext(name)))
	_, _ = w.Write(data)
}

func (h docHandler) serveDoc(w http.ResponseWriter, r *http.Request) {
	id, rel, ok := strings.Cut(strings.TrimPrefix(r.URL.Path, docPrefix), "/")
	if !ok || rel == "" {
		http.NotFound(w, r)
		return
	}
	ds := h.app.docset(id)
	if ds == nil {
		http.NotFound(w, r)
		return
	}
	data, err := ds.Read(rel)
	if err != nil {
		status := http.StatusInternalServerError
		switch {
		case errors.Is(err, docset.ErrNotReady):
			status = http.StatusServiceUnavailable
		case errors.Is(err, docset.ErrNotFound):
			status = http.StatusNotFound
		}
		http.Error(w, err.Error(), status)
		return
	}

	ctype := mime.TypeByExtension(strings.ToLower(path.Ext(rel)))
	if ctype == "" {
		ctype = http.DetectContentType(data)
	}
	if strings.HasPrefix(ctype, "text/html") {
		data = injectReader(data)
		ctype = "text/html; charset=utf-8"
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Content-Security-Policy", docCSP)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data)
}

// injectReader adds the reader stylesheet and script to an HTML page.
func injectReader(page []byte) []byte {
	lower := bytes.ToLower(page)
	if i := bytes.Index(lower, []byte("</head>")); i >= 0 {
		return append(page[:i:i], append([]byte(injectedTags), page[i:]...)...)
	}
	return append([]byte(injectedTags), page...)
}

// docURL builds the reader URL for a docset-relative path, keeping the anchor.
func docURL(id, p string) string {
	page, anchor, hasAnchor := strings.Cut(p, "#")
	segments := strings.Split(page, "/")
	for i, s := range segments {
		segments[i] = url.PathEscape(s)
	}
	u := docPrefix + id + "/" + strings.Join(segments, "/")
	if hasAnchor {
		u += "#" + anchor
	}
	return u
}
