package lumen

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"

	"lumilio.dev/server/internal/kernel/table"
	"lumilio.dev/server/internal/kernel/table/tabletest"
)

func TestTableConformsToMachineFile(t *testing.T) { tabletest.Conform(t, DiscoveryTable) }

// The table, cell by cell, written by hand from
// migration/design/machines/lumen-discovery-backend.md (amendments 512, 513):
// the states a cell names, in any order, or nil for a cell that only refuses.
// No cell both names a state and refuses.
func TestCellsByHand(t *testing.T) {
	const (
		N = StateNone
		X = StateDisabled
		S = StateStarting
		H = StateHealthy
		D = StateDegraded
	)
	refused := []State(nil)
	want := map[State]map[Event][]State{
		N: {
			EvSourceCreated: {S}, EvScanStarted: refused, EvScanSucceeded: refused, EvScanFailed: refused,
			EvBrokerSuccess: refused, EvBrokerFailure: refused, EvStaticResolved: refused,
			EvSupervisorStarting: refused, EvSupervisorActive: refused, EvSupervisorFailure: refused,
			EvMLDisabled: {X},
		},
		X: {
			EvSourceCreated: refused, EvScanStarted: refused, EvScanSucceeded: refused, EvScanFailed: refused,
			EvBrokerSuccess: refused, EvBrokerFailure: refused, EvStaticResolved: refused,
			EvSupervisorStarting: refused, EvSupervisorActive: refused, EvSupervisorFailure: refused,
			EvMLDisabled: refused,
		},
		S: {
			EvSourceCreated: refused, EvScanStarted: {S}, EvScanSucceeded: {H}, EvScanFailed: {D},
			EvBrokerSuccess: {H}, EvBrokerFailure: {D}, EvStaticResolved: {H},
			EvSupervisorStarting: {S}, EvSupervisorActive: {S}, EvSupervisorFailure: {D},
			EvMLDisabled: refused,
		},
		H: {
			EvSourceCreated: refused, EvScanStarted: {H}, EvScanSucceeded: {H}, EvScanFailed: {D},
			EvBrokerSuccess: {H}, EvBrokerFailure: {D}, EvStaticResolved: {H},
			EvSupervisorStarting: {H}, EvSupervisorActive: {H}, EvSupervisorFailure: {D},
			EvMLDisabled: refused,
		},
		D: {
			EvSourceCreated: refused, EvScanStarted: {D}, EvScanSucceeded: {H, D}, EvScanFailed: {D},
			EvBrokerSuccess: {H, D}, EvBrokerFailure: {D}, EvStaticResolved: {D},
			EvSupervisorStarting: {D}, EvSupervisorActive: {S, H, D}, EvSupervisorFailure: {D},
			EvMLDisabled: refused,
		},
	}
	if got := DiscoveryTable.States(); !slices.Equal(got, []State{N, X, S, H, D}) {
		t.Fatalf("states %v", got)
	}
	cells := 0
	for _, from := range DiscoveryTable.States() {
		for _, ev := range DiscoveryTable.Events() {
			w, ok := want[from][ev]
			if !ok {
				t.Fatalf("(%s, %s) has no hand-written cell", from, ev)
			}
			cells++
			outs, refusal := DiscoveryTable.Step(from, ev)
			var got []State
			for _, o := range outs {
				if o.Kind != table.To {
					t.Errorf("(%s, %s): outcome of kind %d", from, ev, o.Kind)
				}
				got = append(got, o.State)
			}
			slices.Sort(got)
			ws := slices.Clone(w)
			slices.Sort(ws)
			if !slices.Equal(got, ws) {
				t.Errorf("(%s, %s) names %v, want %v", from, ev, got, ws)
			}
			if (refusal != nil) != (w == nil) {
				t.Errorf("(%s, %s): refusal %v, want refused=%v", from, ev, refusal, w == nil)
			}
			var r *table.Refusal
			if refusal != nil && (!errors.As(refusal, &r) || r.Reason != "not-applicable") {
				t.Errorf("(%s, %s): refusal %v is not the table's not-applicable", from, ev, refusal)
			}
		}
	}
	if cells != 55 {
		t.Fatalf("%d cells, want 55", cells)
	}
}

// kind is which child resolver a source is: the client builds an mDNS, a
// broker and a static one (HN:152-160).
type kind int

const (
	mdns kind = iota
	broker
	static
)

// childStates are the states the SDK's own writes can give each child: the
// static resolver never writes degraded (ST:39, :77).
var childStates = map[kind][]State{
	mdns:   {StateStarting, StateHealthy, StateDegraded},
	broker: {StateStarting, StateHealthy, StateDegraded},
	static: {StateStarting, StateHealthy},
}

// sdk is the oracle: what each event of a running source writes into the two
// facts, read from the pinned SDK (the machine file's Events and Derivation),
// and whether the event reaches a source of that kind at all.
func sdk(k kind, f Source, ev Event) (Source, bool) {
	switch ev {
	case EvScanStarted: // MD:186-193: starting only while no scan completed, which is the child in starting
		return f, k == mdns
	case EvScanSucceeded: // MD:295
		f.Child = StateHealthy
		return f, k == mdns
	case EvScanFailed: // MD:320
		f.Child = StateDegraded
		return f, k == mdns
	case EvBrokerSuccess: // BR:165
		f.Child = StateHealthy
		return f, k == broker
	case EvBrokerFailure: // BR:154
		f.Child = StateDegraded
		return f, k == broker
	case EvStaticResolved: // ST:77
		f.Child = StateHealthy
		return f, k == static
	case EvSupervisorStarting: // CP:232-241: the supervisor's own State only, not read
		return f, true
	case EvSupervisorActive: // CP:243-253
		f.Flagged = false
		return f, true
	case EvSupervisorFailure: // CP:255-266
		f.Flagged = true
		return f, true
	case EvSourceCreated, EvMLDisabled:
		return f, false
	}
	return f, false
}

// Property: for every source the SDK can hold and every event that reaches it,
// the state derived after the event's write is an outcome of the cell of the
// state derived before, Decide answers exactly it; and every outcome a running
// row's cell names is reached by some such source (the table names no state
// the SDK cannot give).
func TestDecideFollowsTheSDK(t *testing.T) {
	reached := map[State]map[Event]map[State]bool{}
	for _, k := range []kind{mdns, broker, static} {
		for _, child := range childStates[k] {
			for _, flagged := range []bool{false, true} {
				before := Source{Flagged: flagged, Child: child}
				for _, ev := range DiscoveryTable.Events() {
					after, ok := sdk(k, before, ev)
					if !ok {
						continue
					}
					got, err := Decide(before, ev, after)
					if err != nil || got != after.State() {
						t.Errorf("kind %d %+v x %s -> %+v: Decide = %q, %v; want %s", k, before, ev, after, got, err, after.State())
						continue
					}
					from := before.State()
					if reached[from] == nil {
						reached[from] = map[Event]map[State]bool{}
					}
					if reached[from][ev] == nil {
						reached[from][ev] = map[State]bool{}
					}
					reached[from][ev][got] = true
				}
			}
		}
	}
	for _, from := range []State{StateStarting, StateHealthy, StateDegraded} {
		for _, ev := range DiscoveryTable.Events() {
			outs, _ := DiscoveryTable.Step(from, ev)
			for _, o := range outs {
				if !reached[from][ev][o.State] {
					t.Errorf("(%s, %s) names %s, which no source the SDK holds reaches", from, ev, o.State)
				}
			}
		}
	}
}

// The creates are stepped from (none) and nowhere else (amendment 512).
func TestCreates(t *testing.T) {
	if got, err := DecideCreate(EvSourceCreated, Source{Child: StateStarting}); err != nil || got != StateStarting {
		t.Errorf("E1 = %q, %v; want starting", got, err)
	}
	if got, err := DecideCreate(EvMLDisabled, Source{Child: StateDisabled}); err != nil || got != StateDisabled {
		t.Errorf("E11 = %q, %v; want disabled", got, err)
	}
	// A created source is never made in another state.
	for _, c := range []struct {
		ev   Event
		made Source
	}{
		{EvSourceCreated, Source{Child: StateHealthy}},
		{EvSourceCreated, Source{Flagged: true, Child: StateStarting}},
		{EvMLDisabled, Source{Child: StateStarting}},
	} {
		if got, err := DecideCreate(c.ev, c.made); !errors.Is(err, ErrTarget) || got != "" {
			t.Errorf("DecideCreate(%s, %+v) = %q, %v; want ErrTarget", c.ev, c.made, got, err)
		}
	}
	// No other event creates, and no existing source is made again.
	if got, err := DecideCreate(EvScanStarted, Source{Child: StateStarting}); !isRefusal(err) || got != "" {
		t.Errorf("(none) x E2 = %q, %v; want a refusal", got, err)
	}
	disabled := Source{Child: StateDisabled}
	for _, ev := range []Event{EvSourceCreated, EvMLDisabled} {
		if got, err := Decide(disabled, ev, Source{Child: StateStarting}); !isRefusal(err) || got != "" {
			t.Errorf("disabled x %s = %q, %v; want a refusal", ev, got, err)
		}
		if got, err := Decide(disabled, ev, disabled); !isRefusal(err) || got != "" {
			t.Errorf("disabled x %s (unchanged) = %q, %v; want a refusal", ev, got, err)
		}
		for _, running := range []State{StateStarting, StateHealthy, StateDegraded} {
			if _, err := Decide(Source{Child: running}, ev, Source{Child: StateStarting}); !isRefusal(err) {
				t.Errorf("%s x %s = %v; want a refusal", running, ev, err)
			}
		}
	}
}

// A cell with several outcomes is answered by the derivation, not by a choice:
// degraded x E9 gives the child's state once the flag clears.
func TestDecideDerivesAMultiOutcomeCell(t *testing.T) {
	for _, child := range []State{StateStarting, StateHealthy, StateDegraded} {
		got, err := Decide(Source{Flagged: true, Child: child}, EvSupervisorActive, Source{Child: child})
		if err != nil || got != child {
			t.Errorf("degraded(flag, %s) x E9 = %q, %v; want %s", child, got, err, child)
		}
	}
	// A degraded source that took a scan under the flag stays degraded.
	if got, err := Decide(Source{Flagged: true, Child: StateDegraded}, EvScanSucceeded, Source{Flagged: true, Child: StateHealthy}); err != nil || got != StateDegraded {
		t.Errorf("degraded(flag) x E3 = %q, %v; want degraded", got, err)
	}
	// A state the cell does not name is ErrTarget, whatever wraps it.
	_, err := Decide(Source{Child: StateStarting}, EvScanSucceeded, Source{Child: StateDegraded})
	if !errors.Is(fmt.Errorf("outer: %w", err), ErrTarget) || isRefusal(err) {
		t.Errorf("starting x E3 -> degraded = %v; want ErrTarget", err)
	}
	if _, err := Decide(Source{Child: StateDegraded}, EvStaticResolved, Source{Child: StateHealthy}); !errors.Is(err, ErrTarget) {
		t.Errorf("degraded x E7 -> healthy = %v; want ErrTarget (E7 does not clear the flag)", err)
	}
	// A refusal is the table's own error and survives wrapping.
	_, err = Decide(Source{Child: StateStarting}, EvSourceCreated, Source{Child: StateStarting})
	var r *table.Refusal
	if !errors.As(fmt.Errorf("outer: %w", err), &r) || r.Machine != "lumen-discovery-backend" || r.State != "starting" {
		t.Errorf("starting x E1 = %v; want the table's refusal", err)
	}
	// A state outside the table is never taken.
	if got, err := Decide(Source{Child: "bogus"}, EvScanSucceeded, Source{Child: StateHealthy}); !isRefusal(err) || got != "" {
		t.Errorf("bogus x E3 = %q, %v", got, err)
	}
}

func TestSourceState(t *testing.T) {
	for _, child := range []State{StateStarting, StateHealthy, StateDegraded, StateDisabled} {
		if got := (Source{Child: child}).State(); got != child {
			t.Errorf("clear flag, child %s: %s", child, got)
		}
		if got := (Source{Flagged: true, Child: child}).State(); got != StateDegraded {
			t.Errorf("flag set, child %s: %s", child, got)
		}
	}
}

func isRefusal(err error) bool {
	var r *table.Refusal
	return errors.As(err, &r)
}

func TestFoldCases(t *testing.T) {
	cases := []struct {
		in   []State
		want State
	}{
		{nil, StateDisabled},
		{[]State{StateDisabled}, StateDisabled},
		{[]State{StateNone, StateHealthy}, StateHealthy},
		{[]State{StateHealthy}, StateHealthy},
		{[]State{StateHealthy, StateStarting}, StateStarting},
		{[]State{StateStarting, StateDegraded, StateHealthy}, StateDegraded},
		{[]State{StateDegraded, StateStarting}, StateDegraded},
		{[]State{"unfamiliar", StateHealthy}, StateHealthy},
		{[]State{"unfamiliar"}, StateDisabled},
	}
	for _, c := range cases {
		if got := Fold(c.in); got != c.want {
			t.Errorf("Fold(%v) = %s, want %s", c.in, got, c.want)
		}
	}
}

// Property: the fold does not depend on the order of the sources, and it is
// the worst state present (degraded > starting > healthy > disabled).
func TestFoldIsOrderFreeAndWorstWins(t *testing.T) {
	all := []State{StateDisabled, StateStarting, StateHealthy, StateDegraded, "unfamiliar"}
	rank := map[State]int{StateDisabled: 0, "unfamiliar": 0, StateHealthy: 1, StateStarting: 2, StateDegraded: 3}
	rng := rand.New(rand.NewPCG(1, 2))
	for i := 0; i < 2000; i++ {
		in := make([]State, rng.IntN(7))
		for j := range in {
			in[j] = all[rng.IntN(len(all))]
		}
		want := StateDisabled
		for _, s := range in {
			if rank[s] > rank[want] {
				want = s
			}
		}
		if got := Fold(in); got != want {
			t.Fatalf("Fold(%v) = %s, want %s", in, got, want)
		}
		shuffled := slices.Clone(in)
		rng.Shuffle(len(shuffled), func(a, b int) { shuffled[a], shuffled[b] = shuffled[b], shuffled[a] })
		if Fold(shuffled) != Fold(in) {
			t.Fatalf("Fold depends on order: %v vs %v", in, shuffled)
		}
	}
}

func TestOfferingTask(t *testing.T) {
	cases := []struct {
		contract string
		attrs    map[string]string
		want     string
	}{
		{ContractEmbedImage, nil, TaskSemanticImageEmbed},
		{ContractEmbedText, map[string]string{"embedding.space": "x"}, TaskSemanticTextEmbed},
		{ContractClassifyImage, map[string]string{AttrClassifyDomain: "species"}, TaskSpeciesClassify},
		{ContractClassifyImage, map[string]string{AttrClassifyDomain: "scene"}, ""},
		{ContractClassifyImage, nil, ""},
		{ContractOCR, nil, TaskOCR},
		{ContractFaceRecognize, nil, TaskFaceRecognition},
		{"openai.embeddings/1", nil, ""},
		{"", nil, ""},
	}
	for _, c := range cases {
		if got := OfferingTask(c.contract, c.attrs); got != c.want {
			t.Errorf("OfferingTask(%q, %v) = %q, want %q", c.contract, c.attrs, got, c.want)
		}
	}
	// Every task has a selector that maps back to itself.
	for _, task := range Tasks {
		sel, ok := TaskSelector(task)
		if !ok || OfferingTask(sel.Contract, sel.Attributes) != task {
			t.Errorf("task %s: selector %v does not round-trip", task, sel)
		}
	}
	if _, ok := TaskSelector("nope"); ok {
		t.Error("TaskSelector accepted an unknown task")
	}
}

func TestClassifyEveryBranch(t *testing.T) {
	cases := []struct {
		name string
		n    Node
		want NodeState
	}{
		{"connecting", Node{}, NodeState{"connecting", "pending", ""}},
		{"failed attempt", Node{LastError: "dial"}, NodeState{"unavailable", "pending", "transport_unavailable"}},
		{"problem", Node{Described: true, Problem: "v1"}, NodeState{"ready", "incompatible", "protocol_incompatible"}},
		{"ready", Node{Described: true}, NodeState{"ready", "compatible", ""}},
		// A problem on a node that is not described is not read: undescribed wins.
		{"undescribed with problem", Node{Problem: "v1"}, NodeState{"connecting", "pending", ""}},
	}
	for _, c := range cases {
		if got := Classify(c.n); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestNodeTasksDedupSortAndProblem(t *testing.T) {
	n := Node{Described: true, Offerings: []Offering{
		{Contract: ContractOCR, Model: "ocr-b"},
		{Contract: ContractEmbedImage, Model: "clip"},
		{Contract: ContractOCR, Model: "ocr-a"},
		{Contract: ContractOCR, Model: "ocr-a"},
		{Contract: "unused/1", Model: "zzz"},
		{Contract: ContractClassifyImage, Model: "bio", Attributes: map[string]string{AttrClassifyDomain: "species"}},
	}}
	got := NodeTasks(n)
	want := []NodeTask{{TaskSpeciesClassify, "bio"}, {TaskOCR, "ocr-a"}, {TaskOCR, "ocr-b"}, {TaskSemanticImageEmbed, "clip"}}
	// bioclip_classify < ocr < semantic_image_embed
	if !slices.Equal(got, want) {
		t.Fatalf("tasks = %v, want %v", got, want)
	}
	n.Problem = "incompatible"
	if got := NodeTasks(n); got == nil || len(got) != 0 {
		t.Fatalf("a node with a problem offers %v, want an empty non-nil list", got)
	}
}

func TestCountNodes(t *testing.T) {
	active := Node{ID: "a", Described: true, Offerings: []Offering{{Contract: ContractOCR, Model: "m"}}}
	idle := Node{ID: "b", Described: true, Offerings: []Offering{{Contract: "unused/1", Model: "m"}}}
	bad := Node{ID: "c", Described: true, Problem: "v1", Offerings: []Offering{{Contract: ContractOCR, Model: "m"}}}
	conn := Node{ID: "d"}
	down := Node{ID: "e", LastError: "x"}
	got := Count([]Node{active, idle, bad, conn, down})
	want := Counts{Discovered: 5, Active: 1, Connecting: 1, Unavailable: 1, Pending: 2, Incompatible: 1}
	if got != want {
		t.Fatalf("counts = %+v, want %+v", got, want)
	}
	if got := Count(nil); got != (Counts{}) {
		t.Fatalf("no nodes: %+v", got)
	}
}

func TestEncodedImageRefusesEmpty(t *testing.T) {
	for _, c := range []struct {
		b  []byte
		ct string
	}{{nil, "image/jpeg"}, {[]byte{}, "image/jpeg"}, {[]byte{1}, ""}} {
		if _, err := NewEncodedImage(c.b, c.ct); !errors.Is(err, ErrNoImage) {
			t.Errorf("NewEncodedImage(%v, %q) = %v, want ErrNoImage", c.b, c.ct, err)
		}
	}
	img, err := NewEncodedImage([]byte{1, 2}, "image/jpeg")
	if err != nil || img.ContentType() != "image/jpeg" || len(img.Bytes()) != 2 {
		t.Fatalf("image = %+v, %v", img, err)
	}
	if ErrNoImage.Error() != "lumen inference needs an encoded image" || ErrDisabled.Error() != "lumen ML integration is disabled" {
		t.Fatal("the legacy error texts changed")
	}
}

func TestAestheticScore(t *testing.T) {
	if _, ok := (Embedding{}).AestheticScore(); ok {
		t.Fatal("score from nothing")
	}
	if s, ok := (Embedding{Scores: map[string]float32{"aesthetic": 0.5}}).AestheticScore(); !ok || s != 0.5 {
		t.Fatalf("score = %v %v", s, ok)
	}
}
