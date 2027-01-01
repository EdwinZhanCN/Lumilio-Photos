package compose_test

import (
	"errors"
	"math/rand/v2"
	"strconv"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/album"
	albumstore "lumilio.dev/server/internal/album/store"
	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/event"
	"lumilio.dev/server/internal/event/compose"
	"lumilio.dev/server/internal/event/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/people"
	peoplestore "lumilio.dev/server/internal/people/store"
	pipelinestore "lumilio.dev/server/internal/pipeline/store"
	placestore "lumilio.dev/server/internal/place/store"
	"lumilio.dev/server/internal/share"
	sharestore "lumilio.dev/server/internal/share/store"
	stackstore "lumilio.dev/server/internal/stack/store"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

// ---- the pure parts ----

func TestEventIDTakesOnlyTheStoredForm(t *testing.T) {
	v, err := id.Parse("550e8400-e29b-41d4-a716-446655440000")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		raw  string
		want id.ID
	}{
		{v.String(), v},
		{strings.ToUpper(v.String()), id.ID{}},
		{"{" + v.String() + "}", id.ID{}},
		{strings.ReplaceAll(v.String(), "-", ""), id.ID{}},
		{"urn:uuid:" + v.String(), id.ID{}},
		{" " + v.String(), id.ID{}},
		{"not-a-uuid", id.ID{}},
		{"", id.ID{}},
	} {
		if got := compose.EventID(c.raw); got != c.want {
			t.Errorf("EventID(%q) = %v, want %v", c.raw, got, c.want)
		}
	}
}

func m(pos int64, media, asset string) compose.Member {
	return compose.Member{Position: pos, Media: media, Asset: asset}
}

// The cover order of the old resolver, cell by cell: the override's rank, then
// the generated cover's, then position order, among members with a
// representative Asset only (legacy: resolver.go:173-192).
func TestSummarizeCover(t *testing.T) {
	members := []compose.Member{m(0, "m0", "a0"), m(1, "m1", ""), m(2, "m2", "a2"), m(3, "m3", "a3")}
	for _, c := range []struct {
		name                string
		override, generated string
		cover, coverAsset   string
		coverOverride       string
	}{
		{"none: first displayable", "", "", "m0", "a0", ""},
		{"generated", "", "m2", "m2", "a2", ""},
		{"override over generated", "m3", "m2", "m3", "a3", "m3"},
		{"override without an Asset falls to generated", "m1", "m2", "m2", "a2", "m1"},
		{"generated without an Asset falls to position", "", "m1", "m0", "a0", ""},
		{"override that is no member", "zz", "", "m0", "a0", ""},
		{"generated that is no member", "", "zz", "m0", "a0", ""},
	} {
		row := compose.ActiveRow{Event: id.Nth(1), CoverOverride: c.override, GeneratedCover: c.generated}
		s, ok := compose.Summarize(row, members)
		if !ok {
			t.Fatalf("%s: no summary", c.name)
		}
		if s.Cover != c.cover || s.CoverAsset != c.coverAsset || s.CoverOverride != c.coverOverride {
			t.Errorf("%s: cover %q/%q override %q", c.name, s.Cover, s.CoverAsset, s.CoverOverride)
		}
		if s.MediaCount != 4 || s.DisplayableCount != 3 || s.Canonical != 4 || s.Projected != 4 {
			t.Errorf("%s: counts %+v", c.name, s)
		}
	}
	if _, ok := compose.Summarize(compose.ActiveRow{}, nil); ok {
		t.Error("an event with no member has a summary")
	}
	// No member with an Asset: no cover, still a summary.
	s, ok := compose.Summarize(compose.ActiveRow{GeneratedCover: "m1"}, []compose.Member{m(0, "m1", "")})
	if !ok || s.Cover != "" || s.CoverAsset != "" || s.DisplayableCount != 0 || s.MediaCount != 1 {
		t.Errorf("undisplayable: %+v %v", s, ok)
	}
}

// A projection keeps the owner-wide cover when it is in the Repository and the
// first displayable member there otherwise; the canonical count stays
// owner-wide (legacy: resolver.go:52-123).
func TestProject(t *testing.T) {
	s := compose.Summary{Cover: "m2", CoverAsset: "a2", MediaCount: 4, DisplayableCount: 3, Canonical: 4, Projected: 4}
	p, ok := compose.Project(s, []compose.Member{m(0, "m0", "a0"), m(2, "m2", "a2")})
	if !ok || p.Cover != "m2" || p.CoverAsset != "a2" || p.MediaCount != 2 || p.DisplayableCount != 2 || p.Canonical != 4 || p.Projected != 2 {
		t.Errorf("kept cover: %+v %v", p, ok)
	}
	p, ok = compose.Project(s, []compose.Member{m(1, "m1", ""), m(3, "m3", "a3")})
	if !ok || p.Cover != "m3" || p.CoverAsset != "a3" || p.MediaCount != 2 || p.DisplayableCount != 1 || p.Projected != 2 {
		t.Errorf("fallback cover: %+v %v", p, ok)
	}
	p, ok = compose.Project(s, []compose.Member{m(1, "m1", "")})
	if !ok || p.Cover != "" || p.DisplayableCount != 0 || p.MediaCount != 1 {
		t.Errorf("no displayable: %+v %v", p, ok)
	}
	if _, ok := compose.Project(s, nil); ok {
		t.Error("an empty projection answered")
	}
}

// Page's invariants, over random member lists: the total is the members with
// an Asset, the page is the first min(limit, total) of them in order, and a
// limit of zero lists all (legacy: scanOrderedAssets, resolver.go:303-341).
func TestPageInvariants(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 8))
	for range 500 {
		n := r.IntN(12)
		var members []compose.Member
		var displayable []compose.Member
		for i := range n {
			a := ""
			if r.IntN(3) > 0 {
				a = "a" + string(rune('a'+i))
			}
			mm := m(int64(i), "m"+string(rune('a'+i)), a)
			members = append(members, mm)
			if a != "" {
				displayable = append(displayable, mm)
			}
		}
		limit := r.IntN(8)
		p := compose.Page(members, limit)
		if p.Assets == nil || p.Total != len(displayable) {
			t.Fatalf("total %d of %d, nil %v", p.Total, len(displayable), p.Assets == nil)
		}
		want := len(displayable)
		if limit > 0 && limit < want {
			want = limit
		}
		if len(p.Assets) != want {
			t.Fatalf("limit %d: %d listed, want %d", limit, len(p.Assets), want)
		}
		for i, a := range p.Assets {
			d := displayable[i]
			if a.Media != d.Media || a.Asset != d.Asset || a.Position != d.Position {
				t.Fatalf("entry %d = %+v, want %+v", i, a, d)
			}
		}
	}
}

// ---- on a catalog ----

// routeWorld is newWorld with the schemas the route reads join besides the
// facts': faces, places, thumbnails, albums and share links.
func routeWorld(t *testing.T) *world {
	t.Helper()
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, assetstore.Schema, store.Schema, stackstore.Schema,
		peoplestore.Schema, placestore.Schema, pipelinestore.Schema, albumstore.Schema, sharestore.Schema)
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

// routes is alice's catalog with two published events: first holds a and b
// (a minute apart), second holds c two days later.
type routes struct {
	p             *delivery
	a, b, c       assetstoretest.Inserted
	first, second id.ID
	scope         owner.Scope
}

func newRoutes(t *testing.T) *routes {
	t.Helper()
	p := newDelivery(routeWorld(t))
	w := p.w
	r := &routes{p: p, scope: owner.Of(w.alice)}
	r.a = w.add(w.alice, "a.jpg", asset.Photo, day)
	r.b = w.add(w.alice, "b.jpg", asset.Photo, day.Add(time.Minute))
	r.c = w.add(w.alice, "c.jpg", asset.Photo, day.Add(48*time.Hour))
	p.changed()
	p.mustRun()
	evs := p.events()
	if len(evs) != 2 {
		t.Fatalf("events = %d", len(evs))
	}
	r.first, r.second = evs[0].ID, evs[1].ID
	return r
}

func read[T any](t *testing.T, r *routes, x db.Read[T]) (T, error) {
	t.Helper()
	return catalogtest.Read(t, r.p.w.d, x)
}

func write[T any](t *testing.T, r *routes, x db.Write[T]) (T, error) {
	t.Helper()
	return catalogtest.Write(t, r.p.w.d, x)
}

func TestReadAndList(t *testing.T) {
	r := newRoutes(t)
	w := r.p.w
	d, err := read(t, r, compose.Read(r.scope, w.alice, r.first, ""))
	if err != nil {
		t.Fatal(err)
	}
	if d.Event != r.first || !d.RedirectedFrom.IsZero() || d.MediaCount != 2 || d.DisplayableCount != 2 ||
		d.Cover != r.a.MediaItem.String() || d.CoverAsset != r.a.Asset.String() || d.Pending || d.Start != day.UnixMicro() {
		t.Fatalf("detail = %+v", d)
	}
	// An id that is no event of alice's, and bob's view of hers, are 404s.
	for _, c := range []struct {
		user owner.UserID
		ev   id.ID
	}{{w.alice, id.Nth(999999)}, {w.alice, id.ID{}}, {w.bob, r.first}} {
		if _, err := read(t, r, compose.Read(owner.Of(c.user), c.user, c.ev, "")); !errors.Is(err, event.ErrNotFound) {
			t.Errorf("read %v as %v = %v", c.ev, c.user, err)
		}
	}
	// A repository_id that is not a UUID is the read's 400; one that holds
	// none of the Event's members its 404; alice's own projects.
	if _, err := read(t, r, compose.Read(r.scope, w.alice, r.first, "nope")); !errors.Is(err, event.ErrRepositoryInvalid) {
		t.Errorf("bad repository = %v", err)
	}
	if _, err := read(t, r, compose.Read(r.scope, w.alice, r.first, w.repo[w.bob].String())); !errors.Is(err, event.ErrNotFound) {
		t.Errorf("other repository = %v", err)
	}
	if d, err := read(t, r, compose.Read(r.scope, w.alice, r.first, w.repo[w.alice].String())); err != nil || d.MediaCount != 2 || d.Projected != 2 {
		t.Errorf("own repository = %+v, %v", d, err)
	}
	// The list is newest first and continues after its cursor.
	page, err := read(t, r, compose.List(r.scope, w.alice, compose.ListQuery{Limit: 1}))
	if err != nil || len(page.Events) != 1 || page.Total != 2 || page.Events[0].Event != r.second {
		t.Fatalf("first page = %+v, %v", page, err)
	}
	page, err = read(t, r, compose.List(r.scope, w.alice, compose.ListQuery{Limit: 5, AfterEvent: page.Events[0].Event.String(), AfterStart: page.Events[0].Start}))
	if err != nil || len(page.Events) != 1 || page.Total != 2 || page.Events[0].Event != r.first {
		t.Fatalf("second page = %+v, %v", page, err)
	}
	if page, err := read(t, r, compose.List(r.scope, w.alice, compose.ListQuery{Limit: 5, Repository: w.repo[w.bob].String()})); err != nil || len(page.Events) != 0 || page.Total != 0 {
		t.Fatalf("other repository's list = %+v, %v", page, err)
	}
	if page, err := read(t, r, compose.List(owner.Of(w.bob), w.bob, compose.ListQuery{Limit: 5})); err != nil || len(page.Events) != 0 || page.Total != 0 {
		t.Fatalf("bob's list = %+v, %v", page, err)
	}
	// A hidden event leaves the default list only.
	hidden := true
	if _, err := write(t, r, compose.Patch(r.scope, w.alice, r.second.String(), event.Patch{Hidden: &hidden})); err != nil {
		t.Fatal(err)
	}
	if page, _ := read(t, r, compose.List(r.scope, w.alice, compose.ListQuery{Limit: 5})); len(page.Events) != 1 || page.Total != 1 || page.Events[0].Event != r.first {
		t.Fatalf("list without hidden = %+v", page)
	}
	if page, _ := read(t, r, compose.List(r.scope, w.alice, compose.ListQuery{Limit: 5, IncludeHidden: true})); len(page.Events) != 2 || page.Total != 2 {
		t.Fatalf("list with hidden = %+v", page)
	}
}

func TestAssetsTakesTheIDAsSent(t *testing.T) {
	r := newRoutes(t)
	w := r.p.w
	page, err := read(t, r, compose.Assets(r.scope, w.alice, r.first.String(), "", 1))
	if err != nil || page.Total != 2 || len(page.Assets) != 1 || page.Assets[0].Asset != r.a.Asset.String() {
		t.Fatalf("page = %+v, %v", page, err)
	}
	for _, raw := range []string{"{" + r.first.String() + "}", "garbage", id.Nth(999999).String()} {
		if page, err := read(t, r, compose.Assets(r.scope, w.alice, raw, "", 10)); err != nil || page.Total != 0 || page.Assets == nil {
			t.Errorf("assets of %q = %+v, %v", raw, page, err)
		}
	}
	if page, err := read(t, r, compose.Assets(r.scope, w.alice, r.first.String(), w.repo[w.bob].String(), 10)); err != nil || page.Total != 0 {
		t.Errorf("other repository = %+v, %v", page, err)
	}
}

func TestMergeReadsTheSurvivorBack(t *testing.T) {
	r := newRoutes(t)
	w := r.p.w
	first, second := r.first.String(), r.second.String()
	// The containment check is on the text as sent, before anything is read.
	for _, c := range []struct {
		ids      []string
		survivor string
	}{
		{[]string{first}, first},
		{[]string{first, second}, "{" + first + "}"},
		{[]string{first, second}, id.Nth(999999).String()},
		// two texts that both name no event: the survivor is still not listed
		{[]string{second, "garbage-1"}, "garbage-2"},
	} {
		if _, err := write(t, r, compose.Merge(r.scope, w.alice, c.ids, c.survivor)); !errors.Is(err, event.ErrConstraintConflict) {
			t.Errorf("merge %v into %s = %v", c.ids, c.survivor, err)
		}
	}
	m, err := write(t, r, compose.Merge(r.scope, w.alice, []string{second, first}, first))
	if err != nil || !m.Found || m.Event.Event != r.first || m.Event.MediaCount != 3 || !m.Event.RedirectedFrom.IsZero() {
		t.Fatalf("merge = %+v, %v", m, err)
	}
	d, err := read(t, r, compose.Read(r.scope, w.alice, r.second, ""))
	if err != nil || d.Event != r.first || d.RedirectedFrom != r.second {
		t.Fatalf("redirected read = %+v, %v", d, err)
	}
	// The redirected id's Assets are its target's.
	if page, _ := read(t, r, compose.Assets(r.scope, w.alice, second, "", 10)); page.Total != 3 {
		t.Fatalf("assets through the redirect = %+v", page)
	}
}

func TestCorrectionsAnswerTheEvent(t *testing.T) {
	r := newRoutes(t)
	w := r.p.w
	first := r.first.String()
	// split before b: the source keeps a
	m, err := write(t, r, compose.Split(r.scope, w.alice, first, r.b.MediaItem.String()))
	if err != nil || !m.Found || m.Event.Event != r.first || m.Event.MediaCount != 1 {
		t.Fatalf("split = %+v, %v", m, err)
	}
	// add c's Asset: c moves in from the second event, which it would empty
	if _, err := write(t, r, compose.AddAssets(r.scope, w.alice, first, []string{r.c.Asset.String()})); !errors.Is(err, event.ErrWouldBeEmpty) {
		t.Fatalf("add emptying = %v", err)
	}
	// an Asset that names no media item of alice's is a 404, an empty list a 409
	if _, err := write(t, r, compose.AddAssets(r.scope, w.alice, first, []string{id.Nth(999999).String()})); !errors.Is(err, event.ErrNotFound) {
		t.Fatalf("add unknown = %v", err)
	}
	if _, err := write(t, r, compose.AddAssets(r.scope, w.alice, first, nil)); !errors.Is(err, event.ErrConstraintConflict) {
		t.Fatalf("add none = %v", err)
	}
	// patch: a title, read back by the Event's own id
	title := "  Beach "
	m, err = write(t, r, compose.Patch(r.scope, w.alice, first, event.Patch{Title: &title}))
	if err != nil || !m.Found || m.Event.TitleOverride == nil || *m.Event.TitleOverride != "Beach" {
		t.Fatalf("patch = %+v, %v", m, err)
	}
	blank := "  "
	if _, err := write(t, r, compose.Patch(r.scope, w.alice, first, event.Patch{Title: &blank})); !errors.Is(err, event.ErrBlankTitle) {
		t.Fatalf("blank title = %v", err)
	}
	// remove the last member of the source: refused
	if _, err := write(t, r, compose.RemoveMember(r.scope, w.alice, first, r.a.MediaItem.String())); !errors.Is(err, event.ErrWouldBeEmpty) {
		t.Fatalf("remove last = %v", err)
	}
}

func TestShareSnapshotsTheResolvedEvent(t *testing.T) {
	r := newRoutes(t)
	w := r.p.w
	nl := sharestore.NewLink{TokenHash: []byte("hash-1"), TokenSeed: []byte("seed"), Title: "Trip", ExpiresInDays: 7}
	l, err := write(t, r, compose.Share(w.alice, r.first.String(), nl))
	if err != nil {
		t.Fatal(err)
	}
	if l.AssetCount != 2 || l.SourceRef == nil || *l.SourceRef != "event:"+r.first.String() || l.SourceKind != share.SourceAssetSnapshot ||
		len(l.AssetIDs) != 2 || l.AssetIDs[0] != r.a.Asset || l.AssetIDs[1] != r.b.Asset {
		t.Fatalf("link = %+v", l)
	}
	if _, err := write(t, r, compose.Share(w.alice, "{"+r.first.String()+"}", sharestore.NewLink{TokenHash: []byte("hash-2"), TokenSeed: []byte("seed"), Title: "x"})); !errors.Is(err, event.ErrNotFound) {
		t.Fatalf("share of an unknown id = %v", err)
	}
	if _, err := write(t, r, compose.Share(w.bob, r.first.String(), sharestore.NewLink{TokenHash: []byte("hash-3"), TokenSeed: []byte("seed"), Title: "x"})); !errors.Is(err, event.ErrNotFound) {
		t.Fatalf("bob's share of alice's event = %v", err)
	}
}

func TestRelations(t *testing.T) {
	r := newRoutes(t)
	w := r.p.w
	w.locate(r.a, 48.8584, 2.2945)
	rel, err := read(t, r, compose.EventRelations(r.scope, w.alice, r.first))
	if err != nil || !rel.Complete || rel.SourceVersion != event.AlgorithmVersion {
		t.Fatalf("relations = %+v, %v", rel, err)
	}
	if len(rel.Relations) != 1 {
		t.Fatalf("relations = %+v", rel.Relations)
	}
	got := rel.Relations[0]
	if got.Relation != "occurred_at" || got.To.Kind != "location_cell" || !strings.HasPrefix(got.To.ID, w.repo[w.alice].String()+":") ||
		len(got.To.ID) != len(w.repo[w.alice].String())+1+7 || got.Count != 1 || got.From != (compose.Ref{Kind: "event", ID: r.first.String()}) {
		t.Fatalf("location relation = %+v", got)
	}
	// Two albums: one holds a and b, the other b; the relations follow the
	// location, by album id, each with its distinct members.
	var albums []int64
	for _, c := range []struct {
		name   string
		assets []id.ID
	}{{"both", []id.ID{r.a.Asset, r.b.Asset}}, {"one", []id.ID{r.b.Asset}}} {
		al, err := write(t, r, albumstore.Albums{}.Create(r.scope, album.NewAlbum{Name: c.name}))
		if err != nil {
			t.Fatal(err)
		}
		for i, a := range c.assets {
			if _, err := write(t, r, albumstore.Albums{}.Add(r.scope, al.ID, a, int64(i))); err != nil {
				t.Fatal(err)
			}
		}
		albums = append(albums, int64(al.ID))
	}
	// an album of bob's that holds her Asset is none of hers
	bobs, err := write(t, r, albumstore.Albums{}.Create(owner.Of(w.bob), album.NewAlbum{Name: "bob's"}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := write(t, r, albumstore.Albums{}.Add(owner.Of(w.bob), bobs.ID, r.a.Asset, 0)); err != nil {
		t.Fatal(err)
	}
	rel, err = read(t, r, compose.EventRelations(r.scope, w.alice, r.first))
	if err != nil || len(rel.Relations) != 3 {
		t.Fatalf("relations with albums = %+v, %v", rel, err)
	}
	for i, want := range []int64{2, 1} {
		got := rel.Relations[i]
		if got.Relation != "represented_in" || got.To.Kind != "album" || got.To.ID != strconv.FormatInt(albums[i], 10) ||
			got.Count != want || got.Origin != "album_membership" || got.Fact != compose.FactDistinctMedia {
			t.Errorf("album relation %d = %+v", i, got)
		}
	}
	if rel.Relations[2].Relation != "occurred_at" {
		t.Errorf("the location does not follow the albums: %+v", rel.Relations)
	}
	if rel, err := read(t, r, compose.EventRelations(r.scope, w.alice, r.second)); err != nil || rel.Relations == nil || len(rel.Relations) != 0 {
		t.Fatalf("no relations = %+v, %v", rel, err)
	}
	if _, err := read(t, r, compose.EventRelations(r.scope, w.alice, id.Nth(999999))); !errors.Is(err, event.ErrNotFound) {
		t.Fatalf("unknown event's relations = %v", err)
	}
	if _, err := read(t, r, compose.PersonRelations(r.scope, w.alice, 12345)); !errors.Is(err, event.ErrNotFound) {
		t.Fatalf("unknown person = %v", err)
	}
}

func TestPauseRebuildsAnswersTheCaller(t *testing.T) {
	r := newRoutes(t)
	w := r.p.w
	// alice's own status, when she pauses bob's
	st, err := write(t, r, compose.PauseRebuilds(owner.Everyone(), w.bob, true, r.scope, w.alice))
	if err != nil || st.Paused || !st.Initialized {
		t.Fatalf("pause of bob = %+v, %v", st, err)
	}
	st, err = write(t, r, compose.PauseRebuilds(r.scope, w.alice, true, r.scope, w.alice))
	if err != nil || !st.Paused || !st.Initialized {
		t.Fatalf("pause = %+v, %v", st, err)
	}
	st, err = write(t, r, compose.PauseRebuilds(r.scope, w.alice, false, r.scope, w.alice))
	if err != nil || st.Paused {
		t.Fatalf("resume = %+v, %v", st, err)
	}
	bob, err := read(t, r, store.OwnerState{}.Status(owner.Of(w.bob), w.bob))
	if err != nil || !bob.Paused {
		t.Fatalf("bob = %+v, %v", bob, err)
	}
}

// An Event of share.MaxAssets+1 displayable Assets writes no link: the
// snapshot reads one more than the bound for share/store to refuse (legacy:
// ShareSnapshot, commands.go:280-306; sweep event-svc, 478).
func TestShareOfTooManyAssetsWritesNoLink(t *testing.T) {
	p := newDelivery(routeWorld(t))
	w := p.w
	if _, err := catalogtest.Write(t, w.d, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		for i := range share.MaxAssets + 1 {
			if _, err := assetstoretest.Insert(tx, assetstoretest.Fixture{
				Owner: w.alice, Repository: w.repo[w.alice], Name: "p" + strconv.Itoa(i) + ".jpg", Type: asset.Photo,
				Taken: day.Add(time.Duration(i) * time.Second),
			}); err != nil {
				return struct{}{}, err
			}
		}
		return struct{}{}, nil
	})); err != nil {
		t.Fatal(err)
	}
	p.changed()
	p.mustRun()
	evs := p.events()
	if len(evs) != 1 {
		t.Fatalf("events = %d", len(evs))
	}
	if _, err := catalogtest.Write(t, w.d, compose.Share(w.alice, evs[0].ID.String(), sharestore.NewLink{TokenHash: []byte("h"), TokenSeed: []byte("seed"), Title: "big"})); !errors.Is(err, share.ErrTooLarge) {
		t.Fatalf("share = %v", err)
	}
	n, err := catalogtest.Read(t, w.d, db.Read[int64](func(q db.Query) (int64, error) {
		var n int64
		err := q.Row(`SELECT count(*) FROM share_links`).Scan(&n)
		return n, err
	}))
	if err != nil || n != 0 {
		t.Fatalf("links = %d, %v", n, err)
	}
}

// ownerStateFails is a query whose read of the owner's rebuild state fails;
// every other statement runs. hits counts the failed reads.
type ownerStateFails struct {
	db.Query
	hits *int
}

func (q ownerStateFails) Row(sql string, args ...any) db.Row {
	if failsOwnerState(sql, q.hits) {
		return failedRow{}
	}
	return q.Query.Row(sql, args...)
}

// ownerStateFailsTx is ownerStateFails in a write transaction, from the
// write of the owner's state on: the correction itself reads and advances it
// (the source revision), and the read after that fails.
type ownerStateFailsTx struct {
	db.Tx
	hits    *int
	written *bool
}

func (t ownerStateFailsTx) Exec(sql string, args ...any) (db.Result, error) {
	res, err := t.Tx.Exec(sql, args...)
	if err == nil && strings.Contains(sql, "event_owner_state") {
		*t.written = true
	}
	return res, err
}

func (t ownerStateFailsTx) Row(sql string, args ...any) db.Row {
	if *t.written && failsOwnerState(sql, t.hits) {
		return failedRow{}
	}
	return t.Tx.Row(sql, args...)
}

var errStateUnreadable = errors.New("event_owner_state is unreadable")

func failsOwnerState(sql string, hits *int) bool {
	if strings.HasPrefix(sql, "SELECT") && strings.Contains(sql, "FROM event_owner_state") {
		*hits++
		return true
	}
	return false
}

type failedRow struct{}

func (failedRow) Scan(...any) error { return errStateUnreadable }

// An owner state that cannot be read is no pending rebuild: GET /events/{id}
// answers the Event and a PATCH commits, as the old PendingRebuild swallowed
// the error (legacy: commands.go:266-276; events.go:310, :418).
func TestUnreadableOwnerStateIsNotPending(t *testing.T) {
	r := newRoutes(t)
	w := r.p.w
	r.p.changed()
	if d, err := read(t, r, compose.Read(r.scope, w.alice, r.first, "")); err != nil || !d.Pending {
		t.Fatalf("pending read = %+v, %v", d, err)
	}
	hits := 0
	d, err := read(t, r, db.Read[compose.Detail](func(q db.Query) (compose.Detail, error) {
		return compose.Read(r.scope, w.alice, r.first, "")(ownerStateFails{Query: q, hits: &hits})
	}))
	if err != nil || d.Pending || d.Event != r.first || hits == 0 {
		t.Fatalf("read with an unreadable state = %+v, %v (%d failed reads)", d, err, hits)
	}
	hits = 0
	title := "Kept"
	m, err := write(t, r, db.Write[compose.Mutation](func(tx db.Tx) (compose.Mutation, error) {
		written := false
		return compose.Patch(r.scope, w.alice, r.first.String(), event.Patch{Title: &title})(ownerStateFailsTx{Tx: tx, hits: &hits, written: &written})
	}))
	if err != nil || m.Pending || !m.Found || hits == 0 {
		t.Fatalf("patch with an unreadable state = %+v, %v (%d failed reads)", m, err, hits)
	}
	if d, err := read(t, r, compose.Read(r.scope, w.alice, r.first, "")); err != nil || d.TitleOverride == nil || *d.TitleOverride != title {
		t.Fatalf("the patch did not commit: %+v, %v", d, err)
	}
}

// Three Assets in two events of alice's, each in several albums, one album of
// bob's beside them: one relation per album of hers, its distinct members, by
// album id (legacy: ForEvent, relations.go:68-76).
func TestEventAlbumRelationsCountAndOrder(t *testing.T) {
	r := newRoutes(t)
	w := r.p.w
	if _, err := write(t, r, compose.Merge(r.scope, w.alice, []string{r.first.String(), r.second.String()}, r.first.String())); err != nil {
		t.Fatal(err)
	}
	// the albums in creation order (ascending ids) and their Assets
	sets := [][]id.ID{
		{r.c.Asset},
		{r.a.Asset, r.b.Asset, r.c.Asset},
		{r.b.Asset},
		{r.a.Asset, r.c.Asset},
	}
	want := []int64{1, 3, 1, 2}
	var albums []int64
	for i, assets := range sets {
		al, err := write(t, r, albumstore.Albums{}.Create(r.scope, album.NewAlbum{Name: "album-" + strconv.Itoa(len(sets)-i)}))
		if err != nil {
			t.Fatal(err)
		}
		for j, a := range assets {
			if _, err := write(t, r, albumstore.Albums{}.Add(r.scope, al.ID, a, int64(j))); err != nil {
				t.Fatal(err)
			}
		}
		albums = append(albums, int64(al.ID))
	}
	bobs, err := write(t, r, albumstore.Albums{}.Create(owner.Of(w.bob), album.NewAlbum{Name: "bob's"}))
	if err != nil {
		t.Fatal(err)
	}
	for j, a := range []id.ID{r.a.Asset, r.b.Asset} {
		if _, err := write(t, r, albumstore.Albums{}.Add(owner.Of(w.bob), bobs.ID, a, int64(j))); err != nil {
			t.Fatal(err)
		}
	}
	rel, err := read(t, r, compose.EventRelations(r.scope, w.alice, r.first))
	if err != nil || len(rel.Relations) != len(sets) {
		t.Fatalf("relations = %+v, %v", rel, err)
	}
	for i, got := range rel.Relations {
		if got.Relation != "represented_in" || got.To != (compose.Ref{Kind: "album", ID: strconv.FormatInt(albums[i], 10)}) ||
			got.Count != want[i] || got.Fact != compose.FactDistinctMedia || got.Origin != "album_membership" {
			t.Errorf("relation %d = %+v, want album %d with %d", i, got, albums[i], want[i])
		}
	}
}

// The people of an Event and of a Person over face data: P1 has faces on a
// and b, P2 on b and c, and bob's own person is none of hers (legacy: ForEvent, relations.go:59-67; ForPerson,
// relations.go:120-167).
func TestPersonRelations(t *testing.T) {
	r := newRoutes(t)
	w := r.p.w
	w.locate(r.a, 48.8584, 2.2945)
	al, err := write(t, r, albumstore.Albums{}.Create(r.scope, album.NewAlbum{Name: "trip"}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := write(t, r, albumstore.Albums{}.Add(r.scope, al.ID, r.a.Asset, 0)); err != nil {
		t.Fatal(err)
	}
	box := func(x float32) people.Box { return people.Box{X1: x, Y1: 0.1, X2: x + 0.2, Y2: 0.3} }
	nf := func(x float32) peoplestore.NewFace {
		return peoplestore.NewFace{Box: box(x), Confidence: 0.9, Embedding: db.Vector{1, 0, 0, 0},
			Crop: people.Crop{Fence: "fence", Version: "1", Name: "0-abc.webp"}}
	}
	detect := func(a assetstoretest.Inserted, n int) []people.FaceID {
		fs := make([]peoplestore.NewFace, n)
		for i := range fs {
			fs[i] = nf(0.1 + 0.4*float32(i))
		}
		res, err := write(t, r, peoplestore.Faces{}.Replace(owner.System(), a.Asset, peoplestore.FaceResult{
			Model: "m", Space: "space", Repository: w.repo[w.alice], Faces: fs}))
		if err != nil || len(res.Faces) != n {
			t.Fatalf("detect: %+v, %v", res, err)
		}
		return res.Faces
	}
	fa, fb, fc := detect(r.a, 1), detect(r.b, 2), detect(r.c, 1)
	person := func(user owner.UserID, fs ...people.FaceID) people.ClusterID {
		c, err := write(t, r, peoplestore.Clusters{}.Create(owner.System(), user, fs[0], 0.9))
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range fs {
			if _, err := write(t, r, peoplestore.Members{}.Assign(owner.System(), c, f, 0.9)); err != nil {
				t.Fatal(err)
			}
		}
		return c
	}
	p1 := person(w.alice, fa[0], fb[0])
	p2 := person(w.alice, fb[1], fc[0])
	// bob's person, on a face of his own photo taken in first's minute: a
	// cluster of bob's on alice's face is no state people/store writes
	// (ErrCrossOwner), so the owner filter is held by his own data
	bobs := w.add(w.bob, "bob.jpg", asset.Photo, day)
	res, err := write(t, r, peoplestore.Faces{}.Replace(owner.System(), bobs.Asset, peoplestore.FaceResult{
		Model: "m", Space: "space", Repository: w.repo[w.bob], Faces: []peoplestore.NewFace{nf(0.1)}}))
	if err != nil {
		t.Fatal(err)
	}
	bob := person(w.bob, res.Faces[0])
	ps := func(c people.ClusterID) string { return strconv.FormatInt(int64(c), 10) }

	rel, err := read(t, r, compose.EventRelations(r.scope, w.alice, r.first))
	if err != nil {
		t.Fatal(err)
	}
	type row struct {
		relation, kind, id string
		count              int64
	}
	var got []row
	for _, x := range rel.Relations {
		got = append(got, row{x.Relation, x.To.Kind, x.To.ID, x.Count})
	}
	if len(got) != 4 || got[0] != (row{"contains_person", "person", ps(p1), 2}) || got[1] != (row{"contains_person", "person", ps(p2), 1}) ||
		got[2] != (row{"represented_in", "album", strconv.FormatInt(int64(al.ID), 10), 1}) || got[3].relation != "occurred_at" {
		t.Fatalf("event relations = %+v", got)
	}
	if x := rel.Relations[0]; x.Origin != "face_assignment" || x.Fact != compose.FactDistinctMedia {
		t.Errorf("person relation = %+v", x)
	}

	personRows := func(c people.ClusterID) []row {
		t.Helper()
		rel, err := read(t, r, compose.PersonRelations(r.scope, w.alice, int64(c)))
		if err != nil {
			t.Fatal(err)
		}
		var out []row
		for _, x := range rel.Relations {
			if x.From != (compose.Ref{Kind: "person", ID: ps(c)}) {
				t.Errorf("from = %+v", x.From)
			}
			switch x.Relation {
			case "appears_in":
				if x.Origin != "face_assignment" || x.Fact != compose.FactDistinctMedia {
					t.Errorf("appears_in = %+v", x)
				}
			case "co_occurs_with":
				if x.Origin != "shared_event" || x.Fact != compose.FactSharedEvents {
					t.Errorf("co_occurs_with = %+v", x)
				}
			}
			out = append(out, row{x.Relation, x.To.Kind, x.To.ID, x.Count})
		}
		return out
	}
	want := []row{
		{"appears_in", "event", r.second.String(), 1},
		{"appears_in", "event", r.first.String(), 1},
		{"co_occurs_with", "person", ps(p1), 1},
	}
	if got := personRows(p2); !equalRows(got, want) {
		t.Fatalf("P2 = %+v, want %+v", got, want)
	}
	// bob's person is not alice's
	if _, err := read(t, r, compose.PersonRelations(r.scope, w.alice, int64(bob))); !errors.Is(err, event.ErrNotFound) {
		t.Fatalf("bob's person as alice = %v", err)
	}
	// second is redirected into first: it drops out, and P2's members count
	// once in the survivor
	if _, err := write(t, r, compose.Merge(r.scope, w.alice, []string{r.first.String(), r.second.String()}, r.first.String())); err != nil {
		t.Fatal(err)
	}
	want = []row{
		{"appears_in", "event", r.first.String(), 2},
		{"co_occurs_with", "person", ps(p1), 1},
	}
	if got := personRows(p2); !equalRows(got, want) {
		t.Fatalf("P2 after the merge = %+v, want %+v", got, want)
	}
}

func equalRows[T comparable](a, b []T) bool {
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
