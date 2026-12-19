package store_test

import (
	"testing"
	"time"

	assetstore "lumilio.dev/server/internal/asset/store"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	pipelinestore "lumilio.dev/server/internal/pipeline/store"
	receiptstore "lumilio.dev/server/internal/receipt/store"
	"lumilio.dev/server/internal/scan/store"
	searchstore "lumilio.dev/server/internal/search/store"
	sidecarstore "lumilio.dev/server/internal/sidecar/store"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
	uploadstore "lumilio.dev/server/internal/upload/store"
)

var (
	scans   = store.Scans{}
	commits = store.Commits{}
)

// world is a catalog with two users and two Repositories.
type world struct {
	t          *testing.T
	d          *catalogtest.DB
	alice, bob owner.UserID
	r1, r2     id.ID
	now        time.Time
}

func newWorld(t *testing.T) *world {
	t.Helper()
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, receiptstore.Schema, assetstore.Schema, searchstore.Schema,
		pipelinestore.Schema, sidecarstore.Schema, uploadstore.Schema, store.Schema)
	w := &world{t: t, d: d, now: time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)}
	d.SetNow(w.now)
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

func (w *world) tick(d time.Duration) {
	w.now = w.now.Add(d)
	w.d.SetNow(w.now)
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

func (w *world) count(table, where string, args ...any) int {
	w.t.Helper()
	return view(w, db.Read[int](func(q db.Query) (int, error) {
		var n int
		err := q.Row("SELECT COUNT(*) FROM "+table+" WHERE "+where, args...).Scan(&n)
		return n, err
	}))
}

func (w *world) entry(repository id.ID, key string) (assetstore.Entry, bool) {
	w.t.Helper()
	type found struct {
		e  assetstore.Entry
		ok bool
	}
	f := view(w, db.Read[found](func(q db.Query) (found, error) {
		var out found
		var err error
		out.e, out.ok, err = assetstore.Entries{}.LiveByKey(q, repository, key)
		return out, err
	}))
	return f.e, f.ok
}
