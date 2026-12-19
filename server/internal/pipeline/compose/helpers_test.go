package compose_test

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
	eventstore "lumilio.dev/server/internal/event/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	musicstore "lumilio.dev/server/internal/music/store"
	peoplestore "lumilio.dev/server/internal/people/store"
	"lumilio.dev/server/internal/pipeline"
	"lumilio.dev/server/internal/pipeline/compose"
	pipelinestore "lumilio.dev/server/internal/pipeline/store"
	placestore "lumilio.dev/server/internal/place/store"
	receiptstore "lumilio.dev/server/internal/receipt/store"
	searchstore "lumilio.dev/server/internal/search/store"
	sidecarstore "lumilio.dev/server/internal/sidecar/store"
	speciesstore "lumilio.dev/server/internal/species/store"
	stackstore "lumilio.dev/server/internal/stack/store"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

var stages = pipelinestore.Stages{}

// world is a catalog of every schema the stage applies touch, with one user
// and one Repository.
type world struct {
	t     *testing.T
	d     *catalogtest.DB
	alice owner.UserID
	repo  id.ID
	now   time.Time
}

func newWorld(t *testing.T) *world {
	t.Helper()
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, receiptstore.Schema, assetstore.Schema, eventstore.Schema,
		musicstore.Schema, peoplestore.Schema, searchstore.Schema, sidecarstore.Schema, placestore.Schema, pipelinestore.Schema,
		stackstore.Schema, speciesstore.Schema, albumstore.Schema)
	w := &world{t: t, d: d, now: time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)}
	d.SetNow(w.now)
	r, err := catalogtest.Write(t, d, authstore.Users{}.Register(authstore.Registration{Username: "alice", PasswordHash: "h", UserHandle: []byte("handle-alice")}))
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	w.alice = r.User.ID
	loc := must(w, storagestore.Locations{}.EnsureDefault(storagestore.NewLocation{ID: id.Nth(1001), Name: "Default", Path: "/data"}))
	must(w, storagestore.Repositories{}.CreatePrimary(storagestore.NewRepository{
		ID: id.Nth(2000), Name: "primary", Path: "/data/primary", Location: loc.Location.ID,
		Rules: storage.VolumeRules{Case: "sensitive", Norm: "nfc"}, Event: storage.RoleOnCreatePrimary, Role: storage.RolePrimary,
	}))
	w.repo = id.Nth(2000)
	return w
}

func (w *world) tick(d time.Duration) {
	w.now = w.now.Add(d)
	w.d.SetNow(w.now)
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
		var s *string
		err := q.Row(query, args...).Scan(&s)
		if s == nil {
			return "", err
		}
		return *s, err
	}))
}

// asset makes an Asset with a present file and requests every stage of its
// type, the way a bind activates it.
func (w *world) asset(name string, typ asset.Type) (assetstoretest.Inserted, compose.Identity) {
	w.t.Helper()
	var in assetstoretest.Inserted
	w.run(func(tx db.Tx) error {
		var err error
		in, err = assetstoretest.Insert(tx, assetstoretest.Fixture{Owner: w.alice, Repository: w.repo, Name: name, Type: typ})
		return err
	})
	must(w, stages.Request(pipelinestore.Request{Asset: in.Asset, Content: in.Content, Stages: pipeline.ForAsset(typ),
		Version: pipeline.Version, Class: pipeline.Background}))
	return in, w.identity(in, pipeline.Analyze)
}

func (w *world) identity(in assetstoretest.Inserted, stage pipeline.Stage) compose.Identity {
	w.t.Helper()
	f := view(w, stages.Facts(in.Asset, stage, w.now))
	if f.Row == nil {
		w.t.Fatalf("no row for %s", stage)
	}
	return compose.Identity{Asset: in.Asset, Fence: in.Content, Stage: stage, Version: pipeline.Version, Desired: f.Row.Desired}
}

func (w *world) state(in assetstoretest.Inserted, stage pipeline.Stage) pipeline.StageState {
	w.t.Helper()
	return view(w, stages.State(in.Asset, stage, w.now))
}

func (w *world) status(in assetstoretest.Inserted) string {
	w.t.Helper()
	return w.text(`SELECT json_extract(status, '$.state') FROM assets WHERE asset_id = ?1`, in.Asset.String())
}

// bio makes a bio album holding the Assets.
func (w *world) bio(name string, members ...id.ID) album.ID {
	w.t.Helper()
	typ := "bio"
	s := must(w, albumstore.Albums{}.Create(owner.Of(w.alice), album.NewAlbum{Name: name, Type: &typ}))
	for i, m := range members {
		must(w, albumstore.Albums{}.Add(owner.Of(w.alice), s.ID, m, int64(i)))
	}
	return s.ID
}

// digest is every row a stage apply may write, as text.
func (w *world) digest() string {
	w.t.Helper()
	out := ""
	for _, q := range []string{
		`SELECT group_concat(asset_id || stage || desired_version || applied_version || coalesce(terminal_error, ''), '|') FROM asset_pipeline_state`,
		`SELECT group_concat(asset_id || size || artifact_name || created_at, '|') FROM thumbnails`,
		`SELECT group_concat(asset_id || status || updated_at, '|') FROM assets`,
		`SELECT group_concat(owner_id || ':' || source_revision, '|') FROM event_owner_state`,
		`SELECT group_concat(asset_id || label, '|') FROM species_predictions`,
		`SELECT group_concat(asset_id || embedding_type || embedding_model, '|') FROM embeddings`,
	} {
		out += w.text(q) + ";"
	}
	return out
}

// writeErr runs a write and returns its refusal instead of failing the test.
func writeErr[T any](w *world, x db.Write[T]) (T, error) {
	w.t.Helper()
	return catalogtest.Write(w.t, w.d, x)
}

// catalogReadErr runs a read and returns its refusal instead of failing the test.
func catalogReadErr[T any](w *world, x db.Read[T]) (T, error) {
	w.t.Helper()
	return catalogtest.Read(w.t, w.d, x)
}
