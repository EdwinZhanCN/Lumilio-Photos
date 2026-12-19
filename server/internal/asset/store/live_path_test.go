package store_test

import (
	"errors"
	"strings"
	"testing"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/table"
)

// refusedByFence says whether err is the unique live path's refusal stepped
// from a cell: ErrRefused wrapping the *table.Refusal (amendment 527).
func refusedByFence(err error) bool {
	var r *table.Refusal
	return errors.Is(err, asset.ErrRefused) && errors.As(err, &r) && strings.HasPrefix(r.Reason, asset.RefuseLivePathTaken)
}

// The unique live path is the fence of the A1 insert and of the A2 and A4
// observes that make a row live (amendment 527): when a live row holds the
// key, (none) x A1, unsupported x A2, missing x A4a and missing x A4b are the
// cells' refusals, not the index's SQL error, and no row changes.
func TestLivePathFencesInsertAndObserve(t *testing.T) {
	w := newWorld(t)
	entriesAt := func(key string) int64 {
		return w.count("SELECT COUNT(*) FROM repository_entries WHERE repository_id = ? AND path_key = ?", w.r1.String(), key)
	}
	insertA1 := func(key string) (store.Entry, error) {
		var e store.Entry
		err := w.write(func(tx db.Tx) error {
			var err error
			e, err = entries.Insert(tx, store.NewEntry{Event: asset.EntryOnA1FileAppeared, Repository: w.r1, Path: key, PathKey: key,
				Kind: asset.File, Stat: stat(1, 1), State: asset.EntryPendingHash})
			return err
		})
		return e, err
	}
	observe := func(e store.Entry, ev asset.EntryEvent) error {
		return w.write(func(tx db.Tx) error {
			_, err := entries.Observe(tx, e.ID, e.Revision, ev, store.Observation{Stat: stat(7, 7)})
			return err
		})
	}

	// (none) x A1 at a key a live row holds.
	live := w.photo(w.alice, w.r1, "a.jpg")
	before := w.entry(live.Entry)
	if _, err := insertA1("a.jpg"); !refusedByFence(err) {
		t.Errorf("A1 at a live key: %v", err)
	}
	if n := entriesAt("a.jpg"); n != 1 {
		t.Errorf("a refused A1 left %d rows at the key", n)
	}
	if got := w.entry(live.Entry); !sameRow(got, before) {
		t.Errorf("a refused A1 changed the live row: %+v, was %+v", got, before)
	}
	// At a free key the same insert is taken.
	if _, err := insertA1("free.jpg"); err != nil {
		t.Errorf("A1 at a free key: %v", err)
	}

	// unsupported x A2 beside a live row (a B4 bind put it there, K:84-99).
	u := entryRow(t, w, "u.bin")
	w.must(func(tx db.Tx) error { return entries.Unsupported(tx, u.ID, u.Revision, stat(9, 9)) })
	u = w.entry(u.ID)
	if _, err := insertA1("u.bin"); err != nil {
		t.Fatalf("a live row beside an unsupported one: %v", err)
	}
	if err := observe(u, asset.EntryOnA2TupleChanged); !refusedByFence(err) {
		t.Errorf("A2 of an unsupported row beside a live one: %v", err)
	}
	if got := w.entry(u.ID); !sameRow(got, u) {
		t.Errorf("a refused A2 changed the row: %+v, was %+v", got, u)
	}

	// missing x A4a and A4b beside a live row (a B4 bind or a C2 restore).
	m := w.photo(w.alice, w.r1, "m.jpg")
	w.must(func(tx db.Tx) error {
		_, err := vanish(tx, m.Entry, 0, asset.EntryOnA6VanishedSoleCopy)
		return err
	})
	missing := w.entry(m.Entry)
	if missing.State != asset.EntryMissing {
		t.Fatalf("the row is %s, want missing", missing.State)
	}
	if _, err := insertA1("m.jpg"); err != nil {
		t.Fatalf("a live row beside a missing one: %v", err)
	}
	for _, ev := range []asset.EntryEvent{asset.EntryOnA4aFileReturnedUnchanged, asset.EntryOnA4bFileReturnedChanged} {
		if err := observe(missing, ev); !refusedByFence(err) {
			t.Errorf("%s of a missing row beside a live one: %v", ev, err)
		}
		if got := w.entry(missing.ID); !sameRow(got, missing) {
			t.Errorf("a refused %s changed the row: %+v, was %+v", ev, got, missing)
		}
	}
}

// Without a live row at the key the same observes are taken.
func TestLivePathFreeObservesAreTaken(t *testing.T) {
	w := newWorld(t)
	u := entryRow(t, w, "u.bin")
	w.must(func(tx db.Tx) error { return entries.Unsupported(tx, u.ID, u.Revision, stat(9, 9)) })
	u = w.entry(u.ID)
	w.must(func(tx db.Tx) error {
		_, err := entries.Observe(tx, u.ID, u.Revision, asset.EntryOnA2TupleChanged, store.Observation{Stat: stat(7, 7)})
		return err
	})
	if got := w.entry(u.ID); got.State != asset.EntryPendingHash {
		t.Errorf("A2 of an unsupported row: %s", got.State)
	}
	for _, c := range []struct {
		ev   asset.EntryEvent
		want asset.EntryState
	}{{asset.EntryOnA4aFileReturnedUnchanged, asset.EntryPresent}, {asset.EntryOnA4bFileReturnedChanged, asset.EntryPendingHash}} {
		m := w.photo(w.alice, w.r1, "m-"+string(c.want)+".jpg")
		w.must(func(tx db.Tx) error {
			_, err := vanish(tx, m.Entry, 0, asset.EntryOnA6VanishedSoleCopy)
			return err
		})
		e := w.entry(m.Entry)
		w.must(func(tx db.Tx) error {
			_, err := entries.Observe(tx, e.ID, e.Revision, c.ev, store.Observation{Stat: stat(7, 7)})
			return err
		})
		if got := w.entry(e.ID); got.State != c.want {
			t.Errorf("%s of a missing row: %s, want %s", c.ev, got.State, c.want)
		}
	}
}

// sameRow says whether a row is as it was: every write moves the revision,
// and the state, path, tuple and binding are what a refused write would touch.
func sameRow(a, b store.Entry) bool {
	return a.ID == b.ID && a.Revision == b.Revision && a.State == b.State && a.Path == b.Path &&
		a.Stat.Size == b.Stat.Size && a.Stat.MtimeNS == b.Stat.MtimeNS && a.AssetID == b.AssetID
}
