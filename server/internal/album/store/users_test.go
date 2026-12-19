package store_test

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/album"
	"lumilio.dev/server/internal/album/store"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

// The administrator's list counts each user's active Assets and every album,
// newest user first, with the total of every user (amendment 456).
func TestListUsersCountsAssetsAndAlbumsOfEachUser(t *testing.T) {
	w := newWorld(t)
	w.photo(w.bob, "1.jpg")
	w.photo(w.bob, "2.jpg")
	gone := w.photo(w.bob, "3.jpg")
	w.photo(w.alice, "4.jpg")
	w.trash(gone) // not an active Asset any more
	w.create(w.bob, "B1", "")
	w.create(w.bob, "B2", "bio")
	w.create(w.alice, "A1", "")

	l := view(w, store.ListUsers(owner.Everyone(), 20, 0))
	if l.Total != 2 || len(l.Users) != 2 {
		t.Fatalf("list = %+v", l)
	}
	// Newest first: bob registered after alice.
	if bob, alice := l.Users[0], l.Users[1]; bob.View.User.Username != "bob" || bob.AssetCount != 2 || bob.AlbumCount != 2 ||
		alice.View.User.Username != "alice" || alice.AssetCount != 1 || alice.AlbumCount != 1 {
		t.Fatalf("users = %+v", l.Users)
	}
	// A page of (1, 1) is the older user, with the total of both.
	page := view(w, store.ListUsers(owner.Everyone(), 1, 1))
	if page.Total != 2 || len(page.Users) != 1 || page.Users[0].View.User.Username != "alice" {
		t.Fatalf("page = %+v", page)
	}
	if past := view(w, store.ListUsers(owner.Everyone(), 5, 9)); past.Total != 2 || len(past.Users) != 0 || past.Users == nil {
		t.Fatalf("past the end = %+v", past)
	}
	// The avatar is part of the view.
	pic := w.photo(w.alice, "me.jpg")
	w.run(func(tx dbTx) error { return assetstore.Avatars{}.Set(tx, w.alice, pic.Asset) })
	if l = view(w, store.ListUsers(owner.Everyone(), 20, 0)); l.Users[1].View.Avatar != pic.Asset.String() || l.Users[0].View.Avatar != "" {
		t.Fatalf("avatars = %q, %q", l.Users[0].View.Avatar, l.Users[1].View.Avatar)
	}
}

// TestOwnerScope reads and writes as two owners: an album is its owner's alone
// in every function of the store, and the statistics of every user are read only
// in the scope of every owner.
func TestOwnerScope(t *testing.T) {
	w := newWorld(t)
	mine := w.photo(w.alice, "a.jpg")
	theirs := w.photo(w.bob, "b.jpg")
	a := w.create(w.alice, "Alice's", "")
	b := w.create(w.bob, "Bob's", "")
	w.add(a, mine, 0)
	w.add(b, theirs, 0)
	alice, bob := owner.Of(w.alice), owner.Of(w.bob)

	// Reads.
	if l := view(w, albums.List(alice, id.ID{}, 20, 0)); l.Total != 1 || l.Albums[0].ID != a.ID {
		t.Fatalf("alice lists %+v", l)
	}
	if l := view(w, albums.List(bob, id.ID{}, 20, 0)); l.Total != 1 || l.Albums[0].ID != b.ID {
		t.Fatalf("bob lists %+v", l)
	}
	if _, err := catalogRead(w, albums.Get(alice, b.ID)); !errors.Is(err, album.ErrNotFound) {
		t.Errorf("alice gets bob's album: %v", err)
	}
	if _, err := catalogRead(w, albums.Summary(alice, b.ID, id.ID{})); !errors.Is(err, album.ErrNotFound) {
		t.Errorf("alice summarises bob's album: %v", err)
	}
	if _, err := catalogRead(w, albums.Members(alice, b.ID, id.ID{})); !errors.Is(err, album.ErrNotFound) {
		t.Errorf("alice lists bob's members: %v", err)
	}
	if _, err := catalogRead(w, albums.BioCandidates(alice, b.ID)); !errors.Is(err, album.ErrNotFound) {
		t.Errorf("alice reads bob's candidates: %v", err)
	}
	if got := view(w, albums.OfAsset(alice, theirs.Asset)); len(got) != 0 {
		t.Errorf("alice sees %+v of bob's asset", got)
	}
	if u := view(w, albums.OwnerOf(a.ID)); u != w.alice {
		t.Errorf("OwnerOf alice's album = %d", u)
	}
	if u := view(w, albums.OwnerOf(b.ID)); u != w.bob {
		t.Errorf("OwnerOf bob's album = %d", u)
	}
	if _, err := catalogRead(w, albums.OwnerOf(9999)); !errors.Is(err, album.ErrNotFound) {
		t.Errorf("OwnerOf an absent album: %v", err)
	}
	// Writes.
	if _, err := do(w, albums.Update(alice, b.Album, album.Changes{Name: str("mine now")})); !errors.Is(err, album.ErrNotFound) {
		t.Errorf("alice updates bob's album: %v", err)
	}
	if _, err := do(w, albums.Add(alice, b.ID, mine.Asset, 0)); !errors.Is(err, album.ErrNotFound) {
		t.Errorf("alice adds to bob's album: %v", err)
	}
	if _, err := do(w, albums.Move(alice, b.ID, theirs.Asset, 9)); !errors.Is(err, album.ErrNotFound) {
		t.Errorf("alice moves in bob's album: %v", err)
	}
	if _, err := do(w, albums.Remove(alice, b.Album, theirs.Asset)); !errors.Is(err, album.ErrNotFound) {
		t.Errorf("alice removes from bob's album: %v", err)
	}
	if _, err := do(w, albums.Delete(alice, b.Album)); !errors.Is(err, album.ErrNotFound) {
		t.Errorf("alice deletes bob's album: %v", err)
	}
	// A create is made in the owner's own scope: the owner is never a request's field.
	if s := w.create(w.bob, "More", ""); s.Owner != w.bob {
		t.Errorf("created for %d", s.Owner)
	}
	if got := view(w, albums.Get(bob, b.ID)); got.Name != "Bob's" {
		t.Errorf("bob's album was changed: %+v", got)
	}
	if n := w.count(`SELECT COUNT(*) FROM album_assets WHERE album_id = ?1`, int64(b.ID)); n != 1 {
		t.Errorf("bob's album has %d members", n)
	}
	// The statistics of every user: everyone's scope only.
	for name, sc := range map[string]owner.Scope{"alice": alice, "none": {}, "system": owner.System()} {
		if _, err := catalogtest.Read(t, w.d, store.ListUsers(sc, 20, 0)); !errors.Is(err, store.ErrAccessDenied) {
			t.Errorf("%s lists users: %v", name, err)
		}
	}
}
