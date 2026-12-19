package store_test

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/proof"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

// world is a catalog with two users and two Repositories.
type world struct {
	t          *testing.T
	d          *catalogtest.DB
	alice, bob owner.UserID
	r1, r2     id.ID
}

func newWorld(t *testing.T) *world {
	t.Helper()
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, store.Schema)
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
	if _, err := catalogtest.Write(t, d, storagestore.Repositories{}.CreatePrimary(storagestore.NewRepository{
		ID: id.Nth(2000), Name: "primary", Path: "/data/primary", Location: loc.Location.ID, Rules: rules,
		Event: storage.RoleOnCreatePrimary, Role: storage.RolePrimary,
	})); err != nil {
		t.Fatalf("primary: %v", err)
	}
	w.r1, w.r2 = mk(2001, "/data/one"), mk(2002, "/data/two")
	return w
}

func (w *world) write(f func(tx db.Tx) error) error {
	w.t.Helper()
	_, err := catalogtest.Write(w.t, w.d, db.Write[struct{}](func(tx db.Tx) (struct{}, error) { return struct{}{}, f(tx) }))
	return err
}

func (w *world) must(f func(tx db.Tx) error) {
	w.t.Helper()
	if err := w.write(f); err != nil {
		w.t.Fatalf("write: %v", err)
	}
}

func read[T any](w *world, f func(q db.Query) (T, error)) T {
	w.t.Helper()
	v, err := catalogtest.Read(w.t, w.d, db.Read[T](f))
	if err != nil {
		w.t.Fatalf("read: %v", err)
	}
	return v
}

func (w *world) insert(f assetstoretest.Fixture) assetstoretest.Inserted {
	w.t.Helper()
	var out assetstoretest.Inserted
	w.must(func(tx db.Tx) error {
		var err error
		out, err = assetstoretest.Insert(tx, f)
		return err
	})
	return out
}

func (w *world) photo(user owner.UserID, repo id.ID, name string) assetstoretest.Inserted {
	return w.insert(assetstoretest.Fixture{Owner: user, Repository: repo, Name: name})
}

func (w *world) lifecycle(aid id.ID) asset.LifecycleState {
	w.t.Helper()
	return read(w, func(q db.Query) (asset.LifecycleState, error) { return store.Assets{}.Lifecycle(q, aid) })
}

func (w *world) entry(eid id.ID) store.Entry {
	w.t.Helper()
	return read(w, func(q db.Query) (store.Entry, error) { return store.Entries{}.Get(q, eid) })
}

func (w *world) asset(aid id.ID) store.Asset {
	w.t.Helper()
	return read(w, func(q db.Query) (store.Asset, error) { return store.Assets{}.ByID(q, aid) })
}

func (w *world) assetExists(aid id.ID) bool {
	w.t.Helper()
	return read(w, func(q db.Query) (bool, error) {
		_, err := store.Assets{}.ByID(q, aid)
		if errors.Is(err, store.ErrNotFound) {
			return false, nil
		}
		return err == nil, err
	})
}

func (w *world) count(query string, args ...any) int64 {
	w.t.Helper()
	return read(w, func(q db.Query) (int64, error) {
		var n int64
		err := q.Row(query, args...).Scan(&n)
		return n, err
	})
}

func stat(size, mtime int64) asset.Stat {
	return asset.Stat{Size: size, MtimeNS: mtime, CheckedNS: mtime + 1}
}

// vanish applies the absence of the row's own entry: the proof is minted from
// the row's Repository, path and kind (proof-mint exempts tests), so a test
// of the lifecycle does not repeat them. The tests of MarkMissing itself mint
// their proofs by hand.
func vanish(tx db.Tx, eid id.ID, revision int64, ev asset.EntryEvent) (store.Vanished, error) {
	cur, err := entries.Get(tx, eid)
	if err != nil {
		return store.Vanished{}, err
	}
	return store.MarkMissing(tx, proof.MintAbsence(cur.Repository, cur.Path, cur.Kind == asset.Directory), eid, revision, ev)
}
