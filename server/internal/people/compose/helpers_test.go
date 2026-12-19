package compose_test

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
	"lumilio.dev/server/internal/people"
	peoplestore "lumilio.dev/server/internal/people/store"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

var (
	clusters = peoplestore.Clusters{}
	members  = peoplestore.Members{}
	faces    = peoplestore.Faces{}
	fence    = peoplestore.RebuildFence{}
)

// The embeddings of the tests: near1 to near3 are neighbours of each other.
var (
	near1 = []float32{1, 0, 0, 0}
	near2 = []float32{0.95, 0.1, 0, 0}
	near3 = []float32{0.9, 0.2, 0, 0}
)

const space = "space"

// world is a catalog with two users, each with a Repository.
type world struct {
	t          *testing.T
	d          *catalogtest.DB
	alice, bob owner.UserID
	repo       map[owner.UserID]id.ID
}

func newWorld(t *testing.T) *world {
	t.Helper()
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, assetstore.Schema, peoplestore.Schema)
	d.SetNow(time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC))
	w := &world{t: t, d: d, repo: map[owner.UserID]id.ID{}}
	reg := func(name string) owner.UserID {
		r := must(w, authstore.Users{}.Register(authstore.Registration{Username: name, PasswordHash: "h", UserHandle: []byte("handle-" + name)}))
		return r.User.ID
	}
	w.alice, w.bob = reg("alice"), reg("bob")
	loc := must(w, storagestore.Locations{}.EnsureDefault(storagestore.NewLocation{ID: id.Nth(1001), Name: "Default", Path: "/data"}))
	rules := storage.VolumeRules{Case: "sensitive", Norm: "nfc"}
	must(w, storagestore.Repositories{}.CreatePrimary(storagestore.NewRepository{
		ID: id.Nth(2000), Name: "primary", Path: "/data/primary", Location: loc.Location.ID, Rules: rules,
		Event: storage.RoleOnCreatePrimary, Role: storage.RolePrimary,
	}))
	for i, u := range []owner.UserID{w.alice, w.bob} {
		path := "/data/r" + string(rune('1'+i))
		r := must(w, storagestore.Repositories{}.Create(storagestore.NewRepository{
			ID: id.Nth(uint64(2001 + i)), Name: path, Path: path, Location: loc.Location.ID, Rules: rules,
			Event: storage.RoleOnCreateRegular, Role: storage.RoleRegular,
		}))
		w.repo[u] = r.ID
	}
	return w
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

// photo inserts a photo of user with one face along e at confidence conf,
// detected under System, and returns the Asset and the face.
func (w *world) photo(user owner.UserID, name string, conf float64, e []float32) (assetstoretest.Inserted, people.FaceID) {
	w.t.Helper()
	var in assetstoretest.Inserted
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		var err error
		in, err = assetstoretest.Insert(tx, assetstoretest.Fixture{Owner: user, Repository: w.repo[user], Name: name, Type: asset.Photo})
		return struct{}{}, err
	}))
	rep := must(w, faces.Replace(owner.System(), in.Asset, peoplestore.FaceResult{Model: "m", Space: space, Repository: w.repo[user], Faces: []peoplestore.NewFace{{
		Box: people.Box{X1: 0, Y1: 0, X2: 10, Y2: 10}, Confidence: conf, Embedding: e,
		Crop: people.Crop{Fence: "fence", Version: "1", Name: "0-abc.webp"},
	}}}))
	return in, rep.Faces[0]
}

// trash moves the Asset to the trash.
func (w *world) trash(in assetstoretest.Inserted) {
	w.t.Helper()
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		_, err := assetstoretest.Trash(tx, in)
		return struct{}{}, err
	}))
}

// plan is the rebuild's plan of one of user's faces, as people/ops makes it
// on the reader: the high water, then the neighbourhood among the owner's
// faces of the space, the face itself left out.
func (w *world) plan(user owner.UserID, face people.FaceID) people.Plan {
	w.t.Helper()
	sc := owner.Of(user)
	hw := view(w, faces.HighWater(sc))
	all := view(w, faces.Vectors(sc, peoplestore.VectorFilter{Owner: user, Space: space, MinConf: float64(people.MinScore)}))
	var self people.FaceVector
	for _, f := range all {
		if f.ID == face {
			self = f
		}
	}
	if self.ID == 0 {
		w.t.Fatalf("face %d is no candidate", face)
	}
	nb, _ := people.Neighbourhood(all, face, self.Embedding)
	return people.Plan{HighWater: hw, Face: people.Node{ID: face, Candidate: true, Embedding: self.Embedding,
		Confidence: self.Confidence, Size: self.Size, Neighbors: nb}}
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

// clusterOf is the person of each face, 0 for none.
func (w *world) clusterOf(fs ...people.FaceID) map[people.FaceID]people.ClusterID {
	w.t.Helper()
	return view(w, members.ClustersOf(owner.Everyone(), fs))
}

// rows is the number of rows of a table, whatever they hold.
func (w *world) rows(table string) int64 {
	w.t.Helper()
	return view(w, db.Read[int64](func(q db.Query) (int64, error) {
		var n int64
		err := q.Row("SELECT count(*) FROM " + table).Scan(&n)
		return n, err
	}))
}

// representative is the person's representative face.
func (w *world) representative(c people.ClusterID) people.FaceID {
	w.t.Helper()
	return view(w, clusters.Get(owner.Everyone(), c, id.ID{})).CoverFace
}
