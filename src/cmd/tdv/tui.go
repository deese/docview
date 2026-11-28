package main

import (
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"docview/internal/core"
	"docview/internal/search"
	"docview/internal/termdoc"
)

const (
	resultLimit   = 200
	twoPaneWidth  = 90 // narrower terminals show one pane at a time
	minListWidth  = 30
	maxListWidth  = 52
	resizeDelay   = 120 * time.Millisecond
	statusTimeout = 4 * time.Second
)

// program receives the library's progress events; set once the TUI runs.
var program atomic.Pointer[tea.Program]

// emitToProgram forwards a core.Library event to the running program.
func emitToProgram(event string, data any) {
	if p := program.Load(); p != nil {
		p.Send(eventMsg{name: event, data: data})
	}
}

type focusArea int

const (
	focusSearch focusArea = iota
	focusPage
)

type rowKind int

const (
	rowResult  rowKind = iota // a symbol: opens its page
	rowDocset                 // browse: lists the docset's types
	rowType                   // browse: lists the symbols of one type
	rowLanding                // browse: the docset's index page
)

// row is a line of the left pane.
type row struct {
	kind   rowKind
	name   string
	typ    string // symbol type, for the badge
	detail string // shown dimmed on the right
	ref    pageRef
	docset string
}

// pageRef addresses a page: a docset and a path that may carry an anchor.
type pageRef struct {
	DocsetID string
	Path     string
}

// file is the path without its anchor.
func (r pageRef) file() string { p, _, _ := strings.Cut(r.Path, "#"); return p }

// anchor is the fragment of the path, or "".
func (r pageRef) anchor() string { _, a, _ := strings.Cut(r.Path, "#"); return a }

type histEntry struct {
	ref    pageRef
	offset int
}

// Messages.
type (
	eventMsg struct {
		name string
		data any
	}
	pageMsg struct {
		seq    int
		ref    pageRef
		html   []byte
		page   *termdoc.Page
		offset int // -1: go to the anchor
		width  int // text width it was rendered at
		err    error
	}
	resizeMsg      struct{ seq int }
	clearStatusMsg struct{ seq int }
)

type model struct {
	lib    *core.Library
	style  termdoc.Style
	width  int
	height int
	focus  focusArea

	input        textinput.Model
	rows         []row
	cursor       int
	offset       int
	browseDocset string
	browseType   string

	vp          viewport.Model
	page        *termdoc.Page
	html        []byte
	current     pageRef
	renderWidth int
	loading     bool
	loadSeq     int
	spinner     spinner.Model
	packing     string
	back        []histEntry
	forward     []histEntry

	finding  bool
	find     textinput.Model
	matches  []int // lines with a match
	matchIdx int

	picker  *picker
	help    bool
	manager *manager

	status    string
	statusErr bool
	statusSeq int
	resizeSeq int

	startPage *pageRef // opened at the first window size
}

// runTUI starts the full-screen browser, opening query's best match when it
// is exact.
func runTUI(lib *core.Library, query string) error {
	m := newModel(lib, termdoc.DetectStyle())
	if query != "" {
		m.input.SetValue(query)
		m.input.CursorEnd()
		m.refreshRows()
		results := lib.Search(query, 2)
		if bestExact(query, results) {
			// Opened once the terminal size is known, to render at its width.
			m.focus = focusPage
			m.input.Blur()
			ref := pageRef{results[0].DocsetID, results[0].Path}
			m.startPage = &ref
		}
	}
	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion())
	program.Store(p)
	defer program.Store(nil)
	_, err := p.Run()
	return err
}

func newModel(lib *core.Library, style termdoc.Style) *model {
	in := textinput.New()
	in.Prompt = "› "
	in.PromptStyle = styleTitle
	in.Placeholder = "search, e.g. py:split"
	in.PlaceholderStyle = styleMuted
	in.Focus()

	find := textinput.New()
	find.Prompt = "/"
	find.PromptStyle = styleKey

	sp := spinner.New()
	sp.Spinner = spinner.MiniDot
	sp.Style = styleTitle

	vp := viewport.New(0, 0)
	vp.MouseWheelEnabled = true

	m := &model{lib: lib, style: style, input: in, find: find, spinner: sp, vp: vp}
	m.refreshRows()
	return m
}

func (m *model) Init() tea.Cmd {
	return textinput.Blink
}

// ---- layout ----

// layout returns the outer widths of the two panes (listW is 0 when only the
// page shows, pageW is 0 when only the list shows) and the body height.
func (m *model) layout() (listW, pageW, bodyH int) {
	bodyH = max(m.height-2, 3) // header and status bar
	if m.width >= twoPaneWidth {
		listW = min(max(m.width*32/100, minListWidth), maxListWidth)
		return listW, m.width - listW, bodyH
	}
	if m.focus == focusSearch {
		return m.width, 0, bodyH
	}
	return 0, m.width, bodyH
}

// pageInnerWidth is the text width of the page pane; it is the same in both
// layouts so switching panes on a narrow terminal does not re-render.
func (m *model) pageInnerWidth() int {
	if m.width >= twoPaneWidth {
		listW := min(max(m.width*32/100, minListWidth), maxListWidth)
		return max(m.width-listW-2, 10)
	}
	return max(m.width-2, 10)
}

func (m *model) applyLayout() {
	_, _, bodyH := m.layout()
	m.vp.Width = m.pageInnerWidth()
	m.vp.Height = max(bodyH-2-m.findBarHeight(), 1)
	listInner := m.width - 2
	if m.width >= twoPaneWidth {
		listInner = min(max(m.width*32/100, minListWidth), maxListWidth) - 2
	}
	m.input.Width = max(listInner-4, 5)
	m.find.Width = max(m.vp.Width-4, 5)
	m.clampCursor()
}

func (m *model) findBarHeight() int {
	if m.finding || len(m.matches) > 0 {
		return 1
	}
	return 0
}

func (m *model) listRowsHeight() int {
	_, _, bodyH := m.layout()
	return max(bodyH-2-2, 1) // border, input and rule
}

// ---- update ----

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.applyLayout()
		if m.startPage != nil {
			ref := *m.startPage
			m.startPage = nil
			return m, m.open(ref)
		}
		if m.page != nil && m.pageInnerWidth() != m.renderWidth {
			m.resizeSeq++
			seq := m.resizeSeq
			return m, tea.Tick(resizeDelay, func(time.Time) tea.Msg { return resizeMsg{seq} })
		}
		return m, nil

	case resizeMsg:
		if msg.seq != m.resizeSeq || m.page == nil {
			return m, nil
		}
		return m, m.rerender()

	case pageMsg:
		return m, m.handlePage(msg)

	case eventMsg:
		return m, m.handleEvent(msg)

	case clearStatusMsg:
		if msg.seq == m.statusSeq {
			m.status = ""
		}
		return m, nil

	case spinner.TickMsg:
		if !m.loading && (m.manager == nil || !m.manager.busy()) {
			return m, nil
		}
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd

	case tea.MouseMsg:
		return m, m.handleMouse(msg)

	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
		switch {
		case m.manager != nil:
			return m, m.manager.handleKey(m, msg)
		case m.picker != nil:
			return m, m.handlePickerKey(msg)
		case m.help:
			m.help = false
			return m, nil
		case m.finding:
			return m, m.handleFindKey(msg)
		}
		if msg.String() == "f2" || msg.String() == "ctrl+o" {
			return m, m.openManager()
		}
		if m.focus == focusSearch {
			return m, m.handleSearchKey(msg)
		}
		return m, m.handlePageKey(msg)
	}

	if m.manager != nil {
		return m, m.manager.handleMsg(m, msg)
	}
	return m, nil
}

func (m *model) handleSearchKey(msg tea.KeyMsg) tea.Cmd {
	browsing := strings.TrimSpace(m.input.Value()) == ""
	switch msg.String() {
	case "esc":
		if m.input.Value() != "" {
			m.input.SetValue("")
			m.refreshRows()
		} else if m.page != nil {
			m.setFocus(focusPage)
		}
		return nil
	case "enter":
		return m.activate()
	case "up", "ctrl+p":
		m.moveCursor(-1)
		return nil
	case "down", "ctrl+n":
		m.moveCursor(1)
		return nil
	case "pgup":
		m.moveCursor(-m.listRowsHeight())
		return nil
	case "pgdown":
		m.moveCursor(m.listRowsHeight())
		return nil
	case "tab":
		if m.page != nil {
			m.setFocus(focusPage)
		}
		return nil
	case "?":
		if browsing {
			m.help = true
			return nil
		}
	case "backspace", "left":
		if browsing && m.input.Value() == "" && m.browseUp() {
			return nil
		}
	case "right":
		if browsing && len(m.rows) > 0 && m.rows[m.cursor].kind != rowResult && m.rows[m.cursor].kind != rowLanding {
			return m.activate()
		}
	}
	before := m.input.Value()
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	if m.input.Value() != before {
		m.refreshRows()
	}
	return cmd
}

func (m *model) handlePageKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "q":
		return tea.Quit
	case "tab", "s", "ctrl+k", "i":
		m.setFocus(focusSearch)
		if msg.String() == "ctrl+k" {
			m.input.SetValue("")
			m.refreshRows()
		}
	case "esc":
		if len(m.matches) > 0 {
			m.clearFind()
		}
	case "?":
		m.help = true
	case "/":
		if m.page != nil {
			m.finding = true
			m.find.SetValue("")
			m.find.Focus()
			m.applyLayout()
			return textinput.Blink
		}
	case "n":
		m.nextMatch(1)
	case "N":
		m.nextMatch(-1)
	case "o", "t":
		return m.openOutline()
	case "f":
		return m.openLinks()
	case "[", "alt+left", "backspace":
		return m.goBack()
	case "]", "alt+right":
		return m.goForward()
	case "j", "down":
		m.vp.ScrollDown(1)
	case "k", "up":
		m.vp.ScrollUp(1)
	case "d", "ctrl+d":
		m.vp.HalfPageDown()
	case "u", "ctrl+u":
		m.vp.HalfPageUp()
	case " ", "pgdown", "ctrl+f":
		m.vp.PageDown()
	case "b", "pgup", "ctrl+b":
		m.vp.PageUp()
	case "g", "home":
		m.vp.GotoTop()
	case "G", "end":
		m.vp.GotoBottom()
	case "left", "h":
		m.vp.ScrollLeft(4)
	case "right", "l":
		m.vp.ScrollRight(4)
	case "r":
		if m.page != nil {
			return m.rerender()
		}
	}
	return nil
}

func (m *model) handleMouse(msg tea.MouseMsg) tea.Cmd {
	if m.manager != nil || m.picker != nil {
		return nil
	}
	listW, _, _ := m.layout()
	if msg.X < listW {
		switch msg.Button {
		case tea.MouseButtonWheelUp:
			m.moveCursor(-3)
		case tea.MouseButtonWheelDown:
			m.moveCursor(3)
		}
		return nil
	}
	var cmd tea.Cmd
	m.vp, cmd = m.vp.Update(msg)
	return cmd
}

func (m *model) setFocus(f focusArea) {
	m.focus = f
	if f == focusSearch {
		m.input.Focus()
	} else {
		m.input.Blur()
	}
	m.applyLayout()
}

// setStatus shows a message in the status bar for a while.
func (m *model) setStatus(text string, isErr bool) tea.Cmd {
	m.status, m.statusErr = text, isErr
	m.statusSeq++
	seq := m.statusSeq
	return tea.Tick(statusTimeout, func(time.Time) tea.Msg { return clearStatusMsg{seq} })
}

// handleEvent shows the library's progress events.
func (m *model) handleEvent(msg eventMsg) tea.Cmd {
	data, _ := msg.data.(map[string]any)
	switch msg.name {
	case "pack:progress":
		m.packing = fmt.Sprintf("Preparing %v (%v files)", data["id"], data["files"])
	case "pack:done":
		m.packing = ""
	}
	if m.manager != nil {
		m.manager.handleEvent(msg.name, data)
	}
	return nil
}

// ---- left pane ----

// refreshRows rebuilds the left pane from the query, or from the browse
// position when the query is empty.
func (m *model) refreshRows() {
	m.cursor, m.offset = 0, 0
	query := strings.TrimSpace(m.input.Value())
	if query != "" {
		results := m.lib.Search(query, resultLimit)
		m.rows = make([]row, len(results))
		for i, r := range results {
			m.rows[i] = resultRow(r)
		}
		return
	}
	m.rows = m.browseRows()
}

func resultRow(r search.Result) row {
	return row{kind: rowResult, name: r.Name, typ: r.Type, detail: shortTitle(r.Docset), ref: pageRef{r.DocsetID, r.Path}}
}

// browseRows lists the docsets, the types of one docset, or the symbols of one
// type, like the browse tree of the desktop app.
func (m *model) browseRows() []row {
	if m.browseDocset == "" {
		docsets := m.lib.Docsets()
		rows := make([]row, 0, len(docsets))
		for _, d := range docsets {
			rows = append(rows, row{kind: rowDocset, name: shortTitle(d.Title), typ: "package", detail: fmt.Sprintf("%d", d.Entries), docset: d.ID})
		}
		return rows
	}
	if m.browseType == "" {
		rows := []row{{kind: rowLanding, name: "Index page", typ: "index", ref: pageRef{m.browseDocset, ""}}}
		for _, t := range m.lib.Types(m.browseDocset) {
			rows = append(rows, row{kind: rowType, name: t.Type, typ: t.Type, detail: fmt.Sprintf("%d", t.Count), docset: m.browseDocset})
		}
		return rows
	}
	entries := m.lib.Entries(m.browseDocset, m.browseType)
	rows := make([]row, len(entries))
	for i, e := range entries {
		rows[i] = resultRow(e)
		rows[i].detail = ""
	}
	return rows
}

// browseUp goes one level up in the browse tree. It reports whether it moved.
func (m *model) browseUp() bool {
	switch {
	case m.browseType != "":
		typ := m.browseType
		m.browseType = ""
		m.refreshRows()
		m.selectRow(func(r row) bool { return r.kind == rowType && r.typ == typ })
	case m.browseDocset != "":
		id := m.browseDocset
		m.browseDocset = ""
		m.refreshRows()
		m.selectRow(func(r row) bool { return r.docset == id })
	default:
		return false
	}
	return true
}

func (m *model) selectRow(match func(row) bool) {
	for i, r := range m.rows {
		if match(r) {
			m.cursor = i
			m.clampCursor()
			return
		}
	}
}

// activate opens the selected row.
func (m *model) activate() tea.Cmd {
	if len(m.rows) == 0 {
		return nil
	}
	r := m.rows[m.cursor]
	switch r.kind {
	case rowDocset:
		m.browseDocset = r.docset
		m.refreshRows()
		return nil
	case rowType:
		m.browseType = r.typ
		m.refreshRows()
		return nil
	}
	m.setFocus(focusPage)
	return m.open(r.ref)
}

func (m *model) moveCursor(delta int) {
	m.cursor += delta
	m.clampCursor()
}

func (m *model) clampCursor() {
	m.cursor = min(max(m.cursor, 0), max(len(m.rows)-1, 0))
	h := m.listRowsHeight()
	if m.cursor < m.offset {
		m.offset = m.cursor
	}
	if m.cursor >= m.offset+h {
		m.offset = m.cursor - h + 1
	}
	m.offset = max(m.offset, 0)
}

// ---- view ----

func (m *model) View() string {
	if m.width == 0 {
		return ""
	}
	if m.manager != nil {
		return lipgloss.JoinVertical(lipgloss.Left, m.headerView(), m.manager.view(m), m.statusView())
	}
	listW, pageW, bodyH := m.layout()
	var panes []string
	if listW > 0 {
		panes = append(panes, m.listView(listW, bodyH))
	}
	if pageW > 0 {
		panes = append(panes, m.pageView(pageW, bodyH))
	}
	body := lipgloss.JoinHorizontal(lipgloss.Top, panes...)
	return lipgloss.JoinVertical(lipgloss.Left, m.headerView(), body, m.statusView())
}

func (m *model) headerView() string {
	left := styleTitle.Render(" ◆ tdv")
	crumb := ""
	if m.page != nil {
		crumb = m.docsetTitle(m.current.DocsetID)
		if m.page.Title != "" {
			crumb += styleMuted.Render(" › ") + styleText.Render(m.page.Title)
		}
	}
	if m.loading {
		crumb = m.spinner.View() + " " + styleMuted.Render("Loading…") + "  " + crumb
	}
	if m.packing != "" {
		crumb = m.spinner.View() + " " + styleMuted.Render(m.packing)
	}
	line := left + "  " + crumb
	return ansi.Truncate(line, m.width, "…")
}

func (m *model) statusView() string {
	var left string
	switch {
	case m.status != "" && m.statusErr:
		left = styleError.Render(" ✗ " + m.status)
	case m.status != "":
		left = styleOK.Render(" ✓ " + m.status)
	default:
		left = " " + m.hints()
	}
	right := ""
	if m.page != nil && m.manager == nil {
		right = styleMuted.Render(fmt.Sprintf("%d/%d %3.0f%% ", min(m.vp.YOffset+m.vp.Height, m.vp.TotalLineCount()), m.vp.TotalLineCount(), m.vp.ScrollPercent()*100))
	}
	gap := m.width - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		return ansi.Truncate(left, m.width, "…")
	}
	return left + strings.Repeat(" ", gap) + right
}

// hints are the main keys for what has focus.
func (m *model) hints() string {
	var pairs [][2]string
	switch {
	case m.manager != nil:
		pairs = m.manager.hints()
	case m.picker != nil:
		pairs = [][2]string{{"↑↓", "move"}, {"enter", "go"}, {"esc", "close"}}
	case m.finding:
		pairs = [][2]string{{"enter", "done"}, {"esc", "cancel"}}
	case m.focus == focusSearch:
		pairs = [][2]string{{"↑↓", "move"}, {"enter", "open"}, {"tab", "page"}, {"esc", "clear"}, {"F2", "docsets"}, {"ctrl+c", "quit"}}
		if strings.TrimSpace(m.input.Value()) == "" && m.browseDocset != "" {
			pairs = append([][2]string{{"←", "up"}}, pairs...)
		}
	default:
		pairs = [][2]string{{"/", "find"}, {"o", "outline"}, {"f", "links"}, {"[ ]", "back/fwd"}, {"tab", "search"}, {"?", "help"}, {"q", "quit"}}
	}
	parts := make([]string, len(pairs))
	for i, p := range pairs {
		parts[i] = styleKey.Render(p[0]) + " " + styleMuted.Render(p[1])
	}
	return strings.Join(parts, styleMuted.Render(" · "))
}

func (m *model) listView(w, h int) string {
	inner := w - 2
	var b strings.Builder
	b.WriteString(ansi.Truncate(m.input.View(), inner, ""))
	b.WriteByte('\n')
	b.WriteString(m.ruleView(inner))
	rowsH := m.listRowsHeight()
	for i := m.offset; i < m.offset+rowsH; i++ {
		b.WriteByte('\n')
		if i < len(m.rows) {
			b.WriteString(m.rowView(m.rows[i], inner, i == m.cursor))
		}
	}
	style := stylePane
	if m.focus == focusSearch {
		style = stylePaneFocused
	}
	return style.Width(inner).Height(h - 2).Render(b.String())
}

// ruleView is the line under the search box, with where the list comes from.
func (m *model) ruleView(w int) string {
	label := ""
	switch {
	case strings.TrimSpace(m.input.Value()) != "":
		label = fmt.Sprintf("%d results", len(m.rows))
		if len(m.rows) == 1 {
			label = "1 result"
		}
		if len(m.rows) == resultLimit {
			label = fmt.Sprintf("%d+ results", resultLimit)
		}
	case m.browseType != "":
		label = m.docsetTitle(m.browseDocset) + " › " + m.browseType
	case m.browseDocset != "":
		label = m.docsetTitle(m.browseDocset)
	default:
		label = "Docsets"
	}
	label = ansi.Truncate(" "+label+" ", max(w-3, 1), "…")
	fill := max(w-2-lipgloss.Width(label), 0)
	return styleMuted.Render("──" + label + strings.Repeat("─", fill))
}

func (m *model) rowView(r row, w int, selected bool) string {
	badge := typeBadge(r.typ)
	if r.kind == rowDocset {
		badge = lipgloss.NewStyle().Background(colorAccent).Foreground(lipgloss.Color("#ffffff")).Bold(true).Render(" " + strings.ToUpper(firstLetter(r.name)) + " ")
	}
	nameW := w - 4
	detail := ""
	if r.detail != "" && nameW > 24 {
		detail = ansi.Truncate(r.detail, min(14, nameW/3), "…")
		nameW -= lipgloss.Width(detail) + 1
	}
	name := ansi.Truncate(r.name, nameW, "…")
	pad := strings.Repeat(" ", max(nameW-lipgloss.Width(name), 0))
	text := " " + name + pad
	if detail != "" {
		if selected {
			text += " " + detail
		} else {
			text += " " + styleMuted.Render(detail)
		}
	}
	if selected {
		return badge + styleSelected.Render(text)
	}
	return badge + styleText.Render(text)
}

func (m *model) pageView(w, h int) string {
	inner := w - 2
	var content string
	switch {
	case m.help:
		content = helpView(inner, h-2)
	case m.picker != nil:
		content = m.picker.view(inner, h-2)
	case m.page == nil:
		content = m.welcomeView(inner, h-2)
	default:
		content = m.vp.View()
		if bar := m.findBarView(inner); bar != "" {
			content += "\n" + bar
		}
	}
	style := stylePane
	if m.focus == focusPage || m.picker != nil {
		style = stylePaneFocused
	}
	return style.Width(inner).Height(h - 2).MaxHeight(h).Render(content)
}

func (m *model) welcomeView(w, h int) string {
	// The key table is one left-aligned block, so lipgloss.Place centers it
	// as a whole instead of each of its lines.
	keys := [][2]string{
		{"type", "search all docsets"},
		{"py:", "scope to one docset (py:split)"},
		{"enter", "open the selected entry"},
		{"F2", "install and update docsets"},
		{"?", "all keys"},
	}
	rows := make([]string, len(keys))
	for i, k := range keys {
		rows[i] = styleKey.Width(8).Render(k[0]) + styleMuted.Render(k[1])
	}
	blocks := []string{
		styleTitle.Render("tdv") + styleMuted.Render(" · offline documentation"),
		"",
		styleText.Render(fmt.Sprintf("%d docsets installed.", len(m.lib.Docsets()))),
		"",
		lipgloss.JoinVertical(lipgloss.Left, rows...),
	}
	if m.loading {
		blocks = append(blocks, "", m.spinner.View()+" "+styleMuted.Render("Loading…"))
	}
	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, lipgloss.JoinVertical(lipgloss.Center, blocks...))
}

func (m *model) docsetTitle(id string) string {
	if d := m.lib.Docset(id); d != nil {
		return shortTitle(d.Title)
	}
	return id
}

// shortTitle drops a parenthesized suffix: "Terraform (user contributed)".
func shortTitle(title string) string {
	if before, _, ok := strings.Cut(title, " ("); ok && before != "" {
		return before
	}
	return title
}

func firstLetter(s string) string {
	for _, r := range s {
		return string(r)
	}
	return "?"
}
