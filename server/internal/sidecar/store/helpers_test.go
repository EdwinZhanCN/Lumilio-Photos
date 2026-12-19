package store_test

import (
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
	"lumilio.dev/server/internal/kernel/proof"
	"lumilio.dev/server/internal/sidecar/store"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

var (
	outbox   = store.Outbox{}
	entries  = store.Entries{}
	removals = store.Removals{}
	assets   = assetstore.Assets{}
	tags     = assetstore.Tags{}
)

// world is a catalog with one user and two Repositories.
type world struct {
	t      *testing.T
	d      *catalogtest.DB
	alice  owner.UserID
	r1, r2 id.ID
	now    time.Time
}

func newWorld(t *testing.T) *world {
	t.Helper()
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, assetstore.Schema, store.Schema)
	w := &world{t: t, d: d, now: time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)}
	d.SetNow(w.now)
	r, err := catalogtest.Write(t, d, authstore.Users{}.Register(authstore.Registration{Username: "alice", PasswordHash: "h", UserHandle: []byte("handle-alice")}))
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	w.alice = r.User.ID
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

// run is a write made of a function of the transaction.
func (w *world) run(f func(tx db.Tx) error) {
	w.t.Helper()
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) { return struct{}{}, f(tx) }))
}

func (w *world) exec(query string, args ...any) {
	w.t.Helper()
	w.run(func(tx db.Tx) error { _, err := tx.Exec(query, args...); return err })
}

func (w *world) count(query string, args ...any) int64 {
	w.t.Helper()
	return view(w, db.Read[int64](func(q db.Query) (int64, error) {
		var n int64
		err := q.Row(query, args...).Scan(&n)
		return n, err
	}))
}

func (w *world) insertIn(repo id.ID, name, seed string) assetstoretest.Inserted {
	w.t.Helper()
	var in assetstoretest.Inserted
	w.run(func(tx db.Tx) error {
		var err error
		in, err = assetstoretest.Insert(tx, assetstoretest.Fixture{Owner: w.alice, Repository: repo, Name: name, Seed: seed, Type: asset.Photo})
		return err
	})
	return in
}

// photo is a present, bound entry and its Asset in the first Repository.
func (w *world) photo(name string) assetstoretest.Inserted { return w.insertIn(w.r1, name, "") }

// duplicate is another entry of the same Asset (one seed, one owner).
func (w *world) duplicate(of assetstoretest.Inserted, repo id.ID, name, seed string) assetstoretest.Inserted {
	w.t.Helper()
	in := w.insertIn(repo, name, seed)
	if in.Asset != of.Asset {
		w.t.Fatalf("%s is the Asset %s, not %s", name, in.Asset, of.Asset)
	}
	return in
}

func (w *world) rate(a id.ID, rating int64) {
	w.t.Helper()
	w.run(func(tx db.Tx) error { return assets.SetRating(tx, a, &rating) })
}

func (w *world) like(a id.ID, liked bool) {
	w.t.Helper()
	w.run(func(tx db.Tx) error { return assets.SetLiked(tx, a, liked) })
}

func (w *world) userTag(a id.ID, name string) assetstore.Tag {
	w.t.Helper()
	var tag assetstore.Tag
	w.run(func(tx db.Tx) error {
		var err error
		tag, err = tags.AddManual(tx, a, name)
		return err
	})
	return tag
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

// offline puts the Repository in maintenance: it is not active, so the drain
// does not reach it (the reachability followers of the sidecar machines).
func (w *world) offline(repo id.ID) {
	w.t.Helper()
	must(w, storagestore.Repositories{}.BeginMaintenance(repo))
}

func (w *world) online(repo id.ID) {
	w.t.Helper()
	must(w, storagestore.Repositories{}.EndMaintenance(repo, storage.ReachActive, storagestore.EndByCommand))
}

func (w *world) entry(eid id.ID) assetstore.Entry {
	w.t.Helper()
	return view(w, db.Read[assetstore.Entry](func(q db.Query) (assetstore.Entry, error) { return assetstore.Entries{}.Get(q, eid) }))
}

var stat = asset.Stat{Size: 1000, MtimeNS: 1_700_000_000_000_000_000, CheckedNS: 1_700_000_000_000_000_000}

// vanish proves the file of a sole copy absent: the entry is missing.
func (w *world) vanish(eid id.ID) {
	w.t.Helper()
	e := w.entry(eid)
	w.run(func(tx db.Tx) error {
		v, err := assetstoretest.MarkMissing(tx, proof.MintAbsence(e.Repository, e.Path, e.Kind == asset.Directory), eid, e.Revision, asset.EntryOnA6VanishedSoleCopy)
		if err == nil && v.Deleted {
			w.t.Fatalf("entry %s was deleted, not made missing", eid)
		}
		return err
	})
}

// rename is a case-only rename the walk sees after the file went missing: the
// entry returns present at another path.
func (w *world) rename(eid id.ID, path string) {
	w.t.Helper()
	w.vanish(eid)
	e := w.entry(eid)
	w.run(func(tx db.Tx) error {
		_, err := assetstore.Entries{}.Observe(tx, eid, e.Revision, asset.EntryOnA4aFileReturnedUnchanged, assetstore.Observation{Path: path, Stat: stat})
		return err
	})
}

// unsupported is a file the hash pass found not to be media: the entry carries
// no sidecar.
func (w *world) unsupported(eid id.ID) {
	w.t.Helper()
	e := w.entry(eid)
	w.run(func(tx db.Tx) error {
		if _, err := (assetstore.Entries{}).Observe(tx, eid, e.Revision, asset.EntryOnA2TupleChanged, assetstore.Observation{Path: e.Path, Stat: stat}); err != nil {
			return err
		}
		e, err := (assetstore.Entries{}).Get(tx, eid)
		if err != nil {
			return err
		}
		return assetstore.Entries{}.Unsupported(tx, eid, e.Revision, stat)
	})
}

func (w *world) trashEntry(in assetstoretest.Inserted) {
	w.t.Helper()
	w.run(func(tx db.Tx) error { _, err := assetstoretest.Trash(tx, in); return err })
}

// brought writes the drain's record of every entry of the Asset at the revision.
func (w *world) brought(a id.ID, revision int64) {
	w.t.Helper()
	for _, tg := range view(w, entries.ForAsset(a)) {
		w.run(func(tx db.Tx) error {
			_, err := entries.Record(tx, store.Recording{Entry: tg.Entry, Asset: a, Path: tg.Path, Revision: revision})
			return err
		})
	}
}

var digestColumns = map[string][]string{
	"asset_sidecar_outbox":   {"asset_id", "revision", "applied_revision", "updated_at", "retry_after", "restored_revision"},
	"asset_sidecar_entries":  {"entry_id", "asset_id", "path", "revision", "skip", "updated_at"},
	"asset_sidecar_removals": {"repository_id", "path", "entry_id", "updated_at", "retry_after"},
}

var digestOrder = []string{"asset_sidecar_outbox", "asset_sidecar_entries", "asset_sidecar_removals"}

func (w *world) digest(table string) string {
	w.t.Helper()
	expr := ""
	for i, c := range digestColumns[table] {
		if i > 0 {
			expr += " || ',' || "
		}
		expr += "quote(" + c + ")"
	}
	return view(w, db.Read[string](func(q db.Query) (string, error) {
		var out *string
		err := q.Row(`SELECT group_concat(r, '|') FROM (SELECT ` + expr + ` AS r FROM ` + table + ` ORDER BY 1)`).Scan(&out)
		if out == nil {
			return "", err
		}
		return *out, err
	}))
}

// snapshot is the digest of the three tables of the unit.
func (w *world) snapshot() string {
	w.t.Helper()
	out := ""
	for _, t := range digestOrder {
		out += t + "=" + w.digest(t) + ";"
	}
	return out
}

// unchanged runs x, which must succeed without writing a row (DESIGN 14: a
// refusal changes nothing).
func unchanged[T any](w *world, name string, x db.Write[T]) T {
	w.t.Helper()
	before := w.snapshot()
	v, err := do(w, x)
	if err != nil {
		w.t.Fatalf("%s: %v", name, err)
	}
	if after := w.snapshot(); after != before {
		w.t.Errorf("%s changed the catalog:\n%s\n%s", name, before, after)
	}
	return v
}
