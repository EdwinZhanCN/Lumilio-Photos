package tabletest

import (
	"fmt"
	"sort"
	"strings"
)

// The grammar is DESIGN 5.1 (amendment 405). Nothing is mapped or guessed: a
// state is the text of the first cell of a row, an event is the text of a
// column header up to " (", an outcome is `-> state`, `-> (deleted)`,
// `-> (recomputed)` or `refused` with an optional `(reason)`.
const (
	deletedLabel    = "(deleted)"
	recomputedLabel = "(recomputed)"
	noteSep         = " — "
	outcomeSep      = " ; "
)

// cellSpec is what one cell of a machine file decides.
type cellSpec struct {
	next      map[string]bool // labels of the `-> state` outcomes
	deletes   bool
	recompute bool
	refuses   bool
}

func (c cellSpec) String() string {
	var parts []string
	var ns []string
	for s := range c.next {
		ns = append(ns, "-> "+s)
	}
	sort.Strings(ns)
	parts = append(parts, ns...)
	if c.deletes {
		parts = append(parts, "-> (deleted)")
	}
	if c.recompute {
		parts = append(parts, "-> (recomputed)")
	}
	if c.refuses {
		parts = append(parts, "refused")
	}
	return strings.Join(parts, " ; ")
}

// spec is a machine file read.
type spec struct {
	states []string // the States section, in file order
	events []string // the columns of the Table section, in file order
	cells  map[[2]string]cellSpec
}

func splitRow(line string) []string {
	line = strings.TrimSpace(line)
	line = strings.TrimPrefix(line, "|")
	line = strings.TrimSuffix(line, "|")
	var cells []string
	var cur strings.Builder
	for i := 0; i < len(line); i++ {
		if line[i] == '|' && (i == 0 || line[i-1] != '\\') {
			cells = append(cells, strings.TrimSpace(cur.String()))
			cur.Reset()
			continue
		}
		cur.WriteByte(line[i])
	}
	return append(cells, strings.TrimSpace(cur.String()))
}

func isRule(cells []string) bool {
	for _, c := range cells {
		if strings.Trim(c, ":- ") != "" {
			return false
		}
	}
	return true
}

type mdTable struct {
	header []string
	rows   [][]string
}

// stateTables returns the tables of lines whose first header cell is State.
// The States section may qualify the word ("State (status / phase)"); the
// Table section's first header cell is exactly State (DESIGN 5.1).
func stateTables(lines []string, exact bool) []mdTable {
	var out []mdTable
	var cur *mdTable
	for _, line := range lines {
		if !strings.HasPrefix(line, "|") {
			cur = nil
			continue
		}
		cells := splitRow(line)
		if cur == nil {
			out = append(out, mdTable{header: cells})
			cur = &out[len(out)-1]
			continue
		}
		if isRule(cells) {
			continue
		}
		cur.rows = append(cur.rows, cells)
	}
	keep := out[:0]
	for _, t := range out {
		if len(t.header) > 0 && (t.header[0] == "State" || (!exact && strings.HasPrefix(t.header[0], "State "))) {
			keep = append(keep, t)
		}
	}
	return keep
}

func sections(md string) map[string][]string {
	out := map[string][]string{}
	cur := ""
	for _, line := range strings.Split(md, "\n") {
		if strings.HasPrefix(line, "## ") {
			cur = strings.TrimSpace(strings.TrimPrefix(line, "## "))
			out[cur] = nil
			continue
		}
		out[cur] = append(out[cur], line)
	}
	return out
}

func depth(s string) int {
	d := 0
	for _, r := range s {
		switch r {
		case '(':
			d++
		case ')':
			d--
			if d < 0 {
				return -1
			}
		}
	}
	return d
}

// cutTop splits s at every sep outside parentheses.
func cutTop(s, sep string) []string {
	var out []string
	d, last := 0, 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			d++
		case ')':
			d--
		}
		if d == 0 && strings.HasPrefix(s[i:], sep) {
			out = append(out, s[last:i])
			last = i + len(sep)
			i += len(sep) - 1
		}
	}
	return append(out, s[last:])
}

// headerEvent is the event of a column header: the text before " (".
func headerEvent(h string) (string, error) {
	event := h
	if i := strings.Index(h, " ("); i >= 0 {
		event = h[:i]
		note := h[i+2:]
		if !strings.HasSuffix(note, ")") || depth(note[:len(note)-1]) != 0 {
			return "", fmt.Errorf("header %q: unbalanced note", h)
		}
	}
	if event == "" || strings.TrimSpace(event) != event {
		return "", fmt.Errorf("header %q has no event", h)
	}
	return event, nil
}

func parseCell(cell string, states map[string]bool) (cellSpec, error) {
	c := cellSpec{next: map[string]bool{}}
	head := cutTop(cell, noteSep)[0]
	if strings.TrimSpace(head) != head || head == "" {
		return c, fmt.Errorf("empty or padded outcomes in %q", cell)
	}
	for _, o := range cutTop(head, outcomeSep) {
		switch {
		case o == "refused":
			c.refuses = true
		case strings.HasPrefix(o, "refused(") && strings.HasSuffix(o, ")") && depth(o) == 0:
			c.refuses = true
		case strings.HasPrefix(o, "-> "):
			switch s := strings.TrimPrefix(o, "-> "); {
			case s == deletedLabel:
				c.deletes = true
			case s == recomputedLabel:
				c.recompute = true
			case states[s]:
				c.next[s] = true
			default:
				return c, fmt.Errorf("outcome %q names no declared state", o)
			}
		default:
			return c, fmt.Errorf("outcome %q is neither `-> state`, `-> (deleted)`, `-> (recomputed)` nor `refused(...)`", o)
		}
	}
	return c, nil
}

// parse reads a machine file. It reports every grammar problem it meets, so a
// file `check:design` passes parses without error.
func parse(md string) (*spec, error) {
	sec := sections(md)
	sp := &spec{cells: map[[2]string]cellSpec{}}
	var errs []string
	bad := func(format string, a ...any) { errs = append(errs, fmt.Sprintf(format, a...)) }

	st := stateTables(sec["States"], false)
	if len(st) == 0 {
		return nil, fmt.Errorf("the States section has no table whose first column is State")
	}
	declared := map[string]bool{}
	for _, r := range st[0].rows {
		if declared[r[0]] {
			bad("state %q is declared twice", r[0])
		}
		declared[r[0]] = true
		sp.states = append(sp.states, r[0])
	}

	tt := stateTables(sec["Table"], true)
	if len(tt) == 0 {
		return nil, fmt.Errorf("the Table section has no table whose first column is State")
	}
	seenEvent := map[string]bool{}
	for ti, t := range tt {
		events := make([]string, len(t.header))
		for i := 1; i < len(t.header); i++ {
			e, err := headerEvent(t.header[i])
			if err != nil {
				bad("table %d: %v", ti+1, err)
				continue
			}
			if seenEvent[e] {
				bad("event %q has two columns", e)
			}
			seenEvent[e] = true
			events[i] = e
			sp.events = append(sp.events, e)
		}
		rowSeen := map[string]bool{}
		for _, r := range t.rows {
			s := r[0]
			if !declared[s] {
				bad("table %d has a row for %q, which is not a declared state", ti+1, s)
				continue
			}
			if rowSeen[s] {
				bad("table %d has two rows for state %q", ti+1, s)
			}
			rowSeen[s] = true
			if len(r) != len(t.header) {
				bad("table %d, state %q: %d cells for %d columns", ti+1, s, len(r)-1, len(t.header)-1)
				continue
			}
			for i := 1; i < len(r); i++ {
				if events[i] == "" {
					continue
				}
				c, err := parseCell(r[i], declared)
				if err != nil {
					bad("(%s, %s): %v", s, events[i], err)
					continue
				}
				sp.cells[[2]string{s, events[i]}] = c
			}
		}
		for _, s := range sp.states {
			if !rowSeen[s] {
				bad("table %d has no row for state %q", ti+1, s)
			}
		}
	}
	if len(errs) > 0 {
		return nil, fmt.Errorf("%s", strings.Join(errs, "\n"))
	}
	return sp, nil
}
