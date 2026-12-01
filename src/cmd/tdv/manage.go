package main

import (
	"fmt"
	"sort"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"docview/internal/core"
)

// mgrRow is a docset in the manager: from the catalog, installed, or both.
type mgrRow struct {
	title     string
	name      string // catalog name; "" for docsets that are not in it
	id        string // docset ID once installed
	version   string // latest version in the catalog
	installed string // installed version; "" when unknown
	isIn      bool   // installed
	updatable bool   // a newer catalog version can replace it
	source    string // URL it was installed from
	feedNew   string // newer version announced by its feed
	removable bool
	size      int64
}

// key identifies the operation running on a row, as install:progress names it.
func (r mgrRow) key() string {
	if r.source != "" {
		return r.source
	}
	return r.name
}

type transfer struct {
	done, total int64
	scan        int // seconds a web gateway has been scanning the download; 0 when it is not
}

// manager is the docsets screen: install, update and remove.
type manager struct {
	filter   textinput.Model
	urlInput textinput.Model
	urlMode  bool
	confirm  string // "delete" or "trust" while waiting for y/n
	target   mgrRow // row the confirmation is about
	pending  string // URL waiting for the trust confirmation

	catalog     []core.CatalogItem
	catalogErr  string
	loading     bool
	installed   []core.DocsetInfo
	feedUpdates map[string]string // docset ID -> newer feed version
	onlyInst    bool

	rows    []mgrRow
	shown   []int
	cursor  int
	offset  int
	height  int
	running map[string]*transfer
}

// Messages of the manager.
type (
	catalogMsg struct {
		items []core.CatalogItem
		err   error
	}
	feedUpdatesMsg struct {
		updates []core.CustomUpdate
		err     error
	}
	opDoneMsg struct {
		key  string
		verb string
		what string
		err  error
	}
)

func (m *model) openManager() tea.Cmd {
	f := textinput.New()
	f.Prompt = "filter › "
	f.PromptStyle = styleKey
	f.Placeholder = "docset name"
	f.PlaceholderStyle = styleMuted
	f.Focus()
	u := textinput.New()
	u.Prompt = "URL › "
	u.PromptStyle = styleKey
	u.Placeholder = "https://… (.tgz archive or Dash feed .xml)"
	u.PlaceholderStyle = styleMuted
	mg := &manager{
		filter: f, urlInput: u, loading: true, height: 10,
		feedUpdates: map[string]string{}, running: map[string]*transfer{},
	}
	mg.installed = m.lib.Docsets()
	mg.rebuild()
	m.manager = mg
	return tea.Batch(m.spinner.Tick, loadCatalog(m.lib, false))
}

func loadCatalog(lib *core.Library, refresh bool) tea.Cmd {
	return func() tea.Msg {
		var items []core.CatalogItem
		var err error
		if refresh {
			items, err = lib.RefreshCatalog()
		} else {
			items, err = lib.Catalog()
		}
		return catalogMsg{items, err}
	}
}

func checkFeeds(lib *core.Library) tea.Cmd {
	return func() tea.Msg {
		updates, err := lib.CustomUpdates()
		return feedUpdatesMsg{updates, err}
	}
}

func (mg *manager) busy() bool { return mg.loading || len(mg.running) > 0 }

// rebuild merges the catalog and the installed docsets into rows.
func (mg *manager) rebuild() {
	byID := map[string]core.DocsetInfo{}
	for _, d := range mg.installed {
		byID[d.ID] = d
	}
	seen := map[string]bool{}
	mg.rows = mg.rows[:0]
	for _, c := range mg.catalog {
		r := mgrRow{title: c.Title, name: c.Name, id: c.ID, version: c.Version, size: c.Size,
			isIn: c.Installed, installed: c.InstalledVersion, updatable: c.Updatable}
		if d, ok := byID[c.ID]; ok {
			r.removable, r.source = d.Removable, d.Source
			r.feedNew = mg.feedUpdates[d.ID]
			seen[c.ID] = true
		}
		mg.rows = append(mg.rows, r)
	}
	for _, d := range mg.installed { // from a URL, or copied by hand
		if seen[d.ID] {
			continue
		}
		mg.rows = append(mg.rows, mgrRow{title: d.Title, id: d.ID, isIn: true, installed: d.Version,
			removable: d.Removable, source: d.Source, feedNew: mg.feedUpdates[d.ID]})
	}
	sort.SliceStable(mg.rows, func(i, j int) bool {
		if mg.rows[i].isIn != mg.rows[j].isIn {
			return mg.rows[i].isIn // installed first
		}
		return strings.ToLower(mg.rows[i].title) < strings.ToLower(mg.rows[j].title)
	})
	mg.applyFilter(true)
}

// applyFilter lists the rows matching the filter: every word typed must be
// in the title or name. Exact and prefix matches come first. With keep set the
// selected row stays selected, else the first one is.
func (mg *manager) applyFilter(keep bool) {
	query := strings.ToLower(strings.TrimSpace(mg.filter.Value()))
	words := strings.Fields(query)
	selected, hadSelection := mg.selected()
	mg.shown = mg.shown[:0]
	for i, r := range mg.rows {
		if mg.onlyInst && !r.isIn {
			continue
		}
		text := strings.ToLower(r.title + " " + r.name)
		ok := true
		for _, w := range words {
			if !strings.Contains(text, w) {
				ok = false
				break
			}
		}
		if ok {
			mg.shown = append(mg.shown, i)
		}
	}
	if query != "" {
		rank := func(r mgrRow) int {
			title, name := strings.ToLower(shortTitle(r.title)), strings.ToLower(r.name)
			switch {
			case title == query || name == query:
				return 0
			case strings.HasPrefix(title, query) || strings.HasPrefix(name, query):
				return 1
			}
			return 2
		}
		sort.SliceStable(mg.shown, func(a, b int) bool { return rank(mg.rows[mg.shown[a]]) < rank(mg.rows[mg.shown[b]]) })
	}
	mg.cursor = 0
	if keep && hadSelection {
		for i, idx := range mg.shown {
			if mg.rows[idx].title == selected.title {
				mg.cursor = i
			}
		}
	}
	mg.clamp()
}

func (mg *manager) selected() (mgrRow, bool) {
	if mg.cursor < 0 || mg.cursor >= len(mg.shown) {
		return mgrRow{}, false
	}
	return mg.rows[mg.shown[mg.cursor]], true
}

func (mg *manager) clamp() {
	mg.cursor = min(max(mg.cursor, 0), max(len(mg.shown)-1, 0))
	if mg.cursor < mg.offset {
		mg.offset = mg.cursor
	}
	if mg.cursor >= mg.offset+mg.height {
		mg.offset = mg.cursor - mg.height + 1
	}
	mg.offset = max(mg.offset, 0)
}

func (mg *manager) handleEvent(name string, data map[string]any) {
	if name != "install:progress" {
		return
	}
	key, _ := data["name"].(string)
	t := mg.running[key]
	if t == nil {
		return
	}
	t.scan, _ = data["scan"].(int)
	if t.scan > 0 {
		return // a scan report carries no byte counts
	}
	t.done, _ = data["done"].(int64)
	t.total, _ = data["total"].(int64)
}

// handleMsg handles the results of the manager's background work.
func (mg *manager) handleMsg(m *model, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case catalogMsg:
		mg.loading = false
		if msg.err != nil {
			mg.catalogErr = msg.err.Error()
			return m.setStatus("catalog: "+msg.err.Error(), true)
		}
		mg.catalog, mg.catalogErr = msg.items, ""
		mg.installed = m.lib.Docsets()
		mg.rebuild()
	case feedUpdatesMsg:
		if msg.err != nil {
			return m.setStatus("feeds: "+msg.err.Error(), true)
		}
		mg.feedUpdates = map[string]string{}
		for _, u := range msg.updates {
			mg.feedUpdates[u.ID] = u.Version
		}
		mg.rebuild()
	case opDoneMsg:
		delete(mg.running, msg.key)
		mg.installed = m.lib.Docsets()
		cmds := []tea.Cmd{loadCatalog(m.lib, false)}
		if msg.err != nil {
			cmds = append(cmds, m.setStatus(fmt.Sprintf("%s %s: %v", msg.verb, msg.what, msg.err), true))
		} else {
			cmds = append(cmds, m.setStatus(fmt.Sprintf("%s %s", pastTense(msg.verb), msg.what), false))
		}
		return tea.Batch(cmds...)
	}
	return nil
}

func pastTense(verb string) string {
	switch verb {
	case "install":
		return "installed"
	case "update":
		return "updated"
	case "remove":
		return "removed"
	}
	return verb
}

func (mg *manager) handleKey(m *model, msg tea.KeyMsg) tea.Cmd {
	key := msg.String()
	if mg.confirm != "" {
		return mg.handleConfirm(m, key)
	}
	if mg.urlMode {
		return mg.handleURLKey(m, msg)
	}
	switch key {
	case "esc":
		if mg.filter.Value() != "" {
			mg.filter.SetValue("")
			mg.applyFilter(false)
			return nil
		}
		m.manager = nil
		m.refreshRows()
		return nil
	case "up", "ctrl+p":
		mg.cursor--
	case "down", "ctrl+n":
		mg.cursor++
	case "pgup":
		mg.cursor -= mg.height
	case "pgdown":
		mg.cursor += mg.height
	case "tab":
		mg.onlyInst = !mg.onlyInst
		mg.applyFilter(true)
	case "enter":
		return mg.primary(m)
	case "ctrl+u":
		return mg.update(m)
	case "ctrl+d", "delete":
		if r, ok := mg.selected(); ok && r.isIn {
			if !r.removable {
				return m.setStatus(r.title+" is managed by Zeal; remove it there", true)
			}
			mg.confirm, mg.target = "delete", r
		}
	case "ctrl+r":
		mg.loading = true
		return tea.Batch(m.spinner.Tick, loadCatalog(m.lib, true), checkFeeds(m.lib))
	case "ctrl+a":
		mg.urlMode = true
		mg.urlInput.SetValue("")
		mg.filter.Blur()
		return mg.urlInput.Focus()
	default:
		before := mg.filter.Value()
		var cmd tea.Cmd
		mg.filter, cmd = mg.filter.Update(msg)
		if mg.filter.Value() != before {
			mg.applyFilter(false)
		}
		return cmd
	}
	mg.clamp()
	return nil
}

// primary installs the selected docset, or updates it when it can be.
func (mg *manager) primary(m *model) tea.Cmd {
	r, ok := mg.selected()
	if !ok {
		return nil
	}
	if !r.isIn {
		return mg.start(m, r.key(), "install", r.title, func() error { return m.lib.Install(r.name) })
	}
	if r.updatable || r.feedNew != "" {
		return mg.update(m)
	}
	return m.setStatus(r.title+" is up to date", false)
}

func (mg *manager) update(m *model) tea.Cmd {
	r, ok := mg.selected()
	switch {
	case !ok || !r.isIn:
		return nil
	case r.source != "":
		return mg.start(m, r.key(), "update", r.title, func() error { return m.lib.UpdateFromSource(r.id) })
	case r.updatable:
		return mg.start(m, r.key(), "update", r.title, func() error { return m.lib.Update(r.name) })
	}
	return m.setStatus(r.title+" has no update", false)
}

// start runs an install, update or removal in the background.
func (mg *manager) start(m *model, key, verb, what string, op func() error) tea.Cmd {
	if _, busy := mg.running[key]; busy {
		return nil
	}
	mg.running[key] = &transfer{}
	return tea.Batch(m.spinner.Tick, func() tea.Msg {
		return opDoneMsg{key: key, verb: verb, what: what, err: op()}
	})
}

func (mg *manager) handleConfirm(m *model, key string) tea.Cmd {
	kind, r, url := mg.confirm, mg.target, mg.pending
	mg.confirm, mg.pending = "", ""
	if key != "y" && key != "Y" {
		return m.setStatus("cancelled", false)
	}
	switch kind {
	case "delete":
		return mg.start(m, "remove:"+r.id, "remove", r.title, func() error { return m.lib.Uninstall(r.id) })
	case "trust":
		return mg.start(m, url, "install", url, func() error { _, err := m.lib.InstallFromURL(url); return err })
	}
	return nil
}

func (mg *manager) handleURLKey(m *model, msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "esc":
		mg.urlMode = false
		mg.urlInput.Blur()
		return mg.filter.Focus()
	case "enter":
		url := strings.TrimSpace(mg.urlInput.Value())
		if url == "" {
			return nil
		}
		mg.urlMode = false
		mg.urlInput.Blur()
		mg.confirm, mg.pending = "trust", url
		return mg.filter.Focus()
	}
	var cmd tea.Cmd
	mg.urlInput, cmd = mg.urlInput.Update(msg)
	return cmd
}

func (mg *manager) hints() [][2]string {
	switch {
	case mg.confirm != "":
		return [][2]string{{"y", "yes"}, {"any other key", "no"}}
	case mg.urlMode:
		return [][2]string{{"enter", "install"}, {"esc", "cancel"}}
	}
	return [][2]string{{"enter", "install/update"}, {"ctrl+u", "update"}, {"ctrl+d", "remove"},
		{"ctrl+r", "check updates"}, {"ctrl+a", "from URL"}, {"tab", "installed/all"}, {"esc", "close"}}
}

func (mg *manager) view(m *model) string {
	w, h := m.width, max(m.height-2, 5)
	inner := w - 2
	var b strings.Builder

	title := styleTitle.Render("Docsets")
	count := 0
	for _, r := range mg.rows {
		if r.isIn {
			count++
		}
	}
	scope := "all"
	if mg.onlyInst {
		scope = "installed"
	}
	title += styleMuted.Render(fmt.Sprintf("  %d installed · %d in the catalog · showing %s", count, len(mg.catalog), scope))
	if mg.loading {
		title += "  " + m.spinner.View() + styleMuted.Render(" loading the catalog…")
	}
	b.WriteString(ansi.Truncate(title, inner, "…") + "\n")

	switch {
	case mg.confirm == "delete":
		b.WriteString(styleError.Render(fmt.Sprintf("Remove %s and its files? (y/n)", mg.target.title)))
	case mg.confirm == "trust":
		b.WriteString(styleError.Render("Install from " + mg.pending + "? Docsets are HTML and run nothing here, but only install from sources you trust. (y/n)"))
	case mg.urlMode:
		mg.urlInput.Width = max(inner-8, 10)
		b.WriteString(mg.urlInput.View())
	default:
		mg.filter.Width = max(inner-12, 10)
		b.WriteString(mg.filter.View())
	}
	b.WriteString("\n" + styleMuted.Render(strings.Repeat("─", inner)))

	mg.height = max(h-2-3, 1)
	mg.clamp()
	if mg.catalogErr != "" && len(mg.rows) == 0 {
		b.WriteString("\n" + styleError.Render("The catalog could not be loaded: "+mg.catalogErr))
	}
	for i := mg.offset; i < mg.offset+mg.height && i < len(mg.shown); i++ {
		b.WriteString("\n" + mg.rowView(m, mg.rows[mg.shown[i]], inner, i == mg.cursor))
	}
	return stylePaneFocused.Width(inner).Height(h - 2).Render(b.String())
}

func (mg *manager) rowView(m *model, r mgrRow, w int, selected bool) string {
	var mark, state string
	switch t := mg.running[r.key()]; {
	case t != nil || mg.running["remove:"+r.id] != nil:
		mark = m.spinner.View()
		state = "working…"
		if t != nil && t.scan > 0 {
			state = fmt.Sprintf("web gateway scanning the download… %ds", t.scan)
		} else if t != nil && t.total > 0 {
			state = fmt.Sprintf("%3d%%  %s / %s", t.done*100/t.total, humanSize(t.done), humanSize(t.total))
		}
	case r.isIn && (r.updatable || r.feedNew != ""):
		mark = styleKey.Render("↑")
		latest := r.version
		if r.feedNew != "" {
			latest = r.feedNew
		}
		state = fmt.Sprintf("update %s → %s", orDash(r.installed), latest)
	case r.isIn:
		mark = styleOK.Render("●")
		state = "installed " + r.installed
		if r.source != "" {
			state += " · from URL"
		}
	default:
		mark = styleMuted.Render("○")
		state = r.version
		if r.size > 0 {
			state += "  " + humanSize(r.size)
		}
	}
	stateW := min(48, w/2)
	state = ansi.Truncate(state, stateW, "…")
	titleW := max(w-4-stateW, 5)
	title := ansi.Truncate(r.title, titleW, "…")
	text := " " + title + strings.Repeat(" ", max(titleW-lipgloss.Width(title), 0)) + " " +
		strings.Repeat(" ", max(stateW-lipgloss.Width(state), 0)) + state
	if selected {
		return mark + styleSelected.Render(text)
	}
	return mark + styleText.Render(text)
}

func orDash(s string) string {
	if s == "" {
		return "?"
	}
	return s
}

func humanSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}
