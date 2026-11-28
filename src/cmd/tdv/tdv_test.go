package main

import (
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/textinput"

	"docview/internal/core"
	"docview/internal/search"
)

func TestResolveLink(t *testing.T) {
	cur := pageRef{"py", "library/stdtypes.html#str.split"}
	cases := []struct {
		href     string
		want     pageRef
		external string
		fails    bool
	}{
		{href: "#str.join", want: pageRef{"py", "library/stdtypes.html#str.join"}},
		{href: "functions.html#len", want: pageRef{"py", "library/functions.html#len"}},
		{href: "../glossary.html", want: pageRef{"py", "glossary.html"}},
		{href: "my%20page.html", want: pageRef{"py", "library/my page.html"}},
		{href: "/index.html", want: pageRef{"py", "index.html"}},
		{href: "?q=1", want: pageRef{"py", "library/stdtypes.html"}},
		{href: "https://docs.python.org/3/", external: "https://docs.python.org/3/"},
		{href: "//example.com/x", external: "https://example.com/x"},
		{href: "../../outside.html", fails: true},
		{href: "javascript:alert(1)", fails: true},
		{href: "mailto:a@b.c", fails: true},
		{href: "http:///nohost", fails: true},
	}
	for _, c := range cases {
		ref, external, err := resolveLink(cur, c.href)
		switch {
		case c.fails:
			if err == nil {
				t.Errorf("%q must be refused, got %+v %q", c.href, ref, external)
			}
		case err != nil:
			t.Errorf("%q: %v", c.href, err)
		case ref != c.want || external != c.external:
			t.Errorf("%q = %+v %q, want %+v %q", c.href, ref, external, c.want, c.external)
		}
	}
}

func TestBestExact(t *testing.T) {
	res := func(names ...string) []search.Result {
		out := make([]search.Result, len(names))
		for i, n := range names {
			out[i] = search.Result{Name: n}
		}
		return out
	}
	cases := []struct {
		query string
		res   []search.Result
		want  bool
	}{
		{"aws_lambda_function", res("aws_lambda_function", "aws_lambda_functions"), true},
		{"tf:aws_lambda_function", res("aws_lambda_function", "x"), true},
		{"tf:resource:aws_lambda_function", res("aws_lambda_function", "x"), true},
		{"std::vec", res("std::vec", "x"), true},
		{"Str.Split", res("str.split", "x"), true},
		{"lambda", res("aws_lambda_function", "x"), false},
		{"anything", res("only_one"), true},
		{"nothing", nil, false},
	}
	for _, c := range cases {
		if got := bestExact(c.query, c.res); got != c.want {
			t.Errorf("bestExact(%q) = %v, want %v", c.query, got, c.want)
		}
	}
}

func TestManagerFilterRanksExactMatchesFirst(t *testing.T) {
	mg := &manager{filter: textinput.New(), height: 10, running: map[string]*transfer{}, feedUpdates: map[string]string{}}
	mg.installed = []core.DocsetInfo{{ID: "jasmine-jquery", Title: "Jasmine-jQuery (cheatsheet)"}}
	mg.catalog = []core.CatalogItem{
		{Name: "Jasmine-jQuery", ID: "jasmine-jquery", Title: "Jasmine-jQuery (cheatsheet)", Installed: true},
		{Name: "jq", ID: "jq", Title: "jq"},
		{Name: "jQuery", ID: "jquery", Title: "jQuery"},
	}
	mg.rebuild()
	mg.filter.SetValue("jq")
	mg.applyFilter(false)
	var got []string
	for _, i := range mg.shown {
		got = append(got, mg.rows[i].name)
	}
	if strings.Join(got, ",") != "jq,jQuery,Jasmine-jQuery" {
		t.Fatalf("order = %v", got)
	}
	if r, _ := mg.selected(); r.name != "jq" {
		t.Fatalf("the best match must be selected, got %q", r.name)
	}
}
