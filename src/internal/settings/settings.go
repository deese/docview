// Package settings keeps the user's preferences in a JSON file that Go reads
// at startup, before the interface exists. Preferences that only the interface
// needs (bookmarks, open tabs, zoom) stay in the webview's localStorage.
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
)

const (
	// maxFontNameLen bounds a font family name. Real names are far shorter.
	maxFontNameLen = 64
	// maxShortcutLen bounds an accelerator like "Ctrl+Alt+Shift+F12".
	maxShortcutLen = 40
	// DefaultLanguage is what a fresh install shows, and what stands in for any
	// language that has no translation.
	DefaultLanguage = "en"
)

// languageCode matches the codes locale files are named by: en, es, pt-br.
var languageCode = regexp.MustCompile(`^[a-z]{2,3}(-[a-z0-9]{2,8})*$`)

// General holds the behavior preferences.
type General struct {
	// Language is the interface language: the code of a locale file (en, es...).
	// Normalize guarantees a well-formed code; one without a locale file shows English.
	Language string `json:"language"`
	// RestoreSession reopens the tabs of the previous run at startup.
	RestoreSession bool `json:"restoreSession"`
	// AlwaysNewTab opens every symbol clicked in the navigator in a new tab
	// instead of replacing the page of the current one.
	AlwaysNewTab bool `json:"alwaysNewTab"`
	// StartMinimized starts without showing the window: minimized to the
	// taskbar, or hidden in the tray when the tray icon is on.
	StartMinimized bool `json:"startMinimized"`
	// Tray shows an icon in the notification area.
	Tray bool `json:"tray"`
	// CloseToTray makes the close button hide the window instead of quitting.
	// It only means something while Tray is on.
	CloseToTray bool `json:"closeToTray"`
	// GlobalShortcut is an accelerator such as "Ctrl+Alt+D" that shows or
	// hides the window from anywhere. Empty means none.
	GlobalShortcut string `json:"globalShortcut"`
	// DocsetsDir is the folder docview installs docsets into and reads them
	// from. Empty means the default (%APPDATA%\docview\docsets).
	DocsetsDir string `json:"docsetsDir"`
}

// FontChoice overrides the fonts of documentation pages. An empty name means
// "leave the font the docset asks for".
type FontChoice struct {
	Body string `json:"body"` // running text: paragraphs, lists, tables, headings
	Code string `json:"code"` // code: <pre>, <code> and friends
}

// Fonts holds the font overrides. A docset's own choice wins over the default,
// and the default wins over what the docset's CSS says.
type Fonts struct {
	Default   FontChoice            `json:"default"`
	PerDocset map[string]FontChoice `json:"perDocset"` // keyed by docset ID
}

// What to do with a link to another site, clicked in a documentation page.
const (
	LinkAsk     = "ask"     // ask every time
	LinkBrowser = "browser" // open it in the desktop browser
	LinkDocview = "docview" // open it in a docview window
)

// Links holds how links to other sites are opened.
type Links struct {
	Mode string `json:"mode"` // LinkAsk, LinkBrowser or LinkDocview
}

// How docview reaches the network for the catalog and docset downloads.
const (
	ProxyNone   = "none"   // connect directly
	ProxySystem = "system" // what Windows (and the environment) say
	ProxyManual = "manual" // the host and port set here
)

// Proxy holds the proxy used for the catalog and docset downloads.
type Proxy struct {
	Mode string `json:"mode"` // ProxyNone, ProxySystem or ProxyManual
	Host string `json:"host"`
	Port int    `json:"port"`
	User string `json:"user"`
	// PasswordEnc is the proxy password encrypted with Windows DPAPI (base64).
	// It is only ever written through SetProxyPassword, never in clear text.
	PasswordEnc string `json:"passwordEnc"`
}

// Network holds the network preferences.
type Network struct {
	Proxy Proxy `json:"proxy"`
}

// Settings is everything the Settings dialog edits.
type Settings struct {
	General General `json:"general"`
	Fonts   Fonts   `json:"fonts"`
	Links   Links   `json:"links"`
	Network Network `json:"network"`
}

// Default returns the settings of a fresh install.
func Default() Settings {
	return Settings{
		General: General{RestoreSession: true, Language: DefaultLanguage},
		Fonts:   Fonts{PerDocset: map[string]FontChoice{}},
		Links:   Links{Mode: LinkBrowser}, // what docview always did
		Network: Network{Proxy: Proxy{Mode: ProxySystem}},
	}
}

// Normalize cleans the settings in place and rejects values that must not be
// stored. Font names end up inside CSS, so they may only contain letters,
// digits, spaces, dots, underscores and hyphens: nothing that could close a
// string or a rule.
func (s *Settings) Normalize() error {
	clean := func(name string) (string, error) {
		name = strings.TrimSpace(name)
		if len(name) > maxFontNameLen {
			return "", fmt.Errorf("font name is longer than %d characters", maxFontNameLen)
		}
		for _, r := range name {
			if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune(" ._-", r) {
				return "", fmt.Errorf("font name %q contains the character %q, which is not allowed", name, r)
			}
		}
		return name, nil
	}
	choice := func(c FontChoice) (FontChoice, error) {
		var err error
		if c.Body, err = clean(c.Body); err != nil {
			return c, err
		}
		c.Code, err = clean(c.Code)
		return c, err
	}

	s.General.Language = strings.ToLower(strings.TrimSpace(s.General.Language))
	switch {
	case s.General.Language == "":
		s.General.Language = DefaultLanguage
	case !languageCode.MatchString(s.General.Language):
		return fmt.Errorf("language %q is not a valid language code", s.General.Language)
	}

	s.General.GlobalShortcut = strings.TrimSpace(s.General.GlobalShortcut)
	if len(s.General.GlobalShortcut) > maxShortcutLen {
		return fmt.Errorf("shortcut is longer than %d characters", maxShortcutLen)
	}
	for _, r := range s.General.GlobalShortcut {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '+' {
			return fmt.Errorf("shortcut %q contains the character %q, which is not allowed", s.General.GlobalShortcut, r)
		}
	}
	switch s.Links.Mode {
	case "":
		s.Links.Mode = LinkBrowser
	case LinkAsk, LinkBrowser, LinkDocview:
	default:
		return fmt.Errorf("unknown link behavior %q", s.Links.Mode)
	}

	if err := s.Network.Proxy.normalize(); err != nil {
		return err
	}

	s.General.DocsetsDir = strings.TrimSpace(s.General.DocsetsDir)
	if dir := s.General.DocsetsDir; dir != "" {
		if !filepath.IsAbs(dir) || strings.ContainsRune(dir, 0) {
			return fmt.Errorf("the docsets folder %q must be an absolute path", dir)
		}
		s.General.DocsetsDir = filepath.Clean(dir)
	}
	if !s.General.Tray {
		s.General.CloseToTray = false // closing to a tray that is not there would leave no way back
	}

	var err error
	if s.Fonts.Default, err = choice(s.Fonts.Default); err != nil {
		return err
	}
	perDocset := make(map[string]FontChoice, len(s.Fonts.PerDocset))
	for id, c := range s.Fonts.PerDocset {
		if c, err = choice(c); err != nil {
			return fmt.Errorf("docset %q: %w", id, err)
		}
		if c != (FontChoice{}) { // an entry with nothing set means "no override"
			perDocset[id] = c
		}
	}
	s.Fonts.PerDocset = perDocset
	return nil
}

// Load reads the settings file. Fields missing from the file keep their
// default, so a file written by an older version is still valid. A missing
// file yields the defaults and no error. An unreadable or invalid file also
// yields the defaults, but is moved to path+".bad" first so the next save does
// not silently destroy what the user had; the returned error says what happened.
func Load(path string) (Settings, error) {
	s := Default()
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return Default(), fmt.Errorf("read settings: %w", err)
	}
	if err := json.Unmarshal(data, &s); err != nil {
		bad := path + ".bad"
		moveErr := os.Rename(path, bad)
		if moveErr != nil {
			return Default(), fmt.Errorf("settings file is invalid (%v) and could not be set aside: %w", err, moveErr)
		}
		return Default(), fmt.Errorf("settings file is invalid (%v); kept as %s and using defaults", err, bad)
	}
	if s.Fonts.PerDocset == nil { // a file with "perDocset": null
		s.Fonts.PerDocset = map[string]FontChoice{}
	}
	return s, nil
}

// Save writes the settings atomically: a crash mid-write leaves the previous
// file intact.
func Save(path string, s Settings) error { return writeJSON(path, s) }

func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// WindowState is where the window was last seen. It lives in its own file, not
// in the settings, so saving preferences from the dialog can never overwrite a
// position the shell recorded a moment earlier.
type WindowState struct {
	X         int  `json:"x"`
	Y         int  `json:"y"`
	Width     int  `json:"width"`
	Height    int  `json:"height"`
	Maximised bool `json:"maximised"`
}

// LoadWindowState reads the remembered window state. ok is false when there is
// none yet or the file is unusable; the window then opens with its defaults.
func LoadWindowState(path string) (w WindowState, ok bool) {
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &w) != nil {
		return WindowState{}, false
	}
	return w, w.Width > 0 && w.Height > 0
}

// SaveWindowState writes the window state atomically.
func SaveWindowState(path string, w WindowState) error { return writeJSON(path, w) }

// hostPattern accepts a host name, an IPv4 address or a bracketed IPv6 address.
// It deliberately rejects anything that could change the meaning of a URL
// (schemes, slashes, credentials, spaces).
var hostPattern = regexp.MustCompile(`^([A-Za-z0-9]([A-Za-z0-9._-]*[A-Za-z0-9])?|\[[0-9A-Fa-f:.]+\])$`)

func (p *Proxy) normalize() error {
	switch p.Mode {
	case "":
		p.Mode = ProxySystem
	case ProxyNone, ProxySystem, ProxyManual:
	default:
		return fmt.Errorf("unknown proxy mode %q", p.Mode)
	}
	p.Host = strings.TrimSpace(p.Host)
	p.User = strings.TrimSpace(p.User)
	if p.Mode != ProxyManual {
		return nil // the manual fields are kept as they are so switching back is painless
	}
	if !hostPattern.MatchString(p.Host) {
		return fmt.Errorf("the proxy host %q is not a valid host name or address", p.Host)
	}
	if p.Port < 1 || p.Port > 65535 {
		return fmt.Errorf("the proxy port %d must be between 1 and 65535", p.Port)
	}
	if len(p.User) > 128 || strings.ContainsAny(p.User, ":\x00\r\n") {
		return errors.New("the proxy user name is too long or contains a colon or a control character")
	}
	return nil
}
