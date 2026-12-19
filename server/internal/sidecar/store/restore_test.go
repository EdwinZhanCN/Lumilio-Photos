package store_test

import (
	"slices"
	"sort"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/sidecar"
	"lumilio.dev/server/internal/sidecar/store"
)

func restoreFacts(w *world, a id.ID, rec sidecar.Record) (sidecar.Restore, error) {
	return do(w, func(tx db.Tx) (sidecar.Restore, error) { return store.RestoreFacts(tx, a, rec) })
}

func mustRestore(w *world, a id.ID, rec sidecar.Record) sidecar.Restore {
	w.t.Helper()
	got, err := restoreFacts(w, a, rec)
	if err != nil {
		w.t.Fatalf("RestoreFacts: %v", err)
	}
	return got
}

func rec(at time.Time, rating int, liked bool, tags ...string) sidecar.Record {
	return sidecar.Record{Facts: sidecar.Facts{Rating: &rating, Liked: liked, Tags: tags}, UpdatedAt: at}
}

// userTags are the names of an Asset's user tags, sorted.
func (w *world) userTags(a id.ID) []string {
	w.t.Helper()
	out := view(w, db.Read[[]string](func(q db.Query) ([]string, error) {
		var names []string
		on, err := tags.ForAsset(q, a)
		for _, t := range on {
			if t.Source == "user" {
				names = append(names, t.Tag.Name)
			}
		}
		return names, err
	}))
	sort.Strings(out)
	return out
}

func (w *world) factsOf(a id.ID) (rating int64, liked int64) {
	w.t.Helper()
	view(w, db.Read[struct{}](func(q db.Query) (struct{}, error) {
		var r *int64
		if err := q.Row("SELECT rating, liked FROM assets WHERE asset_id = ?1", a.String()).Scan(&r, &liked); err != nil {
			return struct{}{}, err
		}
		rating = -1
		if r != nil {
			rating = *r
		}
		return struct{}{}, nil
	}))
	return
}

func TestRestoreFactsGateClosedForAMissingAsset(t *testing.T) {
	w := newWorld(t)
	if got, err := restoreFacts(w, id.Nth(77), rec(w.now, 3, false)); err == nil || got != sidecar.RestoreNone {
		t.Fatalf("%q %v", got, err)
	}
}

func TestRestoreFactsNeverQueuedEmptyRecordWritesNothing(t *testing.T) {
	w := newWorld(t)
	a := w.photo("a.jpg").Asset
	before := w.snapshot()
	if got := mustRestore(w, a, sidecar.Record{UpdatedAt: w.now}); got != sidecar.RestoreNone {
		t.Fatalf("%q", got)
	}
	if w.snapshot() != before || w.outboxRow(a) != nil {
		t.Fatal("an empty record changed the catalog")
	}
}

func TestRestoreFactsNeverQueuedTakesTheRecord(t *testing.T) {
	w := newWorld(t)
	a := w.photo("a.jpg").Asset
	at := w.now.Add(-48 * time.Hour)
	if got := mustRestore(w, a, rec(at, 4, true, "sea", "sun")); got != sidecar.RestoreApplied {
		t.Fatalf("%q", got)
	}
	if r, l := w.factsOf(a); r != 4 || l != 1 {
		t.Fatalf("rating %d liked %d", r, l)
	}
	if got := w.userTags(a); !slices.Equal(got, []string{"sea", "sun"}) {
		t.Fatalf("%v", got)
	}
	// E6: the triggers queued the Asset, the mark carries the record's time
	row := w.outboxRow(a)
	if row == nil || !row.UpdatedAt.Equal(at) || row.Restored != row.Revision {
		t.Fatalf("%+v", row)
	}
}

func TestRestoreFactsKeepsFactsNoTriggerSaw(t *testing.T) {
	w := newWorld(t)
	a := w.photo("a.jpg").Asset
	w.rate(a, 2)
	w.exec("DELETE FROM asset_sidecar_outbox WHERE asset_id = ?1", a.String())
	before := w.snapshot()
	if got := mustRestore(w, a, rec(w.now.Add(time.Hour), 5, true, "x")); got != sidecar.RestoreCatalogWins {
		t.Fatalf("%q", got)
	}
	if w.snapshot() != before {
		t.Fatal("the catalog's facts were touched or queued")
	}
}

func TestRestoreFactsReplaceVersusMerge(t *testing.T) {
	w := newWorld(t)
	a := w.photo("a.jpg").Asset
	first := w.now.Add(-48 * time.Hour)
	mustRestore(w, a, rec(first, 2, true, "old", "keep"))

	// newer record, facts still those a restore left: replace (user tags go)
	second := first.Add(time.Hour)
	if got := mustRestore(w, a, rec(second, 5, false, "keep", "new")); got != sidecar.RestoreApplied {
		t.Fatalf("%q", got)
	}
	if r, l := w.factsOf(a); r != 5 || l != 0 {
		t.Fatalf("rating %d liked %d", r, l)
	}
	if got := w.userTags(a); !slices.Equal(got, []string{"keep", "new"}) {
		t.Fatalf("replace left %v", got)
	}
	if row := w.outboxRow(a); !row.UpdatedAt.Equal(second) || row.Restored != row.Revision {
		t.Fatalf("%+v", row)
	}

	// the same record again (not newer) is the catalog's
	rev := w.outboxRow(a).Revision
	if got := mustRestore(w, a, rec(second, 1, true, "zzz")); got != sidecar.RestoreCatalogWins {
		t.Fatalf("%q", got)
	}
	if row := w.outboxRow(a); row.Revision != rev {
		t.Fatalf("an equal time requeued: %+v", row)
	}
	if got := w.userTags(a); !slices.Equal(got, []string{"keep", "new"}) {
		t.Fatalf("%v", got)
	}
}

func TestRestoreFactsReplaceKeepsOtherSources(t *testing.T) {
	w := newWorld(t)
	a := w.photo("a.jpg").Asset
	first := w.now.Add(-48 * time.Hour)
	mustRestore(w, a, rec(first, 2, false, "old"))
	w.run(func(tx db.Tx) error {
		tag, err := tags.GetOrCreate(tx, "machine", "", true)
		if err != nil {
			return err
		}
		return tags.Add(tx, a, tag.ID, 0.9, "ai")
	})
	// the AI tag does not queue the Asset, so the restore mark still stands
	if row := w.outboxRow(a); row.Restored != row.Revision {
		t.Fatalf("a non-user tag moved the revision: %+v", row)
	}
	mustRestore(w, a, rec(first.Add(time.Minute), 3, false, "new"))
	if got := w.userTags(a); !slices.Equal(got, []string{"new"}) {
		t.Fatalf("%v", got)
	}
	n := w.count(`SELECT COUNT(*) FROM asset_tags WHERE asset_id = ?1 AND source = 'ai'`, a.String())
	if n != 1 {
		t.Fatalf("%d AI tags left, want 1", n)
	}
}

func TestRestoreFactsCatalogWinsRequeuesOnlyOnAnotherTime(t *testing.T) {
	w := newWorld(t)
	a := w.photo("a.jpg").Asset
	w.rate(a, 3) // the catalog's own change: queued, nothing restored
	row := w.outboxRow(a)
	if row.Restored == row.Revision {
		t.Fatalf("%+v", row)
	}
	// E7: a record of another time requeues, whatever its age
	for i, at := range []time.Time{row.UpdatedAt.Add(time.Hour), row.UpdatedAt.Add(-time.Hour)} {
		before := w.outboxRow(a)
		if got := mustRestore(w, a, rec(at, 5, true, "x")); got != sidecar.RestoreCatalogWins {
			t.Fatalf("%d: %q", i, got)
		}
		after := w.outboxRow(a)
		if after.Revision != before.Revision+1 || !after.UpdatedAt.Equal(before.UpdatedAt) {
			t.Fatalf("%d: %+v -> %+v", i, before, after)
		}
	}
	if r, l := w.factsOf(a); r != 3 || l != 0 {
		t.Fatalf("rating %d liked %d", r, l)
	}
	if got := w.userTags(a); len(got) != 0 {
		t.Fatalf("%v", got)
	}
	// the catalog's own time: no requeue
	before := w.outboxRow(a)
	if got := mustRestore(w, a, rec(before.UpdatedAt, 5, true, "x")); got != sidecar.RestoreCatalogWins {
		t.Fatalf("%q", got)
	}
	if after := w.outboxRow(a); after.Revision != before.Revision {
		t.Fatalf("%+v -> %+v", before, after)
	}
}

func TestRestoreFactsCatalogWinsWhenTheRestoredRecordIsNotNewer(t *testing.T) {
	w := newWorld(t)
	a := w.photo("a.jpg").Asset
	first := w.now.Add(-48 * time.Hour)
	mustRestore(w, a, rec(first, 2, true, "old"))
	before := w.outboxRow(a)
	// an older record: the gate holds (restored == revision) but it is not newer
	if got := mustRestore(w, a, rec(first.Add(-time.Hour), 5, false, "new")); got != sidecar.RestoreCatalogWins {
		t.Fatalf("%q", got)
	}
	// E7: a record of another time requeues (legacy sidecar.go:109-114); the restore mark follows the revision
	after := w.outboxRow(a)
	if after.Revision != before.Revision+1 || after.Restored != after.Revision || !after.UpdatedAt.Equal(before.UpdatedAt) {
		t.Fatalf("%+v -> %+v", before, after)
	}
	if r, _ := w.factsOf(a); r != 2 {
		t.Fatalf("rating %d", r)
	}
	if got := w.userTags(a); !slices.Equal(got, []string{"old"}) {
		t.Fatalf("%v", got)
	}
}

// Amendment 447: a sidecar's tag names are restored exactly, never trimmed or
// merged with a differently spelled tag.
func TestRestoreFactsTagsAreExactNames(t *testing.T) {
	w := newWorld(t)
	a := w.photo("a.jpg").Asset
	w.run(func(tx db.Tx) error {
		_, err := tags.GetOrCreate(tx, "sea", "", false)
		return err
	})
	at := w.now.Add(-48 * time.Hour)
	if got := mustRestore(w, a, rec(at, 3, false, " sea", " ")); got != sidecar.RestoreApplied {
		t.Fatalf("%q", got)
	}
	if got := w.userTags(a); !slices.Equal(got, []string{" ", " sea"}) {
		t.Fatalf("%q", got)
	}
	if n := w.count(`SELECT COUNT(*) FROM tags WHERE tag_name IN ('sea', ' sea', ' ')`); n != 3 {
		t.Fatalf("%d tags, want 3 distinct", n)
	}
}
