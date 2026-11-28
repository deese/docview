package main

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// pickerItem is an entry of a picker: a heading of the outline or a link.
type pickerItem struct {
	label  string
	detail string // dimmed, after the label
	indent int    // nesting level
	line   int    // page line (outline) or link index
	link   bool
}

// picker is a filterable list shown in place of the page.
type picker struct {
	title  string
	input  textinput.Model
	items  []pickerItem
	shown  []int // indexes of the items matching the filter
	cursor int   // position in shown
	offset int
	height int // rows visible at the last render
	closed bool
}

func newPicker(title string, items []pickerItem) *picker {
	in := textinput.New()
	in.Prompt = "filter › "
	in.PromptStyle = styleKey
	in.Focus()
	p := &picker{title: title, input: in, items: items, height: 10}
	p.filter()
	return p
}

// filter keeps the items whose label or detail contains every word typed.
func (p *picker) filter() {
	words := strings.Fields(strings.ToLower(p.input.Value()))
	p.shown = p.shown[:0]
	for i, it := range p.items {
		text := strings.ToLower(it.label + " " + it.detail)
		ok := true
		for _, w := range words {
			if !strings.Contains(text, w) {
				ok = false
				break
			}
		}
		if ok {
			p.shown = append(p.shown, i)
		}
	}
	p.cursor = 0
	p.clamp()
}

func (p *picker) clamp() {
	p.cursor = min(max(p.cursor, 0), max(len(p.shown)-1, 0))
	if p.cursor < p.offset {
		p.offset = p.cursor
	}
	if p.cursor >= p.offset+p.height {
		p.offset = p.cursor - p.height + 1
	}
}

// handleKey updates the picker. chosen is true when Enter picked item.
func (p *picker) handleKey(msg tea.KeyMsg) (item pickerItem, chosen bool, cmd tea.Cmd) {
	switch msg.String() {
	case "esc":
		p.closed = true
		return item, false, nil
	case "enter":
		p.closed = true
		if len(p.shown) == 0 {
			return item, false, nil
		}
		return p.items[p.shown[p.cursor]], true, nil
	case "up", "ctrl+p":
		p.cursor--
	case "down", "ctrl+n":
		p.cursor++
	case "pgup":
		p.cursor -= p.height
	case "pgdown":
		p.cursor += p.height
	case "home":
		p.cursor = 0
	case "end":
		p.cursor = len(p.shown) - 1
	default:
		before := p.input.Value()
		p.input, cmd = p.input.Update(msg)
		if p.input.Value() != before {
			p.filter()
		}
		return item, false, cmd
	}
	p.clamp()
	return item, false, nil
}

func (p *picker) view(w, h int) string {
	p.height = max(h-3, 1)
	p.clamp()
	var b strings.Builder
	title := styleTitle.Render(p.title) + styleMuted.Render("  "+strconv.Itoa(len(p.shown))+"/"+strconv.Itoa(len(p.items)))
	b.WriteString(title + "\n")
	p.input.Width = max(w-12, 5)
	b.WriteString(ansi.Truncate(p.input.View(), w, "") + "\n")
	b.WriteString(styleMuted.Render(strings.Repeat("─", w)))
	for i := p.offset; i < p.offset+p.height; i++ {
		b.WriteByte('\n')
		if i >= len(p.shown) {
			continue
		}
		it := p.items[p.shown[i]]
		label := strings.Repeat("  ", it.indent) + it.label
		line := " " + label
		if it.detail != "" && it.detail != it.label {
			line += "  " + styleMuted.Render(it.detail)
		}
		line = ansi.Truncate(line, w-1, "…")
		if i == p.cursor {
			pad := strings.Repeat(" ", max(w-lipgloss.Width(line), 0))
			line = styleSelected.Render(ansi.Strip(line) + pad)
		} else {
			line = styleText.Render(line)
		}
		b.WriteString(line)
	}
	return b.String()
}

// helpView lists every key.
func helpView(w, h int) string {
	sections := []struct {
		title string
		keys  [][2]string
	}{
		{"Search", [][2]string{
			{"type", "search every docset; py:split scopes, py:class:Session also by type"},
			{"↑ ↓  pgup pgdn", "move through the results"},
			{"enter", "open the result (browse: go into the docset or type)"},
			{"← / backspace", "browse: go up a level (with an empty search)"},
			{"esc", "clear the search, then back to the page"},
			{"tab", "go to the page"},
		}},
		{"Page", [][2]string{
			{"j k  ↑ ↓", "scroll a line"},
			{"space b  pgdn pgup", "scroll a page"},
			{"d u", "scroll half a page"},
			{"g G", "top, bottom"},
			{"← →  h l", "scroll sideways (wide tables and code)"},
			{"/  n N", "find in the page, next and previous match"},
			{"o", "outline: jump to a section"},
			{"f", "links: follow one (web links open in the browser)"},
			{"[ ]  backspace", "back and forward"},
			{"r", "render again"},
			{"tab s  ctrl+k", "back to the search (ctrl+k clears it)"},
		}},
		{"Anywhere", [][2]string{
			{"F2  ctrl+o", "install, update and remove docsets"},
			{"q  ctrl+c", "quit (q only from the page)"},
		}},
	}
	var b strings.Builder
	b.WriteString(styleTitle.Render("Keys") + styleMuted.Render("  (any key closes)") + "\n")
	for _, s := range sections {
		b.WriteString("\n" + styleTitle.Render(s.title) + "\n")
		for _, k := range s.keys {
			key := styleKey.Render(padRight(k[0], 20))
			b.WriteString(ansi.Truncate(" "+key+styleText.Render(k[1]), w, "…") + "\n")
		}
	}
	return lipgloss.NewStyle().MaxHeight(h).Render(b.String())
}

func padRight(s string, w int) string {
	return s + strings.Repeat(" ", max(w-lipgloss.Width(s), 1))
}
