package settings

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestLoadMissingFileGivesDefaults(t *testing.T) {
	got, err := Load(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil || !reflect.DeepEqual(got, Default()) {
		t.Fatalf("Load(missing) = %+v, %v; want defaults and no error", got, err)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "settings.json") // Save creates the folder
	want := Default()
	want.General.RestoreSession = false
	want.General.AlwaysNewTab = true
	if err := Save(path, want); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("round trip = %+v, %v; want %+v", got, err, want)
	}
	if _, err := os.Stat(path + ".tmp"); err == nil {
		t.Fatal("temporary file left behind")
	}
}

func TestLoadKeepsDefaultsForMissingFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"unknownFromAFutureVersion": 1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || !got.General.RestoreSession {
		t.Fatalf("a file without our fields must keep the defaults: %+v, %v", got, err)
	}
}

func TestLoadCorruptFileFallsBackAndKeepsACopy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{not json`), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err == nil {
		t.Fatal("a corrupt file must be reported")
	}
	if !reflect.DeepEqual(got, Default()) {
		t.Fatalf("corrupt file must give the defaults, got %+v", got)
	}
	kept, readErr := os.ReadFile(path + ".bad")
	if readErr != nil || string(kept) != `{not json` {
		t.Fatalf("the corrupt file must be kept aside intact: %q, %v", kept, readErr)
	}
	if _, statErr := os.Stat(path); statErr == nil {
		t.Fatal("the corrupt file should have been moved, not copied")
	}
}

func TestNormalizeAcceptsRealFontNames(t *testing.T) {
	for _, name := range []string{"Consolas", "Segoe UI Variable", "Cascadia Code NF", "JetBrains Mono", "Noto Sans CJK JP", "ＭＳ ゴシック", "Fira_Code-2.0"} {
		s := Default()
		s.Fonts.Default.Code = "  " + name + " "
		if err := s.Normalize(); err != nil || s.Fonts.Default.Code != name {
			t.Errorf("Normalize(%q): got %q, err %v; want it accepted and trimmed", name, s.Fonts.Default.Code, err)
		}
	}
}

func TestNormalizeRejectsCSSInjection(t *testing.T) {
	for _, name := range []string{
		`Arial"; } body { display: none`, `Arial'`, "Arial;", "a{b}", `a\b`, "a<b>", "a/*", "url(x)", "a\nb",
		strings.Repeat("x", 65), // one over the limit
	} {
		s := Default()
		s.Fonts.Default.Body = name
		if err := s.Normalize(); err == nil {
			t.Errorf("Normalize accepted the unsafe font name %q", name)
		}
	}
	// The same check applies to per-docset overrides.
	s := Default()
	s.Fonts.PerDocset["python-3"] = FontChoice{Code: `x"; y`}
	if err := s.Normalize(); err == nil {
		t.Error("a per-docset font name must be validated too")
	}
}

func TestNormalizeDropsEmptyOverrides(t *testing.T) {
	s := Default()
	s.Fonts.PerDocset["a"] = FontChoice{Body: " ", Code: ""}
	s.Fonts.PerDocset["b"] = FontChoice{Code: "Consolas"}
	if err := s.Normalize(); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Fonts.PerDocset["a"]; ok || s.Fonts.PerDocset["b"].Code != "Consolas" || len(s.Fonts.PerDocset) != 1 {
		t.Fatalf("empty overrides must be dropped and real ones kept: %+v", s.Fonts.PerDocset)
	}
}

func TestLoadNullPerDocsetBecomesEmptyMap(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"fonts": {"perDocset": null}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || got.Fonts.PerDocset == nil {
		t.Fatalf("PerDocset must never be nil after Load: %+v, %v", got.Fonts, err)
	}
}

func TestNormalizeShortcutAndTray(t *testing.T) {
	s := Default()
	s.General.GlobalShortcut = "  Ctrl+Alt+D "
	s.General.Tray = false
	s.General.CloseToTray = true
	if err := s.Normalize(); err != nil {
		t.Fatal(err)
	}
	if s.General.GlobalShortcut != "Ctrl+Alt+D" {
		t.Errorf("shortcut not trimmed: %q", s.General.GlobalShortcut)
	}
	if s.General.CloseToTray {
		t.Error("CloseToTray must be off while there is no tray icon")
	}

	s.General.Tray, s.General.CloseToTray = true, true
	if err := s.Normalize(); err != nil || !s.General.CloseToTray {
		t.Errorf("CloseToTray must survive when the tray is on: %v", err)
	}

	for _, bad := range []string{"Ctrl+Alt+D; rm", "Ctrl-Alt-D", "Ctrl+Alt+" + strings.Repeat("x", 40)} {
		s := Default()
		s.General.GlobalShortcut = bad
		if err := s.Normalize(); err == nil {
			t.Errorf("shortcut %q should be rejected", bad)
		}
	}
}

func TestWindowStateRoundTripAndBadFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "window.json")
	if _, ok := LoadWindowState(path); ok {
		t.Fatal("a missing file means no remembered state")
	}
	want := WindowState{X: 120, Y: 80, Width: 1100, Height: 700, Maximised: true}
	if err := SaveWindowState(path, want); err != nil {
		t.Fatal(err)
	}
	if got, ok := LoadWindowState(path); !ok || got != want {
		t.Fatalf("round trip = %+v, %v; want %+v", got, ok, want)
	}
	for name, content := range map[string]string{"junk": "{nope", "zero size": `{"x":1,"y":2,"width":0,"height":0}`} {
		bad := filepath.Join(dir, name+".json")
		if err := os.WriteFile(bad, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, ok := LoadWindowState(bad); ok {
			t.Errorf("%s must not count as a remembered state", name)
		}
	}
}

func TestNormalizeDocsetsDir(t *testing.T) {
	s := Default()
	if err := s.Normalize(); err != nil || s.General.DocsetsDir != "" {
		t.Fatalf("empty means the default: %q, %v", s.General.DocsetsDir, err)
	}
	abs := filepath.Join(t.TempDir(), "docsets")
	s.General.DocsetsDir = "  " + abs + string(filepath.Separator) + "." + string(filepath.Separator) + " "
	if err := s.Normalize(); err != nil || s.General.DocsetsDir != abs {
		t.Fatalf("an absolute path is trimmed and cleaned: %q, %v", s.General.DocsetsDir, err)
	}
	for _, bad := range []string{"docsets", `..\docsets`, "./x"} {
		s.General.DocsetsDir = bad
		if err := s.Normalize(); err == nil {
			t.Errorf("relative path %q must be rejected", bad)
		}
	}
}

func TestNormalizeLinkMode(t *testing.T) {
	if got := Default().Links.Mode; got != LinkBrowser {
		t.Fatalf("the default must keep the old behavior (browser), got %q", got)
	}
	for _, mode := range []string{LinkAsk, LinkBrowser, LinkDocview} {
		s := Default()
		s.Links.Mode = mode
		if err := s.Normalize(); err != nil || s.Links.Mode != mode {
			t.Errorf("mode %q must be accepted: %q, %v", mode, s.Links.Mode, err)
		}
	}
	s := Default()
	s.Links.Mode = ""
	if err := s.Normalize(); err != nil || s.Links.Mode != LinkBrowser {
		t.Errorf("an empty mode (older file) becomes browser: %q, %v", s.Links.Mode, err)
	}
	s.Links.Mode = "javascript:alert(1)"
	if err := s.Normalize(); err == nil {
		t.Error("an unknown mode must be rejected")
	}
}

func TestNormalizeProxy(t *testing.T) {
	if got := Default().Network.Proxy.Mode; got != ProxySystem {
		t.Fatalf("the default proxy mode is the system one, got %q", got)
	}
	s := Default()
	s.Network.Proxy.Mode = ""
	if err := s.Normalize(); err != nil || s.Network.Proxy.Mode != ProxySystem {
		t.Errorf("an unset mode (older file) becomes system: %q, %v", s.Network.Proxy.Mode, err)
	}
	s.Network.Proxy.Mode = "socks"
	if err := s.Normalize(); err == nil {
		t.Error("an unknown mode must be rejected")
	}

	good := func(host string, port int) Settings {
		s := Default()
		s.Network.Proxy = Proxy{Mode: ProxyManual, Host: " " + host + " ", Port: port, User: " alice "}
		return s
	}
	for _, host := range []string{"proxy.corp.example", "10.0.0.7", "localhost", "[::1]", "proxy-1"} {
		s := good(host, 8080)
		if err := s.Normalize(); err != nil || s.Network.Proxy.Host != host || s.Network.Proxy.User != "alice" {
			t.Errorf("manual proxy %q must be accepted and trimmed: %+v, %v", host, s.Network.Proxy, err)
		}
	}
	for _, host := range []string{"", "http://proxy", "proxy/path", "user@proxy", "pro xy", "proxy:8080", "-proxy", "proxy.", "a;b"} {
		s := good(host, 8080)
		if err := s.Normalize(); err == nil {
			t.Errorf("manual proxy host %q must be rejected", host)
		}
	}
	for _, port := range []int{0, -1, 65536} {
		s := good("proxy", port)
		if err := s.Normalize(); err == nil {
			t.Errorf("port %d must be rejected", port)
		}
	}
	s = good("proxy", 3128)
	s.Network.Proxy.User = "al:ice"
	if err := s.Normalize(); err == nil {
		t.Error("a colon in the user name would break Basic authentication and must be rejected")
	}

	// Outside manual mode the manual fields are not validated: they are only remembered.
	s = Default()
	s.Network.Proxy = Proxy{Mode: ProxyNone, Host: "not a host", Port: 0}
	if err := s.Normalize(); err != nil {
		t.Errorf("the manual fields of an inactive proxy are not checked: %v", err)
	}
}

func TestLanguageDefaultsToEnglishAndIsValidated(t *testing.T) {
	if Default().General.Language != "en" {
		t.Fatalf("a fresh install must start in English, got %q", Default().General.Language)
	}
	for in, want := range map[string]string{"": "en", " ES ": "es", "pt-br": "pt-br", "en": "en"} {
		s := Default()
		s.General.Language = in
		if err := s.Normalize(); err != nil || s.General.Language != want {
			t.Errorf("Normalize(%q) = %q, %v; want %q", in, s.General.Language, err, want)
		}
	}
	for _, bad := range []string{"../es", "e", "english!", "es/../x", "en_US"} {
		s := Default()
		s.General.Language = bad
		if err := s.Normalize(); err == nil {
			t.Errorf("Normalize(%q) accepted a malformed language code", bad)
		}
	}
}

func TestLoadKeepsEnglishForOldSettingsFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"general":{"restoreSession":false}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || got.General.Language != "en" {
		t.Fatalf("Load = %q, %v; an old file without a language must give English", got.General.Language, err)
	}
}
