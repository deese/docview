package main

import (
	"bytes"
	"embed"
	"errors"
	"mime"
	"net"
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
	// appHost is where the app's own pages are served from. Wails hands us every
	// request whose host merely starts with "wails.localhost", which is how the
	// documentation can live on a second origin.
	appHost   = "wails.localhost"
	appOrigin = "http://" + appHost
	// docsHost is where documentation pages are served from. It is a different
	// origin from the app, so a page cannot reach the app's DOM or storage or
	// call into Go, whatever JavaScript the docset ships.
	//
	// The name is chosen for two reasons. It starts with "wails.localhost" so
	// Wails intercepts it. And it ends with ".wails.localhost" so that it is the
	// same *site* as the app: a frame from another site runs in another process,
	// and WebView2 does not intercept that process's requests, so the page would
	// load without its stylesheets and scripts. Same site, different origin keeps
	// it in the app's process while the same-origin policy still separates them.
	// The ".localhost" ending also keeps it off the real DNS.
	docsHost   = "wails.localhost-docs.wails.localhost"
	docsOrigin = "http://" + docsHost
	// docCSP keeps documentation pages offline: they may run their own scripts
	// and styles but cannot contact other hosts, load remote scripts, or submit
	// forms elsewhere, and only the app (or the page itself) may frame them.
	// This blocks tracking and exfiltration.
	docCSP = "default-src 'self' data: blob:; script-src 'self' 'unsafe-inline' 'unsafe-eval'; " +
		"style-src 'self' 'unsafe-inline'; connect-src 'self'; object-src 'none'; " +
		"base-uri 'self'; form-action 'self'; frame-ancestors 'self' " + appOrigin
	readerPrefix = "/_dv/"
	injectedTags = `<link rel="stylesheet" href="/_dv/reader.css"><script src="/_dv/reader.js"></script>`
)

// docHandler serves documentation pages from the loaded docsets and the
// reader assets injected into them.
type docHandler struct {
	app  *App
	next http.Handler // the embedded frontend; nil in tests
}

// ServeHTTP sends each request to the origin it belongs to. Documentation and
// the app never answer on each other's host.
func (h docHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch requestHost(r) {
	case docsHost:
		h.serveDocsOrigin(w, r)
	case appHost:
		h.serveAppOrigin(w, r)
	default:
		// Wails passes on any host that starts with "wails.localhost", including
		// names like wails.localhost.example.com. Only our two are ours.
		http.Error(w, "unknown host", http.StatusMisdirectedRequest)
	}
}

// serveDocsOrigin serves what documentation pages need: the pages themselves
// and the reader assets injected into them. Nothing else, so a docset cannot
// load the app's scripts or reach the bridge to Go.
func (h docHandler) serveDocsOrigin(w http.ResponseWriter, r *http.Request) {
	switch {
	case strings.HasPrefix(r.URL.Path, readerPrefix):
		h.serveReaderAsset(w, r)
	case strings.HasPrefix(r.URL.Path, docPrefix):
		h.serveDoc(w, r)
	default:
		http.NotFound(w, r)
	}
}

// serveAppOrigin serves the app's own pages, its icons and the bridge to Go.
func (h docHandler) serveAppOrigin(w http.ResponseWriter, r *http.Request) {
	// Calls from the page into Go arrive as requests under /wails/. The webview
	// can also show other sites (a link opened in a docview window), and a page
	// from another origin could otherwise run bound methods with a "simple"
	// cross-origin POST, which needs no CORS preflight.
	if strings.HasPrefix(r.URL.Path, wailsPrefix) && !fromOwnOrigin(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	switch {
	case strings.HasPrefix(r.URL.Path, iconPrefix):
		h.serveIcon(w, r)
	case strings.HasPrefix(r.URL.Path, docPrefix), strings.HasPrefix(r.URL.Path, readerPrefix):
		http.NotFound(w, r) // documentation lives on its own origin
	case h.next != nil:
		h.next.ServeHTTP(w, r)
	default:
		http.NotFound(w, r)
	}
}

// requestHost is the host a request was made to, lower-cased and without a port.
func requestHost(r *http.Request) string {
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return strings.ToLower(strings.TrimSuffix(host, "."))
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
	u := docsOrigin + docPrefix + id + "/" + strings.Join(segments, "/")
	if hasAnchor {
		u += "#" + anchor
	}
	return u
}
