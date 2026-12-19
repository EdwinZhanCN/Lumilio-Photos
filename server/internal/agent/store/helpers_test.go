package store_test

import (
	"encoding/json"
	"testing"
	"time"

	"lumilio.dev/server/internal/agent/store"
	albumstore "lumilio.dev/server/internal/album/store"
	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	musicstore "lumilio.dev/server/internal/music/store"
	pipelinestore "lumilio.dev/server/internal/pipeline/store"
	receiptstore "lumilio.dev/server/internal/receipt/store"
	searchstore "lumilio.dev/server/internal/search/store"
	speciesstore "lumilio.dev/server/internal/species/store"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

var (
	threads     = store.Threads{}
	runs        = store.Runs{}
	checkpoints = store.Checkpoints{}
	effects     = store.Effects{}
	refs        = store.Refs{}
	pins        = store.Pins{}
	membership  = store.Membership{}
)

// world is a catalog with two users, each with a Repository, and every schema
// the agent store reads or composes: users, assets, albums and music.
type world struct {
	t          *testing.T
	d          *catalogtest.DB
	alice, bob owner.UserID
	repo       map[owner.UserID]id.ID
	now        time.Time
}

func newWorld(t *testing.T) *world {
	t.Helper()
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, receiptstore.Schema, assetstore.Schema, searchstore.Schema,
		pipelinestore.Schema, speciesstore.Schema, albumstore.Schema, musicstore.Schema, store.Schema)
	w := &world{t: t, d: d, now: time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC), repo: map[owner.UserID]id.ID{}}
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

func (w *world) tick(d time.Duration) time.Time {
	w.now = w.now.Add(d)
	w.d.SetNow(w.now)
	return w.now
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

func look[T any](w *world, x db.Read[T]) (T, error) {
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

func (w *world) ins(user owner.UserID, name string, typ asset.Type) assetstoretest.Inserted {
	w.t.Helper()
	var in assetstoretest.Inserted
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		var err error
		in, err = assetstoretest.Insert(tx, assetstoretest.Fixture{Owner: user, Repository: w.repo[user], Name: name, Type: typ})
		return struct{}{}, err
	}))
	return in
}

func (w *world) photos(user owner.UserID, n int) []id.ID {
	w.t.Helper()
	out := make([]id.ID, n)
	for i := range out {
		out[i] = w.ins(user, "p"+string(rune('a'+i))+".jpg", asset.Photo).Asset
	}
	return out
}

func (w *world) purge(in assetstoretest.Inserted) {
	w.t.Helper()
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		if _, err := assetstoretest.Trash(tx, in); err != nil {
			return struct{}{}, err
		}
		_, err := assetstoretest.Delete(tx, assetstore.PurgeSet{Entries: []id.ID{in.Entry}})
		return struct{}{}, err
	}))
}

// chat makes a thread of user in a mode and starts a run on it.
func (w *world) chat(user owner.UserID, thread string) store.Run {
	w.t.Helper()
	sc := owner.Of(user)
	must(w, threads.Ensure(sc, thread, "free", nil, nil))
	return must(w, runs.Begin(sc, thread))
}

func (w *world) thread(user owner.UserID, thread string) store.Thread {
	w.t.Helper()
	return view(w, threads.Get(owner.Of(user), thread))
}

func (w *world) run(user owner.UserID, thread string, run id.ID) store.Run {
	w.t.Helper()
	return view(w, runs.Get(owner.Of(user), thread, run))
}

func raw(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

var store_ErrScope = store.ErrScope

type store_Finished = store.Finished

type store_Effect = store.Effect

func db_Time(t time.Time) db.Time { return db.TimeOf(t) }

type (
	store_Created = store.Created
	store_NewPin  = store.NewPin
)

// exec runs one statement that sets up a row the store's API cannot reach.
func (w *world) exec(query string, args ...any) {
	w.t.Helper()
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		_, err := tx.Exec(query, args...)
		return struct{}{}, err
	}))
}
