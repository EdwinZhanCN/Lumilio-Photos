// Package tabletest checks a state table of the code against the machine file
// of the design, cell by cell (DESIGN 5.3). It is the "state tables checked
// cell by cell" of every unit that declares a machine.
package tabletest

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"lumilio.dev/server/internal/kernel/table"
)

// MachinesDir is where the machine files are, relative to the repository root.
const MachinesDir = "internal/kernel/table/tabletest/machines"

// Conform reads machines/<name>.md and compares it with tbl:
// that the table's states and events are the file's, no more and no fewer,
// and, for every cell, through Step, the set of next states, deletion,
// recomputation and whether it refuses. It takes no option: a name is matched
// by its text under the grammar of DESIGN 5.1 (amendment 405), rows and
// `-> state` targets alike.
func Conform[S, E comparable](t testing.TB, tbl *table.Table[S, E]) {
	t.Helper()
	root, err := repoRoot()
	if err != nil {
		t.Fatalf("tabletest: %v", err)
	}
	path := filepath.Join(root, filepath.FromSlash(MachinesDir), tbl.Name()+".md")
	md, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("tabletest: no machine file for table %q: %v", tbl.Name(), err)
	}
	sp, err := parse(string(md))
	if err != nil {
		t.Fatalf("tabletest: %s does not follow the grammar of DESIGN 5.1:\n%v", path, err)
	}
	for _, d := range diff(sp, tbl) {
		t.Errorf("%s: %s", tbl.Name(), d)
	}
}

// repoRoot finds the directory above the working directory that holds the
// machine files.
func repoRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if fi, err := os.Stat(filepath.Join(dir, filepath.FromSlash(MachinesDir))); err == nil && fi.IsDir() {
			return dir, nil
		}
		up := filepath.Dir(dir)
		if up == dir {
			return "", fmt.Errorf("no %s above the working directory", MachinesDir)
		}
		dir = up
	}
}

// diff lists every way tbl differs from the file.
func diff[S, E comparable](sp *spec, tbl *table.Table[S, E]) []string {
	var out []string
	states := map[string]S{}
	var slabels []string
	for _, s := range tbl.States() {
		l := fmt.Sprint(s)
		states[l] = s
		slabels = append(slabels, l)
	}
	events := map[string]E{}
	var elabels []string
	for _, e := range tbl.Events() {
		l := fmt.Sprint(e)
		events[l] = e
		elabels = append(elabels, l)
	}
	out = append(out, setDiff("state", slabels, sp.states)...)
	out = append(out, setDiff("event", elabels, sp.events)...)

	for _, sl := range sp.states {
		s, okS := states[sl]
		for _, el := range sp.events {
			e, okE := events[el]
			if !okS || !okE {
				continue // already reported as a missing state or event
			}
			want := sp.cells[[2]string{sl, el}]
			outcomes, refusal := tbl.Step(s, e)
			got := cellSpec{next: map[string]bool{}, refuses: refusal != nil}
			for _, o := range outcomes {
				switch o.Kind {
				case table.To:
					got.next[fmt.Sprint(o.State)] = true
				case table.Deleted:
					got.deletes = true
				case table.Recomputed:
					got.recompute = true
				}
			}
			if !sameCell(got, want) {
				out = append(out, fmt.Sprintf("(%s, %s): code has [%s], file has [%s]", sl, el, got, want))
			}
		}
	}
	return out
}

func sameCell(a, b cellSpec) bool {
	if a.deletes != b.deletes || a.recompute != b.recompute || a.refuses != b.refuses || len(a.next) != len(b.next) {
		return false
	}
	for s := range a.next {
		if !b.next[s] {
			return false
		}
	}
	return true
}

// setDiff reports labels of the code that the file lacks and the reverse.
func setDiff(what string, code, file []string) []string {
	in := func(xs []string) map[string]bool {
		m := map[string]bool{}
		for _, x := range xs {
			m[x] = true
		}
		return m
	}
	c, f := in(code), in(file)
	var out []string
	for _, x := range sortedKeys(c) {
		if !f[x] {
			out = append(out, fmt.Sprintf("%s %q is in the code and not in the file", what, x))
		}
	}
	for _, x := range sortedKeys(f) {
		if !c[x] {
			out = append(out, fmt.Sprintf("%s %q is in the file and not in the code", what, x))
		}
	}
	return out
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
