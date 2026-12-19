package store_test

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/stack"
)

// TestOwnerScope reads and writes as the other owner and as the invalid scope
// (INV-07): every function finds nothing of alice's and changes nothing.
// Everyone and System see every owner, as the old nil owner did.
func TestOwnerScope(t *testing.T) {
	w := newWorld(t)
	a, b := w.photo("a.jpg", w.at(0)), w.photo("b.jpg", w.at(1))
	c, d := w.photo("c.jpg", w.at(100)), w.photo("d.jpg", w.at(101))
	w.frames(w.alice, w.r1, "DSC", 3, 200)
	info := w.manual(w.alice, a.Asset, b.Asset)
	rows := func() int64 {
		return w.count(`SELECT count(*) FROM asset_stacks`) + w.count(`SELECT count(*) FROM asset_stack_members`) +
			w.count(`SELECT sum(position) + sum(length(stack_id)) FROM asset_stack_members`)
	}
	before, revision := rows(), w.revision(w.alice)

	for _, sc := range []owner.Scope{owner.Of(w.bob), {}} {
		if _, err := catalogRead(w, stacks.ByAsset(sc, a.Asset)); !errors.Is(err, stack.ErrNotFound) {
			t.Errorf("scope %v reads alice's stack: %v", sc, err)
		}
		if _, err := catalogRead(w, stacks.MediaItem(sc, a.Asset)); !errors.Is(err, stack.ErrNoMediaItem) {
			t.Errorf("scope %v reads alice's media item: %v", sc, err)
		}
		if st := view(w, stacks.State(sc, info.ID)); st != stack.Absent {
			t.Errorf("scope %v sees state %s", sc, st)
		}
		if removed := must(w, stacks.RemoveMember(sc, a.Asset)); removed {
			t.Errorf("scope %v removed alice's member", sc)
		}
		if _, err := do(w, stacks.CreateManual(sc, ids(c, d))); !errors.Is(err, stack.ErrNoMediaItem) {
			t.Errorf("scope %v stacked alice's photos: %v", sc, err)
		}
		if got := must(w, stacks.Detect(sc, w.r1)); got.Created != 0 {
			t.Errorf("scope %v detected %d stacks over alice's photos", sc, got.Created)
		}
		if n := must(w, stacks.RehomeStacks(sc, w.r1)); n != 0 {
			t.Errorf("scope %v re-homed %d stacks", sc, n)
		}
	}
	if after := rows(); after != before {
		t.Errorf("another scope changed the rows: %d -> %d", before, after)
	}
	if got := w.revision(w.alice); got != revision {
		t.Errorf("another scope moved alice's revision %d -> %d", revision, got)
	}

	// Alice's own scope, Everyone and System see her rows.
	for _, sc := range []owner.Scope{owner.Of(w.alice), owner.Everyone(), owner.System()} {
		if got := view(w, stacks.ByAsset(sc, a.Asset)); got.ID != info.ID {
			t.Errorf("scope %v: %+v", sc, got)
		}
	}
	if got := must(w, stacks.Detect(owner.Of(w.alice), w.r1)); got.Created != 1 {
		t.Errorf("alice's detect created %d stacks, want 1", got.Created)
	}
}

// Detection of a Repository holding two owners' photos stacks each owner's
// own: a burst key names the owner.
func TestDetectKeepsOwnersApart(t *testing.T) {
	w := newWorld(t)
	w.frames(w.alice, w.r1, "DSC", 3, 0)
	w.frames(w.bob, w.r1, "BSC", 3, 0)
	if got := must(w, stacks.Detect(sys, w.r1)); got.Created != 2 {
		t.Fatalf("created %d stacks, want one per owner", got.Created)
	}
	if n := w.count(`SELECT count(DISTINCT owner_id) FROM asset_stacks`); n != 2 {
		t.Errorf("stacks of %d owners", n)
	}
	for _, u := range []owner.UserID{w.alice, w.bob} {
		if n := w.count(`SELECT count(*) FROM asset_stacks WHERE owner_id = ?1 AND stack_kind = 'burst'`, int64(u)); n != 1 {
			t.Errorf("%d stacks of %d", n, u)
		}
	}
}
