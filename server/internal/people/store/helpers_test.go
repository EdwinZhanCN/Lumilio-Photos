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
	"lumilio.dev/server/internal/people"
	"lumilio.dev/server/internal/people/store"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

var (
	clusters = store.Clusters{}
	members  = store.Members{}
	faces    = store.Faces{}
	fence    = store.RebuildFence{}
)

// world is a catalog with two users, each with a Repository.
type world struct {
	t          *testing.T
	d          *catalogtest.DB
	alice, bob owner.UserID
	repo       map[owner.UserID]id.ID
	now        time.Time
}

func newWorld(t *testing.T) *world {
	t.Helper()
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, assetstore.Schema, store.Schema)
	w := &world{t: t, d: d, now: time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC), repo: map[owner.UserID]id.ID{}}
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

func (w *world) exec(query string, args ...any) {
	w.t.Helper()
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		_, err := tx.Exec(query, args...)
		return struct{}{}, err
	}))
}

func (w *world) ins(user owner.UserID, name string) assetstoretest.Inserted {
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

// photo inserts a PHOTO Asset of user and returns its id.
func (w *world) photo(user owner.UserID, name string) id.ID { return w.ins(user, name).Asset }

// face is a face with a crop and a unit embedding along axis.
func face(box people.Box, conf float64, axis int) store.NewFace {
	emb := make(db.Vector, 4)
	emb[axis%4] = 1
	return store.NewFace{Box: box, Confidence: conf, Embedding: emb, Crop: people.Crop{Fence: "fence", Version: "1", Name: "0-abc.webp"}}
}

func sq(x, y, size float32) people.Box { return people.Box{X1: x, Y1: y, X2: x + size, Y2: y + size} }

// detect applies a face result for asset as the pipeline does, under System.
func (w *world) detect(user owner.UserID, aid id.ID, fs ...store.NewFace) store.Replaced {
	w.t.Helper()
	return must(w, faces.Replace(owner.System(), aid, store.FaceResult{Model: "m", Space: "space", Repository: w.repo[user], Faces: fs}))
}

// person makes a person owned by user holding the faces, refreshed.
func (w *world) person(user owner.UserID, fs ...people.FaceID) people.ClusterID {
	w.t.Helper()
	c := must(w, clusters.Create(owner.System(), user, fs[0], 0.9))
	for _, f := range fs {
		must(w, members.Assign(owner.System(), c, f, 0.9))
	}
	must(w, clusters.Refresh(owner.System(), []people.ClusterID{c}))
	return c
}

// digestColumns are the columns whose values a refused call must not change.
var digestColumns = map[string][]string{
	"face_results":         {"asset_id", "model_id", "total_faces", "updated_at"},
	"face_items":           {"id", "asset_id", "bounding_box", "confidence", "is_primary", "crop_name"},
	"face_clusters":        {"cluster_id", "owner_id", "cluster_name", "representative_face_id", "member_count", "is_confirmed", "is_hidden", "hidden_at", "updated_at"},
	"face_cluster_members": {"cluster_id", "face_id", "similarity_score", "confidence", "is_manual"},
	"people_rebuild_fence": {"slot", "rebuild_id"},
}

// digest is every row of a table, as text, in key order.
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

// snapshot is the digest of every people table.
func (w *world) snapshot() string {
	w.t.Helper()
	out := ""
	for _, t := range []string{"face_results", "face_items", "face_clusters", "face_cluster_members", "people_rebuild_fence"} {
		out += t + "=" + w.digest(t) + ";"
	}
	return out
}

// refuses runs x, which must be refused with want, and checks that no table
// changed (DESIGN 14: a refusal changes nothing).
func refuses[T any](w *world, name string, x db.Write[T], want error) {
	w.t.Helper()
	before := w.snapshot()
	_, err := do(w, x)
	if err == nil || !errorsIs(err, want) {
		w.t.Errorf("%s: got %v, want %v", name, err, want)
	}
	if after := w.snapshot(); after != before {
		w.t.Errorf("%s changed the catalog:\n%s\n%s", name, before, after)
	}
}

func errorsIs(err, target error) bool { return errors.Is(err, target) }

// refusesByCell is refuses, and the error carries the refusal of the cell the
// write stepped: its machine, state and event are the cell's (amendment 497: the
// outcome is the cell's of the row's own state, not a fake state's).
func refusesByCell[T any](w *world, name string, x db.Write[T], want error, cell table.Refusal) {
	w.t.Helper()
	refuses(w, name, x, want)
	_, err := do(w, x)
	var r *table.Refusal
	if !errors.As(err, &r) {
		w.t.Errorf("%s: %v carries no refusal of a cell", name, err)
		return
	}
	if r.Machine != cell.Machine || r.State != cell.State || r.Event != cell.Event {
		w.t.Errorf("%s: refused by %s %q x %q, want %s %q x %q", name, r.Machine, r.State, r.Event, cell.Machine, cell.State, cell.Event)
	}
}

// personCell and memberCell name the cell a refusal comes from.
func personCell(from people.PersonState, ev people.PersonEvent) table.Refusal {
	return table.Refusal{Machine: people.PersonTable.Name(), State: string(from), Event: string(ev)}
}

func memberCell(from people.MemberState, ev people.MemberEvent) table.Refusal {
	return table.Refusal{Machine: people.MemberTable.Name(), State: string(from), Event: string(ev)}
}

// purge deletes an Asset permanently.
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

// apply is the write of an apply of one face to asset that saw ended rebuilds end.
func (w *world) apply(aid id.ID, ended ...people.Fence) db.Write[store.Replaced] {
	return faces.Replace(sys, aid, store.FaceResult{Model: "m", Space: "s", Repository: w.repo[w.alice],
		Faces: []store.NewFace{face(sq(0, 0, 10), 0.9, 0)}, Ended: ended})
}

func (w *world) tick(d time.Duration) {
	w.now = w.now.Add(d)
	w.d.SetNow(w.now)
}

// trash moves an Asset to the trash: its faces are no longer served.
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
