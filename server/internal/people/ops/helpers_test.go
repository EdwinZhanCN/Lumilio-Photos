package ops_test

import (
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/people"
	"lumilio.dev/server/internal/people/compose"
	"lumilio.dev/server/internal/people/ops"
	peoplestore "lumilio.dev/server/internal/people/store"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

var (
	epoch    = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	clusters = peoplestore.Clusters{}
	members  = peoplestore.Members{}
	faces    = peoplestore.Faces{}
	fence    = peoplestore.RebuildFence{}
)

// testCatalog is ops.Catalog over a catalogtest.DB. A method named in fail
// answers that error instead, writing nothing; calls records every method
// called, in order, at records the rebuild's state when each method was
// first called (state, when set, reads it), and fences every fence set.
type testCatalog struct {
	t      *testing.T
	d      *catalogtest.DB
	fail   map[string]error
	calls  []string
	state  func() people.RebuildState
	at     map[string]people.RebuildState
	fences []people.Fence
}

func run[T any](c *testCatalog, name string, f func() (T, error)) (T, error) {
	c.calls = append(c.calls, name)
	if _, seen := c.at[name]; !seen && c.state != nil {
		if c.at == nil {
			c.at = map[string]people.RebuildState{}
		}
		c.at[name] = c.state()
	}
	if err := c.fail[name]; err != nil {
		var zero T
		return zero, err
	}
	return f()
}

func rd[T any](c *testCatalog, name string, x db.Read[T]) (T, error) {
	return run(c, name, func() (T, error) { return catalogtest.Read(c.t, c.d, x) })
}

func wr[T any](c *testCatalog, name string, x db.Write[T]) error {
	_, err := run(c, name, func() (T, error) { return catalogtest.Write(c.t, c.d, x) })
	return err
}

func (c *testCatalog) SetFence(_ wait.Deadline, f people.Fence) error {
	c.fences = append(c.fences, f)
	return wr(c, "SetFence", fence.Set(owner.System(), f))
}

func (c *testCatalog) ClearFence(_ wait.Deadline, f people.Fence) error {
	return wr(c, "ClearFence", fence.Clear(owner.System(), f))
}

func (c *testCatalog) ClearAllFences(wait.Deadline) error {
	return wr(c, "ClearAllFences", fence.ClearAll(owner.System()))
}

func (c *testCatalog) Candidates(_ wait.Deadline, sc owner.Scope, f peoplestore.ScopeFilter) ([]peoplestore.Candidate, error) {
	return rd(c, "Candidates", faces.Candidates(sc, f))
}

func (c *testCatalog) Assignments(_ wait.Deadline, sc owner.Scope, repo id.ID) ([]peoplestore.Assignment, error) {
	return rd(c, "Assignments", members.Assignments(sc, repo))
}

func (c *testCatalog) Unclustered(_ wait.Deadline, sc owner.Scope, user owner.UserID, space string, f peoplestore.ScopeFilter) ([]people.FaceVector, error) {
	return rd(c, "Unclustered", faces.Unclustered(sc, user, space, f))
}

func (c *testCatalog) HighWater(_ wait.Deadline, sc owner.Scope) (people.FaceID, error) {
	return rd(c, "HighWater", faces.HighWater(sc))
}

func (c *testCatalog) Vectors(_ wait.Deadline, sc owner.Scope, f peoplestore.VectorFilter) ([]people.FaceVector, error) {
	return rd(c, "Vectors", faces.Vectors(sc, f))
}

func (c *testCatalog) List(_ wait.Deadline, sc owner.Scope, q peoplestore.ListQuery) (peoplestore.Page, error) {
	return rd(c, "List", clusters.List(sc, q))
}

func (c *testCatalog) Get(_ wait.Deadline, sc owner.Scope, cluster people.ClusterID, repo id.ID) (people.Person, error) {
	return rd(c, "Get", clusters.Get(sc, cluster, repo))
}

func (c *testCatalog) ResetAutomatic(_ wait.Deadline, sc owner.Scope, repo id.ID) error {
	return wr(c, "ResetAutomatic", members.ResetAutomatic(sc, repo))
}

func (c *testCatalog) Publish(_ wait.Deadline, sc owner.Scope, user owner.UserID, space string, plan people.Plan, mode people.RecognitionMode) (compose.Published, error) {
	return run(c, "Publish", func() (compose.Published, error) {
		return catalogtest.Write(c.t, c.d, compose.Publish(sc, user, space, plan, mode))
	})
}

func (c *testCatalog) Finish(_ wait.Deadline, sc owner.Scope, f people.Fence, last []people.ClusterID) error {
	return wr(c, "Finish", compose.Finish(sc, f, last))
}

func (c *testCatalog) Refresh(_ wait.Deadline, sc owner.Scope, ids []people.ClusterID) error {
	return wr(c, "Refresh", clusters.Refresh(sc, ids))
}

func (c *testCatalog) SweepEmpty(_ wait.Deadline, sc owner.Scope, spare bool) error {
	return wr(c, "SweepEmpty", clusters.SweepEmpty(sc, spare))
}

func (c *testCatalog) Rename(_ wait.Deadline, sc owner.Scope, cluster people.ClusterID, name string) error {
	return wr(c, "Rename", clusters.Rename(sc, cluster, name))
}

func (c *testCatalog) SetHidden(_ wait.Deadline, sc owner.Scope, cluster people.ClusterID, hidden bool) error {
	return wr(c, "SetHidden", clusters.SetHidden(sc, cluster, hidden))
}

func (c *testCatalog) SetCover(_ wait.Deadline, sc owner.Scope, cluster people.ClusterID, face people.FaceID) error {
	return wr(c, "SetCover", clusters.SetCover(sc, cluster, face))
}

func (c *testCatalog) Merge(_ wait.Deadline, sc owner.Scope, target people.ClusterID, sources []people.ClusterID) error {
	return wr(c, "Merge", clusters.Merge(sc, target, sources))
}

func (c *testCatalog) Move(_ wait.Deadline, sc owner.Scope, face people.FaceID, target people.ClusterID) error {
	return wr(c, "Move", members.Move(sc, face, target))
}

func (c *testCatalog) Remove(_ wait.Deadline, sc owner.Scope, cluster people.ClusterID, face people.FaceID) error {
	return wr(c, "Remove", members.Remove(sc, cluster, face))
}

var _ ops.Catalog = (*testCatalog)(nil)

// request is a request whose deadlines are budgets over the fake clock.
type request struct{ clk clock.Clock }

func (r request) Deadline(b wait.Budget) wait.Deadline { return b.Start(r.clk) }

// world is a catalog with two users, each with a Repository, and the service
// over it.
type world struct {
	t          *testing.T
	d          *catalogtest.DB
	cat        *testCatalog
	svc        *ops.Service
	req        request
	alice, bob owner.UserID
	repo       map[owner.UserID]id.ID
}

func newWorld(t *testing.T) *world {
	t.Helper()
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, assetstore.Schema, peoplestore.Schema)
	d.SetNow(epoch)
	clk := clock.NewFake(epoch)
	w := &world{t: t, d: d, cat: &testCatalog{t: t, d: d, fail: map[string]error{}}, req: request{clk: clk}, repo: map[owner.UserID]id.ID{}}
	w.svc = ops.New(ops.Config{Catalog: w.cat, Clock: clk, IDs: &id.Sequence{}})
	w.cat.state = w.svc.Rebuilds().State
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
	w.cat.calls, w.cat.at = nil, nil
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

func bind[Tx, V, R any](f func(Tx, V) (R, error), v V) func(Tx) (R, error) {
	return func(tx Tx) (R, error) { return f(tx, v) }
}

// photo inserts a photo of user with faces along the given axes (each a unit
// vector of 4 dimensions, confidence conf), detected under System, and returns
// the new faces' ids.
func (w *world) photo(user owner.UserID, name string, conf float64, axes ...[]float32) []people.FaceID {
	w.t.Helper()
	return w.photoCropped(user, name, conf, people.Crop{Fence: "fence", Version: "1", Name: "0-abc.webp"}, axes...)
}

// photoCropped is photo with the given crop on every face.
func (w *world) photoCropped(user owner.UserID, name string, conf float64, crop people.Crop, axes ...[]float32) []people.FaceID {
	w.t.Helper()
	in := must(w, bind(assetstoretest.Insert, assetstoretest.Fixture{Owner: user, Repository: w.repo[user], Name: name, Type: asset.Photo}))
	var nf []peoplestore.NewFace
	for i, e := range axes {
		x := float32(i * 20)
		nf = append(nf, peoplestore.NewFace{
			Box: people.Box{X1: x, Y1: 0, X2: x + 10, Y2: 10}, Confidence: conf, Embedding: e,
			Crop: crop,
		})
	}
	rep := must(w, faces.Replace(owner.System(), in.Asset, peoplestore.FaceResult{Model: "m", Space: "space", Repository: w.repo[user], Faces: nf}))
	return rep.Faces
}

func (w *world) count(table string) int {
	w.t.Helper()
	switch table {
	case "people":
		return int(view(w, clusters.List(owner.Everyone(), peoplestore.ListQuery{IncludeHidden: true})).Total)
	case "members":
		return len(view(w, members.Assignments(owner.Everyone(), id.ID{})))
	}
	w.t.Fatalf("no table %s", table)
	return 0
}
