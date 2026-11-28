package main

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"docview/internal/core"
	"docview/internal/termdoc"

	_ "modernc.org/sqlite"
)

// makeDocset writes a small plain docset with two pages into dir.
func makeDocset(t *testing.T, dir string) {
	t.Helper()
	res := filepath.Join(dir, "Fake.docset", "Contents", "Resources")
	docs := filepath.Join(res, "Documents")
	if err := os.MkdirAll(docs, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		filepath.Join(dir, "Fake.docset", "Contents", "Info.plist"): `<?xml version="1.0"?><plist version="1.0"><dict>
<key>CFBundleName</key><string>Fake</string>
<key>dashIndexFilePath</key><string>index.html</string></dict></plist>`,
		filepath.Join(docs, "index.html"): `<html><head><title>Index</title></head><body>
<h1>Fake docs</h1><p>See <a href="other.html#target">the other page</a>.</p></body></html>`,
		filepath.Join(docs, "other.html"): `<html><head><title>Other</title></head><body>
<h1>Other page</h1>` + strings.Repeat("<p>filler paragraph</p>", 60) +
			`<h2 id="target">Target section</h2><p>needle in the haystack</p></body></html>`,
	}
	for path, body := range files {
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	db, err := sql.Open("sqlite", filepath.Join(res, "docSet.dsidx"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range []string{
		`CREATE TABLE searchIndex(id INTEGER PRIMARY KEY, name TEXT, type TEXT, path TEXT)`,
		`INSERT INTO searchIndex(name, type, path) VALUES ('hello_world', 'Function', 'index.html')`,
		`INSERT INTO searchIndex(name, type, path) VALUES ('target_thing', 'Function', 'other.html#target')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
}

// harness drives the model like the Bubble Tea runtime does, running the
// commands it returns. Timers (spinner, status, cursor blink) are skipped.
type harness struct {
	t *testing.T
	m *model
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	tmp := t.TempDir()
	makeDocset(t, filepath.Join(tmp, "lib"))
	lib := core.New(core.Config{CacheDir: filepath.Join(tmp, "cache"), Dirs: []string{filepath.Join(tmp, "lib")}})
	t.Cleanup(lib.Close)
	h := &harness{t: t, m: newModel(lib, termdoc.StylePlain)}
	h.send(tea.WindowSizeMsg{Width: 120, Height: 30})
	return h
}

func (h *harness) send(msg tea.Msg) {
	h.t.Helper()
	_, cmd := h.m.Update(msg)
	h.run(cmd)
}

func (h *harness) run(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	var msg tea.Msg
	select {
	case msg = <-done:
	case <-time.After(200 * time.Millisecond):
		return // a timer: not needed to follow the flow
	}
	switch msg := msg.(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			h.run(c)
		}
	case pageMsg, eventMsg, catalogMsg, opDoneMsg, feedUpdatesMsg:
		h.send(msg)
	}
}

func (h *harness) keys(keys ...string) {
	h.t.Helper()
	for _, k := range keys {
		switch k {
		case "enter":
			h.send(tea.KeyMsg{Type: tea.KeyEnter})
		case "esc":
			h.send(tea.KeyMsg{Type: tea.KeyEsc})
		case "tab":
			h.send(tea.KeyMsg{Type: tea.KeyTab})
		default:
			h.send(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)})
		}
	}
}

func (h *harness) screen() string { return h.m.View() }

func TestSearchOpenFollowFindBack(t *testing.T) {
	h := newHarness(t)
	if !strings.Contains(h.screen(), "Fake") {
		t.Fatalf("the docset must be listed when the search is empty:\n%s", h.screen())
	}

	h.keys("hello", "enter")
	if h.m.page == nil || h.m.focus != focusPage || !strings.Contains(h.screen(), "Fake docs") {
		t.Fatalf("enter must open the page:\n%s", h.screen())
	}

	// Follow the only link: to another page, at an anchor below the fold.
	h.keys("f", "enter")
	if h.m.current.file() != "other.html" {
		t.Fatalf("the link was not followed: %+v", h.m.current)
	}
	if want := h.m.page.AnchorLine("target"); want == 0 || h.m.vp.YOffset == 0 {
		t.Fatalf("the page must open at its anchor: offset %d, anchor line %d", h.m.vp.YOffset, want)
	}
	if !strings.Contains(h.screen(), "Target section") {
		t.Fatalf("the anchor's section must be on screen:\n%s", h.screen())
	}

	h.keys("g", "/", "needle", "enter")
	if len(h.m.matches) != 1 || !strings.Contains(h.screen(), "needle") {
		t.Fatalf("find must locate the text: %v\n%s", h.m.matches, h.screen())
	}

	h.keys("[")
	if h.m.current.file() != "index.html" {
		t.Fatalf("back must return to the first page: %+v", h.m.current)
	}
	h.keys("]")
	if h.m.current.file() != "other.html" {
		t.Fatalf("forward must return to the second page: %+v", h.m.current)
	}
}

func TestBrowseTree(t *testing.T) {
	h := newHarness(t)
	h.keys("enter")                                       // into the docset
	if h.m.browseDocset != "fake" || len(h.m.rows) != 2 { // index page + Function
		t.Fatalf("browse into the docset: %q %+v", h.m.browseDocset, h.m.rows)
	}
	h.send(tea.KeyMsg{Type: tea.KeyDown})
	h.keys("enter") // into the Function type
	if h.m.browseType != "Function" || len(h.m.rows) != 2 {
		t.Fatalf("browse into the type: %q %+v", h.m.browseType, h.m.rows)
	}
	h.send(tea.KeyMsg{Type: tea.KeyBackspace})
	h.send(tea.KeyMsg{Type: tea.KeyBackspace})
	if h.m.browseDocset != "" || h.m.browseType != "" {
		t.Fatalf("backspace must go back up: %q %q", h.m.browseDocset, h.m.browseType)
	}
}

func TestStartupQueryOpensExactMatch(t *testing.T) {
	h := newHarness(t)
	ref := pageRef{"fake", "other.html#target"}
	h.m.startPage = &ref
	h.send(tea.WindowSizeMsg{Width: 100, Height: 30})
	if h.m.page == nil || h.m.renderWidth != h.m.pageInnerWidth() {
		t.Fatalf("the start page must open at the window's width: %d vs %d", h.m.renderWidth, h.m.pageInnerWidth())
	}
}
