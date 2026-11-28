package main

import (
	"errors"
	"fmt"
	"net/url"
	"path"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"docview/internal/termdoc"
)

// open shows a page, remembering the current one for "back".
func (m *model) open(ref pageRef) tea.Cmd {
	if m.page != nil {
		if ref.DocsetID == m.current.DocsetID && ref.file() == m.current.file() && ref.anchor() != "" {
			// Same page: only move to the anchor.
			m.pushBack()
			m.current = ref
			m.vp.SetYOffset(m.page.AnchorLine(ref.anchor()))
			return nil
		}
		m.pushBack()
	}
	return m.load(ref, -1)
}

func (m *model) pushBack() {
	m.back = append(m.back, histEntry{m.current, m.vp.YOffset})
	m.forward = nil
}

// load reads and renders a page in the background. offset is the line to
// show first, or -1 for the page's anchor.
func (m *model) load(ref pageRef, offset int) tea.Cmd {
	m.loadSeq++
	m.loading = true
	seq, lib, width, style := m.loadSeq, m.lib, m.pageInnerWidth(), m.style
	load := func() tea.Msg {
		data, err := lib.Read(ref.DocsetID, ref.Path)
		if err != nil {
			return pageMsg{seq: seq, ref: ref, err: err}
		}
		page, err := termdoc.Render(data, termdoc.Options{Width: width, Style: style})
		return pageMsg{seq: seq, ref: ref, html: data, page: page, offset: offset, width: width, err: err}
	}
	return tea.Batch(m.spinner.Tick, load)
}

// rerender renders the current page again at the current width, keeping the
// reading position.
func (m *model) rerender() tea.Cmd {
	m.loadSeq++
	seq, data, ref, width, style := m.loadSeq, m.html, m.current, m.pageInnerWidth(), m.style
	fraction := 0.0
	if total := m.vp.TotalLineCount(); total > 0 {
		fraction = float64(m.vp.YOffset) / float64(total)
	}
	return func() tea.Msg {
		page, err := termdoc.Render(data, termdoc.Options{Width: width, Style: style})
		offset := 0
		if page != nil {
			offset = int(fraction * float64(len(page.Lines)))
		}
		return pageMsg{seq: seq, ref: ref, html: data, page: page, offset: offset, width: width, err: err}
	}
}

func (m *model) handlePage(msg pageMsg) tea.Cmd {
	if msg.seq != m.loadSeq {
		return nil // a newer page was asked for
	}
	m.loading = false
	if msg.err != nil {
		// Nothing changed: drop the history entry pushed for this page.
		if n := len(m.back); n > 0 && m.page != nil && m.back[n-1].ref == m.current {
			m.back = m.back[:n-1]
		}
		if m.page == nil {
			m.setFocus(focusSearch)
		}
		return m.setStatus(loadError(msg.err), true)
	}
	m.page, m.html, m.current = msg.page, msg.html, msg.ref
	m.renderWidth = msg.width
	m.clearFind()
	m.applyLayout()
	m.vp.SetXOffset(0)
	switch {
	case msg.offset >= 0:
		m.vp.SetYOffset(msg.offset)
	case msg.ref.anchor() != "":
		m.vp.SetYOffset(m.page.AnchorLine(msg.ref.anchor()))
	default:
		m.vp.GotoTop()
	}
	if m.renderWidth != m.pageInnerWidth() { // the terminal changed size meanwhile
		return m.rerender()
	}
	return nil
}

func loadError(err error) string {
	return "cannot open the page: " + err.Error()
}

// setContent fills the viewport, highlighting find matches.
func (m *model) setContent() {
	if m.page == nil {
		m.vp.SetContent("")
		return
	}
	query := strings.ToLower(m.find.Value())
	if query == "" || len(m.matches) == 0 {
		m.vp.SetContent(strings.Join(m.page.Lines, "\n"))
		return
	}
	lines := make([]string, len(m.page.Lines))
	copy(lines, m.page.Lines)
	for i, line := range m.matches {
		lines[line] = highlight(m.page.Plain[line], query, i == m.matchIdx)
	}
	m.vp.SetContent(strings.Join(lines, "\n"))
}

// highlight marks every occurrence of query (lower case) in a plain line. The
// line loses its other colors, which keeps the matches easy to see.
func highlight(line, query string, current bool) string {
	style := styleMatch
	if current {
		style = styleCurMatch
	}
	lower := strings.ToLower(line)
	if len(lower) != len(line) { // case folding changed byte offsets
		return style.Render(line)
	}
	var b strings.Builder
	for {
		i := strings.Index(lower, query)
		if i < 0 {
			b.WriteString(styleText.Render(line))
			return b.String()
		}
		b.WriteString(styleText.Render(line[:i]))
		b.WriteString(style.Render(line[i : i+len(query)]))
		line, lower = line[i+len(query):], lower[i+len(query):]
	}
}

// ---- history ----

func (m *model) goBack() tea.Cmd {
	n := len(m.back)
	if n == 0 {
		return m.setStatus("no previous page", true)
	}
	entry := m.back[n-1]
	m.back = m.back[:n-1]
	m.forward = append(m.forward, histEntry{m.current, m.vp.YOffset})
	return m.goTo(entry)
}

func (m *model) goForward() tea.Cmd {
	n := len(m.forward)
	if n == 0 {
		return m.setStatus("no next page", true)
	}
	entry := m.forward[n-1]
	m.forward = m.forward[:n-1]
	m.back = append(m.back, histEntry{m.current, m.vp.YOffset})
	return m.goTo(entry)
}

// goTo shows a history entry at its saved position.
func (m *model) goTo(e histEntry) tea.Cmd {
	if m.page != nil && e.ref.DocsetID == m.current.DocsetID && e.ref.file() == m.current.file() {
		m.current = e.ref
		m.vp.SetYOffset(e.offset)
		return nil
	}
	return m.load(e.ref, e.offset)
}

// ---- links ----

var errUnsupportedLink = errors.New("this kind of link cannot be opened here")

// follow opens a link of the current page: another page of the docset, an
// anchor, or a web address in the system browser.
func (m *model) follow(link termdoc.Link) tea.Cmd {
	ref, external, err := resolveLink(m.current, link.Href)
	switch {
	case err != nil:
		return m.setStatus(fmt.Sprintf("%s: %s", link.Href, err), true)
	case external != "":
		if err := openBrowser(external); err != nil {
			return m.setStatus("cannot open the browser: "+err.Error(), true)
		}
		return m.setStatus("opened "+external+" in the browser", false)
	}
	return m.open(ref)
}

// resolveLink turns an href found on page cur into a docset page, or into an
// external http(s) address.
func resolveLink(cur pageRef, href string) (ref pageRef, external string, err error) {
	href = strings.TrimSpace(href)
	if strings.HasPrefix(href, "#") {
		return pageRef{cur.DocsetID, cur.file() + href}, "", nil
	}
	u, err := url.Parse(href)
	if err != nil {
		return pageRef{}, "", err
	}
	switch {
	case u.Scheme == "http" || u.Scheme == "https":
		if u.Host == "" {
			return pageRef{}, "", errUnsupportedLink
		}
		return pageRef{}, u.String(), nil
	case u.Scheme != "":
		return pageRef{}, "", errUnsupportedLink
	case u.Host != "": // "//host/path"
		u.Scheme = "https"
		return pageRef{}, u.String(), nil
	}
	file := cur.file()
	if u.Path != "" {
		if strings.HasPrefix(u.Path, "/") {
			file = strings.TrimPrefix(path.Clean(u.Path), "/")
		} else {
			file = path.Join(path.Dir(cur.file()), u.Path)
		}
		if file == ".." || strings.HasPrefix(file, "../") {
			return pageRef{}, "", errors.New("the link leads outside the docset")
		}
	}
	if u.Fragment != "" {
		file += "#" + u.Fragment
	}
	return pageRef{cur.DocsetID, file}, "", nil
}

// ---- pickers ----

func (m *model) openOutline() tea.Cmd {
	if m.loading {
		return nil
	}
	if m.page == nil || len(m.page.Headings) == 0 {
		return m.setStatus("this page has no headings", true)
	}
	items := make([]pickerItem, len(m.page.Headings))
	minLevel := 6
	for _, h := range m.page.Headings {
		minLevel = min(minLevel, h.Level)
	}
	for i, h := range m.page.Headings {
		items[i] = pickerItem{label: h.Text, indent: h.Level - minLevel, line: h.Line}
	}
	m.picker = newPicker("Outline", items)
	// Start on the section being read.
	for i, h := range m.page.Headings {
		if h.Line <= m.vp.YOffset {
			m.picker.cursor = i
		}
	}
	m.picker.clamp()
	return nil
}

func (m *model) openLinks() tea.Cmd {
	if m.loading {
		return nil
	}
	if m.page == nil || len(m.page.Links) == 0 {
		return m.setStatus("this page has no links", true)
	}
	items := make([]pickerItem, len(m.page.Links))
	first := -1
	for i, l := range m.page.Links {
		label := l.Text
		if label == "" {
			label = l.Href
		}
		items[i] = pickerItem{label: label, detail: l.Href, line: i, link: true}
		if first < 0 && l.Line >= m.vp.YOffset {
			first = i
		}
	}
	m.picker = newPicker("Links", items)
	m.picker.cursor = max(first, 0) // start at the first link on screen
	m.picker.clamp()
	return nil
}

func (m *model) handlePickerKey(msg tea.KeyMsg) tea.Cmd {
	item, chosen, cmd := m.picker.handleKey(msg)
	if m.picker.closed {
		m.picker = nil
	}
	if !chosen {
		return cmd
	}
	if item.link {
		return m.follow(m.page.Links[item.line])
	}
	m.vp.SetYOffset(item.line)
	return nil
}

// ---- find in page ----

func (m *model) handleFindKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "esc":
		m.clearFind()
		return nil
	case "enter":
		m.finding = false
		m.find.Blur()
		if len(m.matches) == 0 {
			m.clearFind()
			return m.setStatus("not found", true)
		}
		m.applyLayout()
		return nil
	case "down", "ctrl+n":
		m.nextMatch(1)
		return nil
	case "up", "ctrl+p":
		m.nextMatch(-1)
		return nil
	}
	before := m.find.Value()
	var cmd tea.Cmd
	m.find, cmd = m.find.Update(msg)
	if m.find.Value() != before {
		m.search()
	}
	return cmd
}

// search finds the query in the page, starting at the line on screen.
func (m *model) search() {
	m.matches, m.matchIdx = nil, 0
	query := strings.ToLower(m.find.Value())
	if query != "" && m.page != nil {
		for i, line := range m.page.Plain {
			if strings.Contains(strings.ToLower(line), query) {
				m.matches = append(m.matches, i)
			}
		}
		for i, line := range m.matches {
			if line >= m.vp.YOffset {
				m.matchIdx = i
				break
			}
		}
	}
	m.setContent()
	m.showMatch()
}

func (m *model) nextMatch(delta int) {
	if len(m.matches) == 0 {
		return
	}
	m.matchIdx = (m.matchIdx + delta + len(m.matches)) % len(m.matches)
	m.setContent()
	m.showMatch()
}

// showMatch scrolls the current match into view, a third of the way down.
func (m *model) showMatch() {
	if len(m.matches) == 0 {
		return
	}
	line := m.matches[m.matchIdx]
	if line < m.vp.YOffset || line >= m.vp.YOffset+m.vp.Height {
		m.vp.SetYOffset(max(line-m.vp.Height/3, 0))
	}
}

func (m *model) clearFind() {
	m.finding = false
	m.find.Blur()
	m.find.SetValue("")
	m.matches, m.matchIdx = nil, 0
	m.setContent()
	m.applyLayout()
}

func (m *model) findBarView(w int) string {
	if !m.finding && len(m.matches) == 0 {
		return ""
	}
	count := ""
	switch {
	case len(m.matches) > 0:
		count = fmt.Sprintf(" %d/%d", m.matchIdx+1, len(m.matches))
	case m.find.Value() != "":
		count = " no matches"
	}
	if !m.finding {
		return styleKey.Render("/") + styleText.Render(m.find.Value()) + styleMuted.Render(count+"  n/N next/prev · esc clear")
	}
	return m.find.View() + styleMuted.Render(count)
}
