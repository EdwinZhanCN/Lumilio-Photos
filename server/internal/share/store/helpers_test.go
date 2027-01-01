package store_test

import (
	"fmt"
	"strings"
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
	"lumilio.dev/server/internal/share"
	"lumilio.dev/server/internal/share/store"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

var links = store.Links{}

// world is a catalog with two users and one Repository.
type world struct {
	t          *testing.T
	d          *catalogtest.DB
	alice, bob owner.UserID
	repo       id.ID
	now        time.Time
	n          int
	hashes     map[id.ID][]byte
}

func newWorld(t *testing.T) *world {
	t.Helper()
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, assetstore.Schema, store.Schema)
	w := &world{t: t, d: d, now: time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC), hashes: map[id.ID][]byte{}}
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

// share makes a link of the user over the Assets, with a distinct token hash.
func (w *world) share(user owner.UserID, days int, assets ...id.ID) share.Link {
	w.t.Helper()
	w.n++
	hash := []byte(fmt.Sprintf("hash-%d", w.n))
	l := must(w, links.Create(owner.Of(user), store.NewLink{
		TokenHash: hash, TokenSeed: []byte("seed"), Title: "t", SourceKind: share.SourceAssetSnapshot, AssetIDs: assets, ExpiresInDays: days,
	}))
	w.hashes[l.ID] = hash
	return l
}

// hashOf is the token hash a link was made with, kept after it is deleted.
func hashOf(l share.Link, w *world) []byte { return w.hashes[l.ID] }

// grant is what the token of a link, active now, resolves to.
func (w *world) grant(l share.Link) store.Grant {
	w.t.Helper()
	g, err := look(w, links.Resolve(hashOf(l, w), w.now))
	if err != nil {
		w.t.Fatalf("resolve: %v", err)
	}
	return g
}

// state is the state of a link now, Deleted for none.
func (w *world) state(l share.Link) share.State {
	w.t.Helper()
	got, err := look(w, links.Get(owner.Of(l.Owner), l.ID))
	if err != nil {
		return share.Deleted
	}
	return share.StateOfLink(got, w.now)
}

// snapshot is every row of share_links as text.
func (w *world) snapshot() string {
	w.t.Helper()
	var b strings.Builder
	rows := view(w, db.Read[[]string](func(q db.Query) ([]string, error) {
		r := q.Rows(`SELECT share_id, owner_id, title, status, expires_at, updated_at, revoked_at, last_viewed_at, view_count, asset_ids
			FROM share_links ORDER BY share_id`)
		defer func() { _ = r.Close() }()
		var out []string
		for r.Next() {
			var a, c, d, e string
			var o, f, g, h, i, j any
			if err := r.Scan(&a, &o, &c, &d, &f, &g, &h, &i, &e, &j); err != nil {
				return nil, err
			}
			out = append(out, fmt.Sprint(a, o, c, d, f, g, h, i, e, j))
		}
		return out, r.Err()
	}))
	for _, r := range rows {
		b.WriteString(r + "\n")
	}
	return b.String()
}
