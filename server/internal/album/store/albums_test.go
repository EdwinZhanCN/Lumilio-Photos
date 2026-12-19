package store_test

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/album"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

func str(s string) *string { return &s }

func TestCreateGetAndList(t *testing.T) {
	w := newWorld(t)
	pic := w.photo(w.alice, "a.jpg")

	plain := w.create(w.alice, "Plain", "")
	if plain.ID != 1 || plain.Owner != w.alice || plain.Type != album.Default || plain.AssetCount != 0 || !plain.DisplayCover.IsZero() || plain.Description != nil {
		t.Fatalf("plain = %+v", plain)
	}
	w.tick()
	covered := must(w, albums.Create(owner.Of(w.alice), album.NewAlbum{Name: "Covered", Description: str("d"), Cover: pic.Asset, Type: str("bio")}))
	if covered.Type != album.Bio || covered.Cover != pic.Asset || covered.DisplayCover != pic.Asset || *covered.Description != "d" {
		t.Fatalf("covered = %+v", covered)
	}
	w.create(w.bob, "Bob's", "")

	got := view(w, albums.Get(owner.Of(w.alice), covered.ID))
	if got.Name != "Covered" || got.Cover != pic.Asset || got.Type != album.Bio || !got.CreatedAt.Equal(covered.CreatedAt) {
		t.Fatalf("get = %+v", got)
	}
	// Another user's scope does not see it; the invalid scope sees nothing; an
	// administrator's everyone's scope sees every album.
	for name, sc := range map[string]owner.Scope{"bob": owner.Of(w.bob), "invalid": {}} {
		if _, err := catalogRead(w, albums.Get(sc, covered.ID)); !errors.Is(err, album.ErrNotFound) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if a := view(w, albums.Get(owner.Everyone(), covered.ID)); a.ID != covered.ID {
		t.Fatalf("everyone: %+v", a)
	}

	// The list is the user's own, newest first, with its total.
	page := view(w, albums.List(owner.Of(w.alice), id.ID{}, 20, 0))
	if page.Total != 2 || len(page.Albums) != 2 || page.Albums[0].ID != covered.ID || page.Albums[1].ID != plain.ID {
		t.Fatalf("page = %+v", page)
	}
	one := view(w, albums.List(owner.Of(w.alice), id.ID{}, 1, 1))
	if one.Total != 2 || len(one.Albums) != 1 || one.Albums[0].ID != plain.ID {
		t.Fatalf("second page = %+v", one)
	}
	if past := view(w, albums.List(owner.Of(w.alice), id.ID{}, 5, 50)); past.Total != 2 || len(past.Albums) != 0 {
		t.Fatalf("past the end = %+v", past)
	}
	// A list is of one user: another kind of scope is refused.
	for name, sc := range map[string]owner.Scope{"everyone": owner.Everyone(), "invalid": {}, "system": owner.System()} {
		if _, err := catalogRead(w, albums.List(sc, id.ID{}, 20, 0)); !errors.Is(err, store_ErrScope) {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

func TestCreateRefusals(t *testing.T) {
	w := newWorld(t)
	for name, n := range map[string]album.NewAlbum{
		"empty type":    {Name: "x", Type: str("")},
		"unknown type":  {Name: "x", Type: str("film")},
		"unknown cover": {Name: "x", Cover: id.Nth(99)},
	} {
		if _, err := do(w, albums.Create(owner.Of(w.alice), n)); !errors.Is(err, album.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, sc := range map[string]owner.Scope{"everyone": owner.Everyone(), "invalid": {}} {
		if _, err := do(w, albums.Create(sc, album.NewAlbum{Name: "x"})); !errors.Is(err, store_ErrScope) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if n := w.count(`SELECT COUNT(*) FROM albums`); n != 0 {
		t.Fatalf("%d albums after refusals", n)
	}
	// Whitespace and very long names are names; any Asset is a cover, another
	// user's included (scenarios albums-validation-refusals, albums-owner-scope).
	bobs := w.photo(w.bob, "b.jpg")
	if s, err := do(w, albums.Create(owner.Of(w.alice), album.NewAlbum{Name: "   ", Cover: bobs.Asset})); err != nil || s.Name != "   " || s.Cover != bobs.Asset {
		t.Fatalf("whitespace name with a foreign cover: %+v, %v", s, err)
	}
}

func TestSummaryCountsActiveAssetsAndShowsTheCover(t *testing.T) {
	w := newWorld(t)
	a, b, c := w.photo(w.alice, "a.jpg"), w.photo(w.alice, "b.jpg"), w.photo(w.alice, "c.jpg")
	al := w.create(w.alice, "Trip", "")
	w.add(al, a, 5)
	w.add(al, b, 2)
	w.add(al, c, 9)

	s := view(w, albums.Summary(owner.Of(w.alice), al.ID, id.ID{}))
	// No chosen cover: the first member in album order.
	if s.AssetCount != 3 || s.DisplayCover != b.Asset || !s.Cover.IsZero() {
		t.Fatalf("summary = %+v", s)
	}
	// A chosen active cover is shown whatever the order.
	w.tick()
	must(w, albums.Update(owner.Of(w.alice), s.Album, album.Changes{Cover: c.Asset}))
	if s = view(w, albums.Summary(owner.Of(w.alice), al.ID, id.ID{})); s.DisplayCover != c.Asset || s.Cover != c.Asset {
		t.Fatalf("chosen cover: %+v", s)
	}
	// A trashed Asset leaves the count and the display; a trashed cover is
	// replaced in the display and stays chosen.
	w.trash(c)
	w.trash(b)
	if s = view(w, albums.Summary(owner.Of(w.alice), al.ID, id.ID{})); s.AssetCount != 1 || s.DisplayCover != a.Asset || s.Cover != c.Asset {
		t.Fatalf("after trash: %+v", s)
	}
	// A purged cover is no cover at all (the reference's SET NULL).
	w.purge(c)
	if s = view(w, albums.Summary(owner.Of(w.alice), al.ID, id.ID{})); !s.Cover.IsZero() || s.AssetCount != 1 {
		t.Fatalf("after purge: %+v", s)
	}
	// Another user's scope finds no such album; so does an unknown id.
	if _, err := catalogRead(w, albums.Summary(owner.Of(w.bob), al.ID, id.ID{})); !errors.Is(err, album.ErrNotFound) {
		t.Fatal(err)
	}
	for _, unknown := range []album.ID{0, -1, 9999, 1 << 32} {
		if _, err := catalogRead(w, albums.Summary(owner.Everyone(), unknown, id.ID{})); !errors.Is(err, album.ErrNotFound) {
			t.Fatalf("album %d: %v", unknown, err)
		}
	}
}

func TestRepositoryScopeNarrowsCountsAndLists(t *testing.T) {
	w := newWorld(t)
	here := w.insert(w.alice, w.r1, "here.jpg", "PHOTO")
	there := w.insert(w.alice, w.r2, "there.jpg", "PHOTO")
	mixed := w.create(w.alice, "Mixed", "")
	onlyThere := w.create(w.alice, "There", "")
	empty := w.create(w.alice, "Empty", "")
	w.add(mixed, here, 1)
	w.add(mixed, there, 2)
	w.add(onlyThere, there, 1)

	r1 := view(w, albums.List(owner.Of(w.alice), w.r1, 20, 0))
	if r1.Total != 1 || len(r1.Albums) != 1 || r1.Albums[0].ID != mixed.ID || r1.Albums[0].AssetCount != 1 || r1.Albums[0].DisplayCover != here.Asset {
		t.Fatalf("repository one = %+v", r1)
	}
	r2 := view(w, albums.List(owner.Of(w.alice), w.r2, 20, 0))
	if r2.Total != 2 || r2.Albums[0].ID != onlyThere.ID || r2.Albums[1].ID != mixed.ID {
		t.Fatalf("repository two = %+v", r2)
	}
	// An album with no Asset there is listed when its chosen cover is one.
	w.tick()
	must(w, albums.Update(owner.Of(w.alice), empty.Album, album.Changes{Cover: here.Asset}))
	if r1 = view(w, albums.List(owner.Of(w.alice), w.r1, 20, 0)); r1.Total != 2 {
		t.Fatalf("a cover there lists the album: %+v", r1)
	}
	// An unknown repository lists nothing; the same album read narrowed counts nothing.
	if none := view(w, albums.List(owner.Of(w.alice), id.Nth(77), 20, 0)); none.Total != 0 || len(none.Albums) != 0 {
		t.Fatalf("unknown repository = %+v", none)
	}
	if s := view(w, albums.Summary(owner.Of(w.alice), mixed.ID, id.Nth(77))); s.AssetCount != 0 || !s.DisplayCover.IsZero() {
		t.Fatalf("summary narrowed to nothing = %+v", s)
	}
	if ms := view(w, albums.Members(owner.Of(w.alice), mixed.ID, w.r1)); !sameIDs(ids(ms), []id.ID{here.Asset}) {
		t.Fatalf("members narrowed = %v", ids(ms))
	}
}

func TestUpdate(t *testing.T) {
	w := newWorld(t)
	pic := w.photo(w.alice, "a.jpg")
	al := w.create(w.alice, "Old", "")
	sc := owner.Of(w.alice)

	w.tick()
	u := must(w, albums.Update(sc, al.Album, album.Changes{Name: str("New"), Description: str("About")}))
	if u.Summary.Name != "New" || *u.Summary.Description != "About" || u.Promoted || u.Summary.Type != album.Default || !u.Summary.UpdatedAt.After(al.UpdatedAt) || !u.Summary.CreatedAt.Equal(al.CreatedAt) {
		t.Fatalf("update = %+v", u)
	}
	cur := view(w, albums.Get(sc, al.ID))
	if cur.Name != "New" || *cur.Description != "About" || !cur.UpdatedAt.Equal(u.Summary.UpdatedAt) {
		t.Fatalf("stored = %+v", cur)
	}
	// An empty name and an empty description are values; nothing clears a field.
	w.tick()
	u = must(w, albums.Update(sc, cur, album.Changes{Name: str(""), Description: str("")}))
	if u.Summary.Name != "" || *u.Summary.Description != "" {
		t.Fatalf("emptied = %+v", u)
	}
	cur = view(w, albums.Get(sc, al.ID))
	u = must(w, albums.Update(sc, cur, album.Changes{Cover: pic.Asset, Type: str("bio")}))
	if !u.Promoted || u.Summary.Type != album.Bio || u.Summary.Cover != pic.Asset || u.Summary.DisplayCover != pic.Asset {
		t.Fatalf("promoted = %+v", u)
	}

	// The refusals leave the row as it was.
	cur = view(w, albums.Get(sc, al.ID))
	for name, ch := range map[string]album.Changes{
		"empty type":    {Type: str("")},
		"unknown type":  {Type: str("film")},
		"unknown cover": {Cover: id.Nth(99)},
	} {
		if _, err := do(w, albums.Update(sc, cur, ch)); !errors.Is(err, album.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if after := view(w, albums.Get(sc, al.ID)); !sameAlbum(after, cur) {
		t.Fatalf("after refusals: %+v, was %+v", after, cur)
	}
	// An album that is not the scope's, and one that is gone.
	if _, err := do(w, albums.Update(owner.Of(w.bob), cur, album.Changes{Name: str("x")})); !errors.Is(err, album.ErrNotFound) {
		t.Fatalf("another user: %v", err)
	}
	gone := cur
	gone.ID = 99
	if _, err := do(w, albums.Update(owner.Everyone(), gone, album.Changes{Name: str("x")})); !errors.Is(err, album.ErrNotFound) {
		t.Fatalf("unknown album: %v", err)
	}
}

func TestDeleteTakesTheMembershipsAndLeavesTheAssets(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, "a.jpg")
	al := w.create(w.alice, "Gone", "")
	keep := w.create(w.alice, "Keep", "")
	w.add(al, a, 1)
	w.add(keep, a, 1)

	if _, err := do(w, albums.Delete(owner.Of(w.bob), al.Album)); !errors.Is(err, album.ErrNotFound) {
		t.Fatalf("another user: %v", err)
	}
	must(w, albums.Delete(owner.Of(w.alice), al.Album))
	if _, err := catalogRead(w, albums.Get(owner.Everyone(), al.ID)); !errors.Is(err, album.ErrNotFound) {
		t.Fatalf("deleted album is read: %v", err)
	}
	if n := w.count(`SELECT COUNT(*) FROM album_assets WHERE album_id = ?1`, int64(al.ID)); n != 0 {
		t.Fatalf("%d memberships left", n)
	}
	if n := w.count(`SELECT COUNT(*) FROM assets`); n != 1 {
		t.Fatalf("%d assets", n)
	}
	if ms := view(w, albums.OfAsset(owner.Of(w.alice), a.Asset)); len(ms) != 1 || ms[0].ID != keep.ID {
		t.Fatalf("the other album: %+v", ms)
	}
	if _, err := do(w, albums.Delete(owner.Of(w.alice), al.Album)); !errors.Is(err, album.ErrNotFound) {
		t.Fatalf("second delete: %v", err)
	}
}

func TestOwnerOf(t *testing.T) {
	w := newWorld(t)
	al := w.create(w.bob, "b", "")
	if u := view(w, albums.OwnerOf(al.ID)); u != w.bob {
		t.Fatalf("owner = %d", u)
	}
	if _, err := catalogRead(w, albums.OwnerOf(9999)); !errors.Is(err, album.ErrNotFound) {
		t.Fatal(err)
	}
}

func sameAlbum(a, b album.Album) bool {
	same := (a.Description == nil) == (b.Description == nil) && (a.Description == nil || *a.Description == *b.Description)
	return same && a.ID == b.ID && a.Owner == b.Owner && a.Name == b.Name && a.Cover == b.Cover && a.Type == b.Type &&
		a.CreatedAt.Equal(b.CreatedAt) && a.UpdatedAt.Equal(b.UpdatedAt)
}
