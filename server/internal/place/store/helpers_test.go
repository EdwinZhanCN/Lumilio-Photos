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
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/table"
	"lumilio.dev/server/internal/place"
	"lumilio.dev/server/internal/place/store"
	receiptstore "lumilio.dev/server/internal/receipt/store"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

var (
	clusters   = store.Clusters{}
	projection = store.Projection{}
	resolution = store.Resolution{}
	geocoding  = store.Geocoding{}
	cache      = store.Cache{}
	sys        = owner.System()
)

// world is a catalog with two users, each with a Repository.
type world struct {
	t          *testing.T
	d          *catalogtest.DB
	alice, bob owner.UserID
	repo       map[owner.UserID]id.ID
	now        time.Time
	next       uint64
}

func newWorld(t *testing.T) *world {
	t.Helper()
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, receiptstore.Schema, assetstore.Schema, store.Schema)
	w := &world{t: t, d: d, now: time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC), repo: map[owner.UserID]id.ID{}, next: 9000}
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

func (w *world) count(query string, args ...any) int64 {
	w.t.Helper()
	return view(w, db.Read[int64](func(q db.Query) (int64, error) {
		var n int64
		err := q.Row(query, args...).Scan(&n)
		return n, err
	}))
}

func (w *world) exec(query string, args ...any) {
	w.t.Helper()
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		_, err := tx.Exec(query, args...)
		return struct{}{}, err
	}))
}

func (w *world) tick(d time.Duration) {
	w.now = w.now.Add(d)
	w.d.SetNow(w.now)
}

func (w *world) newID() id.ID {
	w.next++
	return id.Nth(w.next)
}

// photo inserts a PHOTO of user, located at (lat, lon) when it has a position.
func (w *world) photo(user owner.UserID, name string, lat, lon float64) assetstoretest.Inserted {
	w.t.Helper()
	var in assetstoretest.Inserted
	_, err := catalogtest.Write(w.t, w.d, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		var err error
		in, err = assetstoretest.Insert(tx, assetstoretest.Fixture{Owner: user, Repository: w.repo[user], Name: name, Type: asset.Photo})
		if err != nil {
			return struct{}{}, err
		}
		_, err = assetstoretest.ApplyMetadata(tx, in.Asset, assetstoretest.Metadata{Latitude: &lat, Longitude: &lon})
		return struct{}{}, err
	}))
	if err != nil {
		w.t.Fatalf("insert %s: %v", name, err)
	}
	return in
}

// plain inserts a PHOTO with no position.
func (w *world) plain(user owner.UserID, name string) assetstoretest.Inserted {
	w.t.Helper()
	var in assetstoretest.Inserted
	_, err := catalogtest.Write(w.t, w.d, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		var err error
		in, err = assetstoretest.Insert(tx, assetstoretest.Fixture{Owner: user, Repository: w.repo[user], Name: name, Type: asset.Photo})
		return struct{}{}, err
	}))
	if err != nil {
		w.t.Fatalf("insert %s: %v", name, err)
	}
	return in
}

func (w *world) purge(in assetstoretest.Inserted) {
	w.t.Helper()
	_, err := catalogtest.Write(w.t, w.d, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		if _, err := assetstoretest.Trash(tx, in); err != nil {
			return struct{}{}, err
		}
		_, err := assetstoretest.Delete(tx, assetstore.PurgeSet{Entries: []id.ID{in.Entry}})
		return struct{}{}, err
	}))
	if err != nil {
		w.t.Fatalf("purge: %v", err)
	}
}

// meta applies a fixture extraction to an Asset: the position, and the
// capture time when it is not zero (the other facts of the Asset follow
// from it as the pipeline's apply does).
func (w *world) meta(in assetstoretest.Inserted, lat, lon float64, taken time.Time) {
	w.t.Helper()
	_, err := catalogtest.Write(w.t, w.d, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		m := assetstoretest.Metadata{Latitude: &lat, Longitude: &lon}
		if !taken.IsZero() {
			m.Taken = &taken
		}
		_, err := assetstoretest.ApplyMetadata(tx, in.Asset, m)
		return struct{}{}, err
	}))
	if err != nil {
		w.t.Fatalf("metadata: %v", err)
	}
}

func (w *world) trash(in assetstoretest.Inserted) {
	w.t.Helper()
	_, err := catalogtest.Write(w.t, w.d, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		_, err := assetstoretest.Trash(tx, in)
		return struct{}{}, err
	}))
	if err != nil {
		w.t.Fatalf("trash: %v", err)
	}
}

// project runs the projection of user's scope as the delivery does until the
// row is published: prepare at the source revision, commit, again while the
// turn is not complete. It returns the number of turns.
func (w *world) project(user owner.UserID) int {
	w.t.Helper()
	turns := 0
	for ; turns < 100; turns++ {
		row := view(w, projection.Row(sys, w.repo[user], user))
		if row == nil || row.Published >= row.Source {
			return turns
		}
		p := view(w, projection.Prepare(sys, w.repo[user], user, row.Source, w.newID))
		if p.Noop {
			return turns
		}
		res := must(w, projection.Commit(sys, p, uint64(row.Source)))
		if res.Outcome != place.CommitApplied {
			w.t.Fatalf("commit outcome %v", res.Outcome)
		}
	}
	w.t.Fatal("the projection did not settle")
	return turns
}

func (w *world) state(user owner.UserID) place.ProjectionState {
	return view(w, projection.State(sys, w.repo[user], user))
}

func (w *world) enable() store.SetResult {
	w.t.Helper()
	g := place.DefaultGeocoding()
	g.Provider = place.ProviderNominatim
	g.NominatimEndpoint = "https://geo.example.org/reverse"
	return must(w, geocoding.Set(sys, g))
}

func str(s string) *string { return &s }

// tables are the tables a refused call must not change, and their columns.
var digestColumns = map[string][]string{
	"location_clusters":                  {"cluster_id", "owner_id", "repository_id", "geohash", "centroid_latitude", "centroid_longitude", "photo_count", "label", "country", "region", "city", "provider", "geocode_status", "geocoded_at", "geocode_attempt_count", "geocode_next_attempt_at", "updated_at"},
	"location_cluster_assets":            {"cluster_id", "asset_id"},
	"location_projection_state":          {"repository_id", "owner_id", "source_revision", "published_revision", "terminal_error", "updated_at"},
	"location_projection_receipt_scopes": {"receipt_id", "repository_id", "owner_id", "desired_revision"},
	"location_resolution_pipeline_state": {"scope", "source_revision", "projection_version", "applied_revision", "terminal_error", "updated_at"},
	"reverse_geocode_cache":              {"source_key", "geohash", "label", "queried_at"},
	"place_geocoding":                    {"id", "provider", "nominatim_endpoint", "language", "user_agent", "revision"},
	"catalog_operation_receipts":         {"receipt_id", "kind", "subject_id", "state", "applied_version"},
}

var digestOrder = []string{"location_clusters", "location_cluster_assets", "location_projection_state", "location_projection_receipt_scopes",
	"location_resolution_pipeline_state", "reverse_geocode_cache", "place_geocoding", "catalog_operation_receipts"}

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

// snapshot is the digest of every table of the place unit and of the receipts.
func (w *world) snapshot() string {
	w.t.Helper()
	out := ""
	for _, t := range digestOrder {
		out += t + "=" + w.digest(t) + ";"
	}
	return out
}

// refuses runs x, which must be refused with want, and checks that no table
// changed (DESIGN 14: a refusal changes nothing).
func refuses[T any](w *world, name string, x db.Write[T], want func(error) bool) {
	w.t.Helper()
	before := w.snapshot()
	_, err := do(w, x)
	if err == nil || !want(err) {
		w.t.Errorf("%s: got %v", name, err)
	}
	if after := w.snapshot(); after != before {
		w.t.Errorf("%s changed the catalog:\n%s\n%s", name, before, after)
	}
}

// is is a refusal that wraps target.
func is(target error) func(error) bool { return func(err error) bool { return errors.Is(err, target) } }

// tableRefusal is a refusal of a cell of the machine's table.
func tableRefusal(err error) bool {
	var r *table.Refusal
	return errors.As(err, &r)
}

func look[T any](w *world, x db.Read[T]) (T, error) {
	w.t.Helper()
	return catalogtest.Read(w.t, w.d, x)
}

// unchanged runs x, which must succeed without writing a row.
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

func parse(s string) (id.ID, error) { return id.Parse(s) }

// db1 is a transaction body of a method that takes the transaction.
func db1[T any](f func(tx db.Tx) (T, error)) db.Write[T] { return f }
