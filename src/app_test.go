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
