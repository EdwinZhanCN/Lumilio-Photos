package compose_test

import (
	"fmt"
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
	"lumilio.dev/server/internal/pipeline"
	pipelinestore "lumilio.dev/server/internal/pipeline/store"
	receiptstore "lumilio.dev/server/internal/receipt/store"
	searchstore "lumilio.dev/server/internal/search/store"
	"lumilio.dev/server/internal/share"
	sharestore "lumilio.dev/server/internal/share/store"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

// world is a catalog with two users and one Repository.
type world struct {
	t          *testing.T
	d          *catalogtest.DB
	alice, bob owner.UserID
	repo       id.ID
	now        time.Time
	n          int
}

func newWorld(t *testing.T) *world {
	t.Helper()
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, receiptstore.Schema, assetstore.Schema, searchstore.Schema, pipelinestore.Schema, sharestore.Schema)
	w := &world{t: t, d: d, now: time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)}
	d.SetNow(w.now)
	user := func(name string) owner.UserID {
		r, err := catalogtest.Write(t, d, authstore.Users{}.Register(authstore.Registration{Username: name, PasswordHash: "h", UserHandle: []byte("handle-" + name)}))
		if err != nil {
			t.Fatalf("register %s: %v", name, err)
		}
		return r.User.ID
	}
	w.alice, w.bob = user("alice"), user("bob")
	loc, err := catalogtest.Write(t, d, storagestore.Locations{}.EnsureDefault(storagestore.NewLocation{ID: id.Nth(1001), Name: "Default", Path: "/data"}))
	if err != nil {
		t.Fatalf("location: %v", err)
	}
	if _, err := catalogtest.Write(t, d, storagestore.Repositories{}.CreatePrimary(storagestore.NewRepository{
		ID: id.Nth(2000), Name: "primary", Path: "/data/primary", Location: loc.Location.ID,
		Rules: storage.VolumeRules{Case: "sensitive", Norm: "nfc"}, Event: storage.RoleOnCreatePrimary, Role: storage.RolePrimary,
	})); err != nil {
		t.Fatalf("primary: %v", err)
	}
	w.repo = id.Nth(2000)
	return w
}

func do[T any](w *world, x db.Write[T]) (T, error) {
	w.t.Helper()
	return catalogtest.Write(w.t, w.d, x)
}

func must[T any](w *world, x db.Write[T]) T {
	w.t.Helper()
	v, err := do(w, x)
	if err != nil {
		w.t.Fatalf("write: %v", err)
	}
	return v
}

func look[T any](w *world, x db.Read[T]) (T, error) {
	w.t.Helper()
	return catalogtest.Read(w.t, w.d, x)
}

func view[T any](w *world, x db.Read[T]) T {
	w.t.Helper()
	v, err := look(w, x)
	if err != nil {
		w.t.Fatalf("read: %v", err)
	}
	return v
}

func (w *world) run(f func(tx db.Tx) error) {
	w.t.Helper()
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) { return struct{}{}, f(tx) }))
}

// photo is a present, bound entry and its Asset of a user.
func (w *world) photo(user owner.UserID) assetstoretest.Inserted {
	w.t.Helper()
	w.n++
	var in assetstoretest.Inserted
	w.run(func(tx db.Tx) error {
		var err error
		in, err = assetstoretest.Insert(tx, assetstoretest.Fixture{Owner: user, Repository: w.repo, Name: fmt.Sprintf("p%d.jpg", w.n), Type: asset.Photo})
		return err
	})
	return in
}

func (w *world) thumbnail(in assetstoretest.Inserted, size pipeline.ThumbnailSize) {
	w.t.Helper()
	must(w, pipelinestore.Thumbnails{}.Write(pipelinestore.Thumbnail{
		Asset: in.Asset, Size: size, Fence: in.Content, Version: pipeline.Version, Name: size.FileName(),
		MimeType: size.MimeType(), Repository: w.repo,
	}))
}

// grantOf is the Grant of a link of alice over the Assets: the link is made
// and its token read, as a request reads it.
func (w *world) grantOf(assets ...id.ID) sharestore.Grant {
	w.t.Helper()
	w.n++
	hash := []byte(fmt.Sprintf("hash-%d", w.n))
	must(w, sharestore.Links{}.Create(owner.Of(w.alice), sharestore.NewLink{
		TokenHash: hash, TokenSeed: []byte("seed"), Title: "t", SourceKind: share.SourceAssetSnapshot, AssetIDs: assets,
	}))
	return view(w, sharestore.Links{}.Resolve(hash, w.now))
}
