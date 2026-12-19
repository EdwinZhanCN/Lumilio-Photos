package store_test

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/album"
	"lumilio.dev/server/internal/album/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/species"
	speciesstore "lumilio.dev/server/internal/species/store"
	"lumilio.dev/server/internal/species/store/speciesstoretest"
)

// predict gives an Asset predictions as an apply in a bio album does.
func (w *world) predict(in assetstoretest.Inserted) {
	w.t.Helper()
	w.run(func(tx db.Tx) error {
		return speciesstoretest.Predict(tx, in.Asset, species.Prediction{Label: "sparrow", Score: 0.9}, species.Prediction{Label: "finch", Score: 0.4})
	})
}

func (w *world) predictions(in assetstoretest.Inserted) int {
	w.t.Helper()
	return len(view(w, speciesstore.Predictions{}.OfAsset(in.Asset)))
}

// bioWorld: two bio albums, "first" with x, y and z and "second" with x only;
// every Asset has predictions, and so does w, which is in no album.
type bioWorld struct {
	*world
	first, second  album.Summary
	x, y, z, loose assetstoretest.Inserted
	sc             owner.Scope
}

func newBioWorld(t *testing.T) *bioWorld {
	t.Helper()
	w := newWorld(t)
	b := &bioWorld{world: w, sc: owner.Of(w.alice)}
	b.x, b.y, b.z, b.loose = w.photo(w.alice, "x.jpg"), w.photo(w.alice, "y.jpg"), w.photo(w.alice, "z.jpg"), w.photo(w.alice, "w.jpg")
	b.first, b.second = w.create(w.alice, "First", "bio"), w.create(w.alice, "Second", "bio")
	w.add(b.first, b.x, 0)
	w.add(b.first, b.y, 1)
	w.add(b.first, b.z, 2)
	w.add(b.second, b.x, 0)
	// y is also in a default album, which keeps nothing: only a bio album does.
	plain := w.create(w.alice, "Plain", "")
	w.add(plain, b.y, 0)
	for _, in := range []assetstoretest.Inserted{b.x, b.y, b.z, b.loose} {
		w.predict(in)
	}
	return b
}

func (b *bioWorld) kept(t *testing.T, want map[string]bool) {
	t.Helper()
	for name, in := range map[string]assetstoretest.Inserted{"x": b.x, "y": b.y, "z": b.z, "loose": b.loose} {
		if got := b.predictions(in) > 0; got != want[name] {
			t.Errorf("%s keeps predictions = %v, want %v", name, got, want[name])
		}
	}
}

func TestInBioAlbum(t *testing.T) {
	b := newBioWorld(t)
	plain := b.create(b.alice, "Plain", "")
	b.add(plain, b.loose, 0)
	for name, c := range map[string]struct {
		in   assetstoretest.Inserted
		want bool
	}{"in two bio albums": {b.x, true}, "in one": {b.y, true}, "only in a default album": {b.loose, false}, "in none": {b.photo(b.alice, "n.jpg"), false}} {
		if got := view(b.world, store.InBioAlbum(c.in.Asset)); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
	if view(b.world, store.InBioAlbum(id.Nth(99))) {
		t.Error("an unknown Asset is in a bio album")
	}
	// Leaving the last bio album, and the album's own demotion, change it.
	must(b.world, albums.Remove(b.sc, b.second.Album, b.x.Asset))
	if !view(b.world, store.InBioAlbum(b.x.Asset)) {
		t.Error("x left its first album too")
	}
	must(b.world, albums.Remove(b.sc, b.first.Album, b.x.Asset))
	if view(b.world, store.InBioAlbum(b.x.Asset)) {
		t.Error("x is in no bio album")
	}
}

// The demotion of a bio album clears the predictions of the Assets that are in
// no other bio album; x, in a second bio album, keeps them, and an Asset in no
// album is not this command's (DESIGN 6.3, amendment 459).
func TestDemotingABioAlbumClearsWhatLeavesEveryBioAlbum(t *testing.T) {
	b := newBioWorld(t)
	u := must(b.world, albums.Update(b.sc, b.first.Album, album.Changes{Type: str("default")}))
	if u.Promoted || u.Summary.Type != album.Default {
		t.Fatalf("update = %+v", u)
	}
	b.kept(t, map[string]bool{"x": true, "y": false, "z": false, "loose": true})
	// The memberships stay, the album is just not a bio one.
	if n := b.count(`SELECT COUNT(*) FROM album_assets WHERE album_id = ?1`, int64(b.first.ID)); n != 3 {
		t.Fatalf("%d memberships", n)
	}
}

func TestEditingABioAlbumWithoutDemotingClearsNothing(t *testing.T) {
	b := newBioWorld(t)
	must(b.world, albums.Update(b.sc, b.first.Album, album.Changes{Name: str("Renamed"), Type: str("bio")}))
	b.kept(t, map[string]bool{"x": true, "y": true, "z": true, "loose": true})
	// A default album that becomes bio clears nothing and asks for the enrichment.
	plain := b.create(b.alice, "Plain", "")
	b.add(plain, b.loose, 0)
	if u := must(b.world, albums.Update(b.sc, plain.Album, album.Changes{Type: str("bio")})); !u.Promoted {
		t.Fatalf("not promoted: %+v", u)
	}
	b.kept(t, map[string]bool{"x": true, "y": true, "z": true, "loose": true})
}

func TestDeletingABioAlbumClearsWhatLeavesEveryBioAlbum(t *testing.T) {
	b := newBioWorld(t)
	must(b.world, albums.Delete(b.sc, b.first.Album))
	b.kept(t, map[string]bool{"x": true, "y": false, "z": false, "loose": true})
	// Deleting the second takes the last bio album x was in.
	must(b.world, albums.Delete(b.sc, b.second.Album))
	b.kept(t, map[string]bool{"x": false, "y": false, "z": false, "loose": true})
}

func TestDeletingADefaultAlbumClearsNothing(t *testing.T) {
	b := newBioWorld(t)
	plain := b.create(b.alice, "Plain", "")
	b.add(plain, b.y, 0)
	must(b.world, albums.Delete(b.sc, plain.Album))
	b.kept(t, map[string]bool{"x": true, "y": true, "z": true, "loose": true})
}

func TestRemovingAnAssetFromABioAlbumClearsItWhenItIsInNoOther(t *testing.T) {
	b := newBioWorld(t)
	must(b.world, albums.Remove(b.sc, b.first.Album, b.y.Asset))
	b.kept(t, map[string]bool{"x": true, "y": false, "z": true, "loose": true})
	// x is also in the second bio album: leaving the first keeps its predictions.
	must(b.world, albums.Remove(b.sc, b.first.Album, b.x.Asset))
	b.kept(t, map[string]bool{"x": true, "y": false, "z": true, "loose": true})
	// Leaving the second, its last, clears them.
	must(b.world, albums.Remove(b.sc, b.second.Album, b.x.Asset))
	b.kept(t, map[string]bool{"x": false, "y": false, "z": true, "loose": true})
}

func TestRemovingFromAnAlbumThatIsNotBioClearsNothing(t *testing.T) {
	b := newBioWorld(t)
	plain := b.create(b.alice, "Plain", "")
	b.add(plain, b.loose, 0)
	must(b.world, albums.Remove(b.sc, plain.Album, b.loose.Asset))
	// The type is the one the command read: a bio album read as default, and
	// the reverse, are decided on that read, as the old service did.
	stale := b.first.Album
	stale.Type = album.Default
	must(b.world, albums.Remove(b.sc, stale, b.z.Asset))
	b.kept(t, map[string]bool{"x": true, "y": true, "z": true, "loose": true})
	staleBio := plain.Album
	staleBio.Type = album.Bio
	b.add(plain, b.y, 3)
	must(b.world, albums.Remove(b.sc, staleBio, b.y.Asset)) // still in the first bio album
	must(b.world, albums.Remove(b.sc, staleBio, b.loose.Asset))
	b.kept(t, map[string]bool{"x": true, "y": true, "z": true, "loose": false})
}

func TestARefusedCommandClearsNothing(t *testing.T) {
	b := newBioWorld(t)
	// Another user's scope finds no album, so the demotion, the delete and the
	// removal all stop before any clear.
	bob := owner.Of(b.bob)
	if _, err := do(b.world, albums.Update(bob, b.first.Album, album.Changes{Type: str("default")})); !errors.Is(err, album.ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := do(b.world, albums.Delete(bob, b.first.Album)); !errors.Is(err, album.ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := do(b.world, albums.Remove(bob, b.first.Album, b.y.Asset)); !errors.Is(err, album.ErrNotFound) {
		t.Fatal(err)
	}
	// A refused patch (an empty type) rolls the whole command back.
	if _, err := do(b.world, albums.Update(b.sc, b.first.Album, album.Changes{Type: str("")})); !errors.Is(err, album.ErrInvalid) {
		t.Fatal(err)
	}
	b.kept(t, map[string]bool{"x": true, "y": true, "z": true, "loose": true})
}

func TestBioCandidatesAreTheActivePhotosWithoutPredictions(t *testing.T) {
	w := newWorld(t)
	bio := w.create(w.alice, "Bio", "bio")
	plain := w.create(w.alice, "Plain", "")
	have, none1, none2, gone := w.photo(w.alice, "have.jpg"), w.photo(w.alice, "n1.jpg"), w.photo(w.alice, "n2.jpg"), w.photo(w.alice, "gone.jpg")
	song := w.insert(w.alice, w.r1, "song.mp3", "AUDIO")
	w.add(bio, none2, 2)
	w.add(bio, have, 0)
	w.add(bio, none1, 1)
	w.add(bio, gone, 3)
	w.add(bio, song, 4)
	w.add(plain, none1, 0)
	w.predict(have)
	w.trash(gone)

	got := view(w, albums.BioCandidates(owner.Of(w.alice), bio.ID))
	if len(got) != 2 || got[0].Asset != none1.Asset || got[1].Asset != none2.Asset || got[0].Content != none1.Content || !got[0].Photo {
		t.Fatalf("candidates = %+v", got)
	}
	// An album that is not a bio album has none; another user's scope has no album.
	if got = view(w, albums.BioCandidates(owner.Of(w.alice), plain.ID)); len(got) != 0 {
		t.Fatalf("plain album: %+v", got)
	}
	if _, err := catalogRead(w, albums.BioCandidates(owner.Of(w.bob), bio.ID)); !errors.Is(err, album.ErrNotFound) {
		t.Fatal(err)
	}
}
