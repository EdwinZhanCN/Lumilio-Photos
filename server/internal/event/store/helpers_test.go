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
	"lumilio.dev/server/internal/event"
	"lumilio.dev/server/internal/event/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/table"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

var (
	events = store.Events{}
	pipe   = store.Pipeline{}
	state  = store.OwnerState{}
	runs   = store.RebuildRuns{}
	// read is the lookup of GET /events/{id} with no repository_id.
	read = store.Lookup{On: event.StatusOnRead}
)

// world is a catalog with two users, each with a Repository.
type world struct {
	t          *testing.T
	d          *catalogtest.DB
	alice, bob owner.UserID
	repo       map[owner.UserID]id.ID
	next       uint64
	now        time.Time
}

func newWorld(t *testing.T) *world {
	t.Helper()
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, assetstore.Schema, store.Schema)
	w := &world{t: t, d: d, next: 5000, now: time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC), repo: map[owner.UserID]id.ID{}}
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
	for i, u := range []owner.UserID{w.alice, w.bob} {
		path := "/data/r" + string(rune('1'+i))
		r, err := catalogtest.Write(t, d, storagestore.Repositories{}.Create(storagestore.NewRepository{
			ID: id.Nth(uint64(2001 + i)), Name: path, Path: path, Location: loc.Location.ID, Rules: rules,
			Event: storage.RoleOnCreateRegular, Role: storage.RoleRegular,
		}))
		if err != nil {
			t.Fatalf("repository %s: %v", path, err)
		}
		w.repo[u] = r.ID
	}
	return w
}

func (w *world) tick() time.Time {
	w.now = w.now.Add(time.Minute)
	w.d.SetNow(w.now)
	return w.now
}

func (w *world) nid() id.ID { w.next++; return id.Nth(w.next) }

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

func catalogRead[T any](w *world, x db.Read[T]) (T, error) {
	w.t.Helper()
	return catalogtest.Read(w.t, w.d, x)
}

func (w *world) count(query string, args ...any) int64 {
	w.t.Helper()
	return view(w, db.Read[int64](func(q db.Query) (int64, error) {
		var n int64
		err := q.Row(query, args...).Scan(&n)
		return n, err
	}))
}

// media makes a photo of user taken at the given minute offset and returns its
// media item.
func (w *world) media(user owner.UserID, name string, minute int) id.ID {
	w.t.Helper()
	return w.ins(user, name, minute, asset.Photo).MediaItem
}

func (w *world) ins(user owner.UserID, name string, minute int, typ asset.Type) assetstoretest.Inserted {
	w.t.Helper()
	var in assetstoretest.Inserted
	w.must(func(tx db.Tx) error {
		var err error
		in, err = assetstoretest.Insert(tx, assetstoretest.Fixture{
			Owner: user, Repository: w.repo[user], Name: name, Type: typ,
			Taken: time.Date(2026, 1, 1, 10, minute, 0, 0, time.UTC),
		})
		return err
	})
	return in
}

// purge deletes the Asset behind a media item permanently.
func (w *world) purgeAll(ins ...assetstoretest.Inserted) {
	w.t.Helper()
	for _, in := range ins {
		w.must(func(tx db.Tx) error { _, err := assetstoretest.Trash(tx, in); return err })
	}
	w.must(func(tx db.Tx) error {
		var set assetstore.PurgeSet
		for _, in := range ins {
			set.Entries = append(set.Entries, in.Entry)
		}
		_, err := assetstoretest.Delete(tx, set)
		return err
	})
}

// event is a published event of members, minutes apart.
func (w *world) pub(ms ...id.ID) store.PublishedEvent {
	e := store.PublishedEvent{
		ID: w.nid(), Start: time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC), End: time.Date(2026, 1, 1, 11, 0, 0, 0, time.UTC),
		Timezone: "UTC", Members: ms,
	}
	if len(ms) > 0 {
		e.GeneratedCover = ms[0]
	}
	return e
}

// publish publishes exactly these events for user, at the current revision.
func (w *world) publish(user owner.UserID, evs ...store.PublishedEvent) store.Published {
	w.t.Helper()
	return must(w, events.Publish(owner.Of(user), user, store.Publication{Events: evs}))
}

func (w *world) status(user owner.UserID, ev id.ID) event.StatusState {
	w.t.Helper()
	e := view(w, events.Get(owner.Of(user), user, ev))
	if e == nil {
		return event.StatusAbsent
	}
	return e.Status
}

func (w *world) members(user owner.UserID, ev id.ID) []id.ID {
	w.t.Helper()
	var out []id.ID
	for _, m := range view(w, events.Members(owner.Of(user), user, ev)) {
		out = append(out, m.Media)
	}
	return out
}

func refusal(err error) bool { return errors.As(err, new(*table.Refusal)) }
