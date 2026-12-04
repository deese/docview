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
func listMatches(lib *core.Library, query string, limit int, asJSON bool) error {
	if query == "" {
		if asJSON {
			return writeJSON(os.Stdout, lib.Docsets())
		}
		return listDocsets(lib)
	}
	results := lib.Search(query, limit)
	if asJSON {
		if err := writeJSON(os.Stdout, listEntries(results)); err != nil {
			return err
		}
	}
	if len(results) == 0 {
		return errNoMatch
	}
	if asJSON {
		return nil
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

// printOptions is what -p prints and how.
type printOptions struct {
	query    string
	ref      string // an exact page ("<docset id>/<path>"), instead of the best match of query
	rawHTML  bool
	markdown bool
	outline  bool   // only the headings of the page (Markdown)
	section  string // only the section under this heading (Markdown)
	maxChars int    // cut the Markdown output to this many characters; 0 means no limit
	width    int
}

// printMatch renders the best match of query (or the page ref names) to stdout.
// The page is styled when stdout is a terminal and plain text otherwise;
// -outline, -section and -max always print Markdown.
func printMatch(lib *core.Library, o printOptions) error {
	var docsetID, path string
	if o.ref != "" {
		var err error
		if docsetID, path, err = splitRef(o.ref); err != nil {
			return err
		}
	} else {
		if o.query == "" {
			return errors.New("-p needs a query")
		}
		results := lib.Search(o.query, 1)
		if len(results) == 0 {
			return errNoMatch
		}
		docsetID, path = results[0].DocsetID, results[0].Path
	}
	data, err := lib.Read(docsetID, path)
	if err != nil {
		return err
	}
	if o.rawHTML {
		_, err = os.Stdout.Write(data)
		return err
	}
	if o.markdown || o.outline || o.section != "" || o.maxChars > 0 {
		// A page starts at its anchor, except to look for headings: those are on the whole page.
		_, anchor, _ := strings.Cut(path, "#")
		if o.outline || o.section != "" {
			anchor = ""
		}
		md, err := termdoc.Markdown(data, anchor)
		if err != nil {
			return err
		}
		switch {
		case o.outline:
			md = outlineOf(md)
		case o.section != "":
			if md, err = sectionOf(md, o.section); err != nil {
				return err
			}
		}
		_, err = io.WriteString(os.Stdout, truncate(md, o.maxChars))
		return err
	}
	width := o.width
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
	if _, anchor, ok := strings.Cut(path, "#"); ok {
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
