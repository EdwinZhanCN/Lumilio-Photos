package assetstoretest_test

import (
	"testing"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

// Rebind binds the entry as asset.DecideRebind decides: the sole entry of an
// Asset re-points it, an entry of an Asset with other entries gets a new
// Asset, and content the owner already has is that Asset.
func TestRebind(t *testing.T) {
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, store.Schema)
	write := func(f func(tx db.Tx) error) {
		t.Helper()
		if _, err := catalogtest.Write(t, d, db.Write[struct{}](func(tx db.Tx) (struct{}, error) { return struct{}{}, f(tx) })); err != nil {
			t.Fatal(err)
		}
	}
	u, err := catalogtest.Write(t, d, authstore.Users{}.Register(authstore.Registration{Username: "alice", PasswordHash: "h", UserHandle: []byte("h")}))
	if err != nil {
		t.Fatal(err)
	}
	alice := u.User.ID
	loc, err := catalogtest.Write(t, d, storagestore.Locations{}.EnsureDefault(storagestore.NewLocation{ID: id.Nth(1001), Name: "Default", Path: "/data"}))
	if err != nil {
		t.Fatal(err)
	}
	rules := storage.VolumeRules{Case: "sensitive", Norm: "nfc"}
	if _, err := catalogtest.Write(t, d, storagestore.Repositories{}.CreatePrimary(storagestore.NewRepository{
		ID: id.Nth(2000), Name: "primary", Path: "/data/primary", Location: loc.Location.ID, Rules: rules,
		Event: storage.RoleOnCreatePrimary, Role: storage.RolePrimary,
	})); err != nil {
		t.Fatal(err)
	}
	r, err := catalogtest.Write(t, d, storagestore.Repositories{}.Create(storagestore.NewRepository{
		ID: id.Nth(2001), Name: "one", Path: "/data/one", Location: loc.Location.ID, Rules: rules,
		Event: storage.RoleOnCreateRegular, Role: storage.RoleRegular,
	}))
	if err != nil {
		t.Fatal(err)
	}
	fx := func(name, seed string) assetstoretest.Fixture {
		return assetstoretest.Fixture{Owner: alice, Repository: r.ID, Name: name, Seed: seed}
	}
	insert := func(f assetstoretest.Fixture) (in assetstoretest.Inserted) {
		t.Helper()
		write(func(tx db.Tx) (err error) { in, err = assetstoretest.Insert(tx, f); return })
		return
	}
	rebind := func(in assetstoretest.Inserted, f assetstoretest.Fixture) (out assetstoretest.Inserted) {
		t.Helper()
		write(func(tx db.Tx) (err error) { out, err = assetstoretest.Rebind(tx, in, f); return })
		return
	}
	entry := func(eid id.ID) store.Entry {
		t.Helper()
		e, err := catalogtest.Read(t, d, db.Read[store.Entry](func(q db.Query) (store.Entry, error) { return store.Entries{}.Get(q, eid) }))
		if err != nil {
			t.Fatal(err)
		}
		return e
	}

	// Sole entry, new content: the Asset is re-pointed.
	a := insert(fx("a.jpg", "a"))
	a2 := rebind(a, fx("a.jpg", "a-new"))
	if a2.Asset != a.Asset || a2.Entry != a.Entry || a2.Content == a.Content {
		t.Errorf("sole entry: before %+v, after %+v", a, a2)
	}
	if e := entry(a.Entry); e.State != asset.EntryPresent || e.AssetID != a.Asset {
		t.Errorf("entry after rebind: %+v", e)
	}
	// The entry's size is its content's size, and a second rebind of the same
	// entry changes the tuple again.
	e1 := entry(a.Entry)
	if e1.Stat.Size != 1000 {
		t.Errorf("entry size after rebind %d, want the content's 1000", e1.Stat.Size)
	}

	// An Asset of that content the owner has: the entry is its.
	b := insert(fx("b.jpg", "b"))
	b2 := rebind(b, fx("b.jpg", "a-new"))
	if b2.Asset != a.Asset || b2.Entry != b.Entry || b2.Content != a2.Content {
		t.Errorf("existing content: %+v, want Asset %v", b2, a.Asset)
	}

	// An entry of an Asset that keeps another entry: a new Asset.
	c := insert(fx("c.jpg", "c"))
	c2 := insert(fx("c-copy.jpg", "c"))
	if c.Asset != c2.Asset {
		t.Fatal("fixtures of one seed are one Asset")
	}
	c3 := rebind(c2, fx("c-copy.jpg", "c-other"))
	if c3.Asset == c.Asset || c3.Entry != c2.Entry {
		t.Errorf("other entries: %+v, old Asset %v", c3, c.Asset)
	}
	if e := entry(c.Entry); e.AssetID != c.Asset {
		t.Errorf("the other entry moved: %+v", e)
	}

	// A second rebind of the first entry (b now shares its Asset, so it gets a new one).
	a3 := rebind(a2, fx("a.jpg", "a-newer"))
	e2 := entry(a.Entry)
	if a3.Entry != a.Entry || a3.Content == a2.Content || e2.State != asset.EntryPresent ||
		e2.Stat.Size != 1000 || e2.Stat.MtimeNS <= e1.Stat.MtimeNS {
		t.Errorf("second rebind: %+v then %+v, entry %+v then %+v", a2, a3, e1, e2)
	}
}
