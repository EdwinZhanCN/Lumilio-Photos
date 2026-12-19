package asset

import (
	"encoding/json"
	"errors"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"testing/quick"

	"lumilio.dev/server/internal/kernel/table"
)

var allEntryStates = []EntryState{EntryPendingHash, EntryPresent, EntryMissing, EntryUnsupported, EntryTrashed}

// Invariant (asset-lifecycle L1 to L4): the lifecycle an Asset gets is a
// function of the set of its entry states, whatever their order, and it is the
// one the old triggers computed: active over missing over trashed, and no
// opinion for no entry or only unsupported ones.
func TestAssessIsAFunctionOfTheSetOfStates(t *testing.T) {
	f := func(seed uint64, n uint8) bool {
		r := rand.New(rand.NewPCG(seed, 1))
		var es []EntryState
		for range int(n % 8) {
			es = append(es, allEntryStates[r.IntN(len(allEntryStates))])
		}
		want, wantOK := assessByDefinition(es)
		got, ok := Assess(es)
		if got != want || ok != wantOK {
			return false
		}
		shuffled := slices.Clone(es)
		r.Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
		got2, ok2 := Assess(shuffled)
		return got2 == got && ok2 == ok
	}
	if err := quick.Check(f, nil); err != nil {
		t.Error(err)
	}
}

func assessByDefinition(es []EntryState) (LifecycleState, bool) {
	has := func(ss ...EntryState) bool {
		for _, e := range es {
			if slices.Contains(ss, e) {
				return true
			}
		}
		return false
	}
	switch {
	case has(EntryPresent, EntryPendingHash):
		return LifecycleActive, true
	case has(EntryMissing):
		return LifecycleMissing, true
	case has(EntryTrashed):
		return LifecycleTrashed, true
	}
	return "", false
}

// Every cell of the lifecycle table that Recompute reaches: from each stored
// state and each entry set, the result is the table's own outcome, and the
// only outcome the entries allow. No input makes the state fall outside the
// three, and an Asset with nothing to say about it keeps its state (L4).
func TestRecomputeCellByCell(t *testing.T) {
	sets := [][]EntryState{nil, {EntryUnsupported}, {EntryPresent}, {EntryPendingHash}, {EntryMissing}, {EntryTrashed},
		{EntryMissing, EntryTrashed}, {EntryPresent, EntryMissing}, {EntryTrashed, EntryUnsupported}}
	for _, from := range []LifecycleState{LifecycleActive, LifecycleMissing, LifecycleTrashed} {
		for _, es := range sets {
			next, changed, err := Recompute(from, es)
			if err != nil {
				t.Fatalf("%s %v: %v", from, es, err)
			}
			want, ok := assessByDefinition(es)
			if !ok {
				want = from
			}
			if next != want || changed != (want != from) {
				t.Errorf("%s %v = %s changed=%v, want %s", from, es, next, changed, want)
			}
		}
	}
	// No Asset row, no recompute: the table refuses every L event on (none) and (gone).
	for _, from := range []LifecycleState{LifecycleNone, LifecycleGone} {
		if _, _, err := Recompute(from, []EntryState{EntryPresent}); !errors.Is(err, ErrRefused) {
			t.Errorf("%s: recompute is not refused: %v", from, err)
		}
	}
}

// Invariant: GuardEntry lets exactly the transitions the table has, no more.
func TestGuardEntryIsTheTable(t *testing.T) {
	for _, from := range EntryTable.States() {
		for _, ev := range EntryTable.Events() {
			outs, _ := EntryTable.Step(from, ev)
			for _, to := range EntryTable.States() {
				allowed := false
				for _, o := range outs {
					allowed = allowed || (o.Kind == table.To && o.State == to)
				}
				err := GuardEntry(from, ev, to)
				if allowed != (err == nil) {
					t.Errorf("%s x %s -> %s: allowed=%v, guard error %v", from, ev, to, allowed, err)
				}
				if err != nil && !errors.Is(err, ErrRefused) {
					t.Errorf("%s x %s -> %s: error is not a refusal: %v", from, ev, to, err)
				}
			}
		}
	}
}

// Invariants of the entry table that the store relies on: A1 is an insert
// stepped from (none) and leaves an existing row as it is (amendment 527), a
// purge never selects a live entry, and a trashed entry is never observed by a
// scan.
func TestEntryTableInvariants(t *testing.T) {
	for _, s := range allEntryStates {
		outs, refusal := EntryTable.Step(s, EntryOnA1FileAppeared)
		if refusal != nil || len(outs) != 1 || outs[0] != (table.Outcome[EntryState]{Kind: table.To, State: s}) {
			t.Errorf("A1 on an existing %s row: %v, %v; want -> %s", s, outs, refusal, s)
		}
	}
	if outs, refusal := EntryTable.Step(EntryGone, EntryOnA1FileAppeared); len(outs) != 0 || refusal == nil {
		t.Errorf("A1 on (gone): %v, %v; want only a refusal", outs, refusal)
	}
	for _, s := range []EntryState{EntryPendingHash, EntryPresent, EntryUnsupported} {
		if err := GuardEntry(s, EntryOnD1PurgeEntry, EntryGone); err == nil {
			t.Errorf("D1 purges a %s entry", s)
		}
	}
	for _, s := range []EntryState{EntryMissing, EntryTrashed} {
		if err := GuardEntry(s, EntryOnD1PurgeEntry, EntryGone); err != nil {
			t.Errorf("D1 on %s: %v", s, err)
		}
	}
	for _, s := range allEntryStates {
		if err := GuardEntry(s, EntryOnD2PurgeRepository, EntryGone); err != nil {
			t.Errorf("D2 on %s: %v", s, err)
		}
	}
	for _, ev := range []EntryEvent{EntryOnA2TupleChanged, EntryOnA3Unchanged, EntryOnA4aFileReturnedUnchanged, EntryOnA4bFileReturnedChanged, EntryOnA5Settling} {
		outs, refusal := EntryTable.Step(EntryTrashed, ev)
		if len(outs) != 0 || refusal == nil {
			t.Errorf("a scan event %s takes a trashed entry: %v", ev, outs)
		}
	}
}

func TestStored(t *testing.T) {
	for _, s := range EntryTable.States() {
		want := slices.Contains(allEntryStates, s)
		if s.Stored() != want {
			t.Errorf("%s.Stored() = %v", s, s.Stored())
		}
	}
	if !EntryUnsupported.Live() || EntryMissing.Live() || EntryTrashed.Live() {
		t.Error("Live")
	}
}

// DecideRebind over every reachable input, as an explicit table written from
// the legacy hash commit (storage/scan/hash.go:242-300) and amendment 019, not
// from the function: the three cases of INV-39 and the cases around them.
func TestDecideRebind(t *testing.T) {
	cases := []struct {
		name                         string
		bound, same, existing, other bool
		want                         Rebind
	}{
		{"unbound, nothing known", false, false, false, false, NewAsset},
		{"unbound, nothing known, other entries are moot", false, false, false, true, NewAsset},
		{"unbound, owner has an Asset of the content", false, false, true, false, UseExisting},
		{"unbound, owner has an Asset, other entries moot", false, false, true, true, UseExisting},
		{"bound, same content (a re-hash)", true, true, false, false, KeepAsset},
		{"bound, same content, other entries", true, true, false, true, KeepAsset},
		{"bound, same content, existing is its own Asset", true, true, true, false, KeepAsset},
		{"bound, same content, existing and other entries", true, true, true, true, KeepAsset},
		{"bound, new content, sole entry: the Asset is re-pointed", true, false, false, false, Repoint},
		{"bound, new content, another entry (amendment 019): a new Asset", true, false, false, true, NewAsset},
		{"bound, new content, owner has an Asset of it", true, false, true, false, UseExisting},
		{"bound, new content, owner has an Asset, other entries", true, false, true, true, UseExisting},
	}
	for _, c := range cases {
		f := RebindFacts{Bound: c.bound, SameContent: c.same, ExistingForContent: c.existing, OtherEntries: c.other}
		if got := DecideRebind(f); got != c.want {
			t.Errorf("%s: %+v = %v, want %v", c.name, f, got, c.want)
		}
	}
}

func TestPickPrimary(t *testing.T) {
	m := func(id string, rel Relation, pos int64, at int64, lc LifecycleState) Member {
		return Member{AssetID: id, Relation: rel, Position: pos, CreatedAt: at, Lifecycle: lc}
	}
	members := []Member{
		m("raw", RelRawOriginal, 0, 1, LifecycleActive),
		m("jpg", RelJPEGOriginal, 0, 2, LifecycleActive),
		m("edit", RelEditedVersion, 0, 3, LifecycleActive),
		m("gone", RelJPEGOriginal, 0, 0, LifecycleMissing),
	}
	if got := PickPrimary(members, "raw"); got != "jpg" {
		t.Errorf("primary = %s, want jpg: the best active relation, not a missing one", got)
	}
	// Keeps the current primary when no member is active.
	inactive := []Member{m("a", RelOriginal, 0, 1, LifecycleMissing), m("b", RelJPEGOriginal, 0, 2, LifecycleTrashed)}
	if got := PickPrimary(inactive, "a"); got != "a" {
		t.Errorf("no active member: primary = %s, want the current one", got)
	}
	// Re-pick after a purge prefers an active member, then the best of the rest.
	if got, ok := RepickPrimary(inactive); !ok || got != "b" {
		t.Errorf("repick = %s %v, want b", got, ok)
	}
	if _, ok := RepickPrimary(nil); ok {
		t.Error("an empty item has no primary")
	}
	mixed := []Member{m("a", RelJPEGOriginal, 0, 1, LifecycleMissing), m("z", RelOriginal, 5, 9, LifecycleActive)}
	if got, _ := RepickPrimary(mixed); got != "z" {
		t.Errorf("repick = %s, want the active z", got)
	}
}

// Invariant: the primary is a member, an active one whenever one exists, and
// the choice does not depend on the order the members are listed in.
func TestPickPrimaryProperties(t *testing.T) {
	f := func(seed uint64, n uint8) bool {
		r := rand.New(rand.NewPCG(seed, 2))
		var ms []Member
		for i := range int(n%6) + 1 {
			ms = append(ms, Member{
				AssetID:   string(rune('a' + i)),
				Relation:  Relations[r.IntN(len(Relations))],
				Position:  int64(r.IntN(3)),
				CreatedAt: int64(r.IntN(4)),
				Lifecycle: []LifecycleState{LifecycleActive, LifecycleMissing, LifecycleTrashed}[r.IntN(3)],
			})
		}
		got := PickPrimary(ms, "current")
		anyActive := false
		for _, m := range ms {
			anyActive = anyActive || m.Lifecycle == LifecycleActive
		}
		if !anyActive {
			return got == "current"
		}
		ok := false
		for _, m := range ms {
			if m.AssetID == got {
				ok = m.Lifecycle == LifecycleActive
			}
		}
		shuffled := slices.Clone(ms)
		r.Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
		a, _ := RepickPrimary(ms)
		b, _ := RepickPrimary(shuffled)
		return ok && PickPrimary(shuffled, "current") == got && a == b
	}
	if err := quick.Check(f, nil); err != nil {
		t.Error(err)
	}
}

func TestVanishAndRestore(t *testing.T) {
	cases := []struct {
		f    VanishFacts
		want Vanish
	}{
		{VanishFacts{Kind: File, Bound: true}, VanishMissing},
		{VanishFacts{Kind: File, Bound: true, OtherPresent: true}, VanishDrop},
		{VanishFacts{Kind: File, Bound: true, TrashedTwin: true}, VanishDrop},
		{VanishFacts{Kind: File}, VanishDrop},
		{VanishFacts{Kind: Directory, Bound: true}, VanishDrop},
	}
	for _, c := range cases {
		if got := DecideVanish(c.f); got != c.want {
			t.Errorf("%+v = %v, want %v", c.f, got, c.want)
		}
	}
	if VanishEvent(VanishMissing) != EntryOnA6VanishedSoleCopy || VanishEvent(VanishDrop) != EntryOnA7VanishedDropped {
		t.Error("vanish events")
	}
	a := Stat{Size: 10, MtimeNS: 5, CheckedNS: 7}
	if RestoredState(a, Stat{Size: 10, MtimeNS: 5, CheckedNS: 99}) != EntryPresent {
		t.Error("the same size and mtime restore to present")
	}
	if RestoredState(a, Stat{Size: 11, MtimeNS: 5, CheckedNS: 99}) != EntryPendingHash {
		t.Error("another size restores to pending_hash")
	}
	if RestoredState(Stat{}, Stat{}) != EntryPendingHash {
		t.Error("a cleared tuple is never the same")
	}
}

func TestGeohash(t *testing.T) {
	h, ok := Geohash(57.64911, 10.40744, 11)
	if !ok || h != "u4pruydqqvj" {
		t.Errorf("geohash = %q %v", h, ok)
	}
	for _, c := range [][3]float64{{91, 0, 5}, {0, 181, 5}, {0, 0, 0}} {
		if _, ok := Geohash(c[0], c[1], int(c[2])); ok {
			t.Errorf("%v encoded", c)
		}
	}
	lat, lng := 10.0, 20.0
	if a, b := NormalizedGPS(&lat, &lng); a == nil || b == nil || *a != 10 {
		t.Error("a valid pair is kept")
	}
	bad := 200.0
	if a, b := NormalizedGPS(&lat, &bad); a != nil || b != nil {
		t.Error("an out-of-range pair is dropped")
	}
	if a, _ := NormalizedGPS(&lat, nil); a != nil {
		t.Error("an incomplete pair is dropped")
	}
}

func TestFacts(t *testing.T) {
	got, err := PreserveDescription(json.RawMessage(`{"description":"mine","description_edited":true,"camera":"x"}`), json.RawMessage(`{"description":"from file","camera":"y"}`))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(got, &m); err != nil || m["description"] != "mine" || m["camera"] != "y" || m["description_edited"] != true {
		t.Errorf("preserved = %s, %v", got, err)
	}
	same, _ := PreserveDescription(json.RawMessage(`{"description":"a"}`), json.RawMessage(`{"description":"b"}`))
	if string(same) != `{"description":"b"}` {
		t.Errorf("an unedited description follows the file: %s", same)
	}
	if HasStoredExif("") || HasStoredExif(" null ") || HasStoredExif("{}") || !HasStoredExif(`{"a":1}`) {
		t.Error("HasStoredExif")
	}
	five, zero := int64(5), int64(0)
	in := Imported{Rating: &five, Keywords: []string{"k"}}
	if out := PrepareImported(true, &zero, in); out.Rating == nil || len(out.Keywords) != 1 {
		t.Error("the first read imports")
	}
	if out := PrepareImported(false, nil, in); out.Rating != nil || out.Keywords != nil {
		t.Error("a re-read imports nothing")
	}
	if out := PrepareImported(true, &five, in); out.Rating != nil {
		t.Error("a rated Asset keeps its rating")
	}
	if StatusFailed.Doc() != `{"state":"failed"}` || Status("x").Valid() {
		t.Error("status")
	}
	if Photo.MediaKind() != KindPhoto || Type("x").MediaKind() != "" || !Audio.Valid() {
		t.Error("type")
	}
}

// TestDecideVanishStep checks the walk's vanish decision (amendment 492) case
// by case, then over every state, vanish event, moved flag and fact.
func TestDecideVanishStep(t *testing.T) {
	sole := VanishFacts{Kind: File, Bound: true}
	unbound := VanishFacts{Kind: File}
	other := VanishFacts{Kind: File, Bound: true, OtherPresent: true}
	dir := VanishFacts{Kind: Directory}
	A2, A6, A7, A8 := EntryOnA2TupleChanged, EntryOnA6VanishedSoleCopy, EntryOnA7VanishedDropped, EntryOnA8KindChanged
	cases := []struct {
		name  string
		from  EntryState
		ev    EntryEvent
		moved bool
		f     VanishFacts
		want  VanishStep
		err   error
	}{
		{"moved present A6 sole", EntryPresent, A6, true, sole, VanishStep{A6, EntryPresent}, nil},
		{"moved present A6 unbound", EntryPresent, A6, true, unbound, VanishStep{A7, EntryPresent}, nil},
		{"moved pending_hash A7", EntryPendingHash, A7, true, unbound, VanishStep{A7, EntryPendingHash}, nil},
		{"moved present A8", EntryPresent, A8, true, sole, VanishStep{A8, EntryPresent}, nil},
		{"moved trashed A6", EntryTrashed, A6, true, sole, VanishStep{}, ErrRefused},
		{"moved missing A6", EntryMissing, A6, true, sole, VanishStep{}, ErrRefused},
		{"moved missing A8", EntryMissing, A8, true, sole, VanishStep{A8, EntryMissing}, nil},
		{"moved unsupported A6", EntryUnsupported, A6, true, sole, VanishStep{}, ErrNoOutcome},
		{"present A6 sole", EntryPresent, A6, false, sole, VanishStep{A6, EntryMissing}, nil},
		{"present A6 unbound", EntryPresent, A6, false, unbound, VanishStep{A7, EntryGone}, nil},
		{"present A6 other present", EntryPresent, A6, false, other, VanishStep{A7, EntryGone}, nil},
		{"present A8 sole", EntryPresent, A8, false, sole, VanishStep{A8, EntryMissing}, nil},
		{"present A8 directory", EntryPresent, A8, false, dir, VanishStep{A8, EntryGone}, nil},
		{"missing A8", EntryMissing, A8, false, sole, VanishStep{A8, EntryMissing}, nil},
		{"unsupported A6 sole", EntryUnsupported, A6, false, sole, VanishStep{A6, EntryMissing}, nil},
		{"A2 is not a vanish", EntryPresent, A2, false, sole, VanishStep{}, ErrNoOutcome},
	}
	for _, c := range cases {
		got, err := DecideVanishStep(c.from, c.ev, c.moved, c.f)
		if c.err != nil {
			if !errors.Is(err, c.err) {
				t.Errorf("%s: err %v, want %v", c.name, err, c.err)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("%s: %+v, %v; want %+v", c.name, got, err, c.want)
		}
	}

	// Over every state x {A6, A7, A8} x moved x the sixteen facts: a result is
	// one of the cell's own outcomes; moved means nothing is written (To is
	// the row's state); not moved means a write, except missing x A8.
	for _, from := range append([]EntryState{EntryNone, EntryGone}, allEntryStates...) {
		for _, ev := range []EntryEvent{A6, A7, A8} {
			for _, moved := range []bool{false, true} {
				for bits := 0; bits < 16; bits++ {
					f := VanishFacts{Kind: File, Bound: bits&1 != 0, OtherPresent: bits&2 != 0, TrashedTwin: bits&4 != 0}
					if bits&8 != 0 {
						f.Kind = Directory
					}
					step, err := DecideVanishStep(from, ev, moved, f)
					if err != nil {
						if !errors.Is(err, ErrRefused) && !errors.Is(err, ErrNoOutcome) {
							t.Errorf("%s x %s moved=%v %+v: %v", from, ev, moved, f, err)
						}
						continue
					}
					outs, _ := EntryTable.Step(from, step.Event)
					if !slices.ContainsFunc(outs, func(o table.Outcome[EntryState]) bool {
						return o.Kind == table.To && o.State == step.To
					}) {
						t.Errorf("%s x %s moved=%v %+v: %+v is not an outcome of the cell", from, ev, moved, f, step)
					}
					if moved && step.To != from {
						t.Errorf("%s x %s moved %+v: writes %s", from, ev, f, step.To)
					}
					if !moved && step.To == from && (from != EntryMissing || step.Event != A8) {
						t.Errorf("%s x %s not moved %+v: writes nothing", from, ev, f)
					}
				}
			}
		}
	}
}

// The cells amendment 527 changed, cell by cell: the unique live path is the
// fence of the A1 insert and of the A2 and A4 observes that make a row live.
func TestLivePathCells(t *testing.T) {
	to := func(ss ...EntryState) []table.Outcome[EntryState] {
		var o []table.Outcome[EntryState]
		for _, s := range ss {
			o = append(o, table.Outcome[EntryState]{Kind: table.To, State: s})
		}
		return o
	}
	cases := []struct {
		from    EntryState
		ev      EntryEvent
		outs    []table.Outcome[EntryState]
		refuses string // the reason's prefix; "" when the cell does not refuse
	}{
		{EntryNone, EntryOnA1FileAppeared, to(EntryPendingHash, EntryPresent), RefuseLivePathTaken},
		{EntryPendingHash, EntryOnA1FileAppeared, to(EntryPendingHash), ""},
		{EntryPresent, EntryOnA1FileAppeared, to(EntryPresent), ""},
		{EntryMissing, EntryOnA1FileAppeared, to(EntryMissing), ""},
		{EntryUnsupported, EntryOnA1FileAppeared, to(EntryUnsupported), ""},
		{EntryTrashed, EntryOnA1FileAppeared, to(EntryTrashed), ""},
		{EntryGone, EntryOnA1FileAppeared, nil, "no row; a new row is a (none) transition"},
		{EntryUnsupported, EntryOnA2TupleChanged, to(EntryPendingHash), RefuseLivePathTaken},
		{EntryMissing, EntryOnA4aFileReturnedUnchanged, to(EntryPresent), RefuseLivePathTaken},
		{EntryMissing, EntryOnA4bFileReturnedChanged, to(EntryPendingHash), RefuseLivePathTaken},
	}
	for _, c := range cases {
		outs, refusal := EntryTable.Step(c.from, c.ev)
		if !slices.Equal(outs, c.outs) {
			t.Errorf("%s x %s: outcomes %v, want %v", c.from, c.ev, outs, c.outs)
		}
		var r *table.Refusal
		switch {
		case c.refuses == "" && refusal != nil:
			t.Errorf("%s x %s refuses: %v", c.from, c.ev, refusal)
		case c.refuses != "" && (!errors.As(refusal, &r) || !strings.HasPrefix(r.Reason, c.refuses)):
			t.Errorf("%s x %s: refusal %v, want %q", c.from, c.ev, refusal, c.refuses)
		}
	}
}

// Invariant (amendment 527): a cell whose write makes a row hold the live path
// and that may be refused is refused only by the unique live path, so
// DecideEntryWrite answers a taken key with the cell's own refusal.
func TestLivePathRefusalsAreTheFence(t *testing.T) {
	for _, from := range EntryTable.States() {
		for _, ev := range EntryTable.Events() {
			outs, refusal := EntryTable.Step(from, ev)
			live := slices.ContainsFunc(outs, func(o table.Outcome[EntryState]) bool { return o.Kind == table.To && o.State.HoldsLivePath() })
			var r *table.Refusal
			if live && errors.As(refusal, &r) && !strings.HasPrefix(r.Reason, RefuseLivePathTaken) {
				t.Errorf("%s x %s leads to a live state and refuses for %q", from, ev, r.Reason)
			}
		}
	}
}

// DecideEntryWrite over every cell and both values of the fact: a free key, a
// target that does not hold the live path, and a target the cell does not
// reach are GuardEntry exactly; a taken key refuses a reached live target with
// the cell's refusal (ErrRefused wrapping the *table.Refusal), or is
// ErrNoOutcome where the cell names none.
func TestDecideEntryWrite(t *testing.T) {
	for _, from := range EntryTable.States() {
		for _, ev := range EntryTable.Events() {
			outs, refusal := EntryTable.Step(from, ev)
			for _, to := range EntryTable.States() {
				guard := GuardEntry(from, ev, to)
				if got := DecideEntryWrite(from, ev, to, false); (got == nil) != (guard == nil) {
					t.Errorf("%s x %s -> %s, key free: %v, guard %v", from, ev, to, got, guard)
				}
				got := DecideEntryWrite(from, ev, to, true)
				if !to.HoldsLivePath() || guard != nil {
					if (got == nil) != (guard == nil) || (guard != nil && got.Error() != guard.Error()) {
						t.Errorf("%s x %s -> %s, key taken, not live or not reached: %v, guard %v", from, ev, to, got, guard)
					}
					continue
				}
				var r, want *table.Refusal
				switch {
				case errors.As(refusal, &want):
					if !errors.Is(got, ErrRefused) || !errors.As(got, &r) || r.Reason != want.Reason {
						t.Errorf("%s x %s -> %s, key taken: %v, want the cell's refusal %v", from, ev, to, got, refusal)
					}
				case !errors.Is(got, ErrNoOutcome):
					t.Errorf("%s x %s -> %s, key taken, no refusal in %v: %v", from, ev, to, outs, got)
				}
			}
		}
	}
	// The four cells of amendment 527 refuse a taken key with the fence.
	for _, c := range []struct {
		from EntryState
		ev   EntryEvent
		to   EntryState
	}{
		{EntryNone, EntryOnA1FileAppeared, EntryPendingHash},
		{EntryNone, EntryOnA1FileAppeared, EntryPresent},
		{EntryUnsupported, EntryOnA2TupleChanged, EntryPendingHash},
		{EntryMissing, EntryOnA4aFileReturnedUnchanged, EntryPresent},
		{EntryMissing, EntryOnA4bFileReturnedChanged, EntryPendingHash},
	} {
		if err := DecideEntryWrite(c.from, c.ev, c.to, false); err != nil {
			t.Errorf("%s x %s -> %s, key free: %v", c.from, c.ev, c.to, err)
		}
		var r *table.Refusal
		err := DecideEntryWrite(c.from, c.ev, c.to, true)
		if !errors.Is(err, ErrRefused) || !errors.As(err, &r) || !strings.HasPrefix(r.Reason, RefuseLivePathTaken) {
			t.Errorf("%s x %s -> %s, key taken: %v", c.from, c.ev, c.to, err)
		}
	}
}
