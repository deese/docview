package main

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"docview/internal/catalog"
	"docview/internal/core"
	"docview/internal/netproxy"
	"docview/internal/settings"
)

// recordingProxy is a proxy that remembers what it was asked.
type recordingProxy struct {
	mu       sync.Mutex
	url      string
	auth     string
	requests int
}

func (p *recordingProxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	p.url, p.auth = r.URL.String(), r.Header.Get("Proxy-Authorization")
	p.requests++
	p.mu.Unlock()
	_, _ = w.Write([]byte("[]"))
}

func (p *recordingProxy) seen() (url, auth string, requests int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.url, p.auth, p.requests
}

func proxyHostPort(t *testing.T, srv *httptest.Server) (string, int) {
	t.Helper()
	host, port, _ := strings.Cut(strings.TrimPrefix(srv.URL, "http://"), ":")
	n, err := strconv.Atoi(port)
	if err != nil {
		t.Fatal(err)
	}
	return host, n
}

func TestProxySettingsReachTheCatalog(t *testing.T) {
	if _, err := netproxy.Protect("x"); err != nil {
		t.Skip("the proxy password needs Windows DPAPI:", err)
	}
	proxy := &recordingProxy{}
	srv := httptest.NewServer(proxy)
	defer srv.Close()
	host, port := proxyHostPort(t, srv)

	tmp := t.TempDir()
	cl := catalog.New(filepath.Join(tmp, "catalog.json"))
	cl.IndexURL = "http://docs.example.invalid/index" // only reachable through the proxy
	app := &App{lib: core.New(core.Config{Catalog: cl}), settings: settings.Default(), settingsPath: filepath.Join(tmp, "settings.json")}

	save := func(mutate func(*settings.Proxy)) {
		t.Helper()
		next := app.Settings()
		mutate(&next.Network.Proxy)
		if err := app.SaveSettings(next); err != nil {
			t.Fatal(err)
		}
	}

	save(func(p *settings.Proxy) { p.Mode = settings.ProxyNone })
	if _, err := app.TestConnection(); err == nil {
		t.Fatal("without a proxy the made-up host cannot be reached")
	}

	save(func(p *settings.Proxy) {
		*p = settings.Proxy{Mode: settings.ProxyManual, Host: host, Port: port, User: "alice"}
	})
	if err := app.SetProxyPassword("hunter2-secret"); err != nil {
		t.Fatal(err)
	}
	result, err := app.TestConnection()
	if err != nil || result.Host != "docs.example.invalid" {
		t.Fatalf("through the manual proxy the test must succeed: %+v, %v", result, err)
	}
	gotURL, gotAuth, _ := proxy.seen()
	if gotURL != cl.IndexURL {
		t.Errorf("the proxy saw %q", gotURL)
	}
	if want := "Basic " + base64.StdEncoding.EncodeToString([]byte("alice:hunter2-secret")); gotAuth != want {
		t.Errorf("Proxy-Authorization = %q, want %q", gotAuth, want)
	}

	onDisk, err := os.ReadFile(app.settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(onDisk), "hunter2-secret") {
		t.Fatal("the proxy password must never be written in clear text")
	}
	if saved, _ := settings.Load(app.settingsPath); saved.Network.Proxy.PasswordEnc == "" {
		t.Fatal("the encrypted password must be stored")
	}

	if err := app.ClearProxyPassword(); err != nil {
		t.Fatal(err)
	}
	if _, err := app.TestConnection(); err != nil {
		t.Fatal(err)
	}
	if app.Settings().Network.Proxy.PasswordEnc != "" {
		t.Error("ClearProxyPassword must forget the password")
	}
}

func TestUnreadableProxyPasswordIsRefused(t *testing.T) {
	if _, err := netproxy.Protect("x"); err != nil {
		t.Skip("the proxy password needs Windows DPAPI:", err)
	}
	tmp := t.TempDir()
	app := &App{
		lib:          core.New(core.Config{Catalog: catalog.New(filepath.Join(tmp, "catalog.json"))}),
		settings:     settings.Default(),
		settingsPath: filepath.Join(tmp, "settings.json"),
	}
	bad := settings.Default()
	bad.Network.Proxy = settings.Proxy{
		Mode: settings.ProxyManual, Host: "proxy", Port: 3128, User: "alice",
		PasswordEnc: base64.StdEncoding.EncodeToString([]byte("valid base64 but not a DPAPI blob")),
	}
	if err := app.SaveSettings(bad); err == nil || !strings.Contains(err.Error(), "proxy password") {
		t.Fatalf("an undecryptable password must be refused with an explanation, got %v", err)
	}
	if app.Settings().Network.Proxy.Mode != settings.ProxySystem {
		t.Error("a refused save must leave the previous settings in place")
	}
	if _, err := os.Stat(app.settingsPath); err == nil {
		t.Error("nothing may be written for a refused save")
	}
}
