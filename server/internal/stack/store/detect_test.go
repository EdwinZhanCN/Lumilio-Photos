package store_test

import (
	"slices"
	"strconv"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/stack"
)

func TestDetectTimeBurst(t *testing.T) {
	w := newWorld(t)
	frames := w.frames(w.alice, w.r1, "DSC", 3, 0)
	// two frames of another run are too few
	w.frames(w.alice, w.r1, "IMG", 2, 100)
	lone := w.photo("lone.jpg", w.at(500))
	rev := w.revision(w.alice)

	if got := must(w, stacks.Detect(sys, w.r1)); got.Created != 1 {
		t.Fatalf("created %d, want 1", got.Created)
	}
	if w.revision(w.alice) <= rev {
		t.Error("INV-22: a created stack did not move the revision")
	}
	info := view(w, stacks.ByAsset(owner.Of(w.alice), frames[0].Asset))
	if info.Kind != stack.KindBurst || !slices.Equal(memberItems(info), []id.ID{frames[0].MediaItem, frames[1].MediaItem, frames[2].MediaItem}) {
		t.Errorf("burst: %+v", info)
	}
	if got, want := w.text(`SELECT group_key FROM asset_stacks`), "time:"+itoa(w.alice)+":cam x:dsc_:"+strconv.FormatInt(w.at(0).UnixMilli(), 10); got != want {
		t.Errorf("group key %q, want %q", got, want)
	}
	if got := w.text(`SELECT cover_media_item_id FROM asset_stacks`); got != frames[0].MediaItem.String() {
		t.Errorf("cover %s", got)
	}
	if n := w.count(`SELECT count(*) FROM asset_stack_members`); n != 3 {
		t.Errorf("%d members", n)
	}
	if _, err := catalogRead(w, stacks.ByAsset(owner.Of(w.alice), lone.Asset)); err == nil {
		t.Error("a lone photo is stacked")
	}

	// A second run finds nothing new: the frames are stacked.
	rev = w.revision(w.alice)
	if got := must(w, stacks.Detect(sys, w.r1)); got.Created != 0 || w.revision(w.alice) != rev {
		t.Errorf("a second run: %+v, revision %d -> %d", got, rev, w.revision(w.alice))
	}
}

// A cluster whose key already has a burst stack extends it with every frame,
// however few, after the last position, and does not count it as created.
func TestDetectExtendsTheStackOfItsKey(t *testing.T) {
	w := newWorld(t)
	x, y := w.photo("x.jpg", w.at(-300)), w.photo("y.jpg", w.at(-200))
	info := w.manual(w.alice, x.Asset, y.Asset)
	// the stack a cluster found earlier would have, under its key
	key := "time:" + itoa(w.alice) + ":cam x:dsc_:" + strconv.FormatInt(w.at(0).UnixMilli(), 10)
	w.exec(`UPDATE asset_stacks SET stack_kind = 'burst', group_key = ?1`, key)

	frames := w.frames(w.alice, w.r1, "DSC", 3, 0)
	rev := w.revision(w.alice)
	if got := must(w, stacks.Detect(sys, w.r1)); got.Created != 0 {
		t.Errorf("an extension counts as created: %+v", got)
	}
	if w.revision(w.alice) <= rev {
		t.Error("INV-22: an extension did not move the revision")
	}
	got := view(w, stacks.ByAsset(owner.Of(w.alice), frames[2].Asset))
	if got.ID != info.ID || len(got.Members) != 5 {
		t.Fatalf("extended stack: %+v", got)
	}
	for i, m := range got.Members {
		if m.Position != int64(i) {
			t.Errorf("member %d at position %d", i, m.Position)
		}
	}
	if got.Members[2].Item != frames[0].MediaItem || got.Members[4].Item != frames[2].MediaItem {
		t.Errorf("order %+v", got.Members)
	}
	if n := w.count(`SELECT count(*) FROM asset_stacks`); n != 1 {
		t.Errorf("%d stacks", n)
	}
}

func TestDetectNeverTouchesAManualStack(t *testing.T) {
	w := newWorld(t)
	frames := w.frames(w.alice, w.r1, "DSC", 3, 0)
	info := w.manual(w.alice, frames[0].Asset, frames[1].Asset)
	// the third frame alone is too few for a new stack
	if got := must(w, stacks.Detect(sys, w.r1)); got.Created != 0 {
		t.Errorf("created %d", got.Created)
	}
	got := view(w, stacks.ByAsset(owner.Of(w.alice), frames[0].Asset))
	if got.ID != info.ID || got.Kind != stack.KindManual || len(got.Members) != 2 {
		t.Errorf("the manual stack changed: %+v", got)
	}
}

func TestDetectMergesRawAndJpeg(t *testing.T) {
	w := newWorld(t)
	raw, jpg := w.photo("DSC_9.CR3", w.at(0)), w.photo("DSC_9.JPG", w.at(1))
	rev := w.revision(w.alice)
	must(w, stacks.Detect(sys, w.r1))

	if n := w.count(`SELECT count(*) FROM media_items`); n != 1 {
		t.Fatalf("%d media items, want 1", n)
	}
	mi := view(w, stacks.MediaItem(sys, raw.Asset))
	if mi.ID != jpg.MediaItem || mi.Primary != jpg.Asset || mi.Kind != asset.KindPhoto || len(mi.Components) != 2 {
		t.Errorf("merged item: %+v (the JPEG's item keeps its record and serves)", mi)
	}
	got := map[id.ID]asset.Relation{}
	for _, c := range mi.Components {
		got[c.Asset] = c.Relation
	}
	if got[raw.Asset] != asset.RelRawOriginal || got[jpg.Asset] != asset.RelJPEGOriginal {
		t.Errorf("relations %v", got)
	}
	if w.revision(w.alice) <= rev {
		t.Error("INV-22: a merge did not move the revision")
	}
	// idempotent
	must(w, stacks.Detect(sys, w.r1))
	if w.count(`SELECT count(*) FROM media_items`) != 1 {
		t.Error("a second run changed the items")
	}
}

func TestDetectMergesAnEditedVersionOnCaptureTimes(t *testing.T) {
	w := newWorld(t)
	orig, edit := w.photo("trip.jpg", w.at(0)), w.photo("trip-2.png", w.at(2))
	far := w.photo("other-2.png", w.at(1))
	farOrig := w.photo("other.jpg", w.at(600))
	must(w, stacks.Detect(sys, w.r1))
	mi := view(w, stacks.MediaItem(sys, edit.Asset))
	if mi.ID != orig.MediaItem || len(mi.Components) != 2 {
		t.Fatalf("the edit is not merged with its original: %+v", mi)
	}
	for _, c := range mi.Components {
		if c.Asset == edit.Asset && c.Relation != asset.RelEditedVersion {
			t.Errorf("the edit is %s", c.Relation)
		}
	}
	if mi.Primary != orig.Asset && mi.Primary != edit.Asset {
		t.Errorf("primary %s", mi.Primary)
	}
	// ten minutes apart is not one picture (B22)
	if a, b := view(w, stacks.MediaItem(sys, far.Asset)).ID, view(w, stacks.MediaItem(sys, farOrig.Asset)).ID; a == b {
		t.Error("a file ten minutes later merged as an edit")
	}
}

// A file with no capture time clusters at its upload time (legacy: timeCluster).
func TestDetectMergesRawAndJpegWithoutCaptureTimes(t *testing.T) {
	w := newWorld(t)
	w.photo("X.CR3", time.Time{})
	w.photo("X.JPG", time.Time{})
	must(w, stacks.Detect(sys, w.r1))
	if n := w.count(`SELECT count(*) FROM media_items`); n != 1 {
		t.Errorf("%d media items, want the untimed RAW and JPEG merged", n)
	}
}

func TestDetectOfTheNilRepositoryIsAnError(t *testing.T) {
	w := newWorld(t)
	if _, err := do(w, stacks.Detect(sys, id.ID{})); err == nil {
		t.Error("detect of the nil Repository id succeeded")
	}
}

func TestDetectDoesNotMergeWithoutACaptureTime(t *testing.T) {
	w := newWorld(t)
	w.photo("x.jpg", w.at(0))
	w.photo("x-2.jpg", time.Time{}) // no capture time read yet
	must(w, stacks.Detect(sys, w.r1))
	if n := w.count(`SELECT count(*) FROM media_items`); n != 2 {
		t.Errorf("%d media items: a file with no capture time merged", n)
	}
}

// An item of a manual stack that is merged keeps its place in the stack.
func TestMergeKeepsASharedStackMembership(t *testing.T) {
	w := newWorld(t)
	other := w.photo("z.jpg", w.at(-50))
	raw, jpg := w.photo("p.CR3", w.at(0)), w.photo("p.JPG", w.at(1))
	other2 := w.photo("y.jpg", w.at(-40))
	info := w.manual(w.alice, other.Asset, jpg.Asset, other2.Asset)
	_ = raw
	must(w, stacks.Detect(sys, w.r1))
	got := view(w, stacks.ByAsset(owner.Of(w.alice), jpg.Asset))
	if got.ID != info.ID || len(got.Members) != 3 || got.Members[1].Item != jpg.MediaItem || got.Members[1].Position != 1 {
		t.Errorf("stack after the merge: %+v", got)
	}
}

// Items that belong to two different stacks are never merged.
func TestMergeSkipsItemsOfTwoStacks(t *testing.T) {
	w := newWorld(t)
	raw, jpg := w.photo("q.CR3", w.at(0)), w.photo("q.JPG", w.at(1))
	s1 := w.photo("s1.jpg", w.at(-90))
	s2 := w.photo("s2.jpg", w.at(-80))
	w.manual(w.alice, raw.Asset, s1.Asset)
	w.manual(w.alice, jpg.Asset, s2.Asset)
	must(w, stacks.Detect(sys, w.r1))
	if n := w.count(`SELECT count(*) FROM media_items WHERE media_item_id IN (?1, ?2)`, raw.MediaItem.String(), jpg.MediaItem.String()); n != 2 {
		t.Errorf("items of two stacks were merged (%d left)", n)
	}
}

func TestDetectJoinsALivePhoto(t *testing.T) {
	w := newWorld(t)
	still := w.photo("IMG_7.HEIC", w.at(0))
	w.identify(still.Asset, "LIVE-1")
	motion := w.video("IMG_7.MOV", "LIVE-1")
	// an unpaired identifier stays alone
	lone := w.photo("IMG_8.HEIC", w.at(0))
	w.identify(lone.Asset, "LIVE-2")
	rev := w.revision(w.alice)

	must(w, stacks.Detect(sys, w.r1))
	mi := view(w, stacks.MediaItem(sys, motion.Asset))
	if mi.ID != still.MediaItem || mi.Kind != asset.KindLivePhoto || mi.Primary != still.Asset || len(mi.Components) != 2 {
		t.Fatalf("live photo: %+v", mi)
	}
	if mi.Components[0].Relation != asset.RelLivePhotoStill || mi.Components[0].Position != 0 ||
		mi.Components[1].Relation != asset.RelLivePhotoVideo || mi.Components[1].Position != 1 {
		t.Errorf("components %+v", mi.Components)
	}
	if n := w.count(`SELECT count(*) FROM media_items WHERE media_item_id = ?1`, motion.MediaItem.String()); n != 0 {
		t.Error("the motion's own item remains")
	}
	if w.revision(w.alice) <= rev {
		t.Error("INV-22: a live photo join did not move the revision")
	}
	// a second run has nothing to join
	must(w, stacks.Detect(sys, w.r1))
	if w.count(`SELECT count(*) FROM media_items`) != 2 {
		t.Error("a second run changed the items")
	}
}

// A live photo join whose motion item was in a stack takes the stack
// membership down with it and the stack is normalized: the old matcher never
// combined two stacked items, but one stacked item is kept.
func TestLiveJoinNormalizesTheStack(t *testing.T) {
	w := newWorld(t)
	still := w.photo("IMG_1.HEIC", w.at(0))
	w.identify(still.Asset, "L")
	motion := w.video("IMG_1.MOV", "L")
	mate := w.photo("mate.jpg", w.at(-100))
	w.manual(w.alice, motion.Asset, mate.Asset)
	must(w, stacks.Detect(sys, w.r1))
	// the motion's item went; the stack is left with one member and dissolved
	if n := w.count(`SELECT count(*) FROM asset_stacks`); n != 0 {
		t.Errorf("%d stacks after the motion's item left a two-member stack", n)
	}
}

func TestReconcileRepicksThePrimary(t *testing.T) {
	w := newWorld(t)
	// An Asset stored as 'alternative' whose file is a JPEG is reconciled to
	// jpeg_original and its item re-picks.
	a := w.photo("pic.jpg", w.at(0))
	w.relate(a.Asset, asset.RelAlternative)
	must(w, stacks.Detect(sys, w.r1))
	if got := w.text(`SELECT relation FROM media_item_assets WHERE asset_id = ?1`, a.Asset.String()); got != string(asset.RelJPEGOriginal) {
		t.Errorf("relation %s", got)
	}
	// A second component, far apart in time so no cluster joins them, serves
	// as primary while the JPEG is stored as 'alternative'; reconciling the
	// JPEG makes it the better pick, and only the re-pick moves the primary.
	b := w.photo("pic.CR3", w.at(600))
	w.relate(a.Asset, asset.RelAlternative)
	w.run(func(tx db.Tx) error {
		return assetstore.MediaItems{}.Attach(tx, a.MediaItem, b.Asset, asset.RelRawOriginal, 1)
	})
	if got := w.text(`SELECT primary_asset_id FROM media_items WHERE media_item_id = ?1`, a.MediaItem.String()); got != b.Asset.String() {
		t.Fatalf("setup: primary %s", got)
	}
	must(w, stacks.Detect(sys, w.r1))
	if got := w.text(`SELECT primary_asset_id FROM media_items WHERE media_item_id = ?1`, a.MediaItem.String()); got != a.Asset.String() {
		t.Errorf("primary %s after reconciling the JPEG, want the JPEG %s", got, a.Asset)
	}
	// An edited version assigned by an earlier merge is never rewritten.
	w.relate(a.Asset, asset.RelEditedVersion)
	must(w, stacks.Detect(sys, w.r1))
	if got := w.text(`SELECT relation FROM media_item_assets WHERE asset_id = ?1`, a.Asset.String()); got != string(asset.RelEditedVersion) {
		t.Errorf("relation %s", got)
	}
}
