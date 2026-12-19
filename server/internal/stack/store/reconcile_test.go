package store_test

import (
	"testing"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

func (w *world) relation(a id.ID) asset.Relation {
	w.t.Helper()
	return asset.Relation(w.text(`SELECT relation FROM media_item_assets WHERE asset_id = ?1`, a.String()))
}

func (w *world) primary(item id.ID) string {
	w.t.Helper()
	return w.text(`SELECT primary_asset_id FROM media_items WHERE media_item_id = ?1`, item.String())
}

// changes runs Reconcile in one transaction and counts the rows it changed
// there (SQLite total_changes of the transaction's connection).
func (w *world) changes(sc owner.Scope, repository id.ID) int64 {
	w.t.Helper()
	var n int64
	w.run(func(tx db.Tx) error {
		var before, after int64
		if err := tx.Row(`SELECT total_changes()`).Scan(&before); err != nil {
			return err
		}
		if _, err := stacks.Reconcile(sc, repository)(tx); err != nil {
			return err
		}
		if err := tx.Row(`SELECT total_changes()`).Scan(&after); err != nil {
			return err
		}
		n = after - before
		return nil
	})
	return n
}

// A JPEG stored as 'original' becomes jpeg_original and its item re-picks the
// primary; a second run writes nothing (amendment 549).
func TestReconcileGivesAJpegItsRelationAndRepicks(t *testing.T) {
	w := newWorld(t)
	a := w.photo("empty.jpg", w.at(0))
	// a RAW component, far apart in time so no merge is implied, serves as
	// primary while the JPEG is stored as 'original'
	b := w.photo("empty.CR3", w.at(600))
	w.run(func(tx db.Tx) error {
		return assetstore.MediaItems{}.Attach(tx, a.MediaItem, b.Asset, asset.RelRawOriginal, 1)
	})
	w.relate(a.Asset, asset.RelOriginal)
	// a RAW and JPEG pair Detect would merge
	w.photo("X.CR3", w.at(300))
	w.photo("X.JPG", w.at(301))
	if got := w.primary(a.MediaItem); got != b.Asset.String() {
		t.Fatalf("setup: primary %s, want the RAW", got)
	}

	if n := w.changes(sys, w.r1); n == 0 {
		t.Fatal("a run with a relation to reconcile wrote nothing")
	}
	if got := w.relation(a.Asset); got != asset.RelJPEGOriginal {
		t.Errorf("relation %s, want jpeg_original", got)
	}
	if got := w.relation(b.Asset); got != asset.RelRawOriginal {
		t.Errorf("the RAW's relation %s", got)
	}
	if got := w.primary(a.MediaItem); got != a.Asset.String() {
		t.Errorf("primary %s, want the reconciled JPEG %s", got, a.Asset)
	}
	// Reconcile merges, joins and stacks nothing (the first RAW's own item
	// went with the setup's attach).
	if n := w.count(`SELECT count(*) FROM media_items`); n != 3 {
		t.Errorf("%d media items", n)
	}
	if n := w.count(`SELECT count(*) FROM asset_stacks`); n != 0 {
		t.Errorf("%d stacks", n)
	}

	if n := w.changes(sys, w.r1); n != 0 {
		t.Errorf("a second run changed %d rows", n)
	}
}

// The store's guard leaves live-photo and edited-version relations, and a
// run that has only those to look at writes nothing.
func TestReconcileLeavesLivePhotoAndEditedRelations(t *testing.T) {
	w := newWorld(t)
	still := w.photo("IMG_1.jpg", w.at(0))
	w.relate(still.Asset, asset.RelLivePhotoStill)
	edit := w.photo("trip-2.png", w.at(100))
	w.relate(edit.Asset, asset.RelEditedVersion)
	primaries := w.primary(still.MediaItem) + w.primary(edit.MediaItem)

	if n := w.changes(sys, w.r1); n != 0 {
		t.Errorf("a run over guarded relations changed %d rows", n)
	}
	if got := w.relation(still.Asset); got != asset.RelLivePhotoStill {
		t.Errorf("live photo still became %s", got)
	}
	if got := w.relation(edit.Asset); got != asset.RelEditedVersion {
		t.Errorf("edited version became %s", got)
	}
	if got := w.primary(still.MediaItem) + w.primary(edit.MediaItem); got != primaries {
		t.Errorf("primaries %s -> %s", primaries, got)
	}
}

// A user scope reconciles its own rows only; the invalid scope none.
func TestReconcileKeepsOwnersApart(t *testing.T) {
	w := newWorld(t)
	mine := w.photo("a.jpg", w.at(0))
	theirs := w.photoOf(w.bob, w.r1, "b.jpg", w.at(0))
	w.relate(mine.Asset, asset.RelOriginal)
	w.relate(theirs.Asset, asset.RelOriginal)

	if n := w.changes(owner.Scope{}, w.r1); n != 0 {
		t.Errorf("the invalid scope changed %d rows", n)
	}
	must(w, stacks.Reconcile(owner.Of(w.alice), w.r1))
	if got := w.relation(mine.Asset); got != asset.RelJPEGOriginal {
		t.Errorf("alice's relation %s", got)
	}
	if got := w.relation(theirs.Asset); got != asset.RelOriginal {
		t.Errorf("alice's scope reconciled bob's row to %s", got)
	}
}

// Reconcile reads the Repository it is given only.
func TestReconcileStaysInItsRepository(t *testing.T) {
	w := newWorld(t)
	other := w.photoOf(w.alice, w.r2, "c.jpg", w.at(0))
	w.relate(other.Asset, asset.RelOriginal)
	if n := w.changes(sys, w.r1); n != 0 {
		t.Errorf("a run over r1 changed %d rows", n)
	}
	if got := w.relation(other.Asset); got != asset.RelOriginal {
		t.Errorf("r2's row became %s", got)
	}
}

func TestReconcileOfTheNilRepositoryIsAnError(t *testing.T) {
	w := newWorld(t)
	if _, err := do(w, stacks.Reconcile(sys, id.ID{})); err == nil {
		t.Error("reconcile of the nil Repository id succeeded")
	}
}
