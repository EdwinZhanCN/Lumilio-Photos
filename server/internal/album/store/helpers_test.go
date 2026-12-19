package store_test

import (
	"testing"
	"time"

	"lumilio.dev/server/internal/album"
	"lumilio.dev/server/internal/album/store"
	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	pipelinestore "lumilio.dev/server/internal/pipeline/store"
	receiptstore "lumilio.dev/server/internal/receipt/store"
	searchstore "lumilio.dev/server/internal/search/store"
	speciesstore "lumilio.dev/server/internal/species/store"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

var albums = store.Albums{}

// world is a catalog with two users, two Repositories and the schemas the
// album store names: users, Repositories, assets, the stage rows a request
// writes and the predictions a command clears.
type world struct {
	t          *testing.T
	d          *catalogtest.DB
	alice, bob owner.UserID
	r1, r2     id.ID
	clock      time.Time
}

func newWorld(t *testing.T) *world {
	t.Helper()
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, receiptstore.Schema, assetstore.Schema, searchstore.Schema,
		pipelinestore.Schema, speciesstore.Schema, store.Schema)
	w := &world{t: t, d: d, clock: time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)}
	d.SetNow(w.clock)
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
	mk := func(n uint64, path string) id.ID {
		r, err := catalogtest.Write(t, d, storagestore.Repositories{}.Create(storagestore.NewRepository{
			ID: id.Nth(n), Name: path, Path: path, Location: loc.Location.ID, Rules: rules,
			Event: storage.RoleOnCreateRegular, Role: storage.RoleRegular,
		}))
		if err != nil {
			t.Fatalf("repository %s: %v", path, err)
		}
		return r.ID
	}
	w.r1, w.r2 = mk(2001, "/data/one"), mk(2002, "/data/two")
	return w
}

// tick moves the transaction clock on, so two albums never share an instant.
func (w *world) tick() {
	w.clock = w.clock.Add(time.Second)
	w.d.SetNow(w.clock)
}

func do[T any](w *world, x db.Write[T]) (T, error) {
	w.t.Helper()
	return catalogtest.Write(w.t, w.d, x)
}

func must[T any](w *world, x db.Write[T]) T {
	w.t.Helper()
	v, err := catalogtest.Write(w.t, w.d, x)
	if err != nil {
		w.t.Fatalf("write: %v", err)
	}
	return v
}

func view[T any](w *world, x db.Read[T]) T {
	w.t.Helper()
	v, err := catalogtest.Read(w.t, w.d, x)
	if err != nil {
		w.t.Fatalf("read: %v", err)
	}
	return v
}

func (w *world) run(f func(tx db.Tx) error) {
	w.t.Helper()
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) { return struct{}{}, f(tx) }))
}

func (w *world) count(query string, args ...any) int64 {
	w.t.Helper()
	return view(w, db.Read[int64](func(q db.Query) (int64, error) {
		var n int64
		err := q.Row(query, args...).Scan(&n)
		return n, err
	}))
}

func (w *world) insert(user owner.UserID, repo id.ID, name string, typ asset.Type) assetstoretest.Inserted {
	w.t.Helper()
	var in assetstoretest.Inserted
	w.run(func(tx db.Tx) error {
		var err error
		in, err = assetstoretest.Insert(tx, assetstoretest.Fixture{Owner: user, Repository: repo, Name: name, Type: typ})
		return err
	})
	return in
}

func (w *world) photo(user owner.UserID, name string) assetstoretest.Inserted {
	return w.insert(user, w.r1, name, asset.Photo)
}

// create makes an album of a user.
func (w *world) create(user owner.UserID, name string, typ string) album.Summary {
	w.t.Helper()
	w.tick()
	n := album.NewAlbum{Name: name}
	if typ != "" {
		n.Type = &typ
	}
	return must(w, albums.Create(owner.Of(user), n))
}

// add puts an Asset in an album in the album owner's scope.
func (w *world) add(a album.Summary, in assetstoretest.Inserted, position int64) {
	w.t.Helper()
	w.tick()
	must(w, albums.Add(owner.Of(a.Owner), a.ID, in.Asset, position))
}

func (w *world) trash(in assetstoretest.Inserted) {
	w.t.Helper()
	w.run(func(tx db.Tx) error { _, err := assetstoretest.Trash(tx, in); return err })
}

func (w *world) purge(in assetstoretest.Inserted) {
	w.t.Helper()
	w.run(func(tx db.Tx) error {
		if _, err := assetstoretest.Trash(tx, in); err != nil {
			return err
		}
		_, err := assetstoretest.Delete(tx, assetstore.PurgeSet{Entries: []id.ID{in.Entry}})
		return err
	})
}

func ids(members []store.Member) []id.ID {
	out := []id.ID{}
	for _, m := range members {
		out = append(out, m.Asset.ID)
	}
	return out
}

func sameIDs(a, b []id.ID) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// catalogRead is view for a read that is expected to fail.
func catalogRead[T any](w *world, x db.Read[T]) (T, error) {
	w.t.Helper()
	return catalogtest.Read(w.t, w.d, x)
}

var store_ErrScope = store.ErrScope

type dbTx = db.Tx

func storeCopy(tx db.Tx, source, target id.ID) error {
	return store.CopyMemberships(tx, source, target)
}

func do1(w *world, f func(tx db.Tx) error) error {
	w.t.Helper()
	_, err := do(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) { return struct{}{}, f(tx) }))
	return err
}
