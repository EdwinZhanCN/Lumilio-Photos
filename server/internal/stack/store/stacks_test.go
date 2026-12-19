package store_test

import (
	"errors"
	"slices"
	"testing"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/table"
	"lumilio.dev/server/internal/stack"
)

func TestCreateManual(t *testing.T) {
	w := newWorld(t)
	a, b, c := w.photo("a.jpg", w.at(0)), w.photo("b.jpg", w.at(10)), w.photo("c.jpg", w.at(20))
	before := w.revision(w.alice)

	info := w.manual(w.alice, c.Asset, a.Asset, b.Asset, a.Asset)
	if info.Kind != stack.KindManual || len(info.Members) != 3 {
		t.Fatalf("info: %+v", info)
	}
	if got, want := memberItems(info), []id.ID{c.MediaItem, a.MediaItem, b.MediaItem}; !slices.Equal(got, want) {
		t.Errorf("members %v, want %v (the order asked, a repeat once)", got, want)
	}
	for i, m := range info.Members {
		if m.Position != int64(i) {
			t.Errorf("member %d at position %d", i, m.Position)
		}
	}
	if info.Members[0].Asset != c.Asset {
		t.Errorf("a member is answered by its primary Asset: %+v", info.Members[0])
	}
	if got := w.text(`SELECT cover_media_item_id FROM asset_stacks`); got != c.MediaItem.String() {
		t.Errorf("the cover is %s, not the first item", got)
	}
	if after := w.revision(w.alice); after <= before {
		t.Errorf("INV-22: the owner's source revision %d did not move past %d", after, before)
	}
	if got := w.count(`SELECT count(*) FROM asset_stacks WHERE group_key IS NOT NULL`); got != 0 {
		t.Errorf("a manual stack has a group key")
	}
}

// The create makes the stack with every item, then the event normalize is
// taken from the state it left (legacy: CreateManualStack, service.go:785-805,
// then NormalizePresentationStack, :405-459; amendment 502): the items of
// another owner or Repository than the first's are detached and the positions
// of the rest compacted.
func TestCreateManualNormalizeDetaches(t *testing.T) {
	w := newWorld(t)
	a, b := w.photo("a.jpg", w.at(0)), w.photo("b.jpg", w.at(10))
	c := w.photoOf(w.alice, w.r2, "c.jpg", w.at(20))
	info := w.manual(w.alice, a.Asset, c.Asset, b.Asset)
	if got, want := memberItems(info), []id.ID{a.MediaItem, b.MediaItem}; !slices.Equal(got, want) {
		t.Errorf("members %v, want %v", got, want)
	}
	if got := w.count(`SELECT count(*) FROM asset_stack_members WHERE media_item_id = ?`, c.MediaItem.String()); got != 0 {
		t.Errorf("the item of another Repository is still a member")
	}
	if got := w.count(`SELECT position FROM asset_stack_members WHERE media_item_id = ?`, b.MediaItem.String()); got != 1 {
		t.Errorf("the member after the detached one is at position %d, not compacted to 1", got)
	}

	w2 := newWorld(t)
	a1, a2 := w2.photo("a1.jpg", w2.at(0)), w2.photo("a2.jpg", w2.at(10))
	b1 := w2.photoOf(w2.bob, w2.r1, "b1.jpg", w2.at(20))
	got := must(w2, stacks.CreateManual(owner.Everyone(), ids(a1, b1, a2)))
	if want := []id.ID{a1.MediaItem, a2.MediaItem}; got.Kind != stack.KindManual || !slices.Equal(memberItems(got), want) {
		t.Errorf("administrator: %+v, members %v, want %v", got, memberItems(got), want)
	}
	if n := w2.count(`SELECT count(*) FROM asset_stack_members WHERE media_item_id = ?`, b1.MediaItem.String()); n != 0 {
		t.Errorf("administrator: the other owner's item is still a member")
	}
}

// A create whose normalize leaves fewer than two members dissolves the stack.
// The old transaction committed the dissolve and the owner's invalidation,
// then failed to read the stack (service.go:805-816, :1037-1040; B7): the
// write commits the same and answers an Info of no kind.
func TestCreateManualNormalizeDissolves(t *testing.T) {
	w := newWorld(t)
	c := w.photo("c.jpg", w.at(20))
	bob := w.photoOf(w.bob, w.r2, "bob.jpg", w.at(0))
	other := w.photoOf(w.alice, w.r2, "other.jpg", w.at(0))
	for name, tc := range map[string]struct {
		sc     owner.Scope
		second assetstoretest.Inserted
	}{
		"two owners":       {owner.Everyone(), bob},
		"two repositories": {owner.Of(w.alice), other},
	} {
		rev := w.revision(w.alice)
		got, err := do(w, stacks.CreateManual(tc.sc, ids(c, tc.second)))
		if err != nil || got.Kind.Valid() || len(got.Members) != 0 {
			t.Errorf("%s: %+v, %v; want an Info of no kind, committed", name, got, err)
		}
		if n := w.count(`SELECT count(*) FROM asset_stacks`); n != 0 {
			t.Errorf("%s: %d stacks after the dissolve", name, n)
		}
		if n := w.count(`SELECT count(*) FROM asset_stack_members`); n != 0 {
			t.Errorf("%s: %d memberships after the dissolve", name, n)
		}
		if after := w.revision(w.alice); after <= rev {
			t.Errorf("%s: the old transaction committed the owner's invalidation; revision %d -> %d", name, rev, after)
		}
	}
}

func TestCreateManualRefusals(t *testing.T) {
	w := newWorld(t)
	a, b, c := w.photo("a.jpg", w.at(0)), w.photo("b.jpg", w.at(10)), w.photo("c.jpg", w.at(20))
	w.manual(w.alice, a.Asset, b.Asset)
	rev := w.revision(w.alice)

	if _, err := do(w, stacks.CreateManual(owner.Of(w.alice), ids(c, a))); !errors.Is(err, stack.ErrAlreadyStacked) {
		t.Errorf("a stacked member: %v", err)
	}
	// Fewer than two is the refusal of Absent x create-manual (amendment
	// 502): of two ids of one item, and of one id, decided before it is
	// resolved (an unknown one included; service.go:751-753, 766-768).
	for name, asked := range map[string][]id.ID{
		"one distinct item": ids(c, c), "one id": {c.Asset}, "one unknown id": {id.Nth(99999)}, "no id": nil,
	} {
		_, err := do(w, stacks.CreateManual(owner.Of(w.alice), asked))
		var r *table.Refusal
		if !errors.Is(err, stack.ErrTooFew) || !errors.As(err, &r) || r.State != string(stack.Absent) || r.Event != string(stack.EvCreateManual) {
			t.Errorf("%s: %v, not the refusal of Absent x create-manual", name, err)
		}
	}
	if _, err := do(w, stacks.CreateManual(owner.Of(w.alice), []id.ID{c.Asset, id.Nth(99999)})); !errors.Is(err, stack.ErrNoMediaItem) {
		t.Errorf("an unknown asset: %v", err)
	}
	bob := w.photoOf(w.bob, w.r2, "bob.jpg", w.at(0))
	if _, err := do(w, stacks.CreateManual(owner.Of(w.alice), ids(c, bob))); !errors.Is(err, stack.ErrNoMediaItem) {
		t.Errorf("another owner's asset in a user's scope: %v", err)
	}
	if n := w.count(`SELECT count(*) FROM asset_stacks`); n != 1 {
		t.Errorf("a refused create left %d stacks", n)
	}
	if got := w.revision(w.alice); got != rev {
		t.Errorf("a refused create moved the revision %d -> %d", rev, got)
	}
}

func TestRemoveMember(t *testing.T) {
	w := newWorld(t)
	a, b, c := w.photo("a.jpg", w.at(0)), w.photo("b.jpg", w.at(1)), w.photo("c.jpg", w.at(2))
	info := w.manual(w.alice, a.Asset, b.Asset, c.Asset)
	sc := owner.Of(w.alice)

	rev := w.revision(w.alice)
	if !must(w, stacks.RemoveMember(sc, a.Asset)) {
		t.Fatal("the first member was not removed")
	}
	if w.revision(w.alice) <= rev {
		t.Error("INV-22: removing a member did not move the revision")
	}
	got := view(w, stacks.ByAsset(sc, b.Asset))
	if got.ID != info.ID || !slices.Equal(memberItems(got), []id.ID{b.MediaItem, c.MediaItem}) || got.Members[0].Position != 0 || got.Members[1].Position != 1 {
		t.Errorf("after removal: %+v", got)
	}
	if cover := w.text(`SELECT cover_media_item_id FROM asset_stacks`); cover != b.MediaItem.String() {
		t.Errorf("the cover was not repaired to the first member: %s", cover)
	}
	if _, err := catalogRead(w, stacks.ByAsset(sc, a.Asset)); !errors.Is(err, stack.ErrNotFound) {
		t.Errorf("the removed asset still has a stack: %v", err)
	}

	// Two members left: removing one dissolves the stack.
	if !must(w, stacks.RemoveMember(sc, b.Asset)) {
		t.Fatal("the second member was not removed")
	}
	if n := w.count(`SELECT count(*) FROM asset_stacks`) + w.count(`SELECT count(*) FROM asset_stack_members`); n != 0 {
		t.Errorf("a stack of fewer than two members remains: %d rows", n)
	}
	// An Asset in no stack: nothing written.
	rev = w.revision(w.alice)
	if must(w, stacks.RemoveMember(sc, a.Asset)) {
		t.Error("an asset in no stack was removed")
	}
	if w.revision(w.alice) != rev {
		t.Error("a refused removal moved the revision")
	}
}

func TestReads(t *testing.T) {
	w := newWorld(t)
	a, b := w.photo("a.jpg", w.at(0)), w.photo("b.jpg", w.at(1))
	w.manual(w.alice, a.Asset, b.Asset)
	sc := owner.Of(w.alice)

	// the read answers every member, whatever the lifecycle of its primary
	w.run(func(tx db.Tx) error {
		_, err := assetstoretest.Trash(tx, b)
		return err
	})
	got := view(w, stacks.ByAsset(sc, a.Asset))
	if len(got.Members) != 2 {
		t.Errorf("a trashed member is left out of the read: %+v", got)
	}

	mi := view(w, stacks.MediaItem(sc, a.Asset))
	if mi.ID != a.MediaItem || mi.Primary != a.Asset || mi.Kind != asset.KindPhoto || len(mi.Components) != 1 ||
		mi.Components[0].Relation != asset.RelOriginal {
		t.Errorf("media item: %+v", mi)
	}
	if _, err := catalogRead(w, stacks.MediaItem(sc, id.Nth(777))); !errors.Is(err, stack.ErrNoMediaItem) {
		t.Errorf("unknown asset: %v", err)
	}
	if _, err := catalogRead(w, stacks.ByAsset(sc, id.Nth(777))); !errors.Is(err, stack.ErrNotFound) {
		t.Errorf("unknown asset: %v", err)
	}
	solo := w.photo("solo.jpg", w.at(0))
	if _, err := catalogRead(w, stacks.ByAsset(sc, solo.Asset)); !errors.Is(err, stack.ErrNotFound) {
		t.Errorf("an unstacked asset: %v", err)
	}
}

// A create answers the members whose primary is active.
func TestCreateAnswersActiveMembersOnly(t *testing.T) {
	w := newWorld(t)
	a, b, c := w.photo("a.jpg", w.at(0)), w.photo("b.jpg", w.at(1)), w.photo("c.jpg", w.at(2))
	w.run(func(tx db.Tx) error {
		_, err := assetstoretest.Trash(tx, c)
		return err
	})
	info := w.manual(w.alice, a.Asset, b.Asset, c.Asset)
	if len(info.Members) != 2 {
		t.Errorf("the trashed member is answered: %+v", info)
	}
	if n := w.count(`SELECT count(*) FROM asset_stack_members`); n != 3 {
		t.Errorf("the trashed item left its stack: %d members", n)
	}
}

// Event member-purged: an Asset purge takes the membership with the media item
// and the follower dissolves a stack left with fewer than two members.
func TestMemberPurgedFollower(t *testing.T) {
	w := newWorld(t)
	a, b, c := w.photo("a.jpg", w.at(0)), w.photo("b.jpg", w.at(1)), w.photo("c.jpg", w.at(2))
	w.manual(w.alice, a.Asset, b.Asset, c.Asset)

	w.purge(c)
	if n := w.count(`SELECT count(*) FROM asset_stack_members`); n != 2 {
		t.Errorf("a stack of three after one purge has %d members", n)
	}
	w.purge(b)
	if n := w.count(`SELECT count(*) FROM asset_stacks`) + w.count(`SELECT count(*) FROM asset_stack_members`); n != 0 {
		t.Errorf("a stack left with one member survives: %d rows", n)
	}
	if n := w.count(`SELECT count(*) FROM media_items WHERE media_item_id = ?1`, a.MediaItem.String()); n != 1 {
		t.Error("the surviving member's media item went with the stack")
	}
}

// A membership removed by the unit itself while its media item exists is not
// the follower's: the unit normalizes (the trigger's WHEN).
func TestFollowerIgnoresALiveMediaItem(t *testing.T) {
	w := newWorld(t)
	a, b, c := w.photo("a.jpg", w.at(0)), w.photo("b.jpg", w.at(1)), w.photo("c.jpg", w.at(2))
	w.manual(w.alice, a.Asset, b.Asset, c.Asset)
	w.exec(`DELETE FROM asset_stack_members WHERE media_item_id = ?1`, a.MediaItem.String())
	w.exec(`DELETE FROM asset_stack_members WHERE media_item_id = ?1`, b.MediaItem.String())
	if n := w.count(`SELECT count(*) FROM asset_stacks`); n != 1 {
		t.Errorf("the follower dissolved a stack whose media items exist: %d stacks", n)
	}
}

func TestRehomeStacks(t *testing.T) {
	w := newWorld(t)
	a, b := w.photo("a.jpg", w.at(0)), w.photo("b.jpg", w.at(1))
	w.photo("c.jpg", w.at(2))
	w.manual(w.alice, a.Asset, b.Asset)
	staying := w.photo("d.jpg", w.at(3))
	w.manual(w.alice, staying.Asset, w.photo("e.jpg", w.at(4)).Asset)

	// The removal re-homes the media items first (amendment 304): b has a
	// second file in another Repository, so its item moves there.
	w.elsewhere(w.alice, w.r2, "b-copy.jpg", "b.jpg")
	w.run(func(tx db.Tx) error {
		n, err := assetstore.MediaItems{}.RehomeMediaItems(tx, w.r1)
		if n != 1 {
			t.Errorf("re-homed %d media items, want 1", n)
		}
		return err
	})
	if n := must(w, stacks.RehomeStacks(owner.Of(w.bob), w.r1)); n != 0 {
		t.Errorf("another owner's scope re-homed %d stacks", n)
	}
	if n := must(w, stacks.RehomeStacks(sys, w.r1)); n != 1 {
		t.Fatalf("re-homed %d stacks, want 1", n)
	}
	if got := w.text(`SELECT repository_id FROM asset_stacks WHERE stack_id = (SELECT stack_id FROM asset_stack_members WHERE media_item_id = ?1)`, a.MediaItem.String()); got != w.r2.String() {
		t.Errorf("the stack is in %s, want %s", got, w.r2)
	}
	if n := w.count(`SELECT count(*) FROM asset_stacks WHERE repository_id = ?1`, w.r1.String()); n != 1 {
		t.Errorf("%d stacks left in the removed Repository, want the one with no member elsewhere", n)
	}
}

// The state of a stack is the row's kind.
func TestState(t *testing.T) {
	w := newWorld(t)
	a, b := w.photo("a.jpg", w.at(0)), w.photo("b.jpg", w.at(1))
	info := w.manual(w.alice, a.Asset, b.Asset)
	if got := view(w, stacks.State(owner.Of(w.alice), info.ID)); got != stack.Manual {
		t.Errorf("state %s", got)
	}
	if got := view(w, stacks.State(owner.Of(w.alice), id.Nth(5))); got != stack.Absent {
		t.Errorf("unknown stack: %s", got)
	}
	if got := view(w, stacks.State(owner.Of(w.bob), info.ID)); got != stack.Absent {
		t.Errorf("another owner's stack: %s", got)
	}
}
