package storage

import "testing"

func TestPathsOverlapOnWindowsPaths(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{`C:\Photos`, `C:\Photos`, true},
		{`C:\Photos`, `c:\photos\2026`, true}, // the volumes of Windows fold case
		{`C:\Photos\2026`, `C:\Photos`, true},
		{`C:\Photos`, `C:\Photos 2`, false},
		{`C:\Photos`, `D:\Photos`, false},
		{`D:\`, `D:\Photos`, true},
	}
	for _, c := range cases {
		if got := PathsOverlap(c.a, c.b); got != c.want {
			t.Errorf("PathsOverlap(%q, %q) = %v", c.a, c.b, got)
		}
	}
}
