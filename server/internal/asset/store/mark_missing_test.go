package store_test

import (
	"errors"
	"slices"
	"testing"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/proof"
	"lumilio.dev/server/internal/kernel/table"
)

// dirEntry reads the directory row at a path key.
func (w *world) dirEntry(repo id.ID, key string) store.Entry {
	w.t.Helper()
	return read(w, func(q db.Query) (store.Entry, error) {
		var eid string
		if err := q.Row("SELECT entry_id FROM repository_entries WHERE repository_id = ?1 AND path_key = ?2 AND kind = 'directory'",
			repo.String(), key).Scan(&eid); err != nil {
			return store.Entry{}, err
		}
		parsed, err := id.Parse(eid)
		if err != nil {
			return store.Entry{}, err
		}
		return entries.Get(q, parsed)
	})
}

func (w *world) markMissing(abs proof.Absence, e store.Entry, ev asset.EntryEvent) (store.Vanished, error) {
	var v store.Vanished
	err := w.write(func(tx db.Tx) (err error) { v, err = store.MarkMissing(tx, abs, e.ID, e.Revision, ev); return })
	return v, err
}

// MarkMissing refuses a proof that is not about this entry, before any
// statement: nothing is written and the Asset stays active.
func TestMarkMissingRefusesAProofThatDoesNotCoverTheRow(t *testing.T) {
	w := newWorld(t)
	in := w.photo(w.alice, w.r1, "dir/a.jpg")
	e := w.entry(in.Entry)
	for name, abs := range map[string]proof.Absence{
		"zero proof":               {},
		"another repository":       proof.MintAbsence(w.r2, e.Path, false),
		"another path":             proof.MintAbsence(e.Repository, "dir/b.jpg", false),
		"other kind":               proof.MintAbsence(e.Repository, e.Path, true),
		"a file proof of a parent": proof.MintAbsence(e.Repository, "dir", false),
	} {
		if _, err := w.markMissing(abs, e, asset.EntryOnA6VanishedSoleCopy); !errors.Is(err, store.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// The refusal precedes any statement: a zero proof on an entry that is not
	// there is ErrInvalid, not ErrNotFound; on a moved revision, not ErrStale.
	ghost := store.Entry{ID: id.Random().New(), Revision: 1}
	if _, err := w.markMissing(proof.Absence{}, ghost, asset.EntryOnA6VanishedSoleCopy); !errors.Is(err, store.ErrInvalid) {
		t.Errorf("zero proof, no such entry: %v", err)
	}
	stale := e
	stale.Revision = e.Revision + 7
	if _, err := w.markMissing(proof.Absence{}, stale, asset.EntryOnA6VanishedSoleCopy); !errors.Is(err, store.ErrInvalid) {
		t.Errorf("zero proof, stale revision: %v", err)
	}
	if _, err := w.markMissing(proof.MintAbsence(e.Repository, e.Path, false), e, asset.EntryOnA3Unchanged); !errors.Is(err, store.ErrInvalid) {
		t.Errorf("an event that is not a vanish: %v", err)
	}
	if got := w.entry(in.Entry); got.State != asset.EntryPresent || got.Revision != e.Revision {
		t.Errorf("a refusal wrote: %+v", got)
	}
	if got := w.lifecycle(in.Asset); got != asset.LifecycleActive {
		t.Errorf("lifecycle = %s", got)
	}
}

// A directory's proof covers a file two levels below it (the sweep spends one
// proof on every row), and a file's proof covers its own row only.
func TestMarkMissingDirectoryProofCoversTheSubtree(t *testing.T) {
	w := newWorld(t)
	in := w.photo(w.alice, w.r1, "D/E/f.jpg")
	w.must(func(tx db.Tx) error {
		_, err := entries.EnsureDirectories(tx, w.r1, "D/E/f.jpg", "d/e/f.jpg")
		return err
	})
	e := w.entry(in.Entry)
	if _, err := w.markMissing(proof.MintAbsence(w.r1, "D/E/f.jpg", false), e, asset.EntryOnA6VanishedSoleCopy); err != nil {
		t.Fatalf("own file proof: %v", err)
	}
	in2 := w.photo(w.alice, w.r1, "D/E/g.jpg")
	e2 := w.entry(in2.Entry)
	if _, err := w.markMissing(proof.MintAbsence(w.r1, "D/E/f.jpg", false), e2, asset.EntryOnA6VanishedSoleCopy); !errors.Is(err, store.ErrInvalid) {
		t.Errorf("a file proof covered a sibling: %v", err)
	}
	if _, err := w.markMissing(proof.MintAbsence(w.r1, "D", true), e2, asset.EntryOnA6VanishedSoleCopy); err != nil {
		t.Errorf("directory proof, file two levels down: %v", err)
	}
	if got := w.entry(in2.Entry); got.State != asset.EntryMissing {
		t.Errorf("state = %s", got.State)
	}
}

// A directory row is refused (ErrStale) while a live row is below its path,
// and accepted once that row is missing: the sweep goes children first.
func TestMarkMissingDirectoryRowWaitsForItsChildren(t *testing.T) {
	w := newWorld(t)
	in := w.photo(w.alice, w.r1, "D/E/f.jpg")
	w.must(func(tx db.Tx) error {
		_, err := entries.EnsureDirectories(tx, w.r1, "D/E/f.jpg", "d/e/f.jpg")
		return err
	})
	// the file row sits at key "d/e/f.jpg"; make sure the directory keys exist
	d, de := w.dirEntry(w.r1, "d"), w.dirEntry(w.r1, "d/e")
	abs := proof.MintAbsence(w.r1, "D", true)
	if _, err := w.markMissing(abs, d, asset.EntryOnA7VanishedDropped); !errors.Is(err, store.ErrStale) {
		t.Fatalf("top directory with live rows below: %v", err)
	}
	if _, err := w.markMissing(abs, de, asset.EntryOnA7VanishedDropped); !errors.Is(err, store.ErrStale) {
		t.Fatalf("inner directory with a live file below: %v", err)
	}
	if got := w.dirEntry(w.r1, "d"); got.Revision != d.Revision {
		t.Errorf("a refusal wrote: %+v", got)
	}
	f := w.entry(in.Entry)
	if _, err := w.markMissing(abs, f, asset.EntryOnA6VanishedSoleCopy); err != nil {
		t.Fatalf("file: %v", err)
	}
	if _, err := w.markMissing(abs, de, asset.EntryOnA7VanishedDropped); err != nil {
		t.Errorf("inner directory once its file is missing: %v", err)
	}
	if _, err := w.markMissing(abs, d, asset.EntryOnA7VanishedDropped); err != nil {
		t.Errorf("top directory once the inner one is gone: %v", err)
	}
}

// LiveUnder lists children before their directory, pages by `before`, and
// leaves other Repositories and sibling names ("D0", "Dx") alone.
func TestLiveUnderDescendsAndPages(t *testing.T) {
	w := newWorld(t)
	for _, n := range []string{"D/a.jpg", "D/E/b.jpg", "D/E/c.jpg", "Dx/n.jpg", "D0/n.jpg"} {
		w.photo(w.alice, w.r1, n)
	}
	w.photo(w.alice, w.r2, "D/other.jpg")
	w.must(func(tx db.Tx) error {
		_, err := entries.EnsureDirectories(tx, w.r1, "D/E/b.jpg", "d/e/b.jpg")
		return err
	})
	page := func(before string, limit int64) []string {
		return read(w, func(q db.Query) ([]string, error) {
			rows, err := entries.LiveUnder(q, w.r1, "D", before, limit)
			var out []string
			for _, r := range rows {
				out = append(out, r.Path)
			}
			return out, err
		})
	}
	want := []string{"D/a.jpg", "D/E/c.jpg", "D/E/b.jpg", "D/E", "D"}
	all := page("", 100)
	// descending byte order of the path
	if !slices.IsSortedFunc(all, func(a, b string) int { return -compareStrings(a, b) }) {
		t.Errorf("not descending: %v", all)
	}
	if len(all) != len(want) || all[len(all)-1] != "D" {
		t.Fatalf("all = %v", all)
	}
	for _, p := range all {
		if !slices.Contains(want, p) {
			t.Errorf("unexpected %q in %v", p, all)
		}
	}
	// pages of two, each after the last path of the previous one, cover the same rows
	var paged []string
	before := ""
	for i := 0; i < 10; i++ {
		got := page(before, 2)
		if len(got) == 0 {
			break
		}
		paged = append(paged, got...)
		before = got[len(got)-1]
	}
	if !slices.Equal(paged, all) {
		t.Errorf("paged = %v, all = %v", paged, all)
	}
	// a child always comes before its directory
	for i, p := range all {
		for _, q := range all[i+1:] {
			if len(q) > len(p) && q[:len(p)] == p && q[len(p)] == '/' {
				t.Errorf("%q listed before its child %q", p, q)
			}
		}
	}
}

func compareStrings(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// A row that is not there is ErrNotFound; a moved revision is ErrStale.
func TestMarkMissingNotFoundVersusStale(t *testing.T) {
	w := newWorld(t)
	in := w.photo(w.alice, w.r1, "a.jpg")
	e := w.entry(in.Entry)
	abs := proof.MintAbsence(e.Repository, e.Path, false)
	if _, err := w.markMissing(abs, store.Entry{ID: id.Random().New(), Revision: 1}, asset.EntryOnA6VanishedSoleCopy); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("no such entry: %v", err)
	}
	stale := e
	stale.Revision++
	if _, err := w.markMissing(abs, stale, asset.EntryOnA6VanishedSoleCopy); !errors.Is(err, store.ErrStale) {
		t.Errorf("moved revision: %v", err)
	}
}

// Exported Insert refuses B6 and writes nothing: only MarkMissing and Bind
// write missing.
func TestInsertRefusesB6(t *testing.T) {
	w := newWorld(t)
	in := w.photo(w.alice, w.r1, "a.jpg")
	e := w.entry(in.Entry)
	a := w.asset(in.Asset)
	err := w.write(func(tx db.Tx) error {
		_, err := entries.Insert(tx, store.NewEntry{
			Event: asset.EntryOnB6ContentReplacedKeepMissing, Repository: w.r1, Path: "gone.jpg",
			PathKey: "gone.jpg", ParentKey: e.ParentKey, Kind: asset.File, State: asset.EntryMissing,
			Content: a.ContentID, Asset: a.ID,
		})
		return err
	})
	if !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("B6 via Insert: %v", err)
	}
	if n := w.count("SELECT COUNT(*) FROM repository_entries WHERE state = 'missing'"); n != 0 {
		t.Errorf("%d missing rows written", n)
	}
}

// A row whose revision moved after the walk read it (an upload's known-content
// bind, a Delete then a Restore in the window) is stepped to its own state:
// ErrStale, nothing written, its Asset's lifecycle unchanged (amendment 492).
func TestMarkMissingMovedRevisionWritesNothing(t *testing.T) {
	events := []asset.EntryEvent{asset.EntryOnA6VanishedSoleCopy, asset.EntryOnA7VanishedDropped, asset.EntryOnA8KindChanged}
	check := func(t *testing.T, w *world, in assetstoretest.Inserted, want asset.EntryState) {
		t.Helper()
		e := w.entry(in.Entry)
		if e.State != want {
			t.Fatalf("setup: state %s, want %s", e.State, want)
		}
		life := w.lifecycle(in.Asset)
		abs := proof.MintAbsence(e.Repository, e.Path, false)
		for _, ev := range events {
			read := e
			read.Revision = e.Revision - 1
			if _, err := w.markMissing(abs, read, ev); !errors.Is(err, store.ErrStale) {
				t.Errorf("%s at revision %d of %d: %v", ev, read.Revision, e.Revision, err)
			}
			got := w.entry(in.Entry)
			if got.State != e.State || got.Revision != e.Revision || got.Stat != e.Stat || got.AssetID != e.AssetID || got.ContentID != e.ContentID {
				t.Errorf("%s wrote: %+v, was %+v", ev, got, e)
			}
			if l := w.lifecycle(in.Asset); l != life {
				t.Errorf("%s: lifecycle %s, was %s", ev, l, life)
			}
		}
	}
	t.Run("present", func(t *testing.T) {
		w := newWorld(t)
		in := w.photo(w.alice, w.r1, "a.jpg")
		check(t, w, in, asset.EntryPresent)
	})
	t.Run("pending_hash", func(t *testing.T) {
		w := newWorld(t)
		in := w.photo(w.alice, w.r1, "a.jpg")
		e := w.entry(in.Entry)
		w.must(func(tx db.Tx) error {
			_, err := entries.Observe(tx, e.ID, e.Revision, asset.EntryOnA2TupleChanged, store.Observation{Stat: stat(99, 77)})
			return err
		})
		check(t, w, in, asset.EntryPendingHash)
	})
	t.Run("trashed after the read", func(t *testing.T) {
		w := newWorld(t)
		in := w.photo(w.alice, w.r1, "a.jpg")
		e := w.entry(in.Entry)
		w.must(func(tx db.Tx) error { _, err := assetstoretest.Trash(tx, in); return err })
		for _, ev := range events {
			if _, err := w.markMissing(proof.MintAbsence(e.Repository, e.Path, false), e, ev); !errors.Is(err, store.ErrStale) {
				t.Errorf("%s: %v", ev, err)
			}
		}
		if got := w.entry(in.Entry); got.State != asset.EntryTrashed {
			t.Errorf("state = %s", got.State)
		}
	})
}

// The moved-revision answer is the cell's: with `present x A6` lacking
// `-> present`, a moved revision on a present sole copy is ErrNoOutcome (not
// ErrStale) and nothing is written, so MarkMissing takes it from
// asset.DecideVanishStep and never answers a moved revision before the Step
// (DESIGN 5.3; amendment 492). A7 on a sole copy is decided as A6.
func TestMarkMissingMovedRevisionAnswersFromTheCell(t *testing.T) {
	w := newWorld(t)
	in := w.photo(w.alice, w.r1, "a.jpg")
	e := w.entry(in.Entry)
	life := w.lifecycle(in.Asset)
	abs := proof.MintAbsence(e.Repository, e.Path, false)
	read := e
	read.Revision = e.Revision - 1
	restore := withEntryCell(t, table.Go(asset.EntryPresent, asset.EntryOnA6VanishedSoleCopy, asset.EntryMissing))
	for _, ev := range []asset.EntryEvent{asset.EntryOnA6VanishedSoleCopy, asset.EntryOnA7VanishedDropped} {
		_, err := w.markMissing(abs, read, ev)
		if !errors.Is(err, asset.ErrNoOutcome) || errors.Is(err, store.ErrStale) {
			t.Errorf("%s, a cell with no `-> present`: %v, want the no-outcome error", ev, err)
		}
		if got := w.entry(in.Entry); got.State != e.State || got.Revision != e.Revision || got.Stat != e.Stat {
			t.Errorf("%s: the no-outcome error wrote: %+v, was %+v", ev, got, e)
		}
		if l := w.lifecycle(in.Asset); l != life {
			t.Errorf("%s: lifecycle %s, was %s", ev, l, life)
		}
	}
	restore()
	if _, err := w.markMissing(abs, read, asset.EntryOnA6VanishedSoleCopy); !errors.Is(err, store.ErrStale) {
		t.Errorf("the table restored: %v", err)
	}
}

// withEntryCell replaces one cell of asset.EntryTable until the returned
// restore runs (or the test ends), to show that a store function takes its
// outcome from the cell. No test of this package runs in parallel.
func withEntryCell(t *testing.T, c table.Cell[asset.EntryState, asset.EntryEvent]) (restore func()) {
	t.Helper()
	orig := asset.EntryTable
	var cells []table.Cell[asset.EntryState, asset.EntryEvent]
	for _, s := range orig.States() {
		for _, e := range orig.Events() {
			if s == c.From && e == c.Event {
				cells = append(cells, c)
				continue
			}
			outs, refusal := orig.Step(s, e)
			cell := table.Cell[asset.EntryState, asset.EntryEvent]{From: s, Event: e, Next: outs}
			var r *table.Refusal
			if errors.As(refusal, &r) {
				cell.Refuses, cell.Reason = true, r.Reason
			}
			cells = append(cells, cell)
		}
	}
	asset.EntryTable = table.New("repository-entry", orig.States(), orig.Events(), cells...)
	restore = func() { asset.EntryTable = orig }
	t.Cleanup(restore)
	return restore
}
