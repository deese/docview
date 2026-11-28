package termdoc

import (
	"strings"
	"testing"
)

const samplePage = `<html><head><title>Sample page</title><style>p{}</style><script>alert(1)</script></head>
<body>
<div class="sphinxsidebar" role="navigation"><h3>Table of Contents</h3></div>
<nav>Previous | Next</nav>
<h1 id="top">Sample<a class="headerlink" href="#top">¶</a></h1>
<p>Intro with a <a href="other.html#frag">link to other</a> and <a href="https://example.com">a site</a>.</p>
<div hidden>secret hidden text</div>
<h2>Section two</h2>
<table id="tbl"><tr id="row1"><td>cell one</td><td>cell two</td></tr></table>
<ul id="list"><li>first item</li></ul>
<pre id="code">x = 1
y = 2</pre>
<p><a name="//apple_ref/cpp/Function/split" class="dashAnchor"></a>split goes here</p>
<img src="x.png" alt="diagram">
<h3 id="last">Last</h3>
</body></html>`

func render(t *testing.T) *Page {
	t.Helper()
	p, err := Render([]byte(samplePage), Options{Width: 80, Style: StylePlain})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// lineWith is the first line containing text, or -1.
func lineWith(p *Page, text string) int {
	for i, l := range p.Plain {
		if strings.Contains(l, text) {
			return i
		}
	}
	return -1
}

func TestRenderCleansUp(t *testing.T) {
	p := render(t)
	text := strings.Join(p.Plain, "\n")
	if p.Title != "Sample page" {
		t.Errorf("title = %q", p.Title)
	}
	for _, gone := range []string{"alert", "secret hidden", "p{}", "Table of Contents", "Previous", "¶", "\uE000", "\uE002", "\uE004"} {
		if strings.Contains(text, gone) {
			t.Errorf("%q must not be in the output:\n%s", gone, text)
		}
	}
	for _, kept := range []string{"cell one", "first item", "x = 1", "[diagram]", "link to other"} {
		if !strings.Contains(text, kept) {
			t.Errorf("%q missing from the output:\n%s", kept, text)
		}
	}
	if strings.Contains(text, "example.com") {
		t.Errorf("link URLs must not be printed:\n%s", text)
	}
}

func TestRenderFindsAnchorsLinksAndHeadings(t *testing.T) {
	p := render(t)
	cases := map[string]string{
		"top":                            "Sample",
		"last":                           "Last",
		"tbl":                            "cell one",
		"row1":                           "cell one",
		"list":                           "first item",
		"code":                           "x = 1",
		"//apple_ref/cpp/Function/split": "split goes here",
		"%2F%2Fapple_ref%2Fcpp%2FFunction%2Fsplit": "split goes here",
	}
	for anchor, text := range cases {
		want := lineWith(p, text)
		got := p.AnchorLine(anchor)
		// A table, list or code block is marked just before it.
		if got != want && got != want-1 && got != want-2 {
			t.Errorf("anchor %q on line %d, want about %d (%q)\n%s", anchor, got, want, text, strings.Join(p.Plain, "\n"))
		}
	}
	if p.AnchorLine("missing") != 0 {
		t.Error("an unknown anchor must give the top of the page")
	}

	var hrefs []string
	for _, l := range p.Links {
		hrefs = append(hrefs, l.Href)
	}
	if got := strings.Join(hrefs, " "); got != "other.html#frag https://example.com" {
		t.Errorf("links = %q", got)
	}
	if l := p.Links[0]; l.Text != "link to other" || l.Line != lineWith(p, "link to other") {
		t.Errorf("link = %+v", l)
	}

	var titles []string
	for _, h := range p.Headings {
		titles = append(titles, h.Text)
		if h.Line != lineWith(p, h.Text) {
			t.Errorf("heading %q on line %d, want %d", h.Text, h.Line, lineWith(p, h.Text))
		}
	}
	if got := strings.Join(titles, "|"); got != "Sample|Section two|Last" {
		t.Errorf("headings = %q", got)
	}
}

func TestRenderCollapsesBlankLines(t *testing.T) {
	p := render(t)
	for i := 1; i < len(p.Plain); i++ {
		if p.Plain[i] == "" && p.Plain[i-1] == "" {
			t.Fatalf("two blank lines at %d:\n%s", i, strings.Join(p.Plain, "\n"))
		}
	}
	if p.Plain[0] == "" {
		t.Error("the page must not start with a blank line")
	}
}

func TestRenderBoxesCode(t *testing.T) {
	p, err := Render([]byte(samplePage), Options{Width: 60, Style: StyleDark})
	if err != nil {
		t.Fatal(err)
	}
	i := lineWith(p, "x = 1")
	if i < 1 || !strings.HasPrefix(strings.TrimSpace(p.Plain[i]), "│ x = 1") ||
		!strings.Contains(p.Plain[i-1], "╭") || !strings.Contains(p.Plain[i+2], "╰") {
		t.Errorf("the code block must be boxed:\n%s", strings.Join(p.Plain, "\n"))
	}
	if strings.ContainsAny(strings.Join(p.Plain, ""), codeStart+codeEnd) {
		t.Error("the code markers must be removed")
	}
	if plain := render(t); strings.Contains(strings.Join(plain.Plain, ""), "╭") {
		t.Error("plain text must not be boxed")
	}
}

func TestMarkdown(t *testing.T) {
	md, err := Markdown([]byte(samplePage), "")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# Sample", "[link to other](other.html#frag)", "(https://example.com)", "x = 1\ny = 2"} {
		if !strings.Contains(md, want) {
			t.Errorf("%q missing from the Markdown:\n%s", want, md)
		}
	}
	if strings.ContainsAny(md, ""+codeStart+codeEnd) || strings.Contains(md, "\n\n\n") {
		t.Errorf("markers or runs of blank lines left:\n%s", md)
	}
	from, _ := Markdown([]byte(samplePage), "last")
	if !strings.HasPrefix(from, "### Last") {
		t.Errorf("must start at the anchor:\n%s", from)
	}
}
