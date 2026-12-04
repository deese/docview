package main

import (
	"errors"
	"strings"
	"testing"
)

const samplePage = `# Title

intro

## Parameters

- a

### Details

` + "```" + `
# not a heading
` + "```" + `

## [Returns](#returns)¶

text
`

func TestOutlineSkipsCodeAndStripsLinks(t *testing.T) {
	got := outlineOf(samplePage)
	want := "# Title\n## Parameters\n### Details\n## Returns\n"
	if got != want {
		t.Fatalf("outline = %q, want %q", got, want)
	}
}

func TestHeadingsDropMarkdownEscapesAndBackticks(t *testing.T) {
	md := "# Resource: aws\\_s3\\_bucket\n\n### `cors_rule` Block\n\ntext\n"
	if got, want := outlineOf(md), "# Resource: aws_s3_bucket\n### cors_rule Block\n"; got != want {
		t.Fatalf("outline = %q, want %q", got, want)
	}
	if got, err := sectionOf(md, "cors_rule block"); err != nil || !strings.HasPrefix(got, "### `cors_rule` Block") {
		t.Fatalf("section = %q, %v", got, err)
	}
}

func TestSectionRunsToNextHeadingOfSameOrHigherLevel(t *testing.T) {
	got, err := sectionOf(samplePage, "parameters")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "### Details") || !strings.Contains(got, "# not a heading") || strings.Contains(got, "Returns") {
		t.Fatalf("section = %q", got)
	}
	if sub, _ := sectionOf(samplePage, "Details"); strings.Contains(sub, "Returns") || strings.Contains(sub, "Parameters") {
		t.Fatalf("subsection must stop at the next ## heading: %q", sub)
	}
	if part, _ := sectionOf(samplePage, "param"); !strings.HasPrefix(part, "## Parameters") {
		t.Fatalf("a partial name must match: %q", part)
	}
}

func TestSectionMissing(t *testing.T) {
	_, err := sectionOf(samplePage, "nope")
	if !errors.Is(err, errNoSection) || exitCode(err) != exitNoSection {
		t.Fatalf("err = %v, exit %d", err, exitCode(err))
	}
	if exitCode(errNoMatch) != exitNoMatch || exitCode(errors.New("x")) != exitFailure {
		t.Fatal("wrong exit codes")
	}
}

func TestTruncate(t *testing.T) {
	text := "one\ntwo\nthree\nfour\n"
	if got := truncate(text, 0); got != text {
		t.Fatalf("no limit must keep everything: %q", got)
	}
	if got := truncate(text, 100); got != text {
		t.Fatalf("under the limit must keep everything: %q", got)
	}
	got := truncate(text, 14)
	if !strings.HasPrefix(got, "one\ntwo\nthree\n") || !strings.Contains(got, "[truncated:") || strings.Contains(got, "four") {
		t.Fatalf("truncate = %q", got)
	}
	if got := truncate("ñññññññññ", 3); !strings.HasPrefix(got, "ñññ\n") {
		t.Fatalf("must cut by characters, not bytes: %q", got)
	}
}

func TestSplitRef(t *testing.T) {
	id, path, err := splitRef(makeRef("python_3", "library/stdtypes.html#str.split"))
	if err != nil || id != "python_3" || path != "library/stdtypes.html#str.split" {
		t.Fatalf("splitRef = %q %q %v", id, path, err)
	}
	if _, _, err := splitRef("/x"); err == nil {
		t.Fatal("a ref without a docset must be refused")
	}
}
