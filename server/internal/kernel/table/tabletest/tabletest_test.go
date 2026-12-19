package tabletest

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"lumilio.dev/server/internal/kernel/table"
)

const fixture = `# m

## States

| State | Meaning |
| --- | --- |
| idle | x |
| running / prepared | x |
| (gone) | x |

Initial: ` + "`idle`" + `.

## Events

| Event | Trigger |
| --- | --- |
| E1 start | x |

## Table

| State | E1 start | stop (TTL / timeout) |
| --- | --- | --- |
| idle | -> running / prepared ; refused(guard) — note -> ignored | refused |
| running / prepared | -> (recomputed) ; -> (deleted) | -> idle — note ; with a semicolon |
| (gone) | refused(a ; b) | -> (gone) |
`

func mustParse(t *testing.T, md string) *spec {
	t.Helper()
	sp, err := parse(md)
	if err != nil {
		t.Fatal(err)
	}
	return sp
}

func TestParseFixture(t *testing.T) {
	sp := mustParse(t, fixture)
	if strings.Join(sp.states, "|") != "idle|running / prepared|(gone)" || strings.Join(sp.events, "|") != "E1 start|stop" {
		t.Fatalf("states %v events %v", sp.states, sp.events)
	}
	c := sp.cells[[2]string{"idle", "E1 start"}]
	if !c.next["running / prepared"] || !c.refuses || c.deletes || len(c.next) != 1 {
		t.Fatalf("idle/E1 = %v", c)
	}
	c = sp.cells[[2]string{"running / prepared", "E1 start"}]
	if !c.recompute || !c.deletes || c.refuses || len(c.next) != 0 {
		t.Fatalf("running/E1 = %v", c)
	}
	c = sp.cells[[2]string{"running / prepared", "stop"}]
	if !c.next["idle"] || c.refuses || len(c.next) != 1 {
		t.Fatalf("running/stop = %v", c)
	}
	c = sp.cells[[2]string{"(gone)", "E1 start"}]
	if !c.refuses || len(c.next) != 0 {
		t.Fatalf("gone/E1 = %v", c)
	}
}

func TestParseRefuses(t *testing.T) {
	cases := map[string]string{
		"undeclared target":  strings.Replace(fixture, "-> idle —", "-> nowhere —", 1),
		"unknown outcome":    strings.Replace(fixture, "refused |", "maybe |", 1),
		"missing row":        strings.Replace(fixture, "| (gone) | refused(a ; b) | -> (gone) |\n", "", 1),
		"row of undeclared":  strings.Replace(fixture, "| (gone) | refused(a", "| ghost | refused(a", 1),
		"short row":          strings.Replace(fixture, "| -> (gone) |", "|", 1),
		"duplicate column":   strings.Replace(fixture, "stop (TTL / timeout)", "E1 start", 1),
		"unbalanced note":    strings.Replace(fixture, "stop (TTL / timeout)", "stop (TTL", 1),
		"padded outcome":     strings.Replace(fixture, "| refused |", "| refused  ; |", 1),
		"no states section":  strings.Replace(fixture, "## States", "## Other", 1),
		"no table section":   strings.Replace(fixture, "## Table", "## Other", 1),
		"duplicate state":    strings.Replace(fixture, "| (gone) | x |", "| idle | x |", 1),
		"deleted as a state": strings.Replace(fixture, "-> (recomputed) ; -> (deleted)", "-> (deleted) ; -> (nope)", 1),
	}
	for name, md := range cases {
		if _, err := parse(md); err == nil {
			t.Errorf("%s: parsed", name)
		}
	}
}

type st string
type ev string

func fixtureTable(mutate func(cells []table.Cell[st, ev]) []table.Cell[st, ev]) *table.Table[st, ev] {
	cells := []table.Cell[st, ev]{
		table.Go[st, ev]("idle", "E1 start", "running / prepared").OrRefuse("g"),
		table.Refuse[st, ev]("idle", "stop", "x"),
		table.Recompute[st, ev]("running / prepared", "E1 start").OrDelete(),
		table.Go[st, ev]("running / prepared", "stop", "idle"),
		table.Refuse[st, ev]("(gone)", "E1 start", "x"),
		table.Go[st, ev]("(gone)", "stop", "(gone)"),
	}
	if mutate != nil {
		cells = mutate(cells)
	}
	return table.New("m", []st{"idle", "running / prepared", "(gone)"}, []ev{"E1 start", "stop"}, cells...)
}

func TestDiffCellByCell(t *testing.T) {
	sp := mustParse(t, fixture)
	if d := diff(sp, fixtureTable(nil)); len(d) != 0 {
		t.Fatalf("matching table differs: %v", d)
	}
	// Every cell, changed one at a time in each way, is found.
	base := fixtureTable(nil)
	for _, s := range base.States() {
		for _, e := range base.Events() {
			for name, repl := range map[string]table.Cell[st, ev]{
				"refuse":    table.Refuse[st, ev](s, e, "r"),
				"delete":    table.Delete[st, ev](s, e),
				"recompute": table.Recompute[st, ev](s, e),
				"to-gone":   table.Go[st, ev](s, e, "(gone)"),
				"to-idle":   table.Go[st, ev](s, e, "idle"),
			} {
				tb := fixtureTable(func(cells []table.Cell[st, ev]) []table.Cell[st, ev] {
					for i, c := range cells {
						if c.From == s && c.Event == e {
							cells[i] = repl
						}
					}
					return cells
				})
				d := diff(sp, tb)
				// A replacement equal to the original cell is the one case with no finding.
				identical := sameStep(base, tb, s, e)
				if identical && len(d) != 0 {
					t.Errorf("%s (%s, %s): identical cell reported %v", name, s, e, d)
				}
				if !identical && len(d) == 0 {
					t.Errorf("%s (%s, %s): change not found", name, s, e)
				}
			}
		}
	}
}

func sameStep(a, b *table.Table[st, ev], s st, e ev) bool {
	oa, ra := a.Step(s, e)
	ob, rb := b.Step(s, e)
	if (ra == nil) != (rb == nil) || len(oa) != len(ob) {
		return false
	}
	for i := range oa {
		if oa[i] != ob[i] {
			return false
		}
	}
	return true
}

func TestDiffStatesAndEvents(t *testing.T) {
	sp := mustParse(t, fixture)
	more := table.New("m", []st{"idle", "running / prepared", "(gone)", "extra"}, []ev{"E1 start", "stop"},
		table.Go[st, ev]("idle", "E1 start", "running / prepared").OrRefuse("g"),
		table.Refuse[st, ev]("idle", "stop", "x"),
		table.Recompute[st, ev]("running / prepared", "E1 start").OrDelete(),
		table.Go[st, ev]("running / prepared", "stop", "idle"),
		table.Refuse[st, ev]("(gone)", "E1 start", "x"),
		table.Go[st, ev]("(gone)", "stop", "(gone)"),
		table.Refuse[st, ev]("extra", "E1 start", "x"),
		table.Refuse[st, ev]("extra", "stop", "x"),
	)
	d := strings.Join(diff(sp, more), "\n")
	if !strings.Contains(d, `state "extra" is in the code and not in the file`) {
		t.Fatalf("extra state not found: %s", d)
	}
	fewer := table.New("m", []st{"idle", "running / prepared"}, []ev{"E1 start"},
		table.Go[st, ev]("idle", "E1 start", "running / prepared").OrRefuse("g"),
		table.Recompute[st, ev]("running / prepared", "E1 start").OrDelete())
	d = strings.Join(diff(sp, fewer), "\n")
	for _, want := range []string{`state "(gone)" is in the file and not in the code`, `event "stop" is in the file and not in the code`} {
		if !strings.Contains(d, want) {
			t.Errorf("missing %q in\n%s", want, d)
		}
	}
}

// fromSpec builds, from a parsed file, the table the file describes. The
// machine name is a literal so the checks of rule tables can read it; Conform
// of the one real machine below reads the file by that name.
func fromSpec(t *testing.T, sp *spec) *table.Table[st, ev] {
	t.Helper()
	var states []st
	var events []ev
	var cells []table.Cell[st, ev]
	for _, s := range sp.states {
		states = append(states, st(s))
	}
	for _, e := range sp.events {
		events = append(events, ev(e))
	}
	for _, s := range sp.states {
		for _, e := range sp.events {
			c, ok := sp.cells[[2]string{s, e}]
			if !ok {
				t.Errorf("no cell (%s, %s)", s, e)
				continue
			}
			cell := table.Cell[st, ev]{From: st(s), Event: ev(e), Refuses: c.refuses}
			for _, n := range sortedKeys(c.next) {
				cell.Next = append(cell.Next, table.Outcome[st]{Kind: table.To, State: st(n)})
			}
			if c.deletes {
				cell.Next = append(cell.Next, table.Outcome[st]{Kind: table.Deleted})
			}
			if c.recompute {
				cell.Next = append(cell.Next, table.Outcome[st]{Kind: table.Recomputed})
			}
			cells = append(cells, cell)
		}
	}
	return table.New("agent-ref", states, events, cells...)
}

// Every machine file of the design follows the grammar and has a cell for
// every pair; a table built from each file differs from it nowhere.
func TestEveryMachineFileParses(t *testing.T) {
	root, err := repoRoot()
	if err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(root, filepath.FromSlash(MachinesDir), "*.md"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no machine files: %v", err)
	}
	sort.Strings(files)
	n := 0
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".md")
		if name == "README" {
			continue
		}
		n++
		md, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		sp, err := parse(string(md))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if d := diff(sp, fromSpec(t, sp)); len(d) != 0 {
			t.Errorf("%s: %v", name, d)
		}
	}
	if n < 80 {
		t.Fatalf("only %d machine files", n)
	}
}

// Conform reads the file by the table's name.
func TestConformReadsTheMachineFile(t *testing.T) {
	root, err := repoRoot()
	if err != nil {
		t.Fatal(err)
	}
	md, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(MachinesDir), "agent-ref.md"))
	if err != nil {
		t.Fatal(err)
	}
	Conform(t, fromSpec(t, mustParse(t, string(md))))
}
