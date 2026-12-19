package table

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/quick"
)

type st string
type ev string

func panics(t *testing.T, wantSub string, f func()) {
	t.Helper()
	defer func() {
		r := recover()
		if r == nil {
			t.Errorf("no panic, want one containing %q", wantSub)
			return
		}
		if msg := fmt.Sprint(r); !strings.Contains(msg, wantSub) {
			t.Errorf("panic %q does not contain %q", msg, wantSub)
		}
	}()
	f()
}

func sample() *Table[st, ev] {
	return New("sample", []st{"a", "b", "(gone)"}, []ev{"E1 go", "stop", "reset"},
		Go[st, ev]("a", "E1 go", "b"),
		Go[st, ev]("a", "stop", "a", "b"),
		Delete[st, ev]("a", "reset"),
		Go[st, ev]("b", "E1 go", "a").OrRefuse("guard"),
		Refuse[st, ev]("b", "stop", "already"),
		Recompute[st, ev]("b", "reset").OrDelete(),
		Refuse[st, ev]("(gone)", "E1 go", "gone"),
		Refuse[st, ev]("(gone)", "stop", "gone"),
		Go[st, ev]("(gone)", "reset", "(gone)"),
	)
}

func TestStepCellByCell(t *testing.T) {
	tb := sample()
	type want struct {
		out []Outcome[st]
		ref bool
	}
	to := func(s st) Outcome[st] { return Outcome[st]{Kind: To, State: s} }
	cases := map[[2]string]want{
		{"a", "E1 go"}:      {[]Outcome[st]{to("b")}, false},
		{"a", "stop"}:       {[]Outcome[st]{to("a"), to("b")}, false},
		{"a", "reset"}:      {[]Outcome[st]{{Kind: Deleted}}, false},
		{"b", "E1 go"}:      {[]Outcome[st]{to("a")}, true},
		{"b", "stop"}:       {nil, true},
		{"b", "reset"}:      {[]Outcome[st]{{Kind: Recomputed}, {Kind: Deleted}}, false},
		{"(gone)", "E1 go"}: {nil, true},
		{"(gone)", "stop"}:  {nil, true},
		{"(gone)", "reset"}: {[]Outcome[st]{to("(gone)")}, false},
	}
	for k, w := range cases {
		out, err := tb.Step(st(k[0]), ev(k[1]))
		if !slices.Equal(out, w.out) {
			t.Errorf("Step%v outcomes = %v, want %v", k, out, w.out)
		}
		if (err != nil) != w.ref {
			t.Errorf("Step%v refusal = %v, want refusal %v", k, err, w.ref)
		}
	}
	_, err := tb.Step("b", "stop")
	var r *Refusal
	if !errors.As(err, &r) || r.Machine != "sample" || r.State != "b" || r.Event != "stop" || r.Reason != "already" {
		t.Fatalf("refusal = %#v", err)
	}
	if !strings.Contains(err.Error(), "already") {
		t.Fatalf("error text %q", err)
	}
}

func TestStepOutsideTheTableRefuses(t *testing.T) {
	tb := sample()
	out, err := tb.Step("nope", "stop")
	if len(out) != 0 || err == nil {
		t.Fatalf("unknown state: %v %v", out, err)
	}
	out, err = tb.Step("a", "nope")
	if len(out) != 0 || err == nil {
		t.Fatalf("unknown event: %v %v", out, err)
	}
}

func TestNewPanics(t *testing.T) {
	S := []st{"a", "b"}
	E := []ev{"x"}
	ok := func() []Cell[st, ev] {
		return []Cell[st, ev]{Go[st, ev]("a", "x", "b"), Go[st, ev]("b", "x", "a")}
	}
	panics(t, "no cell", func() { New("m", S, E, ok()[:1]...) })
	panics(t, "(b, x)", func() { New("m", S, E, ok()[:1]...) })
	panics(t, "two cells", func() { New("m", S, E, append(ok(), Go[st, ev]("a", "x", "a"))...) })
	panics(t, "unlisted state", func() { New("m", S, E, append(ok(), Go[st, ev]("z", "x", "a"))...) })
	panics(t, "unlisted event", func() { New("m", S, E, append(ok(), Go[st, ev]("a", "z", "a"))...) })
	panics(t, "unlisted state", func() { New("m", S, E, Go[st, ev]("a", "x", "z"), Go[st, ev]("b", "x", "a")) })
	panics(t, "no outcome", func() { New("m", S, E, Go[st, ev]("a", "x"), Go[st, ev]("b", "x", "a")) })
	panics(t, "twice", func() { New("m", []st{"a", "a"}, E, ok()...) })
	panics(t, "twice", func() { New("m", S, []ev{"x", "x"}, ok()...) })
	panics(t, "no machine name", func() { New("", S, E, ok()...) })
	panics(t, "no states", func() { New[st, ev]("m", nil, E) })
	panics(t, "unknown kind", func() {
		New("m", S, E, Cell[st, ev]{From: "a", Event: "x", Next: []Outcome[st]{{Kind: 9}}}, Go[st, ev]("b", "x", "a"))
	})
	_ = New("m", S, E, ok()...)
}

type num int

func (n num) String() string { return fmt.Sprintf("N%d", int(n)%3) }

func TestNewPanicsWhenTwoValuesPrintAlike(t *testing.T) {
	panics(t, "print as", func() {
		New("m", []num{0, 3}, []ev{"x"}, Go[num, ev](0, "x", 3), Go[num, ev](3, "x", 0))
	})
}

// A table is total: for any n states and m events with one cell each, New
// succeeds, and Step answers every pair with outcomes that name listed
// states, or a refusal, and never anything else.
func TestTotalityProperty(t *testing.T) {
	prop := func(n, m uint8, pick [64]uint8) bool {
		ns, ms := int(n%6)+1, int(m%6)+1
		var states []st
		var events []ev
		for i := 0; i < ns; i++ {
			states = append(states, st(fmt.Sprintf("s%d", i)))
		}
		for j := 0; j < ms; j++ {
			events = append(events, ev(fmt.Sprintf("e%d", j)))
		}
		var cells []Cell[st, ev]
		for i, s := range states {
			for j, e := range events {
				p := pick[(i*ms+j)%64]
				switch p % 4 {
				case 0:
					cells = append(cells, Go(s, e, states[int(p)%ns]))
				case 1:
					cells = append(cells, Delete[st, ev](s, e))
				case 2:
					cells = append(cells, Recompute[st, ev](s, e))
				default:
					cells = append(cells, Refuse[st, ev](s, e, "r"))
				}
			}
		}
		tb := New("p", states, events, cells...)
		for _, s := range tb.States() {
			for _, e := range tb.Events() {
				out, err := tb.Step(s, e)
				if len(out) == 0 && err == nil {
					return false
				}
				for _, o := range out {
					if o.Kind == To && !contains(states, o.State) {
						return false
					}
				}
			}
		}
		return true
	}
	if err := quick.Check(prop, nil); err != nil {
		t.Fatal(err)
	}
}

func contains(xs []st, x st) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

func TestCopiesAreIsolated(t *testing.T) {
	tb := sample()
	tb.States()[0] = "zzz"
	tb.Events()[0] = "zzz"
	out, _ := tb.Step("a", "stop")
	out[0] = Outcome[st]{Kind: Deleted}
	again, _ := tb.Step("a", "stop")
	if again[0].Kind != To || tb.States()[0] != "a" || tb.Events()[0] != "E1 go" || tb.Name() != "sample" {
		t.Fatal("a caller changed the table")
	}
}
