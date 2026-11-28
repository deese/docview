package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/charmbracelet/x/term"

	"docview/internal/core"
	"docview/internal/search"
	"docview/internal/termdoc"
)

// defaultPrintWidth is the text width of -p when stdout is not a terminal.
const defaultPrintWidth = 100

// errNoMatch is returned when a query finds nothing.
var errNoMatch = errors.New("no match")

// listMatches prints the matches of query as a table.
func listMatches(lib *core.Library, query string, limit int) error {
	if query == "" {
		return listDocsets(lib)
	}
	results := lib.Search(query, limit)
	if len(results) == 0 {
		return errNoMatch
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	for _, r := range results {
		fmt.Fprintf(w, "%s\t%s\t%s\n", r.Name, r.Type, r.Docset)
	}
	return w.Flush()
}

// listDocsets prints the installed docsets and their scope prefixes.
func listDocsets(lib *core.Library) error {
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	for _, d := range lib.Docsets() {
		fmt.Fprintf(w, "%s\t%d entries\t%s\n", d.Title, d.Entries, strings.Join(d.Keywords, ", "))
	}
	return w.Flush()
}

// printMatch renders the best match of query to stdout. The page is styled
// when stdout is a terminal and plain text otherwise.
func printMatch(lib *core.Library, query string, rawHTML, markdown bool, width int) error {
	if query == "" {
		return errors.New("-p needs a query")
	}
	results := lib.Search(query, 1)
	if len(results) == 0 {
		return errNoMatch
	}
	best := results[0]
	data, err := lib.Read(best.DocsetID, best.Path)
	if err != nil {
		return err
	}
	if rawHTML {
		_, err = os.Stdout.Write(data)
		return err
	}
	if markdown {
		_, anchor, _ := strings.Cut(best.Path, "#")
		md, err := termdoc.Markdown(data, anchor)
		if err != nil {
			return err
		}
		_, err = io.WriteString(os.Stdout, md)
		return err
	}

	tty := term.IsTerminal(os.Stdout.Fd())
	if width <= 0 {
		width = defaultPrintWidth
		if tty {
			if w, _, err := term.GetSize(os.Stdout.Fd()); err == nil && w > 0 {
				width = w
			}
		}
	}
	style := termdoc.StylePlain
	if tty {
		style = termdoc.DetectStyle()
	}
	page, err := termdoc.Render(data, termdoc.Options{Width: width, Style: style})
	if err != nil {
		return err
	}
	start := 0
	if _, anchor, ok := strings.Cut(best.Path, "#"); ok {
		start = page.AnchorLine(anchor)
	}
	_, err = fmt.Fprintln(os.Stdout, strings.Join(page.Lines[start:], "\n"))
	return err
}

// bestExact reports whether the top result names exactly what was asked for,
// so it can be opened without showing the list.
func bestExact(query string, results []search.Result) bool {
	if len(results) == 0 {
		return false
	}
	if len(results) == 1 {
		return true
	}
	// The query may carry "prefix:" and "type:" scopes, or be a name with
	// colons ("std::vec"): try it whole and without one or two leading parts.
	name := strings.ToLower(results[0].Name)
	rest := strings.ToLower(strings.ReplaceAll(query, " ", ""))
	for range 3 {
		if rest == name {
			return true
		}
		_, after, ok := strings.Cut(rest, ":")
		if !ok {
			break
		}
		rest = after
	}
	return false
}
