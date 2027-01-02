package ops_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/browse"
	"lumilio.dev/server/internal/browse/ops"
	"lumilio.dev/server/internal/browse/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/place"
)

// fake scripts what the store answers and records what the operations asked.
type fake struct {
	page      store.ItemsPage
	media     []store.MediaItem
	rows      []browse.TimelineRow
	placed    []id.ID
	events    []id.ID
	region    []id.ID
	eventSc   owner.Scope
	eventID   string
	assets    []assetstore.Asset
	mapPage   store.MapPage
	err       error
	itemsErr  error
	calls     []string
	scope     owner.Scope
	placeSc   owner.Scope
	params    browse.Params
	assetSet  []id.ID
	placeRepo *string
	placeKey  place.Key
	rating    int64
	limit     int
	offset    int
	mapQ      store.MapQuery
	tagQ      store.TagQuery
	parent    string
	repo      *string
	folderID  id.ID
	folder    string
	start     time.Time
	end       time.Time
	cameraLim int64
}

func (f *fake) rec(name string, sc owner.Scope) { f.calls, f.scope = append(f.calls, name), sc }

func (f *fake) Items(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, p browse.Params, assets []id.ID) (store.ItemsPage, error) {
	f.rec("items", sc)
	f.params, f.assetSet = p, assets
	return f.page, f.itemsErr
}

func (f *fake) Media(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, p browse.Params) ([]store.MediaItem, error) {
	f.rec("media", sc)
	f.params = p
	return f.media, f.err
}

func (f *fake) Timeline(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, p browse.Params, assets []id.ID) ([]browse.TimelineRow, error) {
	f.rec("timeline", sc)
	f.params, f.assetSet = p, assets
	return f.rows, f.err
}

func (f *fake) PlaceAssets(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, repository *string, key place.Key) ([]id.ID, error) {
	f.rec("place", sc)
	f.placeSc = sc
	f.placeRepo, f.placeKey = repository, key
	return f.placed, f.err
}

func (f *fake) RegionAssets(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, _ string) ([]id.ID, error) {
	f.rec("region", sc)
	return f.region, f.err
}

func (f *fake) EventAssets(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, event string) ([]id.ID, error) {
	f.rec("event", sc)
	f.eventSc, f.eventID = sc, event
	return f.events, f.err
}

func (f *fake) Rated(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, rating int64, limit, offset int) ([]assetstore.Asset, error) {
	f.rec("rated", sc)
	f.rating, f.limit, f.offset = rating, limit, offset
	return f.assets, f.err
}

func (f *fake) Liked(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, limit, offset int) ([]assetstore.Asset, error) {
	f.rec("liked", sc)
	f.limit, f.offset = limit, offset
	return f.assets, f.err
}

func (f *fake) MapPoints(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, q store.MapQuery) (store.MapPage, error) {
	f.rec("map", sc)
	f.mapQ = q
	return f.mapPage, f.err
}

func (f *fake) TagSummaries(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, q store.TagQuery) ([]store.TagSummary, error) {
	f.rec("tags", sc)
	f.tagQ = q
	return nil, f.err
}

func (f *fake) Folders(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, repository *string, parent string) ([]store.Folder, error) {
	f.rec("folders", sc)
	f.repo, f.parent = repository, parent
	return nil, f.err
}

func (f *fake) FolderSummary(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, repository id.ID, folder string) (store.Folder, error) {
	f.rec("folder", sc)
	f.folderID, f.folder = repository, folder
	return store.Folder{}, f.err
}

func (f *fake) FilterOptions(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope) (store.FilterOptions, error) {
	f.rec("options", sc)
	return store.FilterOptions{}, f.err
}

func (f *fake) FocalLengths(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, repository *string) ([]store.FocalLength, error) {
	f.rec("focal", sc)
	f.repo = repository
	return nil, f.err
}

func (f *fake) CameraLenses(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, repository *string, limit int64) ([]store.CameraLens, error) {
	f.rec("lenses", sc)
	f.repo, f.cameraLim = repository, limit
	return nil, f.err
}

func (f *fake) Hourly(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, repository *string) ([]store.TimeBucket, error) {
	f.rec("hourly", sc)
	return nil, f.err
}

func (f *fake) Monthly(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, repository *string) ([]store.TimeBucket, error) {
	f.rec("monthly", sc)
	return nil, f.err
}

func (f *fake) DailyActivity(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, repository *string, start, end time.Time) ([]store.DayActivity, error) {
	f.rec("daily", sc)
	f.repo, f.start, f.end = repository, start, end
	return nil, f.err
}

func (f *fake) AvailableYears(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, repository *string) ([]browse.YearCount, error) {
	f.rec("years", sc)
	return nil, f.err
}

var (
	clk = clock.NewFake(time.Date(2026, 5, 17, 10, 0, 0, 0, time.UTC))
	dl  = wait.ReadSnapshot.Start(clk)
	now = time.Date(2026, 5, 17, 10, 0, 0, 0, time.UTC)
)

func code(t *testing.T, err error) problem.Code {
	t.Helper()
	var r problem.Refusal
	if !errors.As(err, &r) {
		t.Fatalf("not a refusal: %v", err)
	}
	return r.Code
}

func str(s string) *string { return &s }

func TestListPassesTheParametersAndTheScope(t *testing.T) {
	f := &fake{page: store.ItemsPage{TotalVisible: 3}}
	s := ops.New(ops.Config{Catalog: f})
	repo := "550E8400-E29B-41D4-A716-446655440000"
	sc := owner.Of(7)
	got, err := s.List(nil, dl, sc, browse.Request{
		Query: "x", StackMode: "EXPANDED", SortBy: "recently_added", Limit: 20,
		Filter: browse.Filter{RepositoryID: &repo, Type: str("PHOTO")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Page.TotalVisible != 3 || got.StackMode != "expanded" {
		t.Errorf("result = %+v", got)
	}
	if f.scope != sc || f.params.Query != "x" || f.params.SortBy != browse.SortRecentlyAdded || f.params.StackMode != "expanded" || *f.params.AssetType != "PHOTO" {
		t.Errorf("asked = %v %+v", f.scope, f.params)
	}
	if f.params.Repository == nil || *f.params.Repository != "550e8400-e29b-41d4-a716-446655440000" {
		t.Errorf("the Repository is not in its canonical text: %v", f.params.Repository)
	}
	// An unknown mode collapses.
	if got, _ := s.List(nil, dl, sc, browse.Request{StackMode: ""}); got.StackMode != browse.StackCollapsed {
		t.Errorf("default stack mode = %q", got.StackMode)
	}
}

func TestListRefusals(t *testing.T) {
	f := &fake{}
	s := ops.New(ops.Config{Catalog: f})
	sc := owner.Everyone()
	for name, req := range map[string]browse.Request{
		"search type":    {SearchType: "psychic"},
		"sort":           {SortBy: "random"},
		"stack mode":     {StackMode: "pile"},
		"composition":    {Filter: browse.Filter{Composition: str("panorama")}},
		"unstacked kind": {Filter: browse.Filter{StackMembership: str("unstacked"), StackKinds: []string{"burst"}}},
	} {
		if _, err := s.List(nil, dl, sc, req); err == nil || code(t, err) != problem.AboutBadRequest {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := s.Timeline(nil, dl, sc, req); err == nil || code(t, err) != problem.AboutBadRequest {
			t.Errorf("timeline %s: %v", name, err)
		}
	}
	if len(f.calls) != 0 {
		t.Errorf("a refused request reached the catalog: %v", f.calls)
	}
	// A Repository that is not a UUID (a padded one too), and a place key that
	// is not one, are bad requests.
	for name, req := range map[string]browse.Request{
		"repository": {Filter: browse.Filter{RepositoryID: str("primary")}},
		"padded":     {Filter: browse.Filter{RepositoryID: str(" 550e8400-e29b-41d4-a716-446655440000")}},
		"place_key":  {Filter: browse.Filter{PlaceKey: str("%%%")}},
	} {
		if _, err := s.List(nil, dl, sc, req); code(t, err) != problem.AboutBadRequest {
			t.Errorf("list %s: %v", name, err)
		}
		if _, err := s.Timeline(nil, dl, sc, req); code(t, err) != problem.AboutBadRequest {
			t.Errorf("timeline %s: %v", name, err)
		}
	}
	if _, err := s.Featured(nil, dl, sc, ops.FeaturedInput{Repository: "nope"}, time.Unix(0, 0)); code(t, err) != problem.AboutBadRequest {
		t.Errorf("featured: %v", err)
	}
	if len(f.calls) != 0 {
		t.Errorf("a refused request reached the catalog: %v", f.calls)
	}
	// Only the empty Repository is none: a blank one is not a UUID.
	if _, err := s.List(nil, dl, sc, browse.Request{Filter: browse.Filter{RepositoryID: str("  ")}}); code(t, err) != problem.AboutBadRequest {
		t.Errorf("blank repository: %v", err)
	}
	if len(f.calls) != 0 {
		t.Errorf("a refused request reached the catalog: %v", f.calls)
	}
	if _, err := s.List(nil, dl, sc, browse.Request{Filter: browse.Filter{RepositoryID: str("")}}); err != nil || f.params.Repository != nil {
		t.Errorf("empty repository: %v %v", err, f.params.Repository)
	}
}

func TestListResolvesAPlaceToItsAssets(t *testing.T) {
	a, b := id.Nth(1), id.Nth(2)
	f := &fake{placed: []id.ID{a, b}}
	s := ops.New(ops.Config{Catalog: f})
	key := place.EncodeKey("Paris", "Ile-de-France", "France")
	repo := id.Nth(9).String()
	owner7 := int64(7)
	if _, err := s.List(nil, dl, owner.Everyone(), browse.Request{Filter: browse.Filter{PlaceKey: &key, RepositoryID: &repo, OwnerID: &owner7}}); err != nil {
		t.Fatal(err)
	}
	calls(t, f, "place", "items")
	if f.placeKey != (place.Key{Name: "paris", Region: "ile-de-france", Country: "france"}) || f.placeRepo == nil || *f.placeRepo != repo {
		t.Errorf("place = %+v %v", f.placeKey, f.placeRepo)
	}
	if len(f.assetSet) != 2 || f.assetSet[0] != a {
		t.Errorf("asset set = %v", f.assetSet)
	}
	// The scope of the place read: one user's for a user, the owner a request names for Everyone, Everyone for none.
	scopes := map[string]struct {
		sc    owner.Scope
		owner *int64
		want  owner.Scope
	}{
		"user":              {owner.Of(3), &owner7, owner.Of(3)},
		"everyone, named":   {owner.Everyone(), &owner7, owner.Of(7)},
		"everyone, unnamed": {owner.Everyone(), nil, owner.Everyone()},
	}
	for name, c := range scopes {
		f.calls = nil
		if _, err := s.Timeline(nil, dl, c.sc, browse.Request{Filter: browse.Filter{PlaceKey: &key, OwnerID: c.owner}}); err != nil {
			t.Fatal(err)
		}
		if f.placeSc != c.want {
			t.Errorf("%s: the place was read in %v, want %v", name, f.placeSc, c.want)
		}
		if f.scope != c.sc {
			t.Errorf("%s: the timeline was read in %v, want %v", name, f.scope, c.sc)
		}
	}
}

// calls compares the exact sequence of reads the catalog saw, and clears it.
func calls(t *testing.T, f *fake, want ...string) {
	t.Helper()
	if !slices.Equal(f.calls, want) {
		t.Fatalf("calls = %v, want %v", f.calls, want)
	}
	f.calls = nil
}

func ids(ns ...uint64) []id.ID {
	out := make([]id.ID, 0, len(ns))
	for _, n := range ns {
		out = append(out, id.Nth(n))
	}
	return out
}

func TestEventFilterNeedsAnOwner(t *testing.T) {
	f := &fake{}
	s := ops.New(ops.Config{Catalog: f})
	req := browse.Request{Filter: browse.Filter{EventID: str("550e8400-e29b-41d4-a716-446655440000")}}
	// Everyone with no owner named: refused, untyped, nothing read.
	_, err := s.List(nil, dl, owner.Everyone(), req)
	if code(t, err) != problem.BrowseEventFilterNoOwner || !errors.Is(err, browse.ErrEventNoOwner) {
		t.Errorf("list: %v", err)
	}
	_, err = s.Timeline(nil, dl, owner.Everyone(), req)
	if code(t, err) != problem.BrowseEventFilterNoOwner {
		t.Errorf("timeline: %v", err)
	}
	calls(t, f)
	// With filter.owner_id 7 it reads in Of(7), with the id as sent.
	seven := int64(7)
	req.Filter.OwnerID = &seven
	if _, err := s.List(nil, dl, owner.Everyone(), req); err != nil {
		t.Fatal(err)
	}
	calls(t, f, "event", "items")
	if f.eventSc != owner.Of(7) || f.scope != owner.Everyone() || f.eventID != *req.Filter.EventID {
		t.Errorf("event read in %v as %q, items in %v", f.eventSc, f.eventID, f.scope)
	}
	// Signed in: the caller's own, whatever the request names, the id untrimmed.
	padded := " 550E8400 "
	req.Filter.EventID = &padded
	if _, err := s.Timeline(nil, dl, owner.Of(1), req); err != nil {
		t.Fatal(err)
	}
	calls(t, f, "event", "timeline")
	if f.eventSc != owner.Of(1) || f.eventID != padded {
		t.Errorf("event read in %v as %q", f.eventSc, f.eventID)
	}
	// An unreadable scope reads the empty set in the store: the list is still read.
	// A blank Event is a plain list, and so is an administrator's.
	req.Filter.EventID, req.Filter.OwnerID = str("  "), nil
	if _, err := s.List(nil, dl, owner.Everyone(), req); err != nil {
		t.Fatal(err)
	}
	calls(t, f, "items")
}

func TestEventSetIsAMembershipFilter(t *testing.T) {
	f := &fake{events: ids(3, 1, 2)}
	s := ops.New(ops.Config{Catalog: f})
	sc := owner.Of(1)
	if _, err := s.List(nil, dl, sc, browse.Request{SortBy: "recently_added", Filter: browse.Filter{EventID: str("e")}}); err != nil {
		t.Fatal(err)
	}
	calls(t, f, "event", "items")
	if !slices.Equal(f.assetSet, ids(3, 1, 2)) || f.params.SortBy != browse.SortRecentlyAdded {
		t.Errorf("set %v sort %q", f.assetSet, f.params.SortBy)
	}
	// With a place: the Event's ids that the place also holds, in the Event's order.
	key := place.EncodeKey("Paris", "", "France")
	f.placed = ids(2, 3, 9)
	req := browse.Request{Filter: browse.Filter{EventID: str("e"), PlaceKey: &key}}
	if _, err := s.Timeline(nil, dl, sc, req); err != nil {
		t.Fatal(err)
	}
	calls(t, f, "event", "place", "timeline")
	if !slices.Equal(f.assetSet, ids(3, 2)) {
		t.Errorf("intersection = %v", f.assetSet)
	}
	// Disjoint from the place, and an unknown Event with a place: the empty
	// intersection, never the place's set (amendment 544;
	// TestNamedSetsStayApartFromNoSet has the cases).
	f.placed = ids(8, 9)
	if _, err := s.List(nil, dl, sc, req); err != nil {
		t.Fatal(err)
	}
	calls(t, f, "event", "place", "items")
	if f.assetSet == nil || len(f.assetSet) != 0 {
		t.Errorf("disjoint set = %#v, want the empty set", f.assetSet)
	}
	f.events = nil
	if _, err := s.List(nil, dl, sc, req); err != nil {
		t.Fatal(err)
	}
	calls(t, f, "event", "place", "items")
	if f.assetSet == nil || len(f.assetSet) != 0 {
		t.Errorf("empty Event with a place = %#v, want the empty set", f.assetSet)
	}
	f.placed = nil
	if _, err := s.List(nil, dl, sc, browse.Request{Filter: browse.Filter{EventID: str("e")}}); err != nil {
		t.Fatal(err)
	}
	calls(t, f, "event", "items")
	if f.assetSet == nil || len(f.assetSet) != 0 {
		t.Errorf("unknown Event = %#v, want the empty set", f.assetSet)
	}
	// A failed read is not an empty set.
	f.err = errors.New("boom")
	if _, err := s.List(nil, dl, sc, browse.Request{Filter: browse.Filter{EventID: str("e")}}); err == nil {
		t.Error("a failed Event read was swallowed")
	}
	calls(t, f, "event")
}

// set names what a read was handed: no filter (nil) or a named set.
func set(v []id.ID) string {
	if v == nil {
		return "nil"
	}
	return fmt.Sprintf("%v", v)
}

// TestNamedSetsStayApartFromNoSet: the set is nil only when no Event,
// place or region is named; a named set that holds nothing is non-nil and empty,
// and an empty Event with a place is the empty intersection, never the place's
// set. The list, the timeline and a registered Semantic each get the set as
// resolved (DESIGN 6.3 "The set", amendment 544).
func TestNamedSetsStayApartFromNoSet(t *testing.T) {
	key := place.EncodeKey("Paris", "", "France")
	none := []id.ID{}
	cases := map[string]struct {
		event  *string
		place  *string
		events []id.ID
		placed []id.ID
		region []id.ID // nil: the request names none
		want   []id.ID
	}{
		"neither":                 {want: nil},
		"blank Event":             {event: str("  "), want: nil},
		"empty Event with place":  {event: str("e"), place: &key, events: nil, placed: ids(8, 9), want: none},
		"Event disjoint of place": {event: str("e"), place: &key, events: ids(1, 2), placed: ids(8, 9), want: none},
		"Event within place":      {event: str("e"), place: &key, events: ids(2, 1), placed: ids(1, 2, 3), want: ids(2, 1)},
		"empty Event alone":       {event: str("e"), events: nil, want: none},
		"Event read as empty":     {event: str("e"), events: []id.ID{}, want: none},
		"empty place alone":       {place: &key, placed: nil, want: none},
		"place alone":             {place: &key, placed: ids(4), want: ids(4)},
		"region alone":            {region: ids(4, 5), want: ids(4, 5)},
		"empty region alone":      {region: none, want: none},
		"place within region":     {place: &key, placed: ids(4, 6), region: ids(4, 5), want: ids(4)},
		"Event with empty place":  {event: str("e"), place: &key, events: ids(1), placed: nil, want: none},
	}
	same := func(got, want []id.ID) bool { return (got == nil) == (want == nil) && slices.Equal(got, want) }
	sentinel := ids(99)
	sc := owner.Of(1)
	for name, c := range cases {
		f := &fake{events: c.events, placed: c.placed, region: c.region}
		s := ops.New(ops.Config{Catalog: f})
		filter := browse.Filter{EventID: c.event, PlaceKey: c.place}
		if c.region != nil {
			filter.RegionID = str("r")
		}

		f.assetSet = sentinel
		if _, err := s.List(nil, dl, sc, browse.Request{Filter: filter}); err != nil {
			t.Fatalf("%s: list: %v", name, err)
		}
		if !same(f.assetSet, c.want) {
			t.Errorf("%s: list handed %s, want %s", name, set(f.assetSet), set(c.want))
		}
		f.assetSet = sentinel
		if _, err := s.Timeline(nil, dl, sc, browse.Request{Filter: filter}); err != nil {
			t.Fatalf("%s: timeline: %v", name, err)
		}
		if !same(f.assetSet, c.want) {
			t.Errorf("%s: timeline handed %s, want %s", name, set(f.assetSet), set(c.want))
		}
		x := &semantic{assets: sentinel}
		if err := s.RegisterSemantic(x); err != nil {
			t.Fatal(err)
		}
		if _, err := s.List(nil, dl, sc, browse.Request{SearchType: "semantic", Query: "a dog", Filter: filter}); err != nil {
			t.Fatalf("%s: semantic: %v", name, err)
		}
		if x.n != 1 || !same(x.assets, c.want) {
			t.Errorf("%s: Semantic handed %s (%d calls), want %s", name, set(x.assets), x.n, set(c.want))
		}
	}
}

// semantic is a registered search.
type semantic struct {
	page   store.ItemsPage
	params browse.Params
	assets []id.ID
	scope  owner.Scope
	n      int
}

func (x *semantic) List(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, p browse.Params, assets []id.ID) (store.ItemsPage, error) {
	x.n++
	x.scope, x.params, x.assets = sc, p, assets
	return x.page, nil
}

func TestSemanticList(t *testing.T) {
	f := &fake{page: store.ItemsPage{TotalVisible: 9}, events: ids(4, 5)}
	s := ops.New(ops.Config{Catalog: f})
	sc := owner.Of(1)
	req := browse.Request{SearchType: "semantic", Query: "a dog", StackMode: "expanded"}
	// Nothing registered: the empty page in the request's stack mode, and nothing read.
	got, err := s.List(nil, dl, sc, req)
	if err != nil || got.Page.Items == nil || len(got.Page.Items) != 0 || got.Page.TotalVisible != 0 || got.Page.TotalMediaItems != 0 || got.Page.TotalFiles != 0 || got.StackMode != "expanded" {
		t.Errorf("unregistered: %+v %v", got, err)
	}
	calls(t, f)
	// The timeline of a semantic search is a filename query; a blank query is a plain list.
	if _, err := s.Timeline(nil, dl, sc, req); err != nil {
		t.Fatal(err)
	}
	if _, err := s.List(nil, dl, sc, browse.Request{SearchType: "semantic", Query: "  "}); err != nil {
		t.Fatal(err)
	}
	calls(t, f, "timeline", "items")

	x := &semantic{page: store.ItemsPage{TotalVisible: 2}}
	if err := s.RegisterSemantic(nil); err == nil {
		t.Error("nil registration accepted")
	}
	if err := s.RegisterSemantic(x); err != nil {
		t.Fatal(err)
	}
	if err := s.RegisterSemantic(&semantic{}); err == nil {
		t.Error("a second registration was accepted")
	}
	req.Filter.EventID = str("e")
	got, err = s.List(nil, dl, sc, req)
	if err != nil || got.Page.TotalVisible != 2 || got.StackMode != "expanded" || x.n != 1 {
		t.Fatalf("registered: %+v %v", got, err)
	}
	calls(t, f, "event")
	if x.scope != sc || x.params.Query != "a dog" || !slices.Equal(x.assets, ids(4, 5)) {
		t.Errorf("handed %v %+v %v", x.scope, x.params, x.assets)
	}
	// The anonymous Event refusal comes before any search.
	if _, err := s.List(nil, dl, owner.Everyone(), req); code(t, err) != problem.BrowseEventFilterNoOwner || x.n != 1 {
		t.Errorf("anonymous event search: %v (%d searches)", err, x.n)
	}
}

func TestTimelineBuckets(t *testing.T) {
	f := &fake{rows: []browse.TimelineRow{
		{SortMicros: time.Date(2025, 12, 31, 20, 0, 0, 0, time.UTC).UnixMicro()},
		{SortMicros: time.Date(2025, 11, 2, 0, 0, 0, 0, time.UTC).UnixMicro()},
		{SortMicros: time.Date(2025, 11, 1, 0, 0, 0, 0, time.UTC).UnixMicro()},
	}}
	s := ops.New(ops.Config{Catalog: f})
	tl, err := s.Timeline(nil, dl, owner.Everyone(), browse.Request{})
	if err != nil {
		t.Fatal(err)
	}
	if tl.TotalVisible != 3 || len(tl.Buckets) != 2 || tl.Buckets[0] != (browse.TimelineBucket{Month: "2025-12", Count: 1, Offset: 0}) || tl.Buckets[1] != (browse.TimelineBucket{Month: "2025-11", Count: 2, Offset: 1}) {
		t.Errorf("timeline = %+v", tl)
	}
	tl, _ = s.Timeline(nil, dl, owner.Everyone(), browse.Request{ViewerTimezone: "Asia/Tokyo", SortBy: "recently_added"})
	if tl.Buckets[0].Month != "2026-01" {
		t.Errorf("the viewer's zone is not used: %+v", tl)
	}
	f.err = errors.New("boom")
	if _, err := s.Timeline(nil, dl, owner.Everyone(), browse.Request{}); err == nil {
		t.Error("a failed read is no timeline")
	}
}

func photoItem(n uint64, taken time.Time) store.MediaItem {
	w, h := int64(4000), int64(3000)
	return store.MediaItem{Primary: assetstore.Asset{ID: id.Nth(n), Type: asset.Photo, Width: &w, Height: &h, TakenTime: &taken, UploadTime: now}}
}

func TestFeatured(t *testing.T) {
	var items []store.MediaItem
	for i := uint64(1); i <= 20; i++ {
		items = append(items, photoItem(i, time.Date(2026, 1, int(i), 9, 0, 0, 0, time.UTC)))
	}
	items = append(items, items[0]) // the same Asset twice counts once
	f := &fake{media: items}
	s := ops.New(ops.Config{Catalog: f})
	sc := owner.Of(4)
	in := ops.FeaturedInput{Count: 5, CandidateLimit: 240, Days: 3650, Seed: " judge ", Repository: ""}
	a, err := s.Featured(nil, dl, sc, in, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Assets) != 5 || a.CandidateCount != 20 || a.Seed != "judge" || !a.GeneratedAt.Equal(now) {
		t.Errorf("featured = %d assets, %d candidates, %q, %v", len(a.Assets), a.CandidateCount, a.Seed, a.GeneratedAt)
	}
	if f.scope != sc || f.params.Limit != 240 || *f.params.AssetType != "PHOTO" || f.params.SearchType != browse.SearchFilename || f.params.Offset != 0 {
		t.Errorf("asked = %v %+v", f.scope, f.params)
	}
	if want := now.AddDate(0, 0, -3650); f.params.DateFrom == nil || !f.params.DateFrom.Equal(want) {
		t.Errorf("date from = %v, want %v", f.params.DateFrom, want)
	}
	b, _ := s.Featured(nil, dl, sc, in, now)
	for i := range a.Assets {
		if a.Assets[i].ID != b.Assets[i].ID {
			t.Fatal("the same seed picked differently")
		}
	}
	// No days is no cut-off; a blank seed is today's date; a Repository is passed on.
	repo := id.Nth(7).String()
	a, _ = s.Featured(nil, dl, sc, ops.FeaturedInput{Count: 2, CandidateLimit: 16, Days: 0, Repository: repo}, now)
	if f.params.DateFrom != nil || a.Seed != "2026-05-17" || f.params.Repository == nil || *f.params.Repository != repo {
		t.Errorf("no days: %+v seed %q", f.params, a.Seed)
	}
	// No candidates: no photos, not null.
	f.media = nil
	a, _ = s.Featured(nil, dl, sc, in, now)
	if a.Assets == nil || len(a.Assets) != 0 || a.CandidateCount != 0 {
		t.Errorf("no candidates = %+v", a)
	}
	if _, err := s.Featured(nil, dl, sc, ops.FeaturedInput{Repository: "nope"}, now); err == nil {
		t.Error("a malformed Repository")
	}
}

func TestRatedAndLikedNeedAUserAndReadInTheRequestsScope(t *testing.T) {
	f := &fake{}
	s := ops.New(ops.Config{Catalog: f})
	req := owner.Of(3)
	if _, err := s.Rated(nil, dl, asset.Caller{}, req, 5, 20, 0); err == nil || code(t, err) != problem.AuthAuthenticationRequired {
		t.Errorf("rated by nobody: %v", err)
	}
	if _, err := s.Liked(nil, dl, asset.Caller{}, req, 20, 0); err == nil || code(t, err) != problem.AuthAuthenticationRequired {
		t.Errorf("liked by nobody: %v", err)
	}
	calls(t, f)
	user := asset.Caller{Signed: true, User: 3}
	admin := asset.Caller{Signed: true, User: 1, Admin: true}
	if _, err := s.Rated(nil, dl, user, req, 4, 7, 9); err != nil {
		t.Fatal(err)
	}
	if f.scope != req || f.rating != 4 || f.limit != 7 || f.offset != 9 {
		t.Errorf("rated = %v %d %d %d", f.scope, f.rating, f.limit, f.offset)
	}
	// The scope is the request's, whoever the caller is: the router's, not ops' own.
	if _, err := s.Liked(nil, dl, admin, owner.System(), 7, 9); err != nil {
		t.Fatal(err)
	}
	if f.scope != owner.System() || f.limit != 7 || f.offset != 9 {
		t.Errorf("liked = %v", f.scope)
	}
	calls(t, f, "rated", "liked")
}

func TestMapPointsViewport(t *testing.T) {
	f := &fake{mapPage: store.MapPage{Total: 2}}
	s := ops.New(ops.Config{Catalog: f})
	one := 1.0
	if _, err := s.MapPoints(nil, dl, owner.Everyone(), store.MapQuery{View: browse.Viewport{South: &one}}); err == nil || code(t, err) != problem.AboutBadRequest {
		t.Errorf("a partial viewport: %v", err)
	}
	if len(f.calls) != 0 {
		t.Errorf("calls = %v", f.calls)
	}
	page, err := s.MapPoints(nil, dl, owner.Everyone(), store.MapQuery{Limit: 10})
	if err != nil || page.Total != 2 || f.mapQ.Limit != 10 {
		t.Errorf("map = %+v %v", page, err)
	}
}

func TestCollections(t *testing.T) {
	f := &fake{}
	s := ops.New(ops.Config{Catalog: f})
	sc := owner.Everyone()
	if _, err := s.TagSummaries(nil, dl, sc, store.TagQuery{Source: str("  manual "), Text: str("   "), Limit: 50}); err != nil {
		t.Fatal(err)
	}
	if f.tagQ.Source == nil || *f.tagQ.Source != "manual" || f.tagQ.Text != nil {
		t.Errorf("tag query = %+v", f.tagQ)
	}
	parent, _, err := s.Folders(nil, dl, sc, nil, `\inbox//2026/`)
	if err != nil || parent != "inbox/2026" || f.parent != "inbox/2026" {
		t.Errorf("folders of %q (%q): %v", f.parent, parent, err)
	}
	repo := id.Nth(5)
	if _, err := s.FolderSummary(nil, dl, sc, " "+repo.String()+" ", "/a//b/"); err != nil || f.folderID != repo || f.folder != "a/b" {
		t.Errorf("folder summary = %v %q %v", f.folderID, f.folder, err)
	}
	if _, err := s.FolderSummary(nil, dl, sc, "nope", ""); err == nil {
		t.Error("a Repository that is not a UUID")
	}
	if _, err := s.FilterOptions(nil, dl, sc); err != nil {
		t.Fatal(err)
	}
}

func TestStats(t *testing.T) {
	f := &fake{}
	s := ops.New(ops.Config{Catalog: f})
	sc := owner.Everyone()
	s.TimeDistribution(nil, dl, sc, nil, false)
	s.TimeDistribution(nil, dl, sc, nil, true)
	if len(f.calls) != 2 || f.calls[0] != "hourly" || f.calls[1] != "monthly" {
		t.Errorf("calls = %v", f.calls)
	}
	// The range is checked before the Repository is read.
	if _, err := s.DailyActivity(nil, dl, sc, browse.HeatmapInput{Year: 2024, StartDate: "2024-01-01"}, "nope", now); err == nil || code(t, err) != problem.AboutBadRequest {
		t.Errorf("range: %v", err)
	}
	if _, err := s.DailyActivity(nil, dl, sc, browse.HeatmapInput{}, "nope", now); code(t, err) != problem.AboutBadRequest {
		t.Errorf("repository: %v", err)
	}
	f.calls = nil
	if _, err := s.DailyActivity(nil, dl, sc, browse.HeatmapInput{Year: 2024}, "", now); err != nil || f.start.Year() != 2024 || f.end.Year() != 2024 || f.repo != nil {
		t.Errorf("daily = %v %v %v", f.start, f.end, err)
	}
	s.CameraLenses(nil, dl, sc, nil, 5)
	if f.cameraLim != 5 {
		t.Errorf("limit = %d", f.cameraLim)
	}
	s.FocalLengths(nil, dl, sc, nil)
	s.AvailableYears(nil, dl, sc, nil)
}
