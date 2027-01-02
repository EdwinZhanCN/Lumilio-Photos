package compose

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	albumstore "lumilio.dev/server/internal/album/store"
	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/browse"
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
	"lumilio.dev/server/internal/search"
	searchstore "lumilio.dev/server/internal/search/store"
	sharestore "lumilio.dev/server/internal/share/store"
	speciesstore "lumilio.dev/server/internal/species/store"
	stackstore "lumilio.dev/server/internal/stack/store"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

// world is a catalog with two users, each with a Repository, and the tables
// the compose statements read.
type world struct {
	t          *testing.T
	d          *catalogtest.DB
	alice, bob owner.UserID
	repo       map[owner.UserID]id.ID
	now        time.Time
}

func newWorld(t *testing.T) *world {
	t.Helper()
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, receiptstore.Schema, assetstore.Schema,
		pipelinestore.Schema, searchstore.Schema, eventstore.Schema, placestore.Schema, peoplestore.Schema, stackstore.Schema,
		speciesstore.Schema, albumstore.Schema, sharestore.Schema)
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

func (w *world) tick() {
	w.now = w.now.Add(time.Second)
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
	w.tick()
	return must(w, db.Write[assetstoretest.Inserted](func(tx db.Tx) (assetstoretest.Inserted, error) {
		return assetstoretest.Insert(tx, assetstoretest.Fixture{Owner: user, Repository: w.repo[user], Name: name, Type: typ})
	}))
}

// analyze marks the analysis of the Asset applied, as the pipeline does: its
// media item is listed.
func (w *world) analyze(in assetstoretest.Inserted) {
	w.t.Helper()
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		if err := pipelinestore.RequestStages(tx, pipelinestore.Request{
			Asset: in.Asset, Content: in.Content, Stages: []pipeline.Stage{pipeline.Analyze}, Version: pipeline.Version, Class: pipeline.Background,
		}); err != nil {
			return struct{}{}, err
		}
		_, err := pipelinestore.Acknowledge(tx, pipelinestore.Ack{Identity: pipelinestore.Identity{
			Asset: in.Asset, Fence: in.Content, Stage: pipeline.Analyze, Version: pipeline.Version, Desired: 1,
		}})
		return struct{}{}, err
	}))
}

func str(s string) *string { return &s }

// The aggregate filter, cell by cell: each request filter lets through the
// candidates the old buildAssetFilterConditions let through, and only those.
func TestAssetFilterCells(t *testing.T) {
	w := newWorld(t)
	sunset := w.insert(w.alice, "sunset.jpg", asset.Photo)
	beach := w.insert(w.alice, "beach-sunset.jpg", asset.Photo)
	clip := w.insert(w.alice, "clip.mp4", asset.Video)
	bobs := w.insert(w.bob, "sunset-bob.jpg", asset.Photo)
	trashed := w.insert(w.alice, "old.jpg", asset.Photo)
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		if _, err := assetstoretest.Trash(tx, trashed); err != nil {
			return struct{}{}, err
		}
		four := int64(4)
		return struct{}{}, assetstore.Assets{}.SetRatingAndLiked(tx, beach.Asset, &four, true)
	}))
	all := []id.ID{sunset.Asset, beach.Asset, clip.Asset, bobs.Asset, trashed.Asset}
	names := map[id.ID]string{sunset.Asset: "sunset", beach.Asset: "beach", clip.Asset: "clip", bobs.Asset: "bob", trashed.Asset: "trashed"}

	video := "VIDEO"
	four, zero := int64(4), int64(0)
	yes, no := true, false
	alice := int64(w.alice)
	cases := []struct {
		name  string
		scope owner.Scope
		p     browse.Params
		set   []id.ID
		want  []string
	}{
		{"everyone, active only", owner.Everyone(), browse.Params{}, nil, []string{"beach", "bob", "clip", "sunset"}},
		{"trashed lifecycle", owner.Everyone(), browse.Params{Lifecycle: str("trashed")}, nil, []string{"trashed"}},
		{"one user's scope", owner.Of(w.alice), browse.Params{}, nil, []string{"beach", "clip", "sunset"}},
		{"owner the request names", owner.Everyone(), browse.Params{Owner: &alice}, nil, []string{"beach", "clip", "sunset"}},
		{"type", owner.Everyone(), browse.Params{AssetType: &video}, nil, []string{"clip"}},
		{"types", owner.Everyone(), browse.Params{AssetTypes: []string{"VIDEO"}}, nil, []string{"clip"}},
		{"source set", owner.Everyone(), browse.Params{}, []id.ID{sunset.Asset, trashed.Asset}, []string{"sunset"}},
		{"filename contains", owner.Everyone(), browse.Params{FilenameValue: str("sunset")}, nil, []string{"beach", "bob", "sunset"}},
		{"filename starts_with", owner.Everyone(), browse.Params{FilenameValue: str("sunset"), FilenameOperator: str("starts_with")}, nil, []string{"bob", "sunset"}},
		{"filename ends_with", owner.Everyone(), browse.Params{FilenameValue: str(".mp4"), FilenameOperator: str("ends_with")}, nil, []string{"clip"}},
		{"filename matches", owner.Everyone(), browse.Params{FilenameValue: str("sunset.jpg"), FilenameOperator: str("matches")}, nil, []string{"sunset"}},
		{"rating", owner.Everyone(), browse.Params{Rating: &four}, nil, []string{"beach"}},
		{"rating zero is unrated", owner.Everyone(), browse.Params{Rating: &zero}, nil, []string{"bob", "clip", "sunset"}},
		{"liked", owner.Everyone(), browse.Params{Liked: &yes}, nil, []string{"beach"}},
		{"not liked", owner.Everyone(), browse.Params{Liked: &no}, nil, []string{"bob", "clip", "sunset"}},
		{"repository", owner.Everyone(), browse.Params{Repository: str(w.repo[w.bob].String())}, nil, []string{"bob"}},
		// The media-item filters are not the aggregate filter's.
		{"composition ignored", owner.Everyone(), browse.Params{Composition: browse.CompositionRAWUnpaired}, nil, []string{"beach", "bob", "clip", "sunset"}},
	}
	for _, c := range cases {
		got := view(w, db.Read[map[id.ID]bool](func(q db.Query) (map[id.ID]bool, error) {
			return assetFilter(q, Filter{Scope: c.scope, Params: c.p, Assets: c.set}, all)
		}))
		var out []string
		for a := range got {
			out = append(out, names[a])
		}
		slices.Sort(out)
		if !slices.Equal(out, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, out, c.want)
		}
	}
}

// Eligibility: an Asset is shown through its media item; a candidate the
// filter refuses is not, while a listed (filename channel) Asset is shown
// without the Asset filter.
func TestEligibleSeparatesCandidatesAndListed(t *testing.T) {
	w := newWorld(t)
	a := w.insert(w.alice, "a.jpg", asset.Photo)
	b := w.insert(w.bob, "b.jpg", asset.Photo)
	pending := w.insert(w.alice, "pending.jpg", asset.Photo)
	w.analyze(a)
	w.analyze(b)
	e := view(w, db.Read[eligibility](func(q db.Query) (eligibility, error) {
		return eligible(q, Filter{Scope: owner.Of(w.alice)}, []id.ID{a.Asset, b.Asset, pending.Asset}, nil)
	}))
	// A media item the gallery does not list yet is not shown.
	if e.member(pending.Asset) {
		t.Error("an unanalyzed Asset is shown")
	}
	if !e.asset(a.Asset) || e.asset(b.Asset) || e.member(b.Asset) {
		t.Errorf("alice's scope: asset(a)=%v asset(b)=%v member(b)=%v", e.asset(a.Asset), e.asset(b.Asset), e.member(b.Asset))
	}
	if e.itemOf[a.Asset] != a.MediaItem {
		t.Errorf("media item of a = %s, want %s", e.itemOf[a.Asset], a.MediaItem)
	}
	e = view(w, db.Read[eligibility](func(q db.Query) (eligibility, error) {
		return eligible(q, Filter{Scope: owner.Of(w.alice)}, nil, []id.ID{b.Asset})
	}))
	if !e.member(b.Asset) || e.asset(b.Asset) {
		t.Errorf("listed b: member=%v asset=%v", e.member(b.Asset), e.asset(b.Asset))
	}
	refs := refsOf([]id.ID{b.Asset, a.Asset}, nil, e, id.ID{})
	if len(refs) != 1 || refs[0].Item.ID != b.MediaItem {
		t.Errorf("refs = %+v", refs)
	}
}

func (w *world) receiptState(r id.ID) string {
	w.t.Helper()
	return view(w, db.Read[string](func(q db.Query) (string, error) {
		var s string
		err := q.Row(`SELECT state FROM catalog_operation_receipts WHERE receipt_id = ?`, r.String()).Scan(&s)
		return s, err
	}))
}

// A rebuild's pages: each applied page requests the enrich stage of its
// candidates; a page replayed at a revision the request left is stale and
// writes nothing; the last page settles the receipt from its outstanding
// stages.
func TestReindexPagesRequestStagesAndSettle(t *testing.T) {
	w := newWorld(t)
	for _, n := range []string{"p1.jpg", "p2.jpg", "p3.jpg"} {
		w.insert(w.alice, n, asset.Photo)
	}
	receipt := must(w, searchstore.Reindex{}.Request(search.ReindexRequest{
		Repository: w.repo[w.alice], Tasks: []search.Task{search.TaskOCR}, Limit: 2, Priority: 1,
	}))
	ml := search.ML{OCREnabled: true}
	stages := `SELECT COUNT(*) FROM asset_pipeline_receipt_stages WHERE receipt_id = ?`

	first := view(w, PlanPage(receipt, 1, ml))
	if !first.OK || len(first.Page.Candidates) != 2 || !first.Page.More {
		t.Fatalf("first page = %+v", first)
	}
	dec := must(w, ReindexPage(first.Page))
	if dec.Outcome != search.CommitApplied || dec.Finish {
		t.Fatalf("first page decision = %+v", dec)
	}
	if n := w.count(stages, receipt.String()); n != 2 {
		t.Errorf("%d stage links after the first page, want 2", n)
	}
	// The same page again: the request has moved on, nothing is written.
	if again := view(w, PlanPage(receipt, 1, ml)); again.OK {
		t.Errorf("a replanned stale page = %+v", again)
	}
	if dec := must(w, ReindexPage(first.Page)); dec.Outcome == search.CommitApplied {
		t.Errorf("a replayed page applied: %+v", dec)
	}
	if n := w.count(stages, receipt.String()); n != 2 {
		t.Errorf("%d stage links after a replayed page, want 2", n)
	}

	row := view(w, searchstore.Reindex{}.Row(receipt))
	second := view(w, PlanPage(receipt, row.Requested, ml))
	if !second.OK || len(second.Page.Candidates) != 1 || second.Page.More {
		t.Fatalf("second page = %+v", second)
	}
	dec = must(w, ReindexPage(second.Page))
	if dec.Outcome != search.CommitApplied || !dec.Finish {
		t.Fatalf("last page decision = %+v", dec)
	}
	if n := w.count(stages, receipt.String()); n != 3 {
		t.Errorf("%d stage links after the last page, want 3", n)
	}
	// The stages are outstanding: the receipt waits for them.
	if s := w.receiptState(receipt); s != "pending" {
		t.Errorf("receipt state %q with stages outstanding, want pending", s)
	}
}

// The enrichments to come are those of active Assets that can still be had: not
// of one in the trash, nor of one whose derivatives ended without a result.
func TestPendingEnrichCountsWhatIsStillToCome(t *testing.T) {
	w := newWorld(t)
	for i, end := range []string{"", "", "trash", "derivatives", "enrich"} {
		in := w.insert(w.alice, fmt.Sprintf("p%d.jpg", i), asset.Photo)
		must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
			if err := pipelinestore.RequestStages(tx, pipelinestore.Request{
				Asset: in.Asset, Content: in.Content, Stages: []pipeline.Stage{pipeline.Derivatives, pipeline.Enrich}, Version: pipeline.Version, Class: pipeline.Background,
			}); err != nil {
				return struct{}{}, err
			}
			var err error
			if end == "trash" {
				_, err = tx.Exec(`UPDATE assets SET lifecycle_state = 'trashed' WHERE asset_id = ?`, in.Asset.String())
			} else if end != "" {
				_, err = tx.Exec(`UPDATE asset_pipeline_state SET terminal_error = 'failed' WHERE asset_id = ? AND stage = ?`, in.Asset.String(), end)
			}
			return struct{}{}, err
		}))
	}
	n := view(w, db.Read[int64](func(q db.Query) (int64, error) {
		r, err := countPendingEnrich(q)
		return r.Total, err
	}))
	if n != 2 {
		t.Errorf("%d enrichments to come, want 2", n)
	}
}

// A rebuild whose tasks are all off finishes on its one page with no stage
// and settles the receipt completed.
func TestReindexDisabledPageSettlesCompleted(t *testing.T) {
	w := newWorld(t)
	w.insert(w.alice, "p1.jpg", asset.Photo)
	receipt := must(w, searchstore.Reindex{}.Request(search.ReindexRequest{
		Tasks: []search.Task{search.TaskOCR}, Limit: 5, Priority: 1,
	}))
	p := view(w, PlanPage(receipt, 1, search.ML{}))
	if !p.OK || !p.Page.Disabled || len(p.Page.Candidates) != 0 {
		t.Fatalf("page = %+v", p)
	}
	dec := must(w, ReindexPage(p.Page))
	if dec.Outcome != search.CommitApplied || !dec.Finish {
		t.Fatalf("decision = %+v", dec)
	}
	if s := w.receiptState(receipt); !strings.EqualFold(s, "completed") {
		t.Errorf("receipt state %q, want completed", s)
	}
}

// The place channel: a cluster the query matches gives the Assets the filter
// lets through, scored by bm25; a filter that lets none through, another
// owner's scope, or a query that names no place gives none.
func TestPlaceMatches(t *testing.T) {
	w := newWorld(t)
	locate := func(user owner.UserID, name string, lat, lon float64) id.ID {
		in := w.insert(user, name, asset.Photo)
		must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
			_, err := assetstoretest.ApplyMetadata(tx, in.Asset, assetstoretest.Metadata{Latitude: &lat, Longitude: &lon})
			return struct{}{}, err
		}))
		repo := w.repo[user]
		row := view(w, placestore.Projection{}.Row(owner.System(), repo, user))
		next := uint64(5000 + 10*int(user))
		p := view(w, placestore.Projection{}.Prepare(owner.System(), repo, user, row.Source, func() id.ID { next++; return id.Nth(next) }))
		must(w, placestore.Projection{}.Commit(owner.System(), p, uint64(row.Source)))
		return in.Asset
	}
	tokyo := locate(w.alice, "tokyo.jpg", 35.6586, 139.7454)
	geohash := view(w, db.Read[string](func(q db.Query) (string, error) {
		var g string
		err := q.Row(`SELECT geohash FROM location_clusters WHERE owner_id = ?`, int64(w.alice)).Scan(&g)
		return g, err
	}))
	run := func(f Filter, query string) ([]placeHit, error) {
		return catalogtest.Read(t, w.d, db.Read[[]placeHit](func(q db.Query) ([]placeHit, error) {
			return placeMatches(q, f, query)
		}))
	}
	if hits, err := run(Filter{Scope: owner.Everyone()}, geohash); err != nil || len(hits) != 1 || hits[0].asset != tokyo || hits[0].score <= 0 {
		t.Errorf("a matching cluster: %+v, %v, want the one Asset it holds with a positive score", hits, err)
	}
	if hits, err := run(Filter{Scope: owner.Of(w.alice)}, geohash); err != nil || len(hits) != 1 || hits[0].asset != tokyo {
		t.Errorf("the owner's scope: %+v, %v", hits, err)
	}
	video := "VIDEO"
	if hits, err := run(Filter{Scope: owner.Everyone(), Params: browse.Params{AssetType: &video}}, geohash); err != nil || len(hits) != 0 {
		t.Errorf("a filter that lets no Asset through: %v, %v", hits, err)
	}
	if hits, err := run(Filter{Scope: owner.Of(w.bob)}, geohash); err != nil || len(hits) != 0 {
		t.Errorf("another owner's scope: %v, %v", hits, err)
	}
	if hits, err := run(Filter{Scope: owner.Everyone()}, "nowhere"); err != nil || len(hits) != 0 {
		t.Errorf("a query that names no place: %v, %v", hits, err)
	}
}

// A missing-only rebuild takes in every Asset that misses a task, a page at a
// time and each once, though the Assets of the pages before are read meanwhile
// and are not missing any more.
func TestReindexMissingOnlyGoesThroughThemAll(t *testing.T) {
	w := newWorld(t)
	want := map[id.ID]bool{}
	for i := range 5 {
		want[w.insert(w.alice, fmt.Sprintf("p%d.jpg", i), asset.Photo).Asset] = true
	}
	want[w.insert(w.alice, "clip.mp4", asset.Video).Asset] = true
	read := func(a id.ID) {
		must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
			_, err := tx.Exec(`INSERT INTO ocr_results (asset_id, model_id, total_count, created_at, updated_at) VALUES (?, 'm', 0, 0, 0)`, a.String())
			return struct{}{}, err
		}))
	}
	read(w.insert(w.alice, "read.jpg", asset.Photo).Asset)
	// One that is asked for already, and one that no derivative could be made of.
	for name, broken := range map[string]bool{"queued.jpg": false, "broken.jpg": true} {
		in := w.insert(w.alice, name, asset.Photo)
		must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
			stage := pipeline.Enrich
			if broken {
				stage = pipeline.Derivatives
			}
			err := pipelinestore.RequestStages(tx, pipelinestore.Request{
				Asset: in.Asset, Content: in.Content, Stages: []pipeline.Stage{stage}, Version: pipeline.Version, Class: pipeline.Background,
			})
			if err == nil && broken {
				_, err = tx.Exec(`UPDATE asset_pipeline_state SET terminal_error = 'failed' WHERE asset_id = ?`, in.Asset.String())
			}
			return struct{}{}, err
		}))
	}
	receipt := must(w, searchstore.Reindex{}.Request(search.ReindexRequest{
		Tasks: []search.Task{search.TaskOCR, search.TaskVideoSemantic}, Limit: 2, MissingOnly: true, Priority: 1,
	}))
	ml := search.ML{SemanticEnabled: true, OCREnabled: true, VideoSemanticEnabled: true}
	got := map[id.ID]bool{}
	for pages := 1; ; pages++ {
		row := view(w, searchstore.Reindex{}.Row(receipt))
		p := view(w, PlanPage(receipt, row.Requested, ml))
		if !p.OK || pages > 4 {
			t.Fatalf("page %d = %+v", pages, p)
		}
		dec := must(w, ReindexPage(p.Page))
		for _, c := range p.Page.Candidates {
			if got[c.Asset] {
				t.Errorf("page %d lists %s again", pages, c.Asset)
			}
			got[c.Asset] = true
			read(c.Asset)
		}
		if dec.Finish {
			break
		}
	}
	if !maps.Equal(got, want) {
		t.Errorf("rebuilt %v, want %v", got, want)
	}
}
