package store_test

import (
	"errors"
	"testing"
	"time"

	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/store"
)

var epoch = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

func open(t *testing.T) *catalogtest.DB {
	t.Helper()
	return catalogtest.Open(t, authstore.Schema, store.Schema)
}

func write[T any](t *testing.T, d *catalogtest.DB, w db.Write[T]) T {
	t.Helper()
	v, err := catalogtest.Write(t, d, w)
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	return v
}

func writeErr[T any](t *testing.T, d *catalogtest.DB, w db.Write[T], want error) {
	t.Helper()
	if _, err := catalogtest.Write(t, d, w); !errors.Is(err, want) {
		t.Fatalf("write error = %v, want %v", err, want)
	}
}

func read[T any](t *testing.T, d *catalogtest.DB, r db.Read[T]) T {
	t.Helper()
	v, err := catalogtest.Read(t, d, r)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	return v
}

func count(t *testing.T, d *catalogtest.DB, query string, args ...any) int64 {
	t.Helper()
	return read(t, d, func(q db.Query) (int64, error) {
		var n int64
		err := q.Row(query, args...).Scan(&n)
		return n, err
	})
}

var (
	locs  store.Locations
	repos store.Repositories
	ops   store.Operations
	audit store.Audit
	acts  store.HostActions
)

var rules = storage.VolumeRules{Case: "sensitive", Norm: "nfc"}

// register creates an account through the real auth store (the follower of
// amendment 425 runs inside that statement).
func register(t *testing.T, d *catalogtest.DB, name string) owner.UserID {
	t.Helper()
	r := write(t, d, authstore.Users{}.Register(authstore.Registration{Username: name, PasswordHash: "h-" + name, UserHandle: []byte("handle-" + name)}))
	return r.User.ID
}

// location registers the default Location at /data.
func defaultLocation(t *testing.T, d *catalogtest.DB) storage.Location {
	t.Helper()
	return write(t, d, locs.EnsureDefault(store.NewLocation{ID: id.Nth(1001), Name: "Default", Path: "/data"})).Location
}

func externalLocation(t *testing.T, d *catalogtest.DB, n uint64, path string) storage.Location {
	t.Helper()
	return write(t, d, locs.AddExternal(store.NewLocation{ID: id.Nth(n), Name: "ext", Path: path})).Location
}

// repoAt creates a Repository with the given role event.
func repoAt(t *testing.T, d *catalogtest.DB, n uint64, loc storage.Location, path string, ev storage.RoleEvent, role storage.RoleState) store.Repo {
	t.Helper()
	p := store.NewRepository{ID: id.Nth(n), Name: "r", Path: path, Location: loc.ID, Rules: rules, Event: ev, Role: role}
	if ev == storage.RoleOnCreatePrimary {
		return write(t, d, repos.CreatePrimary(p))
	}
	if ev == storage.RoleOnAdoptPrimary {
		return write(t, d, repos.AdoptPrimary(p))
	}
	return write(t, d, repos.Create(p))
}

func primary(t *testing.T, d *catalogtest.DB, loc storage.Location) store.Repo {
	return repoAt(t, d, 2001, loc, "/data/primary", storage.RoleOnCreatePrimary, storage.RolePrimary)
}

func regular(t *testing.T, d *catalogtest.DB, n uint64, loc storage.Location, path string) store.Repo {
	return repoAt(t, d, n, loc, path, storage.RoleOnCreateRegular, storage.RoleRegular)
}

type dbTx = db.Tx

func catalogtestWrite[T any](t *testing.T, d *catalogtest.DB, w func(db.Tx) (T, error)) (T, error) {
	t.Helper()
	return catalogtest.Write(t, d, db.Write[T](w))
}

func catalogtestWriteLoc[T any](t *testing.T, d *catalogtest.DB, w db.Write[T]) (T, error) {
	t.Helper()
	return catalogtest.Write(t, d, w)
}

func catalogtestRead[T any](t *testing.T, d *catalogtest.DB, r db.Read[T]) (T, error) {
	t.Helper()
	return catalogtest.Read(t, d, r)
}
