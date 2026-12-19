package store_test

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/album"
	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

func TestMembersAreInPositionThenAddedOrderAndActiveOnly(t *testing.T) {
	w := newWorld(t)
	a, b, c, d := w.photo(w.alice, "a.jpg"), w.photo(w.alice, "b.jpg"), w.photo(w.alice, "c.jpg"), w.photo(w.alice, "d.jpg")
	al := w.create(w.alice, "Order", "")
	sc := owner.Of(w.alice)
	w.add(al, a, 5)
	w.add(al, b, 1)
	w.add(al, c, 1) // the same position as b, added later
	w.add(al, d, 0)

	ms := view(w, albums.Members(sc, al.ID, id.ID{}))
	if want := []id.ID{d.Asset, b.Asset, c.Asset, a.Asset}; !sameIDs(ids(ms), want) {
		t.Fatalf("members = %v, want %v", ids(ms), want)
	}
	m := ms[3]
	if m.Position != 5 || m.AddedTime.IsZero() || m.Asset.OriginalFilename != "a.jpg" || m.Asset.Owner != w.alice || m.Asset.Lifecycle != asset.LifecycleActive || m.Asset.ContentID != a.Content {
		t.Fatalf("member = %+v", m)
	}

	// Adding a member again changes nothing: the first position stays.
	w.add(al, a, 0)
	if ms = view(w, albums.Members(sc, al.ID, id.ID{})); !sameIDs(ids(ms), []id.ID{d.Asset, b.Asset, c.Asset, a.Asset}) || ms[3].Position != 5 {
		t.Fatalf("after a repeated add: %v", ids(ms))
	}
	// A move changes the position; a move of a non-member, known or not, writes nothing.
	must(w, albums.Move(sc, al.ID, a.Asset, -3))
	must(w, albums.Move(sc, al.ID, id.Nth(99), 1))
	stranger := w.photo(w.alice, "z.jpg")
	must(w, albums.Move(sc, al.ID, stranger.Asset, 1))
	if ms = view(w, albums.Members(sc, al.ID, id.ID{})); !sameIDs(ids(ms), []id.ID{a.Asset, d.Asset, b.Asset, c.Asset}) || ms[0].Position != -3 {
		t.Fatalf("after a move: %v", ids(ms))
	}
	if n := w.count(`SELECT COUNT(*) FROM album_assets WHERE album_id = ?1`, int64(al.ID)); n != 4 {
		t.Fatalf("%d memberships", n)
	}
	// A trashed Asset is not listed, and its membership survives a restore (the
	// row stays); a purged one is gone with its row.
	w.trash(b)
	if ms = view(w, albums.Members(sc, al.ID, id.ID{})); !sameIDs(ids(ms), []id.ID{a.Asset, d.Asset, c.Asset}) {
		t.Fatalf("after a trash: %v", ids(ms))
	}
	if n := w.count(`SELECT COUNT(*) FROM album_assets WHERE album_id = ?1`, int64(al.ID)); n != 4 {
		t.Fatalf("a trash removed a membership: %d", n)
	}
	w.purge(c)
	if n := w.count(`SELECT COUNT(*) FROM album_assets WHERE album_id = ?1`, int64(al.ID)); n != 3 {
		t.Fatalf("a purge left %d memberships", n)
	}
	// Removing is no error when the Asset is not a member, known or not.
	must(w, albums.Remove(sc, al.Album, d.Asset))
	must(w, albums.Remove(sc, al.Album, d.Asset))
	must(w, albums.Remove(sc, al.Album, id.Nth(99)))
	if ms = view(w, albums.Members(sc, al.ID, id.ID{})); !sameIDs(ids(ms), []id.ID{a.Asset}) {
		t.Fatalf("after removals: %v", ids(ms))
	}
}

func TestMemberWritesAndReadsAreInTheScopeOfTheAlbum(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, "a.jpg")
	al := w.create(w.alice, "Mine", "")
	bob := owner.Of(w.bob)
	if _, err := do(w, albums.Add(bob, al.ID, a.Asset, 0)); !errors.Is(err, album.ErrNotFound) {
		t.Fatalf("add: %v", err)
	}
	w.add(al, a, 0)
	if _, err := catalogRead(w, albums.Members(bob, al.ID, id.ID{})); !errors.Is(err, album.ErrNotFound) {
		t.Fatalf("members: %v", err)
	}
	if _, err := do(w, albums.Move(bob, al.ID, a.Asset, 3)); !errors.Is(err, album.ErrNotFound) {
		t.Fatalf("move: %v", err)
	}
	if _, err := do(w, albums.Remove(bob, al.Album, a.Asset)); !errors.Is(err, album.ErrNotFound) {
		t.Fatalf("remove: %v", err)
	}
	if n := w.count(`SELECT COUNT(*) FROM album_assets WHERE album_id = ?1 AND position = 0`, int64(al.ID)); n != 1 {
		t.Fatalf("another user's scope changed the album")
	}
	// The administrator's everyone's scope reaches it, and an album may hold
	// another user's Asset when an administrator put it there.
	theirs := w.photo(w.bob, "b.jpg")
	must(w, albums.Add(owner.Everyone(), al.ID, theirs.Asset, 2))
	if ms := view(w, albums.Members(owner.Everyone(), al.ID, id.ID{})); len(ms) != 2 || ms[1].Asset.Owner != w.bob {
		t.Fatalf("members = %+v", ms)
	}
	// An Asset that does not exist cannot be added (the reference).
	if _, err := do(w, albums.Add(owner.Of(w.alice), al.ID, id.Nth(99), 0)); err == nil {
		t.Fatal("an unknown Asset was added")
	}
}

func TestOfAssetListsAlbumsByNameInTheScope(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, "a.jpg")
	zed, abe := w.create(w.alice, "Zed", ""), w.create(w.alice, "Abe", "")
	same1, same2 := w.create(w.alice, "Same", ""), w.create(w.alice, "Same", "")
	bobs := w.create(w.bob, "Bob's", "")
	for i, al := range []album.Summary{zed, abe, same2, same1} {
		w.add(al, a, int64(i))
	}
	w.add(bobs, a, 9) // an administrator's cross-user add

	got := view(w, albums.OfAsset(owner.Of(w.alice), a.Asset))
	if len(got) != 4 || got[0].ID != abe.ID || got[1].ID != same1.ID || got[2].ID != same2.ID || got[3].ID != zed.ID {
		t.Fatalf("alice's = %+v", got)
	}
	if got[0].Position != 1 || got[0].AddedTime.IsZero() || got[0].Owner != w.alice {
		t.Fatalf("membership = %+v", got[0])
	}
	if all := view(w, albums.OfAsset(owner.Everyone(), a.Asset)); len(all) != 5 {
		t.Fatalf("everyone's = %d", len(all))
	}
	if theirs := view(w, albums.OfAsset(owner.Of(w.bob), a.Asset)); len(theirs) != 1 || theirs[0].ID != bobs.ID {
		t.Fatalf("bob's = %+v", theirs)
	}
	if none := view(w, albums.OfAsset(owner.Scope{}, a.Asset)); len(none) != 0 {
		t.Fatalf("the invalid scope sees %+v", none)
	}
	if none := view(w, albums.OfAsset(owner.Everyone(), id.Nth(99))); len(none) != 0 || none == nil {
		t.Fatalf("an unknown Asset: %+v", none)
	}
}

// A purged Asset leaves every album and stops being a cover.
func TestPurgeFollowsIntoAlbums(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, "a.jpg")
	al := w.create(w.alice, "Cover", "")
	sc := owner.Of(w.alice)
	w.add(al, a, 0)
	must(w, albums.Update(sc, al.Album, album.Changes{Cover: a.Asset}))
	w.purge(a)
	if n := w.count(`SELECT COUNT(*) FROM album_assets`); n != 0 {
		t.Fatalf("%d memberships after a purge", n)
	}
	if got := view(w, albums.Get(sc, al.ID)); !got.Cover.IsZero() {
		t.Fatalf("cover after a purge = %v", got.Cover)
	}
}

func TestCopyMembershipsKeepsPositionAndTimeAndWhatTheTargetHas(t *testing.T) {
	w := newWorld(t)
	src, dst := w.photo(w.alice, "src.jpg"), w.photo(w.alice, "dst.jpg")
	one, two, three := w.create(w.alice, "One", ""), w.create(w.alice, "Two", ""), w.create(w.alice, "Three", "")
	w.add(one, src, 4)
	w.add(two, src, 7)
	w.add(two, dst, 1) // already a member of Two, at its own position
	w.add(three, w.photo(w.alice, "other.jpg"), 0)

	w.run(func(tx dbTx) error { return storeCopy(tx, src.Asset, dst.Asset) })
	rows := func(a id.ID) map[album.ID][2]int64 {
		out := map[album.ID][2]int64{}
		for _, m := range view(w, albums.OfAsset(owner.Everyone(), a)) {
			out[m.ID] = [2]int64{m.Position, m.AddedTime.UnixMicro()}
		}
		return out
	}
	s, d := rows(src.Asset), rows(dst.Asset)
	if len(d) != 2 || d[one.ID] != s[one.ID] {
		t.Fatalf("copied = %v, source %v", d, s)
	}
	if d[two.ID][0] != 1 {
		t.Fatalf("a membership the target had was replaced: %v", d[two.ID])
	}
	// A second copy changes nothing; an incomplete call is refused.
	w.run(func(tx dbTx) error { return storeCopy(tx, src.Asset, dst.Asset) })
	if again := rows(dst.Asset); len(again) != 2 || again[two.ID][0] != 1 {
		t.Fatalf("second copy = %v", again)
	}
	if err := do1(w, func(tx dbTx) error { return storeCopy(tx, id.ID{}, dst.Asset) }); err == nil {
		t.Fatal("a copy without a source")
	}
}
