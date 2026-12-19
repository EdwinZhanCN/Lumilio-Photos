package compose_test

import (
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
	stackstore "lumilio.dev/server/internal/stack/store"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

// day is the instant the fixtures are placed around.
var day = time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)

// world is a catalog with users alice and bob and a Repository of each.
type world struct {
	t          *testing.T
	d          *catalogtest.DB
	alice, bob owner.UserID
	repo       map[owner.UserID]id.ID
}

// newWorld opens the catalog with the schemas of the stores the facts read
// joins: users, storage, assets, events and stacks.
func newWorld(t *testing.T) *world {
	t.Helper()
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, assetstore.Schema, eventstore.Schema, stackstore.Schema)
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

// add makes an Asset of the user, taken at the time (zero for none), with its
// media item.
func (w *world) add(user owner.UserID, name string, typ asset.Type, taken time.Time) assetstoretest.Inserted {
	w.t.Helper()
	in, err := catalogtest.Write(w.t, w.d, db.Write[assetstoretest.Inserted](func(tx db.Tx) (assetstoretest.Inserted, error) {
		return assetstoretest.Insert(tx, assetstoretest.Fixture{Owner: user, Repository: w.repo[user], Name: name, Type: typ, Taken: taken})
	}))
	if err != nil {
		w.t.Fatalf("add %s: %v", name, err)
	}
	return in
}

// locate gives an Asset its coordinates, as a metadata extraction does.
func (w *world) locate(a assetstoretest.Inserted, lat, lon float64) {
	w.t.Helper()
	_, err := catalogtest.Write(w.t, w.d, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		_, err := assetstoretest.ApplyMetadata(tx, a.Asset, assetstoretest.Metadata{Latitude: &lat, Longitude: &lon})
		return struct{}{}, err
	}))
	if err != nil {
		w.t.Fatalf("locate: %v", err)
	}
}

// redirects reads the redirect rows of the user as old -> new.
func (w *world) redirects(user owner.UserID) map[id.ID]id.ID {
	w.t.Helper()
	out, err := catalogtest.Read(w.t, w.d, db.Read[map[id.ID]id.ID](func(q db.Query) (map[id.ID]id.ID, error) {
		rows := q.Rows(`SELECT old_event_id, new_event_id FROM event_redirects WHERE owner_id = ?1`, int64(user))
		defer func() { _ = rows.Close() }()
		out := map[id.ID]id.ID{}
		for rows.Next() {
			var o, n string
			if err := rows.Scan(&o, &n); err != nil {
				return nil, err
			}
			oi, err := id.Parse(o)
			if err != nil {
				return nil, err
			}
			if out[oi], err = id.Parse(n); err != nil {
				return nil, err
			}
		}
		return out, rows.Err()
	}))
	if err != nil {
		w.t.Fatalf("redirects: %v", err)
	}
	return out
}

// active lists the active events of the user in the order of their start.
func (w *world) active(user owner.UserID) []id.ID {
	w.t.Helper()
	out, err := catalogtest.Read(w.t, w.d, db.Read[[]id.ID](func(q db.Query) ([]id.ID, error) {
		rows := q.Rows(`SELECT event_id FROM events WHERE owner_id = ?1 AND status = 'active' ORDER BY start_at, event_id`, int64(user))
		defer func() { _ = rows.Close() }()
		var out []id.ID
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				return nil, err
			}
			ev, err := id.Parse(s)
			if err != nil {
				return nil, err
			}
			out = append(out, ev)
		}
		return out, rows.Err()
	}))
	if err != nil {
		w.t.Fatalf("active events: %v", err)
	}
	return out
}
