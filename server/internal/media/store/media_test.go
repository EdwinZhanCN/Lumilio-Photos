package store_test

import (
	"errors"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/media/store"
	"lumilio.dev/server/internal/pipeline"
	pipelinestore "lumilio.dev/server/internal/pipeline/store"
	receiptstore "lumilio.dev/server/internal/receipt/store"
	searchstore "lumilio.dev/server/internal/search/store"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

var media = store.Media{}

type world struct {
	t          *testing.T
	d          *catalogtest.DB
	alice, bob owner.UserID
	repo       id.ID
}

func newWorld(t *testing.T) *world {
	t.Helper()
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, receiptstore.Schema, assetstore.Schema, searchstore.Schema, pipelinestore.Schema)
	d.SetNow(time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC))
	w := &world{t: t, d: d}
	reg := func(name string) owner.UserID {
		r, err := catalogtest.Write(t, d, authstore.Users{}.Register(authstore.Registration{Username: name, PasswordHash: "h", UserHandle: []byte("handle-" + name)}))
		if err != nil {
			t.Fatalf("register %s: %v", name, err)
		}
		return r.User.ID
	}
	w.alice, w.bob = reg("alice"), reg("bob")
	loc, err := catalogtest.Write(t, d, storagestore.Locations{}.EnsureDefault(storagestore.NewLocation{ID: id.Nth(1001), Name: "Default", Path: "/data"}))
	if err != nil {
		t.Fatalf("location: %v", err)
	}
	rules := storage.VolumeRules{Case: "sensitive", Norm: "nfc"}
	if _, err := catalogtest.Write(t, d, storagestore.Repositories{}.CreatePrimary(storagestore.NewRepository{
		ID: id.Nth(2000), Name: "primary", Path: "/data/primary", Location: loc.Location.ID, Rules: rules,
		Event: storage.RoleOnCreatePrimary, Role: storage.RolePrimary,
	})); err != nil {
		t.Fatalf("primary: %v", err)
	}
	w.repo = id.Nth(2000)
	return w
}

func write[T any](w *world, x db.Write[T]) T {
	w.t.Helper()
	v, err := catalogtest.Write(w.t, w.d, x)
	if err != nil {
		w.t.Fatalf("write: %v", err)
	}
	return v
}

func (w *world) insert(user owner.UserID, name string, typ asset.Type) assetstoretest.Inserted {
	w.t.Helper()
	return write(w, func(tx db.Tx) (assetstoretest.Inserted, error) {
		return assetstoretest.Insert(tx, assetstoretest.Fixture{Owner: user, Repository: w.repo, Name: name, Type: typ})
	})
}

func (w *world) thumbnail(in assetstoretest.Inserted, size pipeline.ThumbnailSize, repo id.ID) {
	w.t.Helper()
	write(w, pipelinestore.Thumbnails{}.Write(pipelinestore.Thumbnail{
		Asset: in.Asset, Size: size, Fence: in.Content, Version: pipeline.Version, Name: size.FileName(),
		MimeType: size.MimeType(), Repository: repo,
	}))
}

func read[T any](w *world, x db.Read[T]) (T, error) {
	w.t.Helper()
	return catalogtest.Read(w.t, w.d, x)
}

func TestLocateReadsTheAssetItsCopiesAndItsFiles(t *testing.T) {
	w := newWorld(t)
	in := w.insert(w.alice, "trip/photo.jpg", asset.Photo)
	got, err := read(w, media.Locate(owner.Of(w.alice), in.Asset))
	if err != nil {
		t.Fatalf("locate: %v", err)
	}
	if got.Asset != in.Asset || got.Type != asset.Photo || got.OriginalFilename != "photo.jpg" || got.MimeType == "" ||
		got.Content != in.Content || got.Lifecycle != asset.LifecycleActive {
		t.Errorf("located = %+v", got)
	}
	if len(got.Copies) != 1 || got.Copies[0] != (store.Copy{Repository: w.repo, Reach: storage.ReachActive, Found: true}) {
		t.Errorf("copies = %v", got.Copies)
	}
	if len(got.Places) != 1 || got.Places[0].Path != "trip/photo.jpg" || got.Places[0].RepositoryID != w.repo || !got.Places[0].Found ||
		got.Places[0].Repository.ID != w.repo || got.Places[0].Repository.Path != "/data/primary" || got.Places[0].Repository.Name != "primary" {
		t.Errorf("places = %+v", got.Places)
	}
}

// A trashed Asset is read as the old GetAssetAny read it: its facts are there,
// its copies are counted, and it has no present file.
func TestLocateAnAssetInAnyLifecycleState(t *testing.T) {
	w := newWorld(t)
	in := w.insert(w.alice, "gone.jpg", asset.Photo)
	write(w, func(tx db.Tx) (assetstore.TrashOutcome, error) { return assetstoretest.Trash(tx, in) })
	got, err := read(w, media.Locate(owner.Of(w.alice), in.Asset))
	if err != nil {
		t.Fatalf("locate: %v", err)
	}
	if got.Lifecycle != asset.LifecycleTrashed || len(got.Places) != 0 || len(got.Copies) != 1 || !got.Copies[0].Found || got.Copies[0].Reach != storage.ReachActive {
		t.Errorf("trashed = %+v", got)
	}
}

func TestLocateOfNothing(t *testing.T) {
	w := newWorld(t)
	if _, err := read(w, media.Locate(owner.Of(w.alice), id.Nth(999))); !errors.Is(err, store.ErrNoAsset) {
		t.Errorf("unknown = %v", err)
	}
}

// TestOwnerScope reads as two owners, as the administrator and as nobody: an
// Of scope reads only its user's Assets, Everyone and System read them all, the
// invalid scope reads nothing (INV-07), for the Asset and for its thumbnail.
func TestOwnerScope(t *testing.T) {
	w := newWorld(t)
	a := w.insert(w.alice, "a.jpg", asset.Photo)
	b := w.insert(w.bob, "b.jpg", asset.Photo)
	w.thumbnail(a, pipeline.Small, w.repo)
	w.thumbnail(b, pipeline.Small, w.repo)
	for _, c := range []struct {
		name  string
		sc    owner.Scope
		asset assetstoretest.Inserted
		want  bool
	}{
		{"alice reads her own", owner.Of(w.alice), a, true},
		{"alice reads bob's", owner.Of(w.alice), b, false},
		{"bob reads alice's", owner.Of(w.bob), a, false},
		{"bob reads his own", owner.Of(w.bob), b, true},
		{"everyone reads alice's", owner.Everyone(), a, true},
		{"everyone reads bob's", owner.Everyone(), b, true},
		{"system reads bob's", owner.System(), b, true},
		{"nobody reads alice's", owner.Scope{}, a, false},
	} {
		_, err := read(w, media.Locate(c.sc, c.asset.Asset))
		if (err == nil) != c.want || (err != nil && !errors.Is(err, store.ErrNoAsset)) {
			t.Errorf("%s: locate = %v", c.name, err)
		}
		_, err = read(w, media.Thumbnail(c.sc, c.asset.Asset, pipeline.Small))
		if (err == nil) != c.want || (err != nil && !errors.Is(err, store.ErrNoAsset)) {
			t.Errorf("%s: thumbnail = %v", c.name, err)
		}
	}
}

func TestThumbnail(t *testing.T) {
	w := newWorld(t)
	in := w.insert(w.alice, "a.jpg", asset.Photo)
	sc := owner.Of(w.alice)
	if _, err := read(w, media.Thumbnail(sc, in.Asset, pipeline.Small)); !errors.Is(err, store.ErrNoThumbnail) {
		t.Errorf("no thumbnail yet: %v", err)
	}
	w.thumbnail(in, pipeline.Small, w.repo)
	got, err := read(w, media.Thumbnail(sc, in.Asset, pipeline.Small))
	if err != nil {
		t.Fatalf("thumbnail: %v", err)
	}
	if got.Asset != in.Asset || got.Size != pipeline.Small || got.Fence != in.Content || got.Version != pipeline.Version ||
		got.Name != "small.webp" || got.MimeType != "image/webp" || got.Repository.ID != w.repo || got.Repository.Path != "/data/primary" {
		t.Errorf("thumbnail = %+v", got)
	}
	if _, err := read(w, media.Thumbnail(sc, in.Asset, pipeline.Waveform)); !errors.Is(err, store.ErrNoThumbnail) {
		t.Errorf("another size: %v", err)
	}
	// A thumbnail published with no Repository cannot be opened: the old
	// server's "repository cannot be resolved".
	w.thumbnail(in, pipeline.Large, id.ID{})
	if _, err := read(w, media.Thumbnail(sc, in.Asset, pipeline.Large)); !errors.Is(err, storage.ErrRepositoryNotFound) {
		t.Errorf("no repository: %v", err)
	}
}

// The copies carry the reachability their Repository row has now, read through
// the join, and the places the row itself: a Repository under maintenance is
// seen as such by both (the facts of the availability and of the handle-open).
func TestLocateCarriesTheRepositorysReachability(t *testing.T) {
	w := newWorld(t)
	in := w.insert(w.alice, "a.jpg", asset.Photo)
	write(w, storagestore.Repositories{}.BeginMaintenance(w.repo))
	got, err := read(w, media.Locate(owner.Of(w.alice), in.Asset))
	if err != nil {
		t.Fatalf("locate: %v", err)
	}
	if len(got.Copies) != 1 || got.Copies[0] != (store.Copy{Repository: w.repo, Reach: storage.ReachMaintenance, Found: true}) {
		t.Errorf("copies = %+v", got.Copies)
	}
	if len(got.Places) != 1 || got.Places[0].Repository.Reachability != storage.ReachMaintenance {
		t.Errorf("places = %+v", got.Places)
	}
}
