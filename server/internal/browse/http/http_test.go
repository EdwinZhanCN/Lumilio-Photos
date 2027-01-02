package http

import (
	"encoding/json"
	"errors"
	nethttp "net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/browse"
	"lumilio.dev/server/internal/browse/ops"
	"lumilio.dev/server/internal/browse/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/dto"
	"lumilio.dev/server/internal/httpapi/httpapitest"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
)

var now = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

// The sixteen operations document themselves as the contract does (DESIGN
// 9.1, amendment 483).
func TestFragmentIsTheContracts(t *testing.T) {
	httpapitest.Fragment(t, func(a *httpapi.API) { Register(a, &fakeAPI{}) })
}

// fakeAPI scripts what the operations answer and records what a route asked.
type fakeAPI struct {
	list      ops.ListResult
	timeline  browse.Timeline
	featured  ops.Featured
	assets    []assetstore.Asset
	mapPage   store.MapPage
	tags      []store.TagSummary
	parent    string
	folders   []store.Folder
	folder    store.Folder
	options   store.FilterOptions
	focal     []store.FocalLength
	lenses    []store.CameraLens
	buckets   []store.TimeBucket
	days      []store.DayActivity
	years     []browse.YearCount
	err       error
	calls     []string
	scope     owner.Scope
	who       asset.Caller
	req       browse.Request
	feat      ops.FeaturedInput
	at        time.Time
	rating    int64
	limit     int
	offset    int
	mapQ      store.MapQuery
	tagQ      store.TagQuery
	repo      *string
	path      string
	repoText  string
	monthly   bool
	heat      browse.HeatmapInput
	lensLimit int64
}

func (f *fakeAPI) rec(name string, sc owner.Scope) { f.calls, f.scope = append(f.calls, name), sc }

func (f *fakeAPI) List(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, req browse.Request) (ops.ListResult, error) {
	f.rec("list", sc)
	f.req = req
	return f.list, f.err
}

func (f *fakeAPI) Timeline(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, req browse.Request) (browse.Timeline, error) {
	f.rec("timeline", sc)
	f.req = req
	return f.timeline, f.err
}

func (f *fakeAPI) Featured(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, in ops.FeaturedInput, at time.Time) (ops.Featured, error) {
	f.rec("featured", sc)
	f.feat, f.at = in, at
	return f.featured, f.err
}

func (f *fakeAPI) Rated(_ *catalog.Reader, _ wait.Deadline, who asset.Caller, sc owner.Scope, rating int64, limit, offset int) ([]assetstore.Asset, error) {
	f.calls, f.who, f.scope = append(f.calls, "rated"), who, sc
	f.rating, f.limit, f.offset = rating, limit, offset
	return f.assets, f.err
}

func (f *fakeAPI) Liked(_ *catalog.Reader, _ wait.Deadline, who asset.Caller, sc owner.Scope, limit, offset int) ([]assetstore.Asset, error) {
	f.calls, f.who, f.scope = append(f.calls, "liked"), who, sc
	f.limit, f.offset = limit, offset
	return f.assets, f.err
}

func (f *fakeAPI) MapPoints(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, q store.MapQuery) (store.MapPage, error) {
	f.rec("map", sc)
	f.mapQ = q
	return f.mapPage, f.err
}

func (f *fakeAPI) TagSummaries(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, q store.TagQuery) ([]store.TagSummary, error) {
	f.rec("tags", sc)
	f.tagQ = q
	return f.tags, f.err
}

func (f *fakeAPI) Folders(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, repository *string, parent string) (string, []store.Folder, error) {
	f.rec("folders", sc)
	f.repo, f.path = repository, parent
	return f.parent, f.folders, f.err
}

func (f *fakeAPI) FolderSummary(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, repository, path string) (store.Folder, error) {
	f.rec("folder", sc)
	f.repoText, f.path = repository, path
	return f.folder, f.err
}

func (f *fakeAPI) FilterOptions(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope) (store.FilterOptions, error) {
	f.rec("options", sc)
	return f.options, f.err
}

func (f *fakeAPI) FocalLengths(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, repository *string) ([]store.FocalLength, error) {
	f.rec("focal", sc)
	f.repo = repository
	return f.focal, f.err
}

func (f *fakeAPI) CameraLenses(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, repository *string, limit int64) ([]store.CameraLens, error) {
	f.rec("lenses", sc)
	f.repo, f.lensLimit = repository, limit
	return f.lenses, f.err
}

func (f *fakeAPI) TimeDistribution(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, repository *string, monthly bool) ([]store.TimeBucket, error) {
	f.rec("time", sc)
	f.monthly = monthly
	return f.buckets, f.err
}

func (f *fakeAPI) DailyActivity(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, in browse.HeatmapInput, repository string, at time.Time) ([]store.DayActivity, error) {
	f.rec("daily", sc)
	f.heat, f.repoText, f.at = in, repository, at
	return f.days, f.err
}

func (f *fakeAPI) AvailableYears(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, repository *string) ([]browse.YearCount, error) {
	f.rec("years", sc)
	return f.years, f.err
}

const admin, alice = owner.UserID(1), owner.UserID(2)

func newHandler(t *testing.T, api *fakeAPI) nethttp.Handler {
	t.Helper()
	tokens := map[string]httpapi.Principal{"admin": {User: admin, Admin: true}, "alice": {User: alice}}
	h, err := httpapi.Bind(httpapi.Config{
		Registrations: []httpapi.Registration{func(a *httpapi.API) { Register(a, api) }},
		Deps: httpapi.GateDeps{
			Ready: func(wait.Deadline) (bool, error) { return true, nil },
			Authenticate: func(_ wait.Deadline, token string) (httpapi.Principal, error) {
				p, ok := tokens[token]
				if !ok {
					return httpapi.Principal{}, errors.New("bad token")
				}
				return p, nil
			},
			AgentEnabled: func(wait.Deadline) (bool, error) { return false, nil },
		},
		Origin: httpapi.OriginPolicy{
			Resolve: func(f httpapi.Facts) (httpapi.Origin, error) {
				return httpapi.Origin{TargetOrigin: "http://" + f.Host, BrowserOrigin: "http://" + f.Host}, nil
			},
			Trusted:     func(httpapi.Facts, *httpapi.Origin) error { return nil },
			Normalize:   func(s string) (string, error) { return s, nil },
			CORSAllowed: func(string) bool { return false },
		},
		Clock: clock.NewFake(now), IDs: &id.Sequence{},
	})
	if err != nil {
		t.Fatalf("bind: %v", err)
	}
	return h
}

func do(h nethttp.Handler, method, path, as, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if as != "" {
		r.Header.Set("Authorization", "Bearer "+as)
	}
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("body %q: %v", rec.Body.String(), err)
	}
	return v
}

func photo(n uint64, name string) assetstore.Asset {
	w, h := int64(4000), int64(3000)
	taken, rating, offset := now.Add(-time.Hour), int64(5), int64(120)
	lat, lon := 48.85, 2.35
	return assetstore.Asset{
		ID: id.Nth(n), Owner: alice, ContentID: id.Nth(n + 100), Type: asset.Photo, OriginalFilename: name, MimeType: "image/jpeg",
		Width: &w, Height: &h, UploadTime: now, TakenTime: &taken, CaptureOffsetMinutes: &offset, Lifecycle: asset.LifecycleActive,
		SpecificMetadata: `{"camera_model":"X"}`, Rating: &rating, Liked: true, Status: `{"state":"completed","message":"x"}`,
		GPSLatitude: &lat, GPSLongitude: &lon,
	}
}

func TestRoutesAreTheSixteenOperations(t *testing.T) {
	want := []string{
		"POST /api/v1/assets/list", "POST /api/v1/assets/timeline", "GET /api/v1/assets/featured", "GET /api/v1/assets/map-points",
		"GET /api/v1/assets/rating/{rating}", "GET /api/v1/assets/liked", "GET /api/v1/assets/types", "GET /api/v1/assets/filter-options",
		"GET /api/v1/assets/tag-summaries", "GET /api/v1/assets/folders", "GET /api/v1/assets/folders/summary", "GET /api/v1/stats/focal-length",
		"GET /api/v1/stats/camera-lens", "GET /api/v1/stats/time-distribution", "GET /api/v1/stats/daily-activity", "GET /api/v1/stats/available-years",
	}
	api := httpapi.NewSpecAPI()
	Register(api, &fakeAPI{})
	if err := api.Err(); err != nil {
		t.Fatal(err)
	}
	if got := api.Operations(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("operations = %v, want %v", got, want)
	}
}

// The two POST operations are reads too: their handler is given the caller's
// ReadScope, which only a Read operation carries (DESIGN 9.3).
func TestThePostOperationsAreReads(t *testing.T) {
	for _, path := range []string{"/api/v1/assets/list", "/api/v1/assets/timeline"} {
		api := &fakeAPI{}
		if rec := do(newHandler(t, api), "POST", path, "alice", `{}`); rec.Code != 200 {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
		}
		if api.scope != owner.Of(alice) {
			t.Errorf("%s: scope = %v, want alice's read scope", path, api.scope)
		}
	}
}

func TestListDecodesTheRequestAndEncodesTheItems(t *testing.T) {
	stackID := id.Nth(50)
	cover := store.MediaItem{ID: id.Nth(60), Kind: "photo", Primary: photo(1, "a.jpg"), ComponentCount: 2, HasRAW: true, HasJPEG: true}
	media := store.MediaItem{ID: id.Nth(61), Kind: "video", Primary: photo(2, "b.jpg"), ComponentCount: 1}
	api := &fakeAPI{list: ops.ListResult{StackMode: "collapsed", Page: store.ItemsPage{
		TotalVisible: 2, TotalMediaItems: 3, TotalFiles: 4,
		Items: []store.Item{
			{Stack: &store.Stack{ID: stackID, Kind: "burst", Cover: cover, Members: []store.StackMember{{MediaItem: id.Nth(60), PrimaryAsset: id.Nth(1)}, {MediaItem: id.Nth(62), PrimaryAsset: id.Nth(3)}}, Matched: []store.StackMember{{MediaItem: id.Nth(60), PrimaryAsset: id.Nth(1)}}}},
			{Media: &media},
			{},
		},
	}}}
	h := newHandler(t, api)
	body := `{"query":"sunset","search_type":"semantic","sort_by":"recently_added","viewer_timezone":"Asia/Tokyo","stack_mode":"EXPANDED",
		"pagination":{"limit":500,"offset":-3},
		"filter":{"repository_id":"r","event_id":"e","album_id":7,"type":"PHOTO","types":["VIDEO"],"owner_id":3,
			"media_item":{"composition":"jpeg_raw"},"stack":{"membership":"stacked","kinds":["burst"]},"rating":4,"liked":false,
			"filename":{"mode":"ends_with","value":"jpg"},"date":{"from":"2022-01-20","to":"2022-02-01T10:00:00Z"},
			"lifecycle_state":"trashed","camera_model":"c","lens":"l","location":{"north":1,"south":0,"east":3,"west":2},
			"place_key":"p","region_id":"m","tag_name":"t","tag_source":"s","tag_names":["a","b"],"person_id":9,"folder_path":"f","folder_recursive":false,"colour":"red"}}`
	rec := do(h, "POST", "/api/v1/assets/list", "alice", body)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	req := api.req
	if req.Query != "sunset" || req.SearchType != "semantic" || req.SortBy != "recently_added" || req.ViewerTimezone != "Asia/Tokyo" || req.StackMode != "EXPANDED" || req.Limit != 20 || req.Offset != 0 {
		t.Errorf("request = %+v", req)
	}
	f := req.Filter
	if *f.RepositoryID != "r" || *f.EventID != "e" || *f.AlbumID != 7 || *f.Type != "PHOTO" || f.Types[0] != "VIDEO" || *f.OwnerID != 3 || *f.Composition != "jpeg_raw" ||
		*f.StackMembership != "stacked" || f.StackKinds[0] != "burst" || *f.Rating != 4 || *f.Liked || f.Filename.Operator != "ends_with" || f.Filename.Value != "jpg" ||
		*f.LifecycleState != "trashed" || *f.CameraModel != "c" || *f.Lens != "l" || f.Location.North != 1 || f.Location.West != 2 || *f.PlaceKey != "p" || *f.RegionID != "m" ||
		*f.TagName != "t" || *f.TagSource != "s" || f.TagNames[1] != "b" || *f.PersonID != 9 || *f.FolderPath != "f" || *f.FolderRecursive {
		t.Errorf("filter = %+v", f)
	}
	if f.Date == nil || !f.Date.FromDateOnly || f.Date.ToDateOnly || f.Date.From.Format("2006-01-02") != "2022-01-20" || f.Date.To.Hour() != 10 {
		t.Errorf("date = %+v", f.Date)
	}
	if api.scope != owner.Of(alice) {
		t.Errorf("scope = %v", api.scope)
	}
	out := decode[dto.QueryAssetsResponseDTO](t, rec)
	if out.Limit != 20 || out.Offset != 0 || *out.TotalVisible != 2 || *out.TotalMediaItems != 3 || *out.TotalFiles != 4 || out.StackMode != "collapsed" || len(out.Items) != 2 {
		t.Fatalf("response = %s", rec.Body)
	}
	s := out.Items[0]
	if s.Type != "stack" || s.ID != "stack:"+stackID.String() || s.Stack == nil || s.MediaItem != nil || s.Stack.StackKind != "burst" || len(s.Stack.Members) != 2 || len(s.Stack.MatchedMembers) != 1 {
		t.Errorf("stack row = %+v", s)
	}
	if c := s.Stack.Cover; c.Stack == nil || !c.Stack.StackCover || *c.Stack.StackSize != 2 || c.Stack.StackID != stackID.String() || !c.Composition.HasRAW || c.Composition.ComponentCount != 2 || c.PrimaryAsset.OriginalFilename != "a.jpg" {
		t.Errorf("cover = %+v", c)
	}
	m := out.Items[1]
	if m.Type != "media_item" || m.ID != "media:"+media.ID.String() || m.MediaItem == nil || m.Stack != nil || m.MediaItem.Stack != nil || m.MediaItem.MediaKind != "video" {
		t.Errorf("media row = %+v", m)
	}
	a := m.MediaItem.PrimaryAsset
	if a.AssetID != id.Nth(2).String() || a.OwnerID == nil || *a.OwnerID != int32(alice) || a.Status.State != "completed" || *a.Rating != 5 || !*a.Liked || *a.CaptureOffsetMinutes != 120 ||
		a.LifecycleState != "active" || string(a.Metadata) != `{"camera_model":"X"}` || a.GPSLatitude == nil || *a.Width != 4000 {
		t.Errorf("asset = %+v", a)
	}
	if strings.Contains(rec.Body.String(), "file_size") || strings.Contains(rec.Body.String(), `"hash"`) {
		t.Errorf("the list shows what only the detail shows: %s", rec.Body)
	}
}

func TestListScopeByCaller(t *testing.T) {
	api := &fakeAPI{}
	h := newHandler(t, api)
	for as, want := range map[string]owner.Scope{"alice": owner.Of(alice), "admin": owner.Everyone()} {
		if rec := do(h, "POST", "/api/v1/assets/list", as, `{}`); rec.Code != 200 || api.scope != want {
			t.Errorf("as %q: %d, scope %v, want %v", as, rec.Code, api.scope, want)
		}
	}
}

// An Event-filtered list or timeline is read in the signed-in caller's own
// Assets, an administrator's included (amendment 465); a blank Event is the
// caller's ReadScope. An anonymous caller is refused first (amendment 567:
// TestEveryOwnerReadsNeedACaller).
func TestListScopeWithAnEvent(t *testing.T) {
	api := &fakeAPI{}
	h := newHandler(t, api)
	event := `{"filter":{"event_id":"550e8400-e29b-41d4-a716-446655440000"}}`
	blank := `{"filter":{"event_id":"  "}}`
	for _, route := range []string{"/api/v1/assets/list", "/api/v1/assets/timeline"} {
		for _, c := range []struct {
			as, body string
			want     owner.Scope
		}{
			{"alice", event, owner.Of(alice)},
			{"admin", event, owner.Of(admin)},
			{"admin", `{"filter":{"region_id":"550e8400-e29b-41d4-a716-446655440000"}}`, owner.Of(admin)},
			{"admin", blank, owner.Everyone()},
			{"admin", `{}`, owner.Everyone()},
		} {
			if rec := do(h, "POST", route, c.as, c.body); rec.Code != 200 || api.scope != c.want {
				t.Errorf("%s as %q with %s: %d, scope %v, want %v", route, c.as, c.body, rec.Code, api.scope, c.want)
			}
		}
	}
}

func TestListPageAndEmptyAnswer(t *testing.T) {
	api := &fakeAPI{list: ops.ListResult{StackMode: "expanded"}}
	h := newHandler(t, api)
	for body, want := range map[string][2]int{
		`{}`:                                     {20, 0},
		`{"pagination":{"limit":0}}`:             {20, 0},
		`{"pagination":{"limit":101}}`:           {20, 0},
		`{"pagination":{"limit":100}}`:           {100, 0},
		`{"pagination":{"limit":5,"offset":50}}`: {5, 50},
		`{"pagination":{"limit":3,"offset":-4}}`: {3, 0},
	} {
		rec := do(h, "POST", "/api/v1/assets/list", "admin", body)
		out := decode[dto.QueryAssetsResponseDTO](t, rec)
		if rec.Code != 200 || out.Limit != want[0] || out.Offset != want[1] || api.req.Limit != want[0] || api.req.Offset != want[1] {
			t.Errorf("%s: %d %s", body, rec.Code, rec.Body)
		}
	}
	// An empty page has no items member and still has its totals.
	rec := do(h, "POST", "/api/v1/assets/list", "admin", `{}`)
	if got := rec.Body.String(); strings.Contains(got, `"items"`) || !strings.Contains(got, `"total_visible":0`) || !strings.Contains(got, `"stack_mode":"expanded"`) {
		t.Errorf("empty = %s", got)
	}
}

// The body of a list is not checked against the contract: what the handler's
// decoding refuses, it refuses; a value outside an enum is the service's.
func TestListBody(t *testing.T) {
	api := &fakeAPI{}
	h := newHandler(t, api)
	for name, body := range map[string]string{
		"date not a date":         `{"filter":{"date":{"from":"last tuesday"}}}`,
		"date of the wrong type":  `{"filter":{"date":{"from":5}}}`,
		"limit of the wrong type": `{"pagination":{"limit":"many"}}`,
		"album of the wrong type": `{"filter":{"album_id":"x"}}`,
		"no body":                 ``,
		"not json":                `{nope`,
	} {
		if rec := do(h, "POST", "/api/v1/assets/list", "admin", body); rec.Code != 400 {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if len(api.calls) != 0 {
		t.Fatalf("a refused body reached the operations: %v", api.calls)
	}
	for name, body := range map[string]string{
		"unknown search type": `{"search_type":"psychic"}`,
		"unknown type":        `{"filter":{"type":"DOCUMENT"}}`,
		"unknown member":      `{"filter":{"colour":"red"}}`,
		"null members":        `{"filter":{"date":null,"filename":null},"pagination":null}`,
		"blank date bound":    `{"filter":{"date":{"from":"","to":null}}}`,
	} {
		if rec := do(h, "POST", "/api/v1/assets/list", "admin", body); rec.Code != 200 {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	// A refusal of the operations is its Problem.
	api.err = problem.Refuse(problem.AboutBadRequest, errors.New("invalid search type"))
	if rec := do(h, "POST", "/api/v1/assets/list", "admin", `{}`); rec.Code != 400 {
		t.Errorf("refusal: %d", rec.Code)
	}
	api.err = errors.New("boom")
	if rec := do(h, "POST", "/api/v1/assets/list", "admin", `{}`); rec.Code != 500 {
		t.Errorf("failure: %d", rec.Code)
	}
}

func TestTimeline(t *testing.T) {
	api := &fakeAPI{timeline: browse.Timeline{TotalVisible: 3, Buckets: []browse.TimelineBucket{{Month: "2025-12", Count: 1, Offset: 0}, {Month: "2025-11", Count: 2, Offset: 1}}}}
	h := newHandler(t, api)
	rec := do(h, "POST", "/api/v1/assets/timeline", "alice", `{"sort_by":"recently_added","viewer_timezone":"Asia/Tokyo","filter":{"type":"PHOTO"},"stack_mode":"expanded"}`)
	out := decode[AssetTimelineResponseDTO](t, rec)
	if rec.Code != 200 || out.TotalVisible != 3 || len(out.Buckets) != 2 || out.Buckets[1] != (AssetTimelineBucketDTO{Month: "2025-11", Count: 2, Offset: 1}) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if api.scope != owner.Of(alice) || api.req.SortBy != "recently_added" || api.req.ViewerTimezone != "Asia/Tokyo" || *api.req.Filter.Type != "PHOTO" || api.req.StackMode != "expanded" {
		t.Errorf("asked = %v %+v", api.scope, api.req)
	}
	api.timeline = browse.Timeline{}
	if rec := do(h, "POST", "/api/v1/assets/timeline", "admin", `{}`); rec.Body.String() != "{\"buckets\":[],\"total_visible\":0}\n" || api.scope != owner.Everyone() {
		t.Errorf("empty = %q scope %v", rec.Body.String(), api.scope)
	}
	if rec := do(h, "POST", "/api/v1/assets/timeline", "alice", `{"filter":{"date":{"from":"x"}}}`); rec.Code != 400 {
		t.Errorf("a bad date: %d", rec.Code)
	}
}

func TestFeatured(t *testing.T) {
	api := &fakeAPI{featured: ops.Featured{Assets: []assetstore.Asset{photo(1, "a.jpg")}, CandidateCount: 12, Seed: "s", GeneratedAt: now}}
	h := newHandler(t, api)
	rec := do(h, "GET", "/api/v1/assets/featured", "alice", "")
	out := decode[FeaturedAssetsResponseDTO](t, rec)
	if rec.Code != 200 || out.Count != 1 || out.CandidateCount != 12 || out.Seed != "s" || out.Strategy != "weighted_aes_v1" || !out.GeneratedAtTime.Equal(now) || len(out.Assets) != 1 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if want := (ops.FeaturedInput{Count: 8, CandidateLimit: 240, Days: 3650}); api.feat != want || !api.at.Equal(now) || api.scope != owner.Of(alice) {
		t.Errorf("asked = %+v at %v in %v", api.feat, api.at, api.scope)
	}
	repo := id.Nth(40).String()
	do(h, "GET", "/api/v1/assets/featured?count=3&candidate_limit=20&days=0&seed=x&repository_id="+repo, "admin", "")
	if want := (ops.FeaturedInput{Count: 3, CandidateLimit: 20, Days: 0, Seed: "x", Repository: repo}); api.feat != want {
		t.Errorf("asked = %+v", api.feat)
	}
	for _, bad := range []string{"count=25", "count=0", "candidate_limit=15", "candidate_limit=1001", "days=-1", "days=36501", "repository_id=nope", "count=x"} {
		if rec := do(h, "GET", "/api/v1/assets/featured?"+bad, "alice", ""); rec.Code != 400 {
			t.Errorf("%s: %d", bad, rec.Code)
		}
	}
	api.featured = ops.Featured{}
	if rec := do(h, "GET", "/api/v1/assets/featured", "alice", ""); !strings.Contains(rec.Body.String(), `"assets":[]`) {
		t.Errorf("no photos: %s", rec.Body)
	}
}

func TestRatedAndLiked(t *testing.T) {
	api := &fakeAPI{assets: []assetstore.Asset{photo(1, "a.jpg")}}
	h := newHandler(t, api)
	rec := do(h, "GET", "/api/v1/assets/rating/4?limit=0&offset=-3", "alice", "")
	out := decode[AssetListResponseDTO](t, rec)
	if rec.Code != 200 || out.Limit != 20 || out.Offset != 0 || len(out.Assets) != 1 || api.rating != 4 || api.limit != 20 || api.offset != 0 || api.who.User != alice || out.Total != nil || api.scope != owner.Of(alice) {
		t.Fatalf("%d %s asked %d %d %d", rec.Code, rec.Body, api.rating, api.limit, api.offset)
	}
	if strings.Contains(rec.Body.String(), `"total"`) {
		t.Errorf("a rated list has no total: %s", rec.Body)
	}
	rec = do(h, "GET", "/api/v1/assets/liked?limit=500&offset=2", "admin", "")
	if out = decode[AssetListResponseDTO](t, rec); rec.Code != 200 || out.Limit != 500 || out.Offset != 2 || !api.who.Admin || api.limit != 500 || !api.scope.IsEveryone() {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	// The operations refuse nobody; the answer is theirs.
	api.err = problem.Refuse(problem.AuthAuthenticationRequired, errors.New("user not found in context"))
	if rec := do(h, "GET", "/api/v1/assets/liked", "", ""); rec.Code != 401 || api.who.Signed {
		t.Errorf("anonymous: %d signed=%v", rec.Code, api.who.Signed)
	}
	api.err = nil
	for _, bad := range []string{"/api/v1/assets/rating/6", "/api/v1/assets/rating/-1", "/api/v1/assets/rating/five", "/api/v1/assets/liked?limit=x"} {
		if rec := do(h, "GET", bad, "alice", ""); rec.Code != 400 {
			t.Errorf("%s: %d", bad, rec.Code)
		}
	}
	api.assets = nil
	if rec := do(h, "GET", "/api/v1/assets/liked", "alice", ""); !strings.Contains(rec.Body.String(), `"assets":[]`) {
		t.Errorf("empty: %s", rec.Body)
	}
}

func TestTypesAndFilterOptions(t *testing.T) {
	api := &fakeAPI{options: store.FilterOptions{CameraModels: []string{"Canon"}}}
	h := newHandler(t, api)
	if rec := do(h, "GET", "/api/v1/assets/types", "", ""); rec.Code != 200 || rec.Body.String() != "{\"types\":[\"PHOTO\",\"VIDEO\",\"AUDIO\"]}\n" {
		t.Errorf("types = %d %q", rec.Code, rec.Body)
	}
	if len(api.calls) != 0 {
		t.Errorf("types read the catalog: %v", api.calls)
	}
	// A user's own cameras, every owner's for an administrator (amendment 567,
	// B3 fixed).
	for as, want := range map[string]owner.Scope{"alice": owner.Of(alice), "admin": owner.Everyone()} {
		rec := do(h, "GET", "/api/v1/assets/filter-options", as, "")
		if rec.Code != 200 || api.scope != want || rec.Body.String() != "{\"camera_models\":[\"Canon\"],\"lenses\":[]}\n" {
			t.Errorf("as %q: %d %q scope %v, want %v", as, rec.Code, rec.Body, api.scope, want)
		}
	}
}

func TestMapPoints(t *testing.T) {
	taken := now.Add(-time.Hour)
	api := &fakeAPI{mapPage: store.MapPage{Total: 7, Points: []store.MapPoint{{Asset: id.Nth(1), OriginalFilename: "a.jpg", UploadTime: now, TakenTime: &taken, Latitude: 48.85, Longitude: 2.35}, {Asset: id.Nth(2), OriginalFilename: "b.jpg", UploadTime: now, Latitude: 1, Longitude: 2}}}}
	h := newHandler(t, api)
	rec := do(h, "GET", "/api/v1/assets/map-points?limit=2&offset=1&south=48&north=49&west=2&east=3", "alice", "")
	out := decode[AssetMapPointListResponseDTO](t, rec)
	if rec.Code != 200 || *out.Total != 7 || out.Limit != 2 || out.Offset != 1 || len(out.Points) != 2 || out.Points[0].GPSLatitude != 48.85 || out.Points[0].TakenTime == nil || out.Points[1].TakenTime != nil {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	v := api.mapQ.View
	if *v.South != 48 || *v.North != 49 || *v.West != 2 || *v.East != 3 || api.mapQ.Limit != 2 || api.mapQ.Offset != 1 || api.scope != owner.Of(alice) {
		t.Errorf("asked = %+v in %v", api.mapQ, api.scope)
	}
	do(h, "GET", "/api/v1/assets/map-points", "admin", "")
	if api.mapQ.Limit != 1000 || api.mapQ.Offset != 0 || api.mapQ.View.South != nil || api.mapQ.View.East != nil || api.mapQ.Repository != nil {
		t.Errorf("defaults = %+v", api.mapQ)
	}
	do(h, "GET", "/api/v1/assets/map-points?south=48&north=49", "admin", "")
	if api.mapQ.View.South == nil || api.mapQ.View.West != nil {
		t.Errorf("a partial viewport is passed as it is, for the operations to refuse: %+v", api.mapQ.View)
	}
	for _, bad := range []string{"limit=0", "limit=5001", "offset=-1", "offset=10000001", "repository_id=nope", "south=x"} {
		if rec := do(h, "GET", "/api/v1/assets/map-points?"+bad, "alice", ""); rec.Code != 400 {
			t.Errorf("%s: %d", bad, rec.Code)
		}
	}
	api.mapPage = store.MapPage{}
	if rec := do(h, "GET", "/api/v1/assets/map-points", "alice", ""); !strings.Contains(rec.Body.String(), `"points":[]`) || !strings.Contains(rec.Body.String(), `"total":0`) {
		t.Errorf("empty: %s", rec.Body)
	}
}

func TestTagSummariesAndFolders(t *testing.T) {
	cover := id.Nth(9)
	last := now.Add(-time.Hour)
	api := &fakeAPI{
		tags:    []store.TagSummary{{TagID: 4, TagName: "paris", Source: "user", AssetCount: 3, Cover: &cover, LastUsedAt: &last}, {TagID: 5, TagName: "x"}},
		parent:  "inbox",
		folders: []store.Folder{{Repository: id.Nth(40), RepositoryName: "Primary", Path: "inbox/a", Name: "a", Depth: 2, AssetCount: 3, PhotoCount: 2, VideoCount: 1, DateStart: &last, DateEnd: &now, Cover: &cover}, {Repository: id.Nth(40), Path: "inbox/b", Name: "b", Depth: 2}},
		folder:  store.Folder{Repository: id.Nth(40), Path: "inbox", Name: "inbox", Depth: 1, AssetCount: 5},
	}
	h := newHandler(t, api)
	rec := do(h, "GET", "/api/v1/assets/tag-summaries?q=par&source=user&limit=7&offset=2&repository_id="+id.Nth(40).String(), "alice", "")
	out := decode[TagSummaryListResponseDTO](t, rec)
	if rec.Code != 200 || len(out.Tags) != 2 || out.Tags[0].TagName != "paris" || *out.Tags[0].CoverAssetID != cover.String() || out.Tags[0].LastUsedAt == nil || out.Tags[1].CoverAssetID != nil || out.Tags[1].Source != "" {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if q := api.tagQ; *q.Text != "par" || *q.Source != "user" || q.Limit != 7 || q.Offset != 2 || *q.Repository != id.Nth(40).String() || api.scope != owner.Of(alice) {
		t.Errorf("asked = %+v", q)
	}
	do(h, "GET", "/api/v1/assets/tag-summaries", "admin", "")
	if q := api.tagQ; q.Text != nil || q.Source != nil || q.Limit != 50 || q.Offset != 0 {
		t.Errorf("defaults = %+v", q)
	}
	for _, bad := range []string{"limit=0", "limit=501", "offset=-1"} {
		if rec := do(h, "GET", "/api/v1/assets/tag-summaries?"+bad, "alice", ""); rec.Code != 400 {
			t.Errorf("%s: %d", bad, rec.Code)
		}
	}

	rec = do(h, "GET", "/api/v1/assets/folders?path=/inbox/", "alice", "")
	fl := decode[FolderListResponseDTO](t, rec)
	if rec.Code != 200 || fl.ParentPath != "inbox" || len(fl.Folders) != 2 || api.path != "/inbox/" {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if f := fl.Folders[0]; f.FolderPath != "inbox/a" || f.DisplayName != "a" || f.Depth != 2 || f.RepositoryName != "Primary" || f.PhotoCount != 2 || f.CoverAssetID == nil || f.DateEnd == nil {
		t.Errorf("folder = %+v", f)
	}
	if f := fl.Folders[1]; f.CoverAssetID != nil || f.DateStart != nil || f.RepositoryName != "" {
		t.Errorf("empty folder = %+v", f)
	}
	api.folders = nil
	if rec := do(h, "GET", "/api/v1/assets/folders", "alice", ""); !strings.Contains(rec.Body.String(), `"folders":[]`) {
		t.Errorf("empty: %s", rec.Body)
	}

	repo := id.Nth(40).String()
	rec = do(h, "GET", "/api/v1/assets/folders/summary?repository_id="+repo+"&path=inbox", "alice", "")
	fs := decode[FolderSummaryDTO](t, rec)
	if rec.Code != 200 || fs.FolderPath != "inbox" || fs.AssetCount != 5 || api.repoText != repo || api.path != "inbox" {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	for _, bad := range []string{"", "?path=x", "?repository_id=nope"} {
		if rec := do(h, "GET", "/api/v1/assets/folders/summary"+bad, "alice", ""); rec.Code != 400 {
			t.Errorf("summary %q: %d", bad, rec.Code)
		}
	}
}

func TestStats(t *testing.T) {
	api := &fakeAPI{
		focal:   []store.FocalLength{{Length: 50, Count: 3}, {Length: 24, Count: 1}},
		lenses:  []store.CameraLens{{Camera: "Canon", Lens: "RF 50", Count: 2}},
		buckets: []store.TimeBucket{{Label: "9:00", Value: 9, Count: 4}},
		days:    []store.DayActivity{{Date: "2025-06-08", Count: 1}},
		years:   []browse.YearCount{{Year: 2026, Count: 3}, {Year: 2025, Count: 1}},
	}
	h := newHandler(t, api)
	// Each statistic counts a user's own photos, every owner's for an
	// administrator (amendment 567, B3 fixed).
	for _, path := range []string{"/api/v1/stats/focal-length", "/api/v1/stats/camera-lens", "/api/v1/stats/time-distribution", "/api/v1/stats/daily-activity", "/api/v1/stats/available-years"} {
		for as, want := range map[string]owner.Scope{"alice": owner.Of(alice), "admin": owner.Everyone()} {
			api.calls, api.scope = nil, owner.Scope{}
			if rec := do(h, "GET", path, as, ""); rec.Code != 200 || len(api.calls) != 1 || api.scope != want {
				t.Errorf("%s as %q: %d %s, calls %v, scope %v, want %v", path, as, rec.Code, rec.Body, api.calls, api.scope, want)
			}
		}
	}
	rec := do(h, "GET", "/api/v1/stats/focal-length", "alice", "")
	fl := decode[FocalLengthDistributionResponse](t, rec)
	if rec.Code != 200 || fl.Total != 4 || len(fl.Data) != 2 || fl.Data[0].FocalLength != 50 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	rec = do(h, "GET", "/api/v1/stats/camera-lens?limit=1", "alice", "")
	cl := decode[CameraLensStatsResponse](t, rec)
	if rec.Code != 200 || cl.Total != 2 || cl.Data[0].CameraModel != "Canon" || cl.Data[0].LensModel != "RF 50" || api.lensLimit != 1 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if rec := do(h, "GET", "/api/v1/stats/camera-lens", "alice", ""); rec.Code != 200 || api.lensLimit != 20 {
		t.Errorf("default limit = %d", api.lensLimit)
	}
	if rec := do(h, "GET", "/api/v1/stats/camera-lens?limit=0", "alice", ""); rec.Code != 400 {
		t.Errorf("limit 0: %d", rec.Code)
	}
	rec = do(h, "GET", "/api/v1/stats/time-distribution", "alice", "")
	td := decode[TimeDistributionResponse](t, rec)
	if rec.Code != 200 || td.Type != "hourly" || api.monthly || len(td.Data) != 1 || td.Data[0].Label != "9:00" {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if rec := do(h, "GET", "/api/v1/stats/time-distribution?type=monthly", "alice", ""); !api.monthly || !strings.Contains(rec.Body.String(), `"type":"monthly"`) {
		t.Errorf("monthly: %s", rec.Body)
	}
	if rec := do(h, "GET", "/api/v1/stats/time-distribution?type=weekly", "alice", ""); rec.Code != 400 {
		t.Errorf("weekly: %d", rec.Code)
	}
	rec = do(h, "GET", "/api/v1/stats/daily-activity?year=2025", "alice", "")
	hm := decode[HeatmapResponse](t, rec)
	if rec.Code != 200 || len(hm.Data) != 1 || hm.Data[0].Date != "2025-06-08" || api.heat.Year != 2025 || !api.at.Equal(now) {
		t.Fatalf("%d %s %+v", rec.Code, rec.Body, api.heat)
	}
	do(h, "GET", "/api/v1/stats/daily-activity?start_date=2025-01-01&end_date=2025-01-02&days=5&repository_id="+id.Nth(40).String(), "alice", "")
	if api.heat != (browse.HeatmapInput{StartDate: "2025-01-01", EndDate: "2025-01-02", Days: 5}) || api.repoText != id.Nth(40).String() {
		t.Errorf("heat = %+v %q", api.heat, api.repoText)
	}
	for _, bad := range []string{"year=1899", "year=2201", "days=0", "days=36501"} {
		if rec := do(h, "GET", "/api/v1/stats/daily-activity?"+bad, "alice", ""); rec.Code != 400 {
			t.Errorf("%s: %d", bad, rec.Code)
		}
	}
	rec = do(h, "GET", "/api/v1/stats/available-years", "alice", "")
	if rec.Code != 200 || rec.Body.String() != "{\"years\":[2026,2025],\"counts\":[{\"year\":2026,\"count\":3},{\"year\":2025,\"count\":1}]}\n" {
		t.Errorf("years = %d %q", rec.Code, rec.Body)
	}
	api.years = nil
	if rec := do(h, "GET", "/api/v1/stats/available-years", "alice", ""); rec.Body.String() != "{\"years\":[],\"counts\":[]}\n" {
		t.Errorf("no years = %q", rec.Body)
	}
}

// Amendment 567 (B2, B3): the thirteen routes that read every owner's Assets
// for nobody, or every owner's filter options and statistics for everyone, need
// a signed-in caller. No header and a token the verifier refuses ("Bearer junk")
// are anonymous on these OptionalUser routes and answer 401
// auth/authentication-required before any read: the refusal is the handler's
// first statement, so it precedes the parameter parsing of a Repository and the
// Event filter's own refusal (amendment 465), and huma's 400 still precedes it.
func TestEveryOwnerReadsNeedACaller(t *testing.T) {
	const needAuth = "https://lumilio.org/problems/auth/authentication-required"
	repo := id.Nth(40).String()
	event := `{"filter":{"event_id":"550e8400-e29b-41d4-a716-446655440000"}}`
	routes := []struct{ method, path, body string }{
		{"POST", "/api/v1/assets/list", `{}`},
		{"POST", "/api/v1/assets/list", event},
		{"POST", "/api/v1/assets/timeline", `{}`},
		{"POST", "/api/v1/assets/timeline", event},
		{"GET", "/api/v1/assets/featured", ""},
		{"GET", "/api/v1/assets/map-points?south=1", ""},
		{"GET", "/api/v1/assets/tag-summaries", ""},
		{"GET", "/api/v1/assets/folders", ""},
		{"GET", "/api/v1/assets/folders/summary?repository_id=" + repo, ""},
		{"GET", "/api/v1/assets/filter-options", ""},
		{"GET", "/api/v1/stats/focal-length", ""},
		{"GET", "/api/v1/stats/camera-lens", ""},
		{"GET", "/api/v1/stats/time-distribution", ""},
		{"GET", "/api/v1/stats/daily-activity?start_date=nope", ""},
		{"GET", "/api/v1/stats/available-years?repository_id=" + repo, ""},
	}
	api := &fakeAPI{err: errors.New("the reads were called")}
	h := newHandler(t, api)
	seen := map[string]bool{}
	for _, r := range routes {
		seen[r.method+" "+strings.SplitN(r.path, "?", 2)[0]] = true
		for _, as := range []string{"", "junk"} {
			rec := do(h, r.method, r.path, as, r.body)
			if rec.Code != 401 || rec.Header().Get("Content-Type") != "application/problem+json" {
				t.Errorf("%s %s %s as %q: %d %s", r.method, r.path, r.body, as, rec.Code, rec.Body)
				continue
			}
			if got := decode[map[string]any](t, rec)["type"]; got != needAuth {
				t.Errorf("%s %s as %q: type %v", r.method, r.path, as, got)
			}
		}
	}
	if len(seen) != 13 {
		t.Errorf("%d routes, want 13: %v", len(seen), seen)
	}
	// A request huma refuses keeps its 400 (sweep-assets-roles).
	for _, path := range []string{"/api/v1/assets/folders/summary", "/api/v1/assets/featured?count=25", "/api/v1/stats/camera-lens?limit=0"} {
		if rec := do(h, "GET", path, "", ""); rec.Code != 400 {
			t.Errorf("%s anonymous: %d %s", path, rec.Code, rec.Body)
		}
	}
	if len(api.calls) != 0 {
		t.Fatalf("a refused caller reached the reads: %v", api.calls)
	}
	// The routes that never needed one are unchanged: types reads nothing, and
	// liked and rated keep the operations' own refusal.
	if rec := do(h, "GET", "/api/v1/assets/types", "", ""); rec.Code != 200 {
		t.Errorf("types anonymous: %d", rec.Code)
	}
}
