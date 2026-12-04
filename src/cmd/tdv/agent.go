package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"docview/internal/search"
)

// Exit codes a script (or an AI agent) can tell apart from the generic failure.
const (
	exitFailure   = 1
	exitNoMatch   = 3
	exitNoSection = 4
)

// errNoSection is returned when -section names a heading the page does not have.
var errNoSection = errors.New("no such section")

var (
	headingRe  = regexp.MustCompile(`^(#{1,6})\s+(.*?)\s*$`)
	mdLinkRe   = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	mdEscapeRe = regexp.MustCompile("\\\\([\\\\`*_{}\\[\\]()#+.!|<>~$-])")
)

// mdHeading is a heading of a Markdown document and the line it is on.
type mdHeading struct {
	level int
	text  string
	line  int
}

// exitCode maps an error to the process exit code.
func exitCode(err error) int {
	switch {
	case errors.Is(err, errNoMatch):
		return exitNoMatch
	case errors.Is(err, errNoSection):
		return exitNoSection
	}
	return exitFailure
}

// listEntry is a search hit as -json prints it. Ref identifies the page
// exactly, so it can be passed back to -ref.
type listEntry struct {
	Ref      string `json:"ref"`
	Name     string `json:"name"`
	Type     string `json:"type"`
	Docset   string `json:"docset"`
	DocsetID string `json:"docsetId"`
	Path     string `json:"path"`
}

func makeRef(docsetID, path string) string { return docsetID + "/" + path }

// splitRef is the inverse of makeRef.
func splitRef(ref string) (docsetID, path string, err error) {
	docsetID, path, _ = strings.Cut(ref, "/")
	if docsetID == "" {
		return "", "", fmt.Errorf("-ref %q must look like <docset id>/<path>", ref)
	}
	return docsetID, path, nil
}

// writeJSON prints the matches as a JSON array (an empty one is "[]").
func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func listEntries(results []search.Result) []listEntry {
	out := make([]listEntry, len(results))
	for i, r := range results {
		out[i] = listEntry{makeRef(r.DocsetID, r.Path), r.Name, r.Type, r.Docset, r.DocsetID, r.Path}
	}
	return out
}

// markdownHeadings finds the headings of md, ignoring what looks like one
// inside a code block.
func markdownHeadings(lines []string) []mdHeading {
	var out []mdHeading
	inCode := false
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			inCode = !inCode
			continue
		}
		if inCode {
			continue
		}
		m := headingRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		text := mdLinkRe.ReplaceAllString(m[2], "$1")
		text = mdEscapeRe.ReplaceAllString(text, "$1") // aws\_s3\_bucket -> aws_s3_bucket
		text = strings.TrimSpace(strings.NewReplacer("`", "", "¶", "").Replace(text))
		if text == "" {
			continue
		}
		out = append(out, mdHeading{level: len(m[1]), text: text, line: i})
	}
	return out
}

// outlineOf lists the headings of md, one per line, as Markdown headings.
func outlineOf(md string) string {
	var b strings.Builder
	for _, h := range markdownHeadings(strings.Split(md, "\n")) {
		b.WriteString(strings.Repeat("#", h.level) + " " + h.text + "\n")
	}
	return b.String()
}

// sectionOf returns the part of md under the heading called name: an exact
// match (ignoring case) wins over one that merely contains it. The section
// runs until the next heading of the same or a higher level.
func sectionOf(md, name string) (string, error) {
	lines := strings.Split(md, "\n")
	headings := markdownHeadings(lines)
	want := strings.ToLower(strings.TrimSpace(name))
	found := -1
	for i, h := range headings {
		if strings.ToLower(h.text) == want {
			found = i
			break
		}
		if found < 0 && strings.Contains(strings.ToLower(h.text), want) {
			found = i
		}
	}
	if found < 0 {
		return "", fmt.Errorf("%w %q (see -outline)", errNoSection, name)
	}
	end := len(lines)
	for _, h := range headings[found+1:] {
		if h.level <= headings[found].level {
			end = h.line
			break
		}
	}
	return strings.Join(lines[headings[found].line:end], "\n") + "\n", nil
}

// truncate cuts s to at most limit characters, at a line boundary when there is
// one near the end, and says so. A limit of zero or less keeps everything.
func truncate(s string, limit int) string {
	runes := []rune(s)
	if limit <= 0 || len(runes) <= limit {
		return s
	}
	cut := string(runes[:limit])
	if i := strings.LastIndex(cut, "\n"); i > len(cut)/2 {
		cut = cut[:i+1]
	}
	shown := len([]rune(cut))
	return cut + fmt.Sprintf("\n[truncated: %d of %d characters shown; raise -max to read more, or narrow down with -outline and -section]\n", shown, len(runes))
}
