// Package table is the state-table engine: one type, Table[S, E], the cells of
// one machine's design table (DESIGN 5.3).
//
// A table is built with New, which panics when a (state, event) pair has no
// cell, so a package with an incomplete table does not initialize. Step is the
// only read of a cell. The states and events of a table are the machine file's:
// fmt.Sprint of a state value is its row label and of an event value its
// column's event, exactly (5.1).
package table

import (
	"fmt"
	"strings"
)

// Kind says what one outcome of a cell is.
type Kind uint8

const (
	// To: the event is taken and the instance is then in State.
	To Kind = iota + 1
	// Deleted: the event is taken and the instance no longer exists.
	Deleted
	// Recomputed: the next state is whatever the machine's assessment
	// function returns for the facts as they then are.
	Recomputed
)

// Outcome is one thing a cell allows. State is set only for To.
type Outcome[S comparable] struct {
	Kind  Kind
	State S
}

// Cell is one cell of the table: the outcomes the guard of the old code
// chooses among, and whether the event may be refused. The implementation may
// produce any of the outcomes and no other.
type Cell[S, E comparable] struct {
	From    S
	Event   E
	Next    []Outcome[S]
	Refuses bool
	Reason  string // the reason written in refused(reason), for the error text
}

// Go is a cell `-> to ; -> to…`.
func Go[S, E comparable](from S, ev E, to ...S) Cell[S, E] {
	next := make([]Outcome[S], len(to))
	for i, s := range to {
		next[i] = Outcome[S]{Kind: To, State: s}
	}
	return Cell[S, E]{From: from, Event: ev, Next: next}
}

// Delete is a cell `-> (deleted)`.
func Delete[S, E comparable](from S, ev E) Cell[S, E] {
	return Cell[S, E]{From: from, Event: ev, Next: []Outcome[S]{{Kind: Deleted}}}
}

// Recompute is a cell `-> (recomputed)`.
func Recompute[S, E comparable](from S, ev E) Cell[S, E] {
	return Cell[S, E]{From: from, Event: ev, Next: []Outcome[S]{{Kind: Recomputed}}}
}

// Refuse is a cell `refused(reason)`.
func Refuse[S, E comparable](from S, ev E, reason string) Cell[S, E] {
	return Cell[S, E]{From: from, Event: ev, Refuses: true, Reason: reason}
}

// OrDelete adds the outcome `-> (deleted)` to a cell.
func (c Cell[S, E]) OrDelete() Cell[S, E] {
	c.Next = append(append([]Outcome[S](nil), c.Next...), Outcome[S]{Kind: Deleted})
	return c
}

// OrRecompute adds the outcome `-> (recomputed)` to a cell.
func (c Cell[S, E]) OrRecompute() Cell[S, E] {
	c.Next = append(append([]Outcome[S](nil), c.Next...), Outcome[S]{Kind: Recomputed})
	return c
}

// OrRefuse adds a refusal to a cell: `-> b ; refused(reason)`.
func (c Cell[S, E]) OrRefuse(reason string) Cell[S, E] {
	c.Refuses, c.Reason = true, reason
	return c
}

// Refusal is the error Step returns for a cell that refuses the event. When
// the cell has other outcomes too, the guard chooses and Outcomes of Step
// lists them beside the refusal.
type Refusal struct {
	Machine string
	State   string
	Event   string
	Reason  string
}

func (r *Refusal) Error() string {
	s := fmt.Sprintf("%s: event %q is refused in state %q", r.Machine, r.Event, r.State)
	if r.Reason != "" {
		s += " (" + r.Reason + ")"
	}
	return s
}

// Table is the cells of one machine.
type Table[S, E comparable] struct {
	name   string
	states []S
	events []E
	cells  map[key[S, E]]Cell[S, E]
}

type key[S, E comparable] struct {
	s S
	e E
}

// New builds the table of machine name. It panics when a state or event is
// listed twice, when two states or two events print the same label, when a
// cell names a state or event that is not listed or is given twice, when a
// cell has no outcome, when a `-> state` target is not a listed state, and
// when any (state, event) pair has no cell.
func New[S, E comparable](name string, states []S, events []E, cells ...Cell[S, E]) *Table[S, E] {
	fail := func(format string, a ...any) {
		panic(fmt.Sprintf("table %q: %s", name, fmt.Sprintf(format, a...)))
	}
	if name == "" {
		fail("no machine name")
	}
	if len(states) == 0 || len(events) == 0 {
		fail("no states or no events")
	}
	sset := map[S]bool{}
	slabel := map[string]bool{}
	for _, s := range states {
		if sset[s] {
			fail("state %q listed twice", fmt.Sprint(s))
		}
		if slabel[fmt.Sprint(s)] {
			fail("two states print as %q", fmt.Sprint(s))
		}
		sset[s], slabel[fmt.Sprint(s)] = true, true
	}
	eset := map[E]bool{}
	elabel := map[string]bool{}
	for _, e := range events {
		if eset[e] {
			fail("event %q listed twice", fmt.Sprint(e))
		}
		if elabel[fmt.Sprint(e)] {
			fail("two events print as %q", fmt.Sprint(e))
		}
		eset[e], elabel[fmt.Sprint(e)] = true, true
	}
	t := &Table[S, E]{
		name:   name,
		states: append([]S(nil), states...),
		events: append([]E(nil), events...),
		cells:  make(map[key[S, E]]Cell[S, E], len(states)*len(events)),
	}
	for _, c := range cells {
		k := key[S, E]{c.From, c.Event}
		if !sset[c.From] {
			fail("cell of unlisted state %q", fmt.Sprint(c.From))
		}
		if !eset[c.Event] {
			fail("cell of unlisted event %q", fmt.Sprint(c.Event))
		}
		if _, dup := t.cells[k]; dup {
			fail("(%s, %s) has two cells", fmt.Sprint(c.From), fmt.Sprint(c.Event))
		}
		if len(c.Next) == 0 && !c.Refuses {
			fail("(%s, %s) has no outcome", fmt.Sprint(c.From), fmt.Sprint(c.Event))
		}
		for _, o := range c.Next {
			switch o.Kind {
			case To:
				if !sset[o.State] {
					fail("(%s, %s) leads to unlisted state %q", fmt.Sprint(c.From), fmt.Sprint(c.Event), fmt.Sprint(o.State))
				}
			case Deleted, Recomputed:
			default:
				fail("(%s, %s) has an outcome of unknown kind %d", fmt.Sprint(c.From), fmt.Sprint(c.Event), o.Kind)
			}
		}
		c.Next = append([]Outcome[S](nil), c.Next...)
		t.cells[k] = c
	}
	var missing []string
	for _, s := range states {
		for _, e := range events {
			if _, ok := t.cells[key[S, E]{s, e}]; !ok {
				missing = append(missing, fmt.Sprintf("(%s, %s)", fmt.Sprint(s), fmt.Sprint(e)))
			}
		}
	}
	if len(missing) > 0 {
		fail("%d pairs have no cell: %s", len(missing), strings.Join(missing, " "))
	}
	return t
}

// Name is the machine's name.
func (t *Table[S, E]) Name() string { return t.name }

// States are the states, in the order given to New.
func (t *Table[S, E]) States() []S { return append([]S(nil), t.states...) }

// Events are the events, in the order given to New.
func (t *Table[S, E]) Events() []E { return append([]E(nil), t.events...) }

// Step reads the cell of (state, event). outcomes are what the event may do
// (empty when the cell only refuses); refusal is non-nil when the event may be
// refused, a *Refusal. A pair outside the table is refused too, with no
// outcome, so a state read from a column that holds an unknown value is never
// taken. Step is the only read of a cell.
func (t *Table[S, E]) Step(state S, event E) (outcomes []Outcome[S], refusal error) {
	c, ok := t.cells[key[S, E]{state, event}]
	if !ok {
		return nil, &Refusal{Machine: t.name, State: fmt.Sprint(state), Event: fmt.Sprint(event), Reason: "not in the table"}
	}
	outcomes = append([]Outcome[S](nil), c.Next...)
	if c.Refuses {
		refusal = &Refusal{Machine: t.name, State: fmt.Sprint(state), Event: fmt.Sprint(event), Reason: c.Reason}
	}
	return outcomes, refusal
}
