package relations_test

import (
	"testing"
	"time"

	"lumilio.dev/server/internal/album"
	albumstore "lumilio.dev/server/internal/album/store"
	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/event/relations"
	eventstore "lumilio.dev/server/internal/event/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

// world is a catalog with the schemas the statement joins: two users, each
// with a Repository.
type world struct {
	t          *testing.T
	d          *catalogtest.DB
	alice, bob owner.UserID
	repo       map[owner.UserID]id.ID
}

func newWorld(t *testing.T) *world {
	t.Helper()
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, assetstore.Schema, eventstore.Schema, albumstore.Schema)
	d.SetNow(time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC))
	w := &world{t: t, d: d, repo: map[owner.UserID]id.ID{}}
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

func (w *world) must(f func(tx db.Tx) error) {
	w.t.Helper()
	if _, err := catalogtest.Write(w.t, w.d, db.Write[struct{}](func(tx db.Tx) (struct{}, error) { return struct{}{}, f(tx) })); err != nil {
		w.t.Fatalf("write: %v", err)
	}
}

func (w *world) photo(user owner.UserID, name string) assetstoretest.Inserted {
	w.t.Helper()
	var in assetstoretest.Inserted
	w.must(func(tx db.Tx) (err error) {
		in, err = assetstoretest.Insert(tx, assetstoretest.Fixture{Owner: user, Repository: w.repo[user], Name: name})
		return err
	})
	return in
}

// published is an event and its media items in order.
type published struct {
	ev    id.ID
	media []id.ID
}

// publish publishes exactly these events of user.
func (w *world) publish(user owner.UserID, evs ...published) {
	w.t.Helper()
	var pub eventstore.Publication
	for _, e := range evs {
		pub.Events = append(pub.Events, eventstore.PublishedEvent{
			ID: e.ev, Start: time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC), End: time.Date(2026, 1, 1, 11, 0, 0, 0, time.UTC),
			Timezone: "UTC", Members: e.media, GeneratedCover: e.media[0],
		})
	}
	if _, err := catalogtest.Write(w.t, w.d, eventstore.Events{}.Publish(owner.Of(user), user, pub)); err != nil {
		w.t.Fatalf("publish: %v", err)
	}
}

// album creates an album of user holding the Assets and answers its id.
func (w *world) album(user owner.UserID, assets ...id.ID) int64 {
	w.t.Helper()
	sc := owner.Of(user)
	al, err := catalogtest.Write(w.t, w.d, albumstore.Albums{}.Create(sc, album.NewAlbum{Name: "album"}))
	if err != nil {
		w.t.Fatalf("album: %v", err)
	}
	for i, a := range assets {
		if _, err := catalogtest.Write(w.t, w.d, albumstore.Albums{}.Add(sc, al.ID, a, int64(i))); err != nil {
			w.t.Fatalf("add: %v", err)
		}
	}
	return int64(al.ID)
}

// One Event of alice's holds m1 (Assets a1 and a2) and m2 (b); another holds
// m3 (c). Album A holds a1, b and c: two members of the first Event. Album B,
// bob's, holds a1 and b: not hers, so no relation. Album C holds a1 and a2:
// one member. Album D holds only c, of the other Event. The rows are by album
// id (legacy: ForEvent, relations.go:68-76).
func TestEventAlbumsCountsDistinctMembersOfTheOwnersAlbums(t *testing.T) {
	w := newWorld(t)
	a1, a2 := w.photo(w.alice, "a1.jpg"), w.photo(w.alice, "a2.jpg")
	b, c := w.photo(w.alice, "b.jpg"), w.photo(w.alice, "c.jpg")
	// a2 becomes a second Asset of a1's media item
	w.must(func(tx db.Tx) error {
		return assetstore.MediaItems{}.Attach(tx, a1.MediaItem, a2.Asset, asset.RelAlternative, 1)
	})
	first, second := id.Nth(9001), id.Nth(9002)
	w.publish(w.alice, published{first, []id.ID{a1.MediaItem, b.MediaItem}}, published{second, []id.ID{c.MediaItem}})
	albumA := w.album(w.alice, a1.Asset, b.Asset, c.Asset)
	w.album(w.bob, a1.Asset, b.Asset)
	albumC := w.album(w.alice, a1.Asset, a2.Asset)
	albumD := w.album(w.alice, c.Asset)

	got, err := catalogtest.Read(t, w.d, relations.EventAlbums(w.alice, first.String()))
	want := []relations.AlbumCount{{Album: albumA, Media: 2}, {Album: albumC, Media: 1}}
	if err != nil || len(got) != len(want) {
		t.Fatalf("EventAlbums(first) = %+v, %v; want %+v", got, err, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("EventAlbums(first) = %+v, want %+v", got, want)
		}
	}
	got, err = catalogtest.Read(t, w.d, relations.EventAlbums(w.alice, second.String()))
	if err != nil || len(got) != 2 || got[0] != (relations.AlbumCount{Album: albumA, Media: 1}) || got[1] != (relations.AlbumCount{Album: albumD, Media: 1}) {
		t.Fatalf("EventAlbums(second) = %+v, %v", got, err)
	}
	// bob owns no member of alice's Event, his album beside it included
	if got, err := catalogtest.Read(t, w.d, relations.EventAlbums(w.bob, first.String())); err != nil || len(got) != 0 {
		t.Fatalf("EventAlbums(bob, first) = %+v, %v", got, err)
	}
}
