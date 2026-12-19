package scan

import (
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/id"
)

var ids = id.Random()

var base = time.Unix(10_000, 0)

func stat(size, mtime int64) asset.Stat {
	return asset.Stat{Size: size, MtimeNS: mtime, CheckedNS: base.UnixNano()}
}

func row(key string, kind asset.EntryKind, state asset.EntryState, st asset.Stat) Row {
	return Row{ID: ids.New(), Revision: 1, Path: key, PathKey: key, Kind: kind, State: state, Stat: st, Bound: state == asset.EntryPresent && kind == asset.File}
}

func seen(key string, kind asset.EntryKind, st asset.Stat) Seen {
	return Seen{Path: key, Key: key, Kind: kind, Stat: st}
}

func events(p DirectoryPlan) []asset.EntryEvent {
	var out []asset.EntryEvent
	for _, w := range p.Writes {
		out = append(out, w.Event)
	}
	return out
}

func old() int64 { return base.Add(-time.Hour).UnixNano() }

func TestPlanDirectoryCells(t *testing.T) {
	policy := Policy{Settle: 5 * time.Second, Now: base}
	recent := base.Add(-time.Second).UnixNano()
	cases := []struct {
		name     string
		rows     []Row
		listing  Listing
		events   []asset.EntryEvent
		counters Counters
		absent   int
		kinds    int // KindChanged rows
	}{
		{
			name:     "new file is A1",
			listing:  Listing{Seen: []Seen{seen("a", asset.File, stat(1, old()))}},
			events:   []asset.EntryEvent{asset.EntryOnA1FileAppeared},
			counters: Counters{Seen: 1, NewEntries: 1},
		},
		{
			name:     "unchanged file writes nothing",
			rows:     []Row{row("a", asset.File, asset.EntryPresent, stat(1, old()))},
			listing:  Listing{Seen: []Seen{seen("a", asset.File, stat(1, old()))}},
			counters: Counters{Seen: 1},
		},
		{
			name:     "case-only rename re-records as A3",
			rows:     []Row{func() Row { r := row("a", asset.File, asset.EntryPresent, stat(1, old())); r.Path = "A"; return r }()},
			listing:  Listing{Seen: []Seen{seen("a", asset.File, stat(1, old()))}},
			events:   []asset.EntryEvent{asset.EntryOnA3Unchanged},
			counters: Counters{Seen: 1},
		},
		{
			name: "racily clean unchanged tuple is a change",
			rows: []Row{func() Row {
				r := row("a", asset.File, asset.EntryPresent, stat(1, old()))
				r.Stat.CheckedNS = r.Stat.MtimeNS + int64(time.Second)
				return r
			}()},
			listing:  Listing{Seen: []Seen{seen("a", asset.File, stat(1, old()))}},
			events:   []asset.EntryEvent{asset.EntryOnA2TupleChanged},
			counters: Counters{Seen: 1, Changed: 1},
		},
		{
			name:     "changed file is A2",
			rows:     []Row{row("a", asset.File, asset.EntryPresent, stat(1, old()))},
			listing:  Listing{Seen: []Seen{seen("a", asset.File, stat(2, old()))}},
			events:   []asset.EntryEvent{asset.EntryOnA2TupleChanged},
			counters: Counters{Seen: 1, Changed: 1},
		},
		{
			name:     "changed directory is A2 and counts nothing changed",
			rows:     []Row{row("d", asset.Directory, asset.EntryPresent, stat(0, 5))},
			listing:  Listing{Seen: []Seen{seen("d", asset.Directory, stat(0, 6))}},
			events:   []asset.EntryEvent{asset.EntryOnA2TupleChanged},
			counters: Counters{Seen: 1},
		},
		{
			name:     "file inside the settle window is deferred, not written",
			rows:     []Row{row("a", asset.File, asset.EntryPresent, stat(1, old()))},
			listing:  Listing{Seen: []Seen{seen("a", asset.File, stat(2, recent))}},
			counters: Counters{Seen: 1, Deferred: 1},
		},
		{
			name:     "new file inside the settle window is deferred",
			listing:  Listing{Seen: []Seen{seen("a", asset.File, stat(2, recent))}},
			counters: Counters{Seen: 1, Deferred: 1},
		},
		{
			name:     "missing file back with its tuple is A4a",
			rows:     []Row{func() Row { r := row("a", asset.File, asset.EntryMissing, stat(1, old())); r.Bound = true; return r }()},
			listing:  Listing{Seen: []Seen{seen("a", asset.File, stat(1, old()))}},
			events:   []asset.EntryEvent{asset.EntryOnA4aFileReturnedUnchanged},
			counters: Counters{Seen: 1, Restored: 1},
		},
		{
			name:     "missing file back changed is A4b",
			rows:     []Row{func() Row { r := row("a", asset.File, asset.EntryMissing, stat(1, old())); r.Bound = true; return r }()},
			listing:  Listing{Seen: []Seen{seen("a", asset.File, stat(9, old()))}},
			events:   []asset.EntryEvent{asset.EntryOnA4bFileReturnedChanged},
			counters: Counters{Seen: 1, Restored: 1},
		},
		{
			name:     "missing unbound file back is A4b",
			rows:     []Row{func() Row { r := row("a", asset.File, asset.EntryMissing, stat(1, old())); r.Bound = false; return r }()},
			listing:  Listing{Seen: []Seen{seen("a", asset.File, stat(1, old()))}},
			events:   []asset.EntryEvent{asset.EntryOnA4bFileReturnedChanged},
			counters: Counters{Seen: 1, Restored: 1},
		},
		{
			name:     "missing directory back is A4a",
			rows:     []Row{row("d", asset.Directory, asset.EntryMissing, stat(0, 1))},
			listing:  Listing{Seen: []Seen{seen("d", asset.Directory, stat(0, 99))}},
			events:   []asset.EntryEvent{asset.EntryOnA4aFileReturnedUnchanged},
			counters: Counters{Seen: 1, Restored: 1},
		},
		{
			name:     "kind change is a KindChanged row then a new entry",
			rows:     []Row{row("x", asset.File, asset.EntryPresent, stat(1, old()))},
			listing:  Listing{Seen: []Seen{seen("x", asset.Directory, stat(0, old()))}},
			events:   []asset.EntryEvent{asset.EntryOnA1FileAppeared},
			counters: Counters{Seen: 1, NewEntries: 1},
			kinds:    1,
		},
		{
			name:     "a directory row that is now a file is a KindChanged row too",
			rows:     []Row{row("x", asset.Directory, asset.EntryPresent, stat(0, old()))},
			listing:  Listing{Seen: []Seen{seen("x", asset.File, stat(1, old()))}},
			events:   []asset.EntryEvent{asset.EntryOnA1FileAppeared},
			counters: Counters{Seen: 1, NewEntries: 1},
			kinds:    1,
		},
		{
			name:     "a new file of another kind inside the settle window is deferred, its old row still KindChanged",
			rows:     []Row{row("x", asset.Directory, asset.EntryPresent, stat(0, old()))},
			listing:  Listing{Seen: []Seen{seen("x", asset.File, stat(1, recent))}},
			counters: Counters{Seen: 1, Deferred: 1},
			kinds:    1,
		},
		{
			name:     "a file where only a missing directory row is: the row stays missing (missing x A8), the name is new",
			rows:     []Row{row("x", asset.Directory, asset.EntryMissing, stat(0, old()))},
			listing:  Listing{Seen: []Seen{seen("x", asset.File, stat(1, old()))}},
			events:   []asset.EntryEvent{asset.EntryOnA1FileAppeared},
			counters: Counters{Seen: 1, NewEntries: 1},
		},
		{
			name:     "a directory where only a missing file row is: the row stays missing, the name is new",
			rows:     []Row{row("x", asset.File, asset.EntryMissing, stat(1, old()))},
			listing:  Listing{Seen: []Seen{seen("x", asset.Directory, stat(0, old()))}},
			events:   []asset.EntryEvent{asset.EntryOnA1FileAppeared},
			counters: Counters{Seen: 1, NewEntries: 1},
		},
		{
			name:     "a new file inside the settle window over a missing row of the other kind is deferred",
			rows:     []Row{row("x", asset.Directory, asset.EntryMissing, stat(0, old()))},
			listing:  Listing{Seen: []Seen{seen("x", asset.File, stat(1, recent))}},
			counters: Counters{Seen: 1, Deferred: 1},
		},
		{
			name:     "row the listing lacks is a candidate",
			rows:     []Row{row("gone", asset.File, asset.EntryPresent, stat(1, old()))},
			counters: Counters{},
			absent:   1,
		},
		{
			name:     "row an issue explains is not a candidate",
			rows:     []Row{row("bad", asset.File, asset.EntryPresent, stat(1, old()))},
			listing:  Listing{Issues: []Issue{{Key: "bad"}}},
			counters: Counters{Errors: 1},
		},
		{
			name:     "benign issues count nothing",
			rows:     []Row{row("sub", asset.Directory, asset.EntryPresent, stat(0, 1))},
			listing:  Listing{Issues: []Issue{{Key: "sub", Benign: true}, {Benign: true}}},
			counters: Counters{},
		},
		{
			name:     "a missing row the listing lacks stays",
			rows:     []Row{row("m", asset.File, asset.EntryMissing, stat(1, old()))},
			counters: Counters{},
		},
		{
			name: "colliding or unkeyed names are errors",
			listing: Listing{Seen: []Seen{
				seen("a", asset.File, stat(1, old())), seen("a", asset.File, stat(1, old())), {Path: "z", Kind: asset.File},
			}},
			events:   []asset.EntryEvent{asset.EntryOnA1FileAppeared},
			counters: Counters{Seen: 1, NewEntries: 1, Errors: 2},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := PlanDirectory(policy, "", c.rows, c.listing)
			if got := events(p); !slices.Equal(got, c.events) {
				t.Errorf("events = %v, want %v", got, c.events)
			}
			if p.Counters != c.counters {
				t.Errorf("counters = %+v, want %+v", p.Counters, c.counters)
			}
			if len(p.Absent) != c.absent {
				t.Errorf("absent = %d, want %d", len(p.Absent), c.absent)
			}
			if len(p.KindChanged) != c.kinds {
				t.Errorf("kind changed = %d, want %d", len(p.KindChanged), c.kinds)
			}
		})
	}
}

func TestPlanDirectoryDefersAndSubdirectories(t *testing.T) {
	policy := Policy{Settle: 5 * time.Second, Now: base}
	m1 := base.Add(-time.Second).UnixNano()
	m2 := base.Add(-2 * time.Second).UnixNano()
	l := Listing{Seen: []Seen{
		seen("z", asset.Directory, stat(0, 1)), seen("m", asset.Directory, stat(0, 1)),
		seen("f1", asset.File, stat(1, m1)), seen("f2", asset.File, stat(1, m2)),
	}}
	p := PlanDirectory(policy, "", nil, l)
	if !slices.Equal(p.Subdirectories, []string{"m", "z"}) {
		t.Errorf("subdirectories = %v", p.Subdirectories)
	}
	if len(p.Deferred) != 2 || !p.LatestSettle.Equal(time.Unix(0, m1).Add(5*time.Second)) {
		t.Errorf("deferred = %v latest %v", p.Deferred, p.LatestSettle)
	}
	if p.Files != 4 {
		t.Errorf("files = %d", p.Files)
	}
	// A settle window of 0 defers nothing.
	if p := PlanDirectory(Policy{Now: base}, "", nil, l); p.Counters.Deferred != 0 {
		t.Errorf("settle off deferred %d", p.Counters.Deferred)
	}
}

// Invariant: every name on disk is counted once (seen or error), every written
// row is a row of the input, and a live row appears at most once among the
// writes and the absent candidates.
func TestPlanDirectoryProperties(t *testing.T) {
	rng := rand.New(rand.NewPCG(11, 12))
	keys := []string{"a", "b", "c", "d", "e"}
	states := []asset.EntryState{asset.EntryPendingHash, asset.EntryPresent, asset.EntryMissing, asset.EntryUnsupported}
	kinds := []asset.EntryKind{asset.File, asset.Directory}
	policy := Policy{Settle: 3 * time.Second, Now: base}
	for i := 0; i < 3000; i++ {
		var rows []Row
		for _, k := range keys {
			if rng.IntN(2) == 0 {
				r := row(k, kinds[rng.IntN(2)], states[rng.IntN(len(states))], stat(int64(rng.IntN(3)), int64(rng.IntN(3))*int64(time.Hour)))
				rows = append(rows, r)
			}
		}
		var l Listing
		names := 0
		for _, k := range keys {
			if rng.IntN(2) == 0 {
				mt := old()
				if rng.IntN(3) == 0 {
					mt = base.Add(-time.Second).UnixNano()
				}
				l.Seen = append(l.Seen, seen(k, kinds[rng.IntN(2)], stat(int64(rng.IntN(3)), mt)))
				names++
			}
		}
		p := PlanDirectory(policy, "", rows, l)
		if p.Counters.Seen+p.Counters.Errors != int64(names) {
			t.Fatalf("seen %d + errors %d != %d names", p.Counters.Seen, p.Counters.Errors, names)
		}
		if p.Counters.NewEntries+p.Counters.Restored+p.Counters.Changed+p.Counters.Deferred > p.Counters.Seen {
			t.Fatalf("a name counted twice: %+v", p.Counters)
		}
		in := map[id.ID]bool{}
		for _, r := range rows {
			in[r.ID] = true
		}
		used := map[id.ID]int{}
		for _, w := range p.Writes {
			if w.Event == asset.EntryOnA1FileAppeared {
				if w.Row != nil || w.Seen.Key == "" {
					t.Fatalf("A1 with a row: %+v", w)
				}
				continue
			}
			if w.Row == nil || !in[w.Row.ID] {
				t.Fatalf("write names a row outside the input: %+v", w)
			}
			if !slices.Contains([]asset.EntryEvent{asset.EntryOnA2TupleChanged, asset.EntryOnA3Unchanged,
				asset.EntryOnA4aFileReturnedUnchanged, asset.EntryOnA4bFileReturnedChanged}, w.Event) {
				t.Fatalf("a plan writes %s, which is not A1 to A4b", w.Event)
			}
			used[w.Row.ID]++
		}
		for _, r := range p.KindChanged {
			if !in[r.ID] || r.State == asset.EntryMissing {
				t.Fatalf("a kind change names a row outside the input or a missing one: %+v", r)
			}
			used[r.ID]++
		}
		for _, r := range p.Absent {
			if r.State == asset.EntryMissing {
				t.Fatalf("a missing row is a vanish candidate: %+v", r)
			}
			used[r.ID]++
		}
		for rid, n := range used {
			if n > 1 {
				t.Fatalf("row %v is acted on %d times", rid, n)
			}
		}
	}
}

// A no-write outcome (A3 with nothing to write, A5 settling) is stepped through
// the repository-entry table like a write: a row the table refuses at it (a
// trashed row, which Children never lists) is an error, not a silent skip.
func TestNoWriteOutcomesStepTheEntryTable(t *testing.T) {
	policy := Policy{Settle: 5 * time.Second, Now: base}
	recent := base.Add(-time.Second).UnixNano()
	unchanged := []Row{row("a", asset.File, asset.EntryTrashed, stat(1, old()))}
	p := PlanDirectory(policy, "", unchanged, Listing{Seen: []Seen{seen("a", asset.File, stat(1, old()))}})
	if p.Counters.Errors != 1 || len(p.Writes) != 0 {
		t.Errorf("A3 of a trashed row: %+v writes %d", p.Counters, len(p.Writes))
	}
	p = PlanDirectory(policy, "", unchanged, Listing{Seen: []Seen{seen("a", asset.File, stat(2, recent))}})
	if p.Counters.Errors != 1 || p.Counters.Deferred != 0 || len(p.Deferred) != 0 {
		t.Errorf("A5 of a trashed row: %+v deferred %d", p.Counters, len(p.Deferred))
	}
	// Every state a diff is given settles and stays through its cell.
	for _, st := range []asset.EntryState{asset.EntryPendingHash, asset.EntryPresent, asset.EntryUnsupported} {
		live := []Row{row("a", asset.File, st, stat(1, old()))}
		p := PlanDirectory(policy, "", live, Listing{Seen: []Seen{seen("a", asset.File, stat(1, old()))}})
		if p.Counters.Errors != 0 || len(p.Writes) != 0 {
			t.Errorf("A3 of %s: %+v", st, p)
		}
		p = PlanDirectory(policy, "", live, Listing{Seen: []Seen{seen("a", asset.File, stat(2, recent))}})
		if p.Counters.Errors != 0 || p.Counters.Deferred != 1 {
			t.Errorf("A5 of %s: %+v", st, p.Counters)
		}
	}
	// A missing row of the other kind holds the key: it is stepped at
	// missing x A8 (stays missing); the cell is the plan's only reason to
	// leave it, so a state the cell refuses is an error and no write.
	if err := asset.GuardEntry(asset.EntryMissing, asset.EntryOnA8KindChanged, asset.EntryMissing); err != nil {
		t.Fatalf("missing x A8 -> missing: %v", err)
	}
	other := []Row{row("a", asset.Directory, asset.EntryTrashed, stat(0, old()))}
	if p := PlanDirectory(policy, "", other, Listing{Seen: []Seen{seen("a", asset.File, stat(1, old()))}}); p.Counters.Errors != 0 {
		t.Errorf("a trashed row of the other kind is not stepped: %+v", p.Counters)
	}
	missing := []Row{row("a", asset.File, asset.EntryMissing, stat(1, old()))}
	if p := PlanDirectory(policy, "", missing, Listing{Seen: []Seen{seen("a", asset.File, stat(2, recent))}}); p.Counters.Errors != 0 || p.Counters.Deferred != 1 {
		t.Errorf("A5 of a missing row: %+v", p.Counters)
	}
}

func TestSameTupleRules(t *testing.T) {
	ct := int64(5)
	other := int64(6)
	fid := "f"
	r := Row{Stat: asset.Stat{Size: 1, MtimeNS: 2}}
	if !sameTuple(r, asset.Stat{Size: 1, MtimeNS: 2, CtimeNS: &ct}) {
		t.Error("a ctime the row does not know is not compared")
	}
	r.Stat.CtimeNS = &ct
	if sameTuple(r, asset.Stat{Size: 1, MtimeNS: 2}) || sameTuple(r, asset.Stat{Size: 1, MtimeNS: 2, CtimeNS: &other}) {
		t.Error("a recorded ctime that differs or is gone is a change")
	}
	r.Stat.FileID = &fid
	if sameTuple(r, asset.Stat{Size: 1, MtimeNS: 2, CtimeNS: &ct}) {
		t.Error("a recorded file id that is gone is a change")
	}
	if !unrecorded(Row{}, asset.Stat{CtimeNS: &ct}) || unrecorded(Row{}, asset.Stat{}) {
		t.Error("unrecorded")
	}
}
