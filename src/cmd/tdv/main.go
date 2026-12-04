// Command tdv is the terminal interface of docview: it searches and reads the
// same Dash docsets as the desktop app.
//
//	tdv                      open the browser
//	tdv aws_lambda_function  open the best match (or the results to choose from)
//	tdv -p py:str.split      print the best match to stdout
//	tdv -p -md py:str.split  print it as Markdown (| glow -p)
//	tdv -l tf:lambda         list the matches
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/charmbracelet/x/term"

	"docview/internal/catalog"
	"docview/internal/core"
	"docview/internal/settings"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "tdv:", err)
		os.Exit(exitCode(err))
	}
}

func run() error {
	var (
		printPage = flag.Bool("p", false, "print the best match to stdout instead of opening the browser")
		listOnly  = flag.Bool("l", false, "list the matches (name, type, docset) and exit")
		rawHTML   = flag.Bool("html", false, "with -p, print the page's HTML instead of rendering it")
		markdown  = flag.Bool("md", false, "with -p, print the page as Markdown, e.g. for glow")
		limit     = flag.Int("n", 20, "with -l, the maximum number of matches")
		width     = flag.Int("w", 0, "with -p, the text width (default: the terminal's, or 100)")
		asJSON    = flag.Bool("json", false, "with -l, print JSON (each match has a \"ref\" for -ref)")
		ref       = flag.String("ref", "", "print this exact page (the \"ref\" of a -l -json match) instead of searching; implies -p")
		outline   = flag.Bool("outline", false, "with -p, print only the headings of the page, as Markdown")
		section   = flag.String("section", "", "with -p, print only the section under this heading, as Markdown")
		maxChars  = flag.Int("max", 0, "with -p, cut the Markdown output to this many characters (0: no limit)")
	)
	flag.Usage = usage
	flag.Parse()
	query := strings.TrimSpace(strings.Join(flag.Args(), " "))

	if *ref != "" {
		*printPage = true
	}
	if (*outline || *section != "" || *maxChars > 0) && !*printPage {
		return errors.New("-outline, -section and -max need -p or -ref")
	}
	if *outline && *section != "" {
		return errors.New("-outline and -section cannot be combined")
	}
	if *asJSON && !*listOnly {
		return errors.New("-json needs -l")
	}

	lib, err := openLibrary()
	if err != nil {
		return err
	}
	defer lib.Close()

	switch {
	case *listOnly:
		return listMatches(lib, query, *limit, *asJSON)
	case *printPage:
		return printMatch(lib, printOptions{
			query: query, ref: *ref, rawHTML: *rawHTML, markdown: *markdown,
			outline: *outline, section: *section, maxChars: *maxChars, width: *width,
		})
	}
	return runTUI(lib, query)
}

func usage() {
	fmt.Fprint(flag.CommandLine.Output(), `Usage: tdv [flags] [query]

Searches the installed docsets. Scope a query to one docset with a prefix
(py:split, tf:aws_s3_bucket) and to a symbol type with a second one
(py:class:Session). With a query whose best match is exact, that page opens
directly.

For scripts and AI agents: tdv -l -json <query> lists matches with a "ref";
tdv -ref <ref> -outline shows a page's headings, -ref <ref> -section <heading>
prints one section, and -max N caps the output. Exit codes: 3 no match,
4 no such section, 1 any other failure.

Flags:
`)
	flag.PrintDefaults()
}

// openLibrary loads the settings and the docset library the desktop app uses.
func openLibrary() (*core.Library, error) {
	paths := core.DefaultPaths()
	prefs, err := settings.Load(paths.Settings)
	if err != nil {
		fmt.Fprintln(os.Stderr, "tdv:", err) // defaults are used
	}
	lib := core.New(core.Config{
		CacheDir: paths.Cache,
		Dirs:     []string{paths.LibraryDir(prefs)},
		Catalog:  catalog.New(paths.CatalogPath()),
		Emit:     emitEvent,
	})
	if err := lib.ApplyProxy(prefs.Network.Proxy); err != nil {
		fmt.Fprintln(os.Stderr, "tdv:", err) // the catalog keeps its default connection
	}
	return lib, nil
}

// emitEvent sends the library's progress to the TUI when it runs, and shows
// the packing of a tarix docset on stderr otherwise (tdv -p), as it can take
// a minute the first time.
func emitEvent(event string, data any) {
	if program.Load() != nil {
		emitToProgram(event, data)
		return
	}
	if !term.IsTerminal(os.Stderr.Fd()) {
		return
	}
	d, _ := data.(map[string]any)
	switch event {
	case "pack:progress":
		fmt.Fprintf(os.Stderr, "\rtdv: preparing %v for its first use (%v files)…", d["id"], d["files"])
	case "pack:done":
		fmt.Fprintln(os.Stderr)
	}
}
