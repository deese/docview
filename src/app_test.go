package main

import "testing"

func TestQueryFromArgs(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{nil, ""},
		{[]string{"py:split"}, "py:split"},
		{[]string{"py:class:Session"}, "py:class:Session"},
		{[]string{"go:", "Println"}, "go: Println"},
		{[]string{"-assetdir", "x", "tf:aws"}, "x tf:aws"}, // flags dropped, their values are not
		{[]string{"  ", "--verbose"}, ""},
	}
	for _, c := range cases {
		if got := queryFromArgs(c.args); got != c.want {
			t.Errorf("queryFromArgs(%q) = %q, want %q", c.args, got, c.want)
		}
	}
}

func TestExternalURL(t *testing.T) {
	ok := map[string]string{
		"https://example.com/a?b=1#c": "https://example.com/a?b=1#c",
		"HTTP://Example.com":          "http://Example.com",
	}
	for in, want := range ok {
		if got, err := externalURL(in); err != nil || got != want {
			t.Errorf("externalURL(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	// Only plain web links pass; every other scheme must be refused.
	for _, in := range []string{
		"", "example.com", "file:///C:/some/program.exe", "javascript:alert(1)",
		"custom-handler:payload", "mailto:a@b.c", "https://", "http:///nohost", "//example.com",
	} {
		if got, err := externalURL(in); err == nil {
			t.Errorf("externalURL(%q) = %q, want an error", in, got)
		}
	}
}
