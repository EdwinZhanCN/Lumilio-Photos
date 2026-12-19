package store_test

import (
	"encoding/json"
	"fmt"
	"strconv"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog/catalogtest"
	eventstore "lumilio.dev/server/internal/event/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/stack/store"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

var (
	stacks = store.Stacks{}
	sys    = owner.System()
)

// world is a catalog with two users and two Repositories.
type world struct {
	t          *testing.T
	d          *catalogtest.DB
	alice, bob owner.UserID
	r1, r2     id.ID
	base       time.Time
}

func newWorld(t *testing.T) *world {
	t.Helper()
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, assetstore.Schema, eventstore.Schema, store.Schema)
	w := &world{t: t, d: d, base: time.Date(2026, 7, 13, 12, 0, 0, 0, time.UTC)}
	d.SetNow(time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC))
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

func (w *world) text(query string, args ...any) string {
	w.t.Helper()
	return view(w, db.Read[string](func(q db.Query) (string, error) {
		var s string
		err := q.Row(query, args...).Scan(&s)
		return s, err
	}))
}

// at is the capture time n seconds after the base.
func (w *world) at(n float64) time.Time {
	return w.base.Add(time.Duration(n * float64(time.Second)))
}

// photoOf inserts a present photo of a user in a Repository, captured at
// the given instant.
func (w *world) photoOf(user owner.UserID, repo id.ID, name string, taken time.Time) assetstoretest.Inserted {
	w.t.Helper()
	var in assetstoretest.Inserted
	w.run(func(tx db.Tx) error {
		var err error
		in, err = assetstoretest.Insert(tx, assetstoretest.Fixture{Owner: user, Repository: repo, Name: name, Type: asset.Photo, Taken: taken})
		return err
	})
	return in
}

func (w *world) photo(name string, taken time.Time) assetstoretest.Inserted {
	return w.photoOf(w.alice, w.r1, name, taken)
}

func (w *world) video(name, identifier string) assetstoretest.Inserted {
	w.t.Helper()
	var in assetstoretest.Inserted
	w.run(func(tx db.Tx) error {
		var err error
		in, err = assetstoretest.Insert(tx, assetstoretest.Fixture{Owner: w.alice, Repository: w.r1, Name: name, Type: asset.Video, Taken: w.at(0)})
		return err
	})
	w.identify(in.Asset, identifier)
	return in
}

// specific gives an Asset a type-specific document, as a metadata read does.
func (w *world) specific(a id.ID, doc string) {
	w.t.Helper()
	w.run(func(tx db.Tx) error {
		_, err := assetstoretest.ApplyMetadata(tx, a, assetstoretest.Metadata{Specific: json.RawMessage(doc)})
		return err
	})
}

func (w *world) identify(a id.ID, identifier string) {
	w.t.Helper()
	w.specific(a, fmt.Sprintf(`{"content_identifier":%q}`, identifier))
}

func (w *world) camera(a id.ID, model string) {
	w.t.Helper()
	w.specific(a, fmt.Sprintf(`{"camera_model":%q}`, model))
}

// frames inserts n consecutive frames of one camera, 0.4 s apart from start:
// a burst by file number and time.
func (w *world) frames(user owner.UserID, repo id.ID, prefix string, n int, start float64) []assetstoretest.Inserted {
	w.t.Helper()
	var out []assetstoretest.Inserted
	for i := range n {
		in := w.photoOf(user, repo, fmt.Sprintf("%s_%04d.jpg", prefix, 1+i), w.at(start+float64(i)*0.4))
		w.camera(in.Asset, "Cam X")
		out = append(out, in)
	}
	return out
}

func (w *world) manual(user owner.UserID, assets ...id.ID) store.Info {
	w.t.Helper()
	return must(w, stacks.CreateManual(owner.Of(user), assets))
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

// revision is the source revision of the owner's events.
func (w *world) revision(user owner.UserID) uint64 {
	w.t.Helper()
	st := view(w, eventstore.OwnerState{}.Get(owner.Of(user), user))
	if st == nil {
		return 0
	}
	return st.SourceRevision
}

func ids(in ...assetstoretest.Inserted) []id.ID {
	var out []id.ID
	for _, i := range in {
		out = append(out, i.Asset)
	}
	return out
}

func memberItems(info store.Info) []id.ID {
	var out []id.ID
	for _, m := range info.Members {
		out = append(out, m.Item)
	}
	return out
}

// catalogRead is view for a read that is expected to fail.
func catalogRead[T any](w *world, x db.Read[T]) (T, error) {
	w.t.Helper()
	return catalogtest.Read(w.t, w.d, x)
}

func itoa(u owner.UserID) string { return strconv.FormatInt(int64(u), 10) }

func (w *world) relate(a id.ID, rel asset.Relation) {
	w.t.Helper()
	w.run(func(tx db.Tx) error { return assetstore.MediaItems{}.SetRelation(tx, a, rel) })
}

// elsewhere gives an Asset a second present file in another Repository, the
// state in which the removal of its Repository re-homes its media item.
func (w *world) elsewhere(user owner.UserID, repo id.ID, name, seed string) {
	w.t.Helper()
	w.run(func(tx db.Tx) error {
		_, err := assetstoretest.Insert(tx, assetstoretest.Fixture{Owner: user, Repository: repo, Name: name, Seed: seed, Type: asset.Photo})
		return err
	})
}
