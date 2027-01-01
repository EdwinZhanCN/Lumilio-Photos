package compose_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"lumilio.dev/server/internal/album"
	albumstore "lumilio.dev/server/internal/album/store"
	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/asset/compose"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog/catalogtest"
	eventstore "lumilio.dev/server/internal/event/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/people"
	peoplestore "lumilio.dev/server/internal/people/store"
	"lumilio.dev/server/internal/pipeline"
	pipelinestore "lumilio.dev/server/internal/pipeline/store"
	placestore "lumilio.dev/server/internal/place/store"
	receiptstore "lumilio.dev/server/internal/receipt/store"
	scanstore "lumilio.dev/server/internal/scan/store"
	"lumilio.dev/server/internal/search"
	searchstore "lumilio.dev/server/internal/search/store"
	settingsstore "lumilio.dev/server/internal/settings/store"
	setupstore "lumilio.dev/server/internal/setup/store"
	sidecarstore "lumilio.dev/server/internal/sidecar/store"
	"lumilio.dev/server/internal/species"
	speciesstore "lumilio.dev/server/internal/species/store"
	"lumilio.dev/server/internal/species/store/speciesstoretest"
	stackstore "lumilio.dev/server/internal/stack/store"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
	trashstore "lumilio.dev/server/internal/trash/store"
	uploadstore "lumilio.dev/server/internal/upload/store"
)

var (
	facts   = compose.Facts{}
	tagsOf  = compose.Tags{}
	details = compose.Detail{}
)

// world is a catalog holding every table the unit reads and writes, with two
// users and a Repository.
type world struct {
	t          *testing.T
	d          *catalogtest.DB
	alice, bob owner.UserID
	repo       id.ID
	now        time.Time
}

func newWorld(t *testing.T) *world {
	t.Helper()
	// Every schema of the units asset-svc is built after, in the order the
	// generation registers them: the followers on assets, tags and the stage
	// tables fire in the statements under test as they do in the server.
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, receiptstore.Schema, assetstore.Schema,
		eventstore.Schema, peoplestore.Schema, placestore.Schema, searchstore.Schema, sidecarstore.Schema,
		pipelinestore.Schema, trashstore.Schema, uploadstore.Schema, stackstore.Schema, scanstore.Schema,
		setupstore.Schema, settingsstore.Schema, speciesstore.Schema, albumstore.Schema)
	w := &world{t: t, d: d, now: time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)}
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
	r, err := catalogtest.Write(t, d, storagestore.Repositories{}.CreatePrimary(storagestore.NewRepository{
		ID: id.Nth(2000), Name: "primary", Path: "/data/primary", Location: loc.Location.ID,
		Rules: storage.VolumeRules{Case: "sensitive", Norm: "nfc"}, Event: storage.RoleOnCreatePrimary, Role: storage.RolePrimary,
	}))
	if err != nil {
		t.Fatalf("primary: %v", err)
	}
	w.repo = r.ID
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

func (w *world) exec(query string, args ...any) {
	w.t.Helper()
	must(w, func(tx db.Tx) (struct{}, error) {
		_, err := tx.Exec(query, args...)
		return struct{}{}, err
	})
}

func (w *world) count(query string, args ...any) int64 {
	w.t.Helper()
	return view(w, db.Read[int64](func(q db.Query) (int64, error) {
		var n int64
		err := q.Row(query, args...).Scan(&n)
		return n, err
	}))
}

func (w *world) insert(user owner.UserID, name string, typ asset.Type) assetstoretest.Inserted {
	w.t.Helper()
	return must(w, db.Write[assetstoretest.Inserted](func(tx db.Tx) (assetstoretest.Inserted, error) {
		return assetstoretest.Insert(tx, assetstoretest.Fixture{Owner: user, Repository: w.repo, Name: name, Type: typ})
	}))
}

func (w *world) trash(in assetstoretest.Inserted) {
	w.t.Helper()
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		_, err := assetstoretest.Trash(tx, in)
		return struct{}{}, err
	}))
}

func writeErr[T any](w *world, x db.Write[T]) error {
	w.t.Helper()
	_, err := catalogtest.Write(w.t, w.d, x)
	return err
}

func readErr[T any](w *world, x db.Read[T]) error {
	w.t.Helper()
	_, err := catalogtest.Read(w.t, w.d, x)
	return err
}

func TestFactsWrites(t *testing.T) {
	w := newWorld(t)
	a := w.insert(w.alice, "a.jpg", asset.Photo)
	sc := owner.Of(w.alice)

	must(w, facts.Rate(sc, a.Asset, 4))
	must(w, facts.Like(sc, a.Asset, true))
	got := view(w, details.Of(sc, a.Asset)).Row
	if got.Rating == nil || *got.Rating != 4 || !got.Liked {
		t.Errorf("rating %v liked %v", got.Rating, got.Liked)
	}
	must(w, facts.RateAndLike(sc, a.Asset, 0, false))
	got = view(w, details.Of(sc, a.Asset)).Row
	if got.Rating == nil || *got.Rating != 0 || got.Liked {
		t.Errorf("after the pair: rating %v liked %v", got.Rating, got.Liked)
	}

	must(w, facts.Describe(sc, a.Asset, "The tower at dusk"))
	var doc map[string]any
	if err := json.Unmarshal([]byte(view(w, details.Of(sc, a.Asset)).Row.SpecificMetadata), &doc); err != nil {
		t.Fatal(err)
	}
	if doc["description"] != "The tower at dusk" || doc["description_edited"] != true {
		t.Errorf("document %v", doc)
	}

	must(w, facts.SetSpecific(sc, a.Asset, json.RawMessage(`{"camera_make":"X"}`)))
	if got := view(w, details.Of(sc, a.Asset)).Row.SpecificMetadata; got != `{"camera_make":"X"}` {
		t.Errorf("document %s", got)
	}

	// An out-of-range rating is the store's refusal and writes nothing.
	if err := writeErr(w, facts.Rate(sc, a.Asset, 6)); !errors.Is(err, assetstore.ErrInvalid) {
		t.Errorf("rating 6: %v", err)
	}
}

// A change needs an active Asset; a read takes any lifecycle state.
func TestChangeNeedsAnActiveAsset(t *testing.T) {
	w := newWorld(t)
	a := w.insert(w.alice, "a.jpg", asset.Photo)
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		_, err := assetstoretest.ApplyMetadata(tx, a.Asset, assetstoretest.Metadata{})
		return struct{}{}, err
	}))
	must(w, tagsOf.Add(owner.Of(w.alice), a.Asset, "paris"))
	w.trash(a)
	sc := owner.Of(w.alice)

	for name, err := range map[string]error{
		"rate":     writeErr(w, facts.Rate(sc, a.Asset, 1)),
		"like":     writeErr(w, facts.Like(sc, a.Asset, true)),
		"pair":     writeErr(w, facts.RateAndLike(sc, a.Asset, 1, true)),
		"describe": writeErr(w, facts.Describe(sc, a.Asset, "x")),
		"specific": writeErr(w, facts.SetSpecific(sc, a.Asset, json.RawMessage(`{}`))),
		"add":      writeErr(w, tagsOf.Add(sc, a.Asset, "x")),
		"remove":   writeErr(w, tagsOf.Remove(sc, a.Asset, 1)),
		"active":   readErr(w, facts.Active(sc, a.Asset)),
		"places":   readErr(w, facts.Places(sc, a.Asset)),
		"reproc":   writeErr(w, compose.Reprocess(sc, a.Asset, []pipeline.Stage{pipeline.Analyze})),
	} {
		if !errors.Is(err, compose.ErrNoAsset) {
			t.Errorf("%s of a trashed Asset: %v", name, err)
		}
	}
	if d := view(w, details.Of(sc, a.Asset)); d.Row.Lifecycle != asset.LifecycleTrashed {
		t.Errorf("detail of a trashed Asset: %v", d.Row.Lifecycle)
	}
	if raw := view(w, facts.Exif(sc, a.Asset)); raw != `{"fixture":true}` {
		t.Errorf("exif %q", raw)
	}
	if tags := view(w, tagsOf.Of(sc, a.Asset)); len(tags) != 1 || tags[0].Tag.Name != "paris" {
		t.Errorf("tags %+v", tags)
	}
}

// The tag routes: a tag is found by exact name, created trimmed, put on the
// Asset as the user's with full confidence; the same name twice is one tag and
// one link; a blank name is refused; removing what is not there writes nothing.
func TestTags(t *testing.T) {
	w := newWorld(t)
	a := w.insert(w.alice, "a.jpg", asset.Photo)
	b := w.insert(w.alice, "b.jpg", asset.Photo)
	sc := owner.Of(w.alice)

	paris := must(w, tagsOf.Add(sc, a.Asset, "paris"))
	again := must(w, tagsOf.Add(sc, a.Asset, "paris"))
	caps := must(w, tagsOf.Add(sc, a.Asset, "PARIS"))
	padded := must(w, tagsOf.Add(sc, b.Asset, "  padded  "))
	if paris.ID != again.ID || caps.ID == paris.ID || padded.Name != "padded" {
		t.Errorf("tags %+v %+v %+v %+v", paris, again, caps, padded)
	}
	got := view(w, tagsOf.Of(sc, a.Asset))
	if len(got) != 2 || got[0].Tag.Name != "PARIS" || got[1].Tag.Name != "paris" || got[1].Source != "user" || got[1].Confidence != 1 {
		t.Errorf("tags of a: %+v", got)
	}
	if err := writeErr(w, tagsOf.Add(sc, a.Asset, "   ")); !errors.Is(err, assetstore.ErrInvalid) {
		t.Errorf("blank: %v", err)
	}
	for _, id := range []int64{paris.ID, paris.ID, 9999} {
		must(w, tagsOf.Remove(sc, a.Asset, id))
	}
	if got := view(w, tagsOf.Of(sc, a.Asset)); len(got) != 1 || got[0].Tag.Name != "PARIS" {
		t.Errorf("after removal: %+v", got)
	}
	if names := tagNames(view(w, tagsOf.Vocabulary(owner.Everyone(), "", 20))); !slices.Equal(names, []string{"PARIS", "padded", "paris"}) {
		t.Errorf("every owner's vocabulary %v: the tag stays when no Asset has it, in binary name order", names)
	}
	// The owner's vocabulary is the tags on their Assets: paris is on none now.
	if names := tagNames(view(w, tagsOf.Vocabulary(sc, "", 20))); !slices.Equal(names, []string{"PARIS", "padded"}) {
		t.Errorf("alice's vocabulary %v", names)
	}
	for _, s := range []owner.Scope{sc, owner.Everyone()} {
		if got := view(w, tagsOf.Vocabulary(s, "par", 1)); len(got) != 1 {
			t.Errorf("%v limit 1: %v", s, got)
		}
		if got := view(w, tagsOf.Vocabulary(s, "pad", 20)); len(got) != 1 || got[0].Name != "padded" {
			t.Errorf("%v substring: %v", s, got)
		}
	}
}

func tagNames(tags []assetstore.Tag) []string {
	var names []string
	for _, v := range tags {
		names = append(names, v.Name)
	}
	return names
}

// The tag vocabulary of an owner (amendment 567, B3 fixed): owner.Of(u) reads
// the tags on at least one of u's Assets, a trashed one included, and neither
// another owner's tags nor an unused one; owner.Everyone() and owner.System()
// read every definition; the pattern is trimmed and matches a substring, the
// order is the name's binary order, and the limit is SearchTags' (20 when out
// of 1..100). A tag's id and fields are the definition's in every scope.
func TestOwnerTagVocabulary(t *testing.T) {
	w := newWorld(t)
	shown := w.insert(w.alice, "shown.jpg", asset.Photo)
	binned := w.insert(w.alice, "binned.jpg", asset.Photo)
	bobs := w.insert(w.bob, "bobs.jpg", asset.Photo)
	alice, bob := owner.Of(w.alice), owner.Of(w.bob)
	beach := must(w, tagsOf.Add(alice, shown.Asset, "beach"))
	must(w, tagsOf.Add(alice, shown.Asset, "Beach"))
	must(w, tagsOf.Add(alice, binned.Asset, "bin-day"))
	must(w, tagsOf.Add(bob, bobs.Asset, "bobs-tag"))
	shared := must(w, tagsOf.Add(bob, bobs.Asset, "beach"))
	if shared.ID != beach.ID {
		t.Fatalf("one name is one global tag: %d, %d", beach.ID, shared.ID)
	}
	w.trash(binned)
	// An AI tag on one of alice's Assets, and a definition no Asset carries.
	sky := must(w, db.Write[assetstore.Tag](func(tx db.Tx) (assetstore.Tag, error) {
		t, err := assetstore.Tags{}.GetOrCreate(tx, "sky", "scene", true)
		if err != nil {
			return t, err
		}
		return t, assetstore.Tags{}.Add(tx, shown.Asset, t.ID, 0.5, assetstore.SourceAI)
	}))
	must(w, db.Write[assetstore.Tag](func(tx db.Tx) (assetstore.Tag, error) {
		return assetstore.Tags{}.GetOrCreate(tx, "unused", "", false)
	}))

	for _, c := range []struct {
		name  string
		sc    owner.Scope
		query string
		limit int
		want  []string
	}{
		{"alice", alice, "", 20, []string{"Beach", "beach", "bin-day", "sky"}},
		{"bob", bob, "", 20, []string{"beach", "bobs-tag"}},
		{"everyone", owner.Everyone(), "", 20, []string{"Beach", "beach", "bin-day", "bobs-tag", "sky", "unused"}},
		{"system", owner.System(), "", 20, []string{"Beach", "beach", "bin-day", "bobs-tag", "sky", "unused"}},
		{"alice, a trimmed pattern", alice, "  b  ", 20, []string{"Beach", "beach", "bin-day"}},
		{"alice, LIKE folds ASCII case as SearchTags does", alice, "BEA", 20, []string{"Beach", "beach"}},
		{"alice, the unused tag's name", alice, "unused", 20, nil},
		{"bob, bob's own pattern", bob, "bobs", 20, []string{"bobs-tag"}},
		{"alice, bob's pattern", alice, "bobs", 20, nil},
		{"alice, limit 2", alice, "", 2, []string{"Beach", "beach"}},
		{"alice, limit 0 is 20", alice, "", 0, []string{"Beach", "beach", "bin-day", "sky"}},
		{"alice, limit 101 is 20", alice, "", 101, []string{"Beach", "beach", "bin-day", "sky"}},
		{"no one", owner.Scope{}, "", 20, nil},
		{"a user with no row", owner.Of(0), "", 20, nil},
	} {
		if got := tagNames(view(w, tagsOf.Vocabulary(c.sc, c.query, c.limit))); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	// The limit counts the owner's tags, not every definition: 21 tags of
	// bob's sort before alice's and her page of 20 is still hers.
	for i := 0; i < 21; i++ {
		must(w, tagsOf.Add(bob, bobs.Asset, fmt.Sprintf("A%02d", i)))
	}
	if got := tagNames(view(w, tagsOf.Vocabulary(alice, "", 20))); !slices.Equal(got, []string{"Beach", "beach", "bin-day", "sky"}) {
		t.Errorf("alice after bob's 21 tags: %v", got)
	}
	for _, limit := range []int{20, 0, 101} {
		if got := view(w, tagsOf.Vocabulary(bob, "", limit)); len(got) != 20 || got[0].Name != "A00" {
			t.Errorf("bob's page of 20 at limit %d: %v", limit, tagNames(got))
		}
	}
	if got := view(w, tagsOf.Vocabulary(bob, "", 100)); len(got) != 23 {
		t.Errorf("bob's 23 tags at limit 100: %v", tagNames(got))
	}
	got := view(w, tagsOf.Vocabulary(alice, "sky", 20))
	if len(got) != 1 || got[0] != sky {
		t.Errorf("fields of a tag: %+v, want %+v", got, sky)
	}
	if got := view(w, tagsOf.Vocabulary(bob, "beach", 20)); len(got) != 1 || got[0].ID != beach.ID {
		t.Errorf("the global id: %+v, want %d", got, beach.ID)
	}
}

// Reprocess is one transaction: a pending receipt of kind reprocess for the
// Asset, each stage requested at the interactive class and bound to the
// receipt, and the Asset processing again.
func TestReprocess(t *testing.T) {
	w := newWorld(t)
	a := w.insert(w.alice, "a.jpg", asset.Photo)
	sc := owner.Of(w.alice)
	if got := view(w, db.Read[string](func(q db.Query) (string, error) {
		var s string
		return s, q.Row("SELECT status FROM assets WHERE asset_id = ?1", a.Asset.String()).Scan(&s)
	})); got != asset.DefaultStatus {
		t.Fatalf("status before: %s", got)
	}

	stages := []pipeline.Stage{pipeline.Analyze, pipeline.Enrich, pipeline.Derivatives, pipeline.Analyze}
	r := must(w, compose.Reprocess(sc, a.Asset, stages))
	if r.Receipt.IsZero() {
		t.Fatal("no receipt")
	}
	var kind, subject, state string
	if err := view(w, db.Read[error](func(q db.Query) (error, error) {
		return q.Row("SELECT kind, subject_id, state FROM catalog_operation_receipts WHERE receipt_id = ?1", r.Receipt.String()).Scan(&kind, &subject, &state), nil
	})); err != nil {
		t.Fatal(err)
	}
	if kind != "reprocess" || subject != a.Asset.String() || state != "pending" {
		t.Errorf("receipt %s %s %s", kind, subject, state)
	}
	if n := w.count("SELECT COUNT(*) FROM asset_pipeline_receipt_stages WHERE receipt_id = ?1 AND asset_id = ?2", r.Receipt.String(), a.Asset.String()); n != 3 {
		t.Errorf("%d stages bound to the receipt, want 3 (a repeated stage is one)", n)
	}
	if n := w.count("SELECT COUNT(*) FROM asset_pipeline_state WHERE asset_id = ?1 AND desired_version = 1 AND priority = 1 AND source_content_id = ?2",
		a.Asset.String(), a.Content.String()); n != 3 {
		t.Errorf("%d stage rows at the interactive class of the content", n)
	}
	if got := view(w, db.Read[string](func(q db.Query) (string, error) {
		var s string
		return s, q.Row("SELECT status FROM assets WHERE asset_id = ?1", a.Asset.String()).Scan(&s)
	})); got != `{"state":"processing"}` {
		t.Errorf("status %s", got)
	}

	// A second request raises the generation and binds a second receipt.
	r2 := must(w, compose.Reprocess(sc, a.Asset, []pipeline.Stage{pipeline.Analyze}))
	if r2.Receipt == r.Receipt || w.count("SELECT COUNT(*) FROM catalog_operation_receipts WHERE kind = 'reprocess'") != 2 {
		t.Error("a request is a receipt of its own")
	}
	if n := w.count("SELECT desired_version FROM asset_pipeline_state WHERE asset_id = ?1 AND stage = 'analyze'", a.Asset.String()); n != 2 {
		t.Errorf("analyze desired version %d", n)
	}

	// A refused request writes nothing, receipt included.
	before := w.count("SELECT COUNT(*) FROM catalog_operation_receipts")
	if err := writeErr(w, compose.Reprocess(sc, a.Asset, []pipeline.Stage{"nope"})); err == nil {
		t.Error("an unknown stage was requested")
	}
	if w.count("SELECT COUNT(*) FROM catalog_operation_receipts") != before {
		t.Error("a refused request left a receipt")
	}
}

func TestPlaces(t *testing.T) {
	w := newWorld(t)
	a := w.insert(w.alice, "z.jpg", asset.Photo)
	got := view(w, facts.Places(owner.Of(w.alice), a.Asset))
	if len(got) != 1 || got[0].Path != "z.jpg" || got[0].Repository.ID != w.repo || got[0].Missing || got[0].Entry != a.Entry {
		t.Errorf("places %+v", got)
	}
}

func TestDetailPlacement(t *testing.T) {
	w := newWorld(t)
	a := w.insert(w.alice, "2025/z.jpg", asset.Photo)
	sc := owner.Of(w.alice)
	p := view(w, details.Of(sc, a.Asset)).Placement
	if p == nil || p.Repository != w.repo || p.Path != "2025/z.jpg" || p.Name == "" || p.Role == "" {
		t.Fatalf("placement %+v", p)
	}
	// A missing file is still said to be where it was.
	w.exec("UPDATE repository_entries SET state = 'missing', missing_since = 1 WHERE asset_id = ?1", a.Asset.String())
	if p := view(w, details.Of(sc, a.Asset)).Placement; p == nil || p.Path != "2025/z.jpg" {
		t.Errorf("placement of a missing file %+v", p)
	}
	w.exec("DELETE FROM repository_entries WHERE asset_id = ?1", a.Asset.String())
	if p := view(w, details.Of(sc, a.Asset)).Placement; p != nil {
		t.Errorf("placement with no file %+v", p)
	}
}

func TestDetailRelations(t *testing.T) {
	w := newWorld(t)
	a := w.insert(w.alice, "a.jpg", asset.Photo)
	sc := owner.Of(w.alice)

	d := view(w, details.Of(sc, a.Asset))
	if d.OCR != nil || d.Faces != nil || len(d.Thumbnails) != 0 || len(d.Tags) != 0 || len(d.Predictions) != 0 {
		t.Errorf("an Asset with nothing: %+v", d)
	}
	if d.Hash != assetstoretest.Hash("a.jpg") || d.FileSize != 1000 || d.Row.Owner != w.alice || d.Row.Type != asset.Photo || d.Row.Content != a.Content {
		t.Errorf("row %+v hash %s size %d", d.Row, d.Hash, d.FileSize)
	}

	for _, size := range []pipeline.ThumbnailSize{pipeline.Large, pipeline.Waveform, pipeline.Small, pipeline.Medium} {
		must(w, pipelinestore.Thumbnails{}.Write(pipelinestore.Thumbnail{
			Asset: a.Asset, Size: size, Fence: a.Content, Version: pipeline.Version, Name: string(size) + ".webp", MimeType: "image/webp",
		}))
	}
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		return struct{}{}, speciesstoretest.Predict(tx, a.Asset,
			species.Prediction{Label: "b", Score: 0.5}, species.Prediction{Label: "a", Score: 0.5}, species.Prediction{Label: "c", Score: 0.9})
	}))
	must(w, tagsOf.Add(sc, a.Asset, "zed"))
	must(w, tagsOf.Add(sc, a.Asset, "alpha"))
	must(w, searchstore.OCRResults{}.ApplyWrite(a.Asset, "m", 0, []search.OCRItem{
		{Text: "first", Confidence: 0.25, Box: db.JSON(`{"x":1}`), Length: 5, Area: 12.5},
		{Text: "second", Confidence: 0.5, Box: db.JSON(`[{"x":0}]`), Length: 6},
	}))
	repo := w.repo
	box := func(x float32) people.Box { return people.Box{X1: x, Y1: 0, X2: x + 10, Y2: 10} }
	crop := people.Crop{Fence: "fence", Version: "1", Name: "0-abc.webp"}
	emb := func(axis int) db.Vector { v := make(db.Vector, 4); v[axis] = 1; return v }
	replaced := must(w, peoplestore.Faces{}.Replace(owner.System(), a.Asset, peoplestore.FaceResult{
		Model: "f", Space: "s", ProcessingMS: 7, Repository: repo,
		Faces: []peoplestore.NewFace{
			{Box: box(0), Confidence: 0.9, Embedding: emb(0), Crop: crop},
			{Box: box(20), Confidence: 0.5, Embedding: emb(1), Crop: crop},
			{Box: box(40), Confidence: 0.95, Embedding: emb(2), Crop: crop},
		},
	}))
	person := must(w, peoplestore.Clusters{}.Create(owner.System(), w.alice, replaced.Faces[2], 0.9))
	must(w, peoplestore.Members{}.Assign(owner.System(), person, replaced.Faces[2], 0.9))
	must(w, peoplestore.Clusters{}.Rename(owner.System(), person, "Ann"))

	d = view(w, details.Of(sc, a.Asset))
	var sizes []string
	for _, th := range d.Thumbnails {
		sizes = append(sizes, th.Size)
	}
	if !slices.Equal(sizes, []string{"waveform", "small", "medium", "large"}) {
		t.Errorf("thumbnails %v: a size with no rank sorts first, as the old CASE left it", sizes)
	}
	var labels []string
	for _, p := range d.Predictions {
		labels = append(labels, p.Label)
	}
	if !slices.Equal(labels, []string{"c", "a", "b"}) {
		t.Errorf("predictions %v", labels)
	}
	if len(d.Tags) != 2 || d.Tags[0].Name != "alpha" || d.Tags[0].Source != "user" || d.Tags[1].Name != "zed" {
		t.Errorf("tags %+v", d.Tags)
	}
	if d.OCR == nil || d.OCR.Total != 2 || d.OCR.ProcessingTimeMs == nil || len(d.OCR.Items) != 2 || d.OCR.Items[0].Text != "first" ||
		string(d.OCR.Items[0].BoundingBox) != `{"x":1}` || d.OCR.Items[0].AreaPixels == nil || d.OCR.Items[0].TextLength != 5 ||
		d.OCR.Items[1].ID <= d.OCR.Items[0].ID || d.OCR.CreatedAt != w.now {
		t.Errorf("ocr %+v", d.OCR)
	}
	if d.Faces == nil || d.Faces.Total != 3 || d.Faces.ProcessingTimeMs == nil || *d.Faces.ProcessingTimeMs != 7 || len(d.Faces.Items) != 3 {
		t.Fatalf("faces %+v", d.Faces)
	}
	items := d.Faces.Items
	if !items[0].IsPrimary || items[1].IsPrimary || items[2].IsPrimary || items[1].Confidence < items[2].Confidence {
		t.Errorf("faces %+v: the primary first, then by confidence", items)
	}
	for _, f := range d.Faces.Items {
		if f.ID == int64(replaced.Faces[2]) && (f.ClusterID == nil || *f.ClusterID != int64(person) || f.ClusterName == nil || *f.ClusterName != "Ann") {
			t.Errorf("cluster of a face %+v", f)
		}
		if f.ID == int64(replaced.Faces[0]) && (f.ClusterID != nil || f.ClusterName != nil) {
			t.Errorf("a face in no cluster %+v", f)
		}
	}
}

// The detail carries the albums of the Asset the scope sees, by name: another
// user's album that holds it (an administrator put it there) is that user's.
func TestDetailAlbums(t *testing.T) {
	w := newWorld(t)
	a := w.insert(w.alice, "a.jpg", asset.Photo)
	if d := view(w, details.Of(owner.Of(w.alice), a.Asset)); len(d.Albums) != 0 {
		t.Errorf("an Asset in no album: %+v", d.Albums)
	}
	add := func(user owner.UserID, name string, position int64) album.ID {
		t.Helper()
		al := must(w, albumstore.Albums{}.Create(owner.Of(user), album.NewAlbum{Name: name}))
		must(w, albumstore.Albums{}.Add(owner.Everyone(), al.ID, a.Asset, position))
		return al.ID
	}
	zed, abe := add(w.alice, "Zed", 3), add(w.alice, "Abe", 0)
	add(w.bob, "Bob's", 1)

	got := view(w, details.Of(owner.Of(w.alice), a.Asset)).Albums
	if len(got) != 2 || got[0].ID != abe || got[0].Name != "Abe" || got[1].ID != zed || got[1].Position != 3 || !got[1].AddedTime.Equal(w.now) {
		t.Errorf("alice's detail: %+v", got)
	}
	if all := view(w, details.Of(owner.Everyone(), a.Asset)).Albums; len(all) != 3 {
		t.Errorf("an administrator's detail: %+v", all)
	}
}

// Every function of the unit reads and writes only the Asset's owner's rows:
// as the other user, as nobody, and in a scope made for no one, an Asset is not
// there; Everyone and System see it (DESIGN 6.3, INV-07; rule owner-scope).
func TestOwnerScope(t *testing.T) {
	w := newWorld(t)
	mine := w.insert(w.alice, "mine.jpg", asset.Photo)
	theirs := w.insert(w.bob, "theirs.jpg", asset.Photo)

	reads := func(sc owner.Scope, a id.ID) map[string]error {
		return map[string]error{
			"active": readErr(w, facts.Active(sc, a)),
			"places": readErr(w, facts.Places(sc, a)),
			"exif":   readErr(w, facts.Exif(sc, a)),
			"tags":   readErr(w, tagsOf.Of(sc, a)),
			"detail": readErr(w, details.Of(sc, a)),
		}
	}
	writes := func(sc owner.Scope, a id.ID) map[string]error {
		return map[string]error{
			"rate":     writeErr(w, facts.Rate(sc, a, 2)),
			"like":     writeErr(w, facts.Like(sc, a, true)),
			"pair":     writeErr(w, facts.RateAndLike(sc, a, 2, true)),
			"describe": writeErr(w, facts.Describe(sc, a, "x")),
			"specific": writeErr(w, facts.SetSpecific(sc, a, json.RawMessage(`{}`))),
			"add":      writeErr(w, tagsOf.Add(sc, a, "t")),
			"remove":   writeErr(w, tagsOf.Remove(sc, a, 1)),
			"reproc":   writeErr(w, compose.Reprocess(sc, a, []pipeline.Stage{pipeline.Analyze})),
		}
	}
	for name, sc := range map[string]owner.Scope{"the other user": owner.Of(w.bob), "no one": {}, "a user with no row": owner.Of(0)} {
		for op, err := range reads(sc, mine.Asset) {
			if !errors.Is(err, compose.ErrNoAsset) {
				t.Errorf("%s reads %s: %v", name, op, err)
			}
		}
		for op, err := range writes(sc, mine.Asset) {
			if !errors.Is(err, compose.ErrNoAsset) {
				t.Errorf("%s writes %s: %v", name, op, err)
			}
		}
	}
	for name, query := range map[string]string{
		"receipts": "SELECT COUNT(*) FROM catalog_operation_receipts",
		"tags":     "SELECT COUNT(*) FROM tags",
		"facts":    "SELECT COUNT(*) FROM assets WHERE liked = 1 OR COALESCE(rating, 0) <> 0",
		"stages":   "SELECT COUNT(*) FROM asset_pipeline_state",
	} {
		if n := w.count(query); n != 0 {
			t.Errorf("a refused write left %d %s", n, name)
		}
	}
	for name, sc := range map[string]owner.Scope{"the owner": owner.Of(w.alice), "everyone": owner.Everyone(), "system": owner.System()} {
		for op, err := range reads(sc, mine.Asset) {
			if err != nil {
				t.Errorf("%s reads %s: %v", name, op, err)
			}
		}
	}
	if err := writeErr(w, facts.Like(owner.Everyone(), theirs.Asset, true)); err != nil {
		t.Errorf("everyone writes: %v", err)
	}
	if writes(owner.Of(w.alice), theirs.Asset)["rate"] == nil {
		t.Error("alice rated bob's Asset")
	}
	// The tag vocabulary (amendment 567): tags has no owner column, so an
	// owner's vocabulary is the tags on their Assets; Everyone and System read
	// every definition, the invalid scope and a user with no row nothing.
	must(w, tagsOf.Add(owner.Of(w.bob), theirs.Asset, "bobs"))
	must(w, tagsOf.Add(owner.Of(w.alice), mine.Asset, "alices"))
	for name, c := range map[string]struct {
		sc   owner.Scope
		want []string
	}{
		"alice":              {owner.Of(w.alice), []string{"alices"}},
		"bob":                {owner.Of(w.bob), []string{"bobs"}},
		"everyone":           {owner.Everyone(), []string{"alices", "bobs"}},
		"system":             {owner.System(), []string{"alices", "bobs"}},
		"no one":             {owner.Scope{}, nil},
		"a user with no row": {owner.Of(0), nil},
	} {
		if got := tagNames(view(w, tagsOf.Vocabulary(c.sc, "", 20))); !slices.Equal(got, c.want) {
			t.Errorf("the vocabulary of %s: %v, want %v", name, got, c.want)
		}
	}
}
