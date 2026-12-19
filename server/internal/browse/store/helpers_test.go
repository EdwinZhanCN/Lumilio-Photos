package store_test

import (
	"encoding/json"
	"testing"
	"time"

	"lumilio.dev/server/internal/album"
	albumstore "lumilio.dev/server/internal/album/store"
	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/browse"
	"lumilio.dev/server/internal/browse/store"
	"lumilio.dev/server/internal/catalog/catalogtest"
	eventstore "lumilio.dev/server/internal/event/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	peoplestore "lumilio.dev/server/internal/people/store"
	"lumilio.dev/server/internal/pipeline"
	pipelinestore "lumilio.dev/server/internal/pipeline/store"
	placestore "lumilio.dev/server/internal/place/store"
	receiptstore "lumilio.dev/server/internal/receipt/store"
	searchstore "lumilio.dev/server/internal/search/store"
	sharestore "lumilio.dev/server/internal/share/store"
	speciesstore "lumilio.dev/server/internal/species/store"
	stackstore "lumilio.dev/server/internal/stack/store"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

var (
	browser = store.Browse{}
	stats   = store.Stats{}
)

// world is a catalog with two users and two Repositories, the schemas the
// browse reads name, and helpers that make Assets of known facts.
type world struct {
	t          *testing.T
	d          *catalogtest.DB
	alice, bob owner.UserID
	r1, r2     id.ID
	base       time.Time
	clock      time.Time
}

func newWorld(t *testing.T) *world {
	t.Helper()
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, receiptstore.Schema, assetstore.Schema, searchstore.Schema,
		eventstore.Schema, placestore.Schema, peoplestore.Schema, pipelinestore.Schema, stackstore.Schema, speciesstore.Schema, albumstore.Schema, sharestore.Schema)
	w := &world{t: t, d: d, base: time.Date(2025, 6, 10, 12, 0, 0, 0, time.UTC), clock: time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)}
	d.SetNow(w.clock)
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
	mk := func(n uint64, name, path string) id.ID {
		r, err := catalogtest.Write(t, d, storagestore.Repositories{}.Create(storagestore.NewRepository{
			ID: id.Nth(n), Name: name, Path: path, Location: loc.Location.ID, Rules: rules,
			Event: storage.RoleOnCreateRegular, Role: storage.RoleRegular,
		}))
		if err != nil {
			t.Fatalf("repository %s: %v", path, err)
		}
		return r.ID
	}
	w.r1, w.r2 = mk(2001, "One", "/data/one"), mk(2002, "Two", "/data/two")
	return w
}

// tick moves the transaction clock on, so two writes never share an instant.
func (w *world) tick() {
	w.clock = w.clock.Add(time.Second)
	w.d.SetNow(w.clock)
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

// photo is what a test inserts: the file name (a path in the Repository), the
// owner, the capture time and the document of facts.
type photo struct {
	name     string
	user     owner.UserID
	repo     id.ID
	typ      asset.Type
	taken    time.Time
	specific string
	lat, lon *float64
	rating   *int64
	liked    bool
	tags     []string
	pending  bool // the analysis has not run, so the item is not listed yet
}

type made struct {
	assetstoretest.Inserted
	name string
}

// add inserts a photo and its facts, and marks it analyzed unless it is pending.
func (w *world) add(p photo) made {
	w.t.Helper()
	w.tick()
	if p.user == 0 {
		p.user = w.alice
	}
	if p.repo.IsZero() {
		p.repo = w.r1
	}
	if p.typ == "" {
		p.typ = asset.Photo
	}
	var in assetstoretest.Inserted
	w.run(func(tx db.Tx) error {
		var err error
		in, err = assetstoretest.Insert(tx, assetstoretest.Fixture{Owner: p.user, Repository: p.repo, Name: p.name, Type: p.typ, Taken: p.taken})
		if err != nil {
			return err
		}
		if p.specific != "" || p.lat != nil {
			spec := json.RawMessage(p.specific)
			if p.specific == "" {
				spec = json.RawMessage(`{}`)
			}
			meta := assetstoretest.Metadata{Specific: spec, Latitude: p.lat, Longitude: p.lon}
			if !p.taken.IsZero() {
				meta.Taken = &p.taken
			}
			if _, err = assetstoretest.ApplyMetadata(tx, in.Asset, meta); err != nil {
				return err
			}
		}
		if p.rating != nil || p.liked {
			if err = (assetstore.Assets{}).SetRatingAndLiked(tx, in.Asset, p.rating, p.liked); err != nil {
				return err
			}
		}
		for _, name := range p.tags {
			tag, err := (assetstore.Tags{}).GetOrCreate(tx, name, "", false)
			if err != nil {
				return err
			}
			if err = (assetstore.Tags{}).Add(tx, in.Asset, tag.ID, 1, "user"); err != nil {
				return err
			}
		}
		if p.pending {
			return nil
		}
		return analyze(tx, in)
	})
	return made{Inserted: in, name: p.name}
}

// analyze marks the analysis of the Asset applied, as the pipeline does: its
// media item is listed.
func analyze(tx db.Tx, in assetstoretest.Inserted) error {
	if err := pipelinestore.RequestStages(tx, pipelinestore.Request{
		Asset: in.Asset, Content: in.Content, Stages: []pipeline.Stage{pipeline.Analyze}, Version: pipeline.Version, Class: pipeline.Background,
	}); err != nil {
		return err
	}
	_, err := pipelinestore.Acknowledge(tx, pipelinestore.Ack{Identity: pipelinestore.Identity{
		Asset: in.Asset, Fence: in.Content, Stage: pipeline.Analyze, Version: pipeline.Version, Desired: 1,
	}})
	return err
}

func (w *world) analyzeNow(m made) { w.run(func(tx db.Tx) error { return analyze(tx, m.Inserted) }) }

func (w *world) trash(m made) {
	w.t.Helper()
	w.run(func(tx db.Tx) error { _, err := assetstoretest.Trash(tx, m.Inserted); return err })
}

func (w *world) stack(sc owner.Scope, items ...made) stackstore.Info {
	w.t.Helper()
	w.tick()
	var ids []id.ID
	for _, m := range items {
		ids = append(ids, m.Asset)
	}
	return must(w, stackstore.Stacks{}.CreateManual(sc, ids))
}

func (w *world) album(user owner.UserID, name string, items ...made) album.Summary {
	w.t.Helper()
	w.tick()
	s := must(w, albumstore.Albums{}.Create(owner.Of(user), album.NewAlbum{Name: name}))
	for i, m := range items {
		must(w, albumstore.Albums{}.Add(owner.Of(user), s.ID, m.Asset, int64(i)))
	}
	return s
}

// names are the original file names of the media items of a page, in order; a
// stack row is "stack(<cover>)".
func names(page store.ItemsPage) []string {
	out := []string{}
	for _, it := range page.Items {
		switch {
		case it.Stack != nil:
			out = append(out, "stack("+it.Stack.Cover.Primary.OriginalFilename+")")
		case it.Media != nil:
			out = append(out, it.Media.Primary.OriginalFilename)
		}
	}
	return out
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func ptr[T any](v T) *T { return &v }

// params is a plain request: expanded, newest capture first, the first 100.
func params(f func(p *browse.Params)) browse.Params {
	p := browse.Params{SearchType: browse.SearchFilename, SortBy: browse.SortDateCaptured, StackMode: browse.StackExpanded, Limit: 100}
	if f != nil {
		f(&p)
	}
	return p
}

func (w *world) items(sc owner.Scope, p browse.Params) store.ItemsPage {
	w.t.Helper()
	return view(w, browser.Items(sc, p, nil))
}
