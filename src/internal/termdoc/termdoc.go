// Package termdoc renders documentation pages (HTML) as styled terminal text.
//
// The page is cleaned up, converted to Markdown and rendered with Glamour.
// Anchors, links and headings would be lost on the way, so before the
// conversion they are tagged with invisible markers (Private Use Area
// characters around a number); after rendering, the markers are located to
// learn on which line each one ended up, and removed.
package termdoc

import (
	"bytes"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	htmltomarkdown "github.com/JohannesKaufmann/html-to-markdown/v2/converter"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/base"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/commonmark"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/table"
	"github.com/charmbracelet/glamour"
	"github.com/charmbracelet/glamour/ansi"
	"github.com/charmbracelet/glamour/styles"
	"github.com/charmbracelet/lipgloss"
	xansi "github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Style is the color scheme a page is rendered with.
type Style int

// The available styles.
const (
	StyleDark  Style = iota
	StyleLight       // for terminals with a light background
	StylePlain       // no colors or attributes, for files and pipes
)

const (
	minWidth       = 20 // keeps the renderer usable in a very narrow pane
	documentMargin = 1  // left and right margin of the rendered page
)

// Options control the rendering.
type Options struct {
	Width int // text width in cells, margins included
	Style Style
}

// Link is a hyperlink of the page.
type Link struct {
	Text string
	Href string // as written in the page; may be relative or an anchor
	Line int    // line where its text ends up
}

// Heading is a section title of the page.
type Heading struct {
	Level int
	Text  string
	Line  int
}

// Page is a rendered documentation page.
type Page struct {
	Title    string
	Lines    []string // styled lines, without a trailing newline
	Plain    []string // the same lines without escape codes, for searching
	Links    []Link
	Headings []Heading
	anchors  map[string]int // anchor name -> line
}

// The markers wrap a number: an anchor, link or heading index.
const (
	anchorOpen, anchorClose   = '\uE000', '\uE001'
	linkOpen, linkClose       = '\uE002', '\uE003'
	headingOpen, headingClose = '\uE004', '\uE005'
	markerOpeners             = "\uE000\uE002\uE004"
	// A code block lies between these two, each on a line of its own.
	codeStart, codeEnd = "\uE006", "\uE007"
)

var markerRe = regexp.MustCompile(`[\x{E000}\x{E002}\x{E004}][0-9]+[\x{E001}\x{E003}\x{E005}]`)

// emptyLinkRe is a Markdown link with no text, which shows as nothing.
var emptyLinkRe = regexp.MustCompile(`\[\s*\]\([^)]*\)`)

func marker(open, close rune, n int) string {
	return string(open) + strconv.Itoa(n) + string(close)
}

// DetectStyle picks the dark or light style from the terminal's background.
// It queries the terminal, so call it before a full-screen program starts.
func DetectStyle() Style {
	if lipgloss.HasDarkBackground() {
		return StyleDark
	}
	return StyleLight
}

// Render turns an HTML page into terminal lines.
func Render(page []byte, opts Options) (*Page, error) {
	doc, err := html.Parse(bytes.NewReader(page))
	if err != nil {
		return nil, fmt.Errorf("parse page: %w", err)
	}
	t := &tagger{}
	title := t.prepare(doc)
	md, err := toMarkdown(doc)
	if err != nil {
		return nil, err
	}

	width := max(opts.Width, minWidth)
	r, err := glamour.NewTermRenderer(
		glamour.WithStyles(styleConfig(opts.Style)),
		glamour.WithWordWrap(width-2*documentMargin),
		glamour.WithColorProfile(colorProfile(opts.Style)),
	)
	if err != nil {
		return nil, err
	}
	out, err := r.RenderBytes(md)
	if err != nil {
		return nil, fmt.Errorf("render page: %w", err)
	}
	return t.finish(title, boxCode(string(out), width, opts.Style), opts.Style), nil
}

// Markdown is the page cleaned up and converted to Markdown, with its links
// as written, for another renderer (glow). Given an anchor the page has, it
// starts at the line that anchor ends up on.
func Markdown(page []byte, anchor string) (string, error) {
	doc, err := html.Parse(bytes.NewReader(page))
	if err != nil {
		return "", fmt.Errorf("parse page: %w", err)
	}
	t := &tagger{keepLinks: true}
	t.prepare(doc)
	out, err := toMarkdown(doc)
	if err != nil {
		return "", err
	}
	md := string(out)
	if anchor != "" {
		if decoded, err := url.PathUnescape(anchor); err == nil {
			anchor = decoded
		}
		md = fromAnchor(t, md, anchor)
	}
	// The markers are dropped, and with them the blank lines they leave,
	// except inside code, where blank lines are part of it.
	var b strings.Builder
	prevBlank, inCode := true, false
	unmark := strings.NewReplacer(codeStart, "", codeEnd, "")
	for line := range strings.SplitSeq(md, "\n") {
		line = unmark.Replace(markerRe.ReplaceAllString(line, ""))
		if !inCode {
			line = emptyLinkRe.ReplaceAllString(line, "") // the icons next to headings
		}
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			inCode = !inCode
		}
		blank := strings.TrimSpace(line) == ""
		if blank && prevBlank && !inCode {
			continue
		}
		prevBlank = blank
		b.WriteString(line + "\n")
	}
	return b.String(), nil
}

// fromAnchor cuts md before the line that holds the marker of anchor, or
// returns it whole.
func fromAnchor(t *tagger, md, anchor string) string {
	for i, names := range t.anchors {
		for _, name := range names {
			if name != anchor {
				continue
			}
			if at := strings.Index(md, marker(anchorOpen, anchorClose, i)); at >= 0 {
				return md[strings.LastIndex(md[:at], "\n")+1:]
			}
		}
	}
	return md
}

// toMarkdown converts the cleaned-up document.
func toMarkdown(doc *html.Node) ([]byte, error) {
	conv := htmltomarkdown.NewConverter(htmltomarkdown.WithPlugins(
		base.NewBasePlugin(),
		commonmark.NewCommonmarkPlugin(),
		table.NewTablePlugin(),
	))
	md, err := conv.ConvertNode(doc)
	if err != nil {
		return nil, fmt.Errorf("convert page: %w", err)
	}
	return md, nil
}

// AnchorLine is the line an anchor ("#name", given without the "#") is on,
// or 0 when the page has no such anchor.
func (p *Page) AnchorLine(name string) int {
	if line, ok := p.anchors[name]; ok {
		return line
	}
	if decoded, err := url.PathUnescape(name); err == nil {
		if line, ok := p.anchors[decoded]; ok {
			return line
		}
	}
	return 0
}

// tagger marks anchors, links and headings in the HTML and finds the markers
// again in the rendered text.
type tagger struct {
	anchors   [][]string // marker index -> anchor names
	links     []Link
	headings  []Heading
	keepLinks bool // leave the hrefs as they are (Markdown output)
}

// finish splits the rendered output into lines, records where each marker
// ended up and removes the markers. Runs of blank lines, many of them left by
// markers that stood alone, are reduced to one. Plain text loses the padding
// Glamour adds to the right.
func (t *tagger) finish(title string, lines []string, style Style) *Page {
	p := &Page{Title: title, anchors: map[string]int{}}
	prevBlank := true // also drops blank lines at the top
	for _, line := range lines {
		i := len(p.Lines) // markers on a dropped line belong to the next one kept
		if strings.ContainsAny(line, markerOpeners) {
			line = markerRe.ReplaceAllStringFunc(line, func(m string) string {
				t.record(p, m, i)
				return ""
			})
		}
		plain := strings.TrimRight(xansi.Strip(line), " ")
		blank := plain == ""
		if blank && prevBlank {
			continue
		}
		prevBlank = blank
		if style == StylePlain {
			line = plain
		}
		p.Lines = append(p.Lines, line)
		p.Plain = append(p.Plain, plain)
	}
	if n := len(p.Lines); n > 0 && p.Plain[n-1] == "" {
		p.Lines, p.Plain = p.Lines[:n-1], p.Plain[:n-1]
	}
	clampLines(p)
	for _, h := range t.headings {
		if h.Line >= 0 {
			h.Text = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(p.Plain[h.Line]), "#"))
			p.Headings = append(p.Headings, h)
		}
	}
	p.Links = t.links
	for i := range p.Links {
		p.Links[i].Line = min(p.Links[i].Line, max(len(p.Lines)-1, 0))
	}
	return p
}

// clampLines keeps every recorded line inside the page: a marker on a blank
// line dropped at the end points past it.
func clampLines(p *Page) {
	last := max(len(p.Lines)-1, 0)
	for name, line := range p.anchors {
		p.anchors[name] = min(line, last)
	}
}

// record notes that marker m is on line i.
func (t *tagger) record(p *Page, m string, i int) {
	runes := []rune(m)
	n, err := strconv.Atoi(string(runes[1 : len(runes)-1]))
	if err != nil {
		return
	}
	switch runes[0] {
	case anchorOpen:
		if n < len(t.anchors) {
			for _, name := range t.anchors[n] {
				if _, seen := p.anchors[name]; !seen {
					p.anchors[name] = i
				}
			}
		}
	case linkOpen:
		if n < len(t.links) {
			t.links[n].Line = i
		}
	case headingOpen:
		if n < len(t.headings) && t.headings[n].Line < 0 {
			t.headings[n].Line = i
		}
	}
}

// dropped are elements with nothing to read.
var dropped = map[atom.Atom]bool{
	atom.Head: true, atom.Script: true, atom.Style: true, atom.Noscript: true, atom.Template: true,
	atom.Iframe: true, atom.Object: true, atom.Embed: true, atom.Svg: true, atom.Canvas: true,
	atom.Form: true, atom.Input: true, atom.Button: true, atom.Select: true, atom.Textarea: true,
	atom.Link: true, atom.Meta: true,
}

var codeBorder = map[bool]lipgloss.Style{
	true:  lipgloss.NewStyle().Foreground(lipgloss.Color("#5FAF5F")), // dark background
	false: lipgloss.NewStyle().Foreground(lipgloss.Color("#2E7D32")),
}

// boxCode splits the rendered output into lines and draws a rounded border
// around each code block, between its codeStart and codeEnd markers, like the
// boxes the pages show in a browser. The markers are removed; plain text gets
// no box.
func boxCode(out string, width int, style Style) []string {
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	result := make([]string, 0, len(lines))
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if !strings.Contains(line, codeStart) {
			result = append(result, strings.ReplaceAll(line, codeEnd, ""))
			continue
		}
		result = append(result, strings.ReplaceAll(line, codeStart, ""))
		end := i + 1
		for end < len(lines) && !strings.Contains(lines[end], codeEnd) {
			end++
		}
		if style == StylePlain || end == len(lines) {
			continue
		}
		result = append(result, codeBox(lines[i+1:end], width, codeBorder[style == StyleDark])...)
		i = end - 1 // the line with codeEnd is handled as any other
	}
	return result
}

// codeBox draws the border around the lines of one code block, which Glamour
// indents and pads with spaces. The box fills the page width, or is as wide as
// the longest line.
func codeBox(block []string, width int, border lipgloss.Style) []string {
	blank := func(l string) bool { return strings.TrimSpace(xansi.Strip(l)) == "" }
	for len(block) > 0 && blank(block[0]) {
		block = block[1:]
	}
	for len(block) > 0 && blank(block[len(block)-1]) {
		block = block[:len(block)-1]
	}
	if len(block) == 0 {
		return nil
	}
	indent := width
	for _, l := range block {
		if plain := xansi.Strip(l); !blank(l) {
			indent = min(indent, len(plain)-len(strings.TrimLeft(plain, " ")))
		}
	}
	left := max(indent-2, 0) // the border and a space take the place of the indent
	inner := width - documentMargin - left - 4
	for _, l := range block {
		inner = max(inner, xansi.StringWidth(strings.TrimRight(xansi.Strip(xansi.TruncateLeft(l, indent, "")), " ")))
	}
	pad := strings.Repeat(" ", left)
	boxed := make([]string, 0, len(block)+2)
	boxed = append(boxed, pad+border.Render("╭"+strings.Repeat("─", inner+2)+"╮"))
	for _, l := range block {
		code := xansi.Truncate(xansi.TruncateLeft(l, indent, ""), inner, "")
		code += strings.Repeat(" ", inner-xansi.StringWidth(code))
		boxed = append(boxed, pad+border.Render("│")+" "+code+" "+border.Render("│"))
	}
	return append(boxed, pad+border.Render("╰"+strings.Repeat("─", inner+2)+"╯"))
}

// textless elements cannot hold a text marker: one inside a table row or a
// list would break the Markdown structure.
var textless = map[atom.Atom]bool{
	atom.Table: true, atom.Thead: true, atom.Tbody: true, atom.Tfoot: true, atom.Tr: true,
	atom.Colgroup: true, atom.Col: true, atom.Ul: true, atom.Ol: true, atom.Dl: true,
}

var headingLevel = map[atom.Atom]int{
	atom.H1: 1, atom.H2: 2, atom.H3: 3, atom.H4: 4, atom.H5: 5, atom.H6: 6,
}

// prepare cleans the document up and inserts the markers. It returns the
// page title.
func (t *tagger) prepare(doc *html.Node) string {
	title := findTitle(doc)
	var pending []string // anchors waiting for an element that can hold a marker
	var walk func(n *html.Node, inPre bool)
	walk = func(n *html.Node, inPre bool) {
		for c := n.FirstChild; c != nil; {
			next := c.NextSibling
			switch {
			case c.Type != html.ElementNode:
			case dropped[c.DataAtom] || hidden(c) || chrome(c):
				n.RemoveChild(c)
			case c.DataAtom == atom.Img:
				replaceImage(n, c)
			default:
				pending = t.tagAnchors(n, c, inPre, pending)
				if c.DataAtom == atom.Pre && !inPre && !textless[n.DataAtom] {
					n.InsertBefore(textNode(codeStart), c)
					n.InsertBefore(textNode(codeEnd), next)
				}
				t.tagElement(c, inPre)
				walk(c, inPre || c.DataAtom == atom.Pre)
			}
			c = next
		}
	}
	walk(doc, false)
	return title
}

// tagAnchors gives element c (a child of n) a marker for its anchors and those
// still pending. An element that can hold text gets the marker as its first
// child; a table, list or code block gets it just before itself, unless it sits
// where no text may go, in which case the next element that can holds it. It
// returns the anchors still pending.
func (t *tagger) tagAnchors(n, c *html.Node, inPre bool, pending []string) []string {
	names := anchorNames(c)
	switch {
	case inPre:
		// A marker inside a code block would show as text.
	case !textless[c.DataAtom] && c.DataAtom != atom.Pre:
		if all := append(pending, names...); len(all) > 0 {
			c.InsertBefore(t.anchorText(all), c.FirstChild)
			pending = nil
		}
	case len(names) > 0 && !textless[n.DataAtom]:
		n.InsertBefore(t.anchorText(names), c)
	default:
		pending = append(pending, names...)
	}
	return pending
}

// tagElement marks headings and links, and the language of code blocks.
func (t *tagger) tagElement(c *html.Node, inPre bool) {
	if c.DataAtom == atom.Pre {
		markCodeLanguage(c)
	}
	if inPre {
		return
	}
	if level, ok := headingLevel[c.DataAtom]; ok {
		t.headings = append(t.headings, Heading{Level: level, Line: -1})
		c.InsertBefore(textNode(marker(headingOpen, headingClose, len(t.headings)-1)), c.FirstChild)
	}
	if c.DataAtom == atom.A {
		if href := attr(c, "href"); href != "" {
			t.links = append(t.links, Link{Text: strings.Join(strings.Fields(textOf(c)), " "), Href: href, Line: -1})
			if !t.keepLinks {
				setAttr(c, "href", "#") // Glamour prints no URL for a bare "#"
			}
			c.AppendChild(textNode(marker(linkOpen, linkClose, len(t.links)-1)))
		}
	}
}

// anchorText is a text node carrying a marker for names.
func (t *tagger) anchorText(names []string) *html.Node {
	t.anchors = append(t.anchors, names)
	return textNode(marker(anchorOpen, anchorClose, len(t.anchors)-1))
}

// findTitle is the text of the page's <title>, or "".
func findTitle(n *html.Node) string {
	if n.Type == html.ElementNode && n.DataAtom == atom.Title {
		return strings.Join(strings.Fields(textOf(n)), " ")
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if title := findTitle(c); title != "" {
			return title
		}
	}
	return ""
}

// anchorNames are the fragment names that lead to n.
func anchorNames(n *html.Node) []string {
	var names []string
	if id := attr(n, "id"); id != "" {
		names = append(names, id)
	}
	if n.DataAtom == atom.A {
		if name := attr(n, "name"); name != "" {
			names = append(names, name)
		}
	}
	return names
}

// hidden reports whether an element is not meant to be shown.
func hidden(n *html.Node) bool {
	if _, ok := attrOK(n, "hidden"); ok {
		return true
	}
	style := strings.ReplaceAll(strings.ToLower(attr(n, "style")), " ", "")
	return strings.Contains(style, "display:none")
}

// chrome reports whether an element is site navigation rather than content:
// the sidebar and the previous/next bars of Sphinx pages, and the "¶" links
// next to headings.
func chrome(n *html.Node) bool {
	if n.DataAtom == atom.Nav || strings.EqualFold(attr(n, "role"), "navigation") {
		return true
	}
	if n.DataAtom == atom.A && strings.TrimSpace(textOf(n)) == "¶" {
		return true
	}
	for class := range strings.FieldsSeq(attr(n, "class")) {
		switch class {
		case "sphinxsidebar", "headerlink":
			return true
		}
	}
	return false
}

// replaceImage puts an image's alternative text in its place, or drops it.
func replaceImage(parent, img *html.Node) {
	if alt := strings.TrimSpace(attr(img, "alt")); alt != "" {
		parent.InsertBefore(textNode("["+alt+"]"), img)
	}
	parent.RemoveChild(img)
}

// markCodeLanguage gives a code block the language of the highlighting
// wrapper Sphinx puts around it ("highlight-python3"), so it is colored.
func markCodeLanguage(pre *html.Node) {
	if strings.Contains(attr(pre, "class"), "language-") {
		return
	}
	for n := pre.Parent; n != nil && n.Type == html.ElementNode; n = n.Parent {
		for class := range strings.FieldsSeq(attr(n, "class")) {
			if lang, ok := strings.CutPrefix(class, "highlight-"); ok && lang != "default" {
				setAttr(pre, "class", strings.TrimSpace(attr(pre, "class")+" language-"+lang))
				return
			}
		}
	}
}

func textNode(s string) *html.Node { return &html.Node{Type: html.TextNode, Data: s} }

func attrOK(n *html.Node, key string) (string, bool) {
	for _, a := range n.Attr {
		if a.Namespace == "" && strings.EqualFold(a.Key, key) {
			return a.Val, true
		}
	}
	return "", false
}

func attr(n *html.Node, key string) string {
	v, _ := attrOK(n, key)
	return v
}

func setAttr(n *html.Node, key, val string) {
	for i, a := range n.Attr {
		if a.Namespace == "" && strings.EqualFold(a.Key, key) {
			n.Attr[i].Val = val
			return
		}
	}
	n.Attr = append(n.Attr, html.Attribute{Key: key, Val: val})
}

// textOf is the text content of n.
func textOf(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return b.String()
}

// styleConfig is Glamour's style for s, with a narrower margin and underlined
// links (their URL is not printed).
func styleConfig(s Style) ansi.StyleConfig {
	var cfg ansi.StyleConfig
	switch s {
	case StyleLight:
		cfg = styles.LightStyleConfig
	case StylePlain:
		cfg = styles.ASCIIStyleConfig
	default:
		cfg = styles.DarkStyleConfig
	}
	margin := uint(documentMargin)
	cfg.Document.Margin = &margin
	if cfg.CodeBlock.Chroma != nil {
		// The code blocks get a border instead of a background that covers
		// only the text, not the whole box.
		chroma := *cfg.CodeBlock.Chroma
		chroma.Background.BackgroundColor = nil
		cfg.CodeBlock.Chroma = &chroma
	}
	if s != StylePlain {
		underline := true
		cfg.LinkText.Underline = &underline
	}
	return cfg
}

// colorProfile is the color depth to render with: none for plain text, else
// what the terminal supports.
func colorProfile(s Style) termenv.Profile {
	if s == StylePlain {
		return termenv.Ascii
	}
	return lipgloss.ColorProfile()
}
