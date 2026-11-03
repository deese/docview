package search

import (
	"fmt"
	"testing"
	"time"

	"docview/internal/docset"
)

func testIndex(names ...string) *Index {
	d := &docset.Docset{ID: "py", Name: "Python", Title: "Python 3", Keywords: []string{"python", "py"}}
	for _, n := range names {
		d.Entries = append(d.Entries, docset.Entry{Name: n, Type: "Function", Path: n + ".html"})
	}
	return NewIndex([]*docset.Docset{d})
}

func TestRanking(t *testing.T) {
	ix := testIndex("str.rsplit", "re.split", "str.split", "shlex.split", "os.path.splitext", "unrelated")
	got := ix.Search("split", 10)
	if len(got) == 0 || got[0].Name != "str.split" && got[0].Name != "re.split" {
		t.Fatalf("unexpected top result: %+v", got)
	}
	for _, r := range got {
		if r.Name == "unrelated" {
			t.Fatalf("non-matching entry returned: %+v", r)
		}
	}
	if top := ix.Search("str.split", 3); top[0].Name != "str.split" {
		t.Fatalf("exact match must win, got %+v", top)
	}
}

func TestBoundaryBeatsScatter(t *testing.T) {
	ix := testIndex("aws_s3_bucket", "assorted_widgets_sbtt")
	if got := ix.Search("asb", 2); got[0].Name != "aws_s3_bucket" {
		t.Fatalf("expected boundary match first, got %+v", got)
	}
}

func TestScopePrefix(t *testing.T) {
	ix := testIndex("split")
	if got := ix.Search("py:split", 5); len(got) != 1 {
		t.Fatalf("scoped search failed: %+v", got)
	}
	// An unknown prefix is searched literally, so "std::vec" style queries work.
	if got := ix.Search("go:split", 5); len(got) != 0 {
		t.Fatalf("unknown prefix must be treated literally: %+v", got)
	}
	if got := testIndex("std::vector").Search("std::vec", 5); len(got) != 1 {
		t.Fatalf("literal colon query failed: %+v", got)
	}
}

func TestPerformance(t *testing.T) {
	names := make([]string, 150000)
	for i := range names {
		names[i] = fmt.Sprintf("package%d.SomeFunction_%d.Method", i%300, i)
	}
	ix := testIndex(names...)
	start := time.Now()
	for _, q := range []string{"s", "sf", "somefunc", "pkg12 meth"} {
		ix.Search(q, 50)
	}
	t.Logf("4 queries over %d entries: %s", ix.Len(), time.Since(start))
}
