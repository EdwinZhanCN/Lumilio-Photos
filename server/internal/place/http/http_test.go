package http

import (
	"encoding/json"
	"errors"
	nethttp "net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/httpapitest"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/place"
	"lumilio.dev/server/internal/place/store"
)

// The three operations document themselves as the contract does (DESIGN
// 9.1, amendment 483).
func TestFragmentIsTheContracts(t *testing.T) {
	httpapitest.Fragment(t, func(a *httpapi.API) { Register(a, &fakeAPI{}, &fakeAPI{}) })
}

// fakeAPI records what a route asked of the operations and answers a script.
type fakeAPI struct {
	clusters  store.ClusterPage
	places    store.PlacesResult
	rebuilt   store.Rebuilt
	err       error
	gotQuery  store.ListQuery
	gotPlaces store.PlacesQuery
	gotScope  owner.Scope
	gotRepo   string
	rebuilds  int
	reads     int
}

func (f *fakeAPI) ListClusters(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, q store.ListQuery) (store.ClusterPage, error) {
	f.reads++
	f.gotScope, f.gotQuery = sc, q
	return f.clusters, f.err
}

func (f *fakeAPI) ListPlaces(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, q store.PlacesQuery) (store.PlacesResult, error) {
	f.reads++
	f.gotScope, f.gotPlaces = sc, q
	return f.places, f.err
}

func (f *fakeAPI) RequestRebuild(_ wait.Deadline, sc owner.Scope, repo string) (store.Rebuilt, error) {
	f.rebuilds++
	f.gotScope, f.gotRepo = sc, repo
	return f.rebuilt, f.err
}

const admin, bob = owner.UserID(1), owner.UserID(2)

func newHandler(t *testing.T, api *fakeAPI) nethttp.Handler {
	t.Helper()
	tokens := map[string]httpapi.Principal{"admin": {User: admin, Admin: true}, "bob": {User: bob}}
	h, err := httpapi.Bind(httpapi.Config{
		Registrations: []httpapi.Registration{func(a *httpapi.API) { Register(a, api, api) }},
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
		Clock: clock.NewFake(time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)), IDs: &id.Sequence{},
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

func str(s string) *string { return &s }

var geocoded = time.Date(2026, 2, 10, 12, 0, 0, 0, time.UTC)

// The recorded scenarios places-errors and places-clusters-offline: the
// default page, the filters, the scope of an administrator and a user, the
// contract's bounds, and the wire form. TestListsNeedACaller holds the
// anonymous caller (amendment 567).
func TestListClusters(t *testing.T) {
	api := &fakeAPI{clusters: store.ClusterPage{Total: 7, Clusters: []place.Cluster{
		{ID: "c1", Repository: "r1", Geohash: "xn76ggr", Precision: 7, Latitude: 35.6586, Longitude: 139.7454, PhotoCount: 2,
			Status: place.ClusterDisabled, Provider: str("disabled")},
		{ID: "c2", Repository: "r1", Geohash: "u09tvny", Precision: 7, Latitude: 48.8606, Longitude: 2.3376, PhotoCount: 1,
			Label: str("Paris"), Country: str("France"), Region: str("IdF"), City: str("Paris"), Provider: str("nominatim"), Status: place.ClusterResolved, GeocodedAt: &geocoded},
	}}}
	h := newHandler(t, api)
	rec := do(h, "GET", "/api/v1/locations/clusters", "admin", "")
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	got := decode[LocationClusterListResponseDTO](t, rec)
	if got.Total == nil || *got.Total != 7 || got.Limit != 100 || got.Offset != 0 || len(got.Clusters) != 2 {
		t.Fatalf("%+v", got)
	}
	if q := api.gotQuery; q.Limit != 100 || q.Offset != 0 || q.Repository != "" || q.Geohash != "" || !api.gotScope.IsEveryone() {
		t.Errorf("query %+v scope %v", q, api.gotScope)
	}
	var raw map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &raw)
	first := raw["clusters"].([]any)[0].(map[string]any)
	for _, k := range []string{"cluster_id", "repository_id", "geohash", "precision", "centroid_latitude", "centroid_longitude", "photo_count", "geocode_status", "provider"} {
		if _, ok := first[k]; !ok {
			t.Errorf("no %s", k)
		}
	}
	for _, k := range []string{"label", "country", "region", "city", "geocoded_at"} {
		if _, ok := first[k]; ok {
			t.Errorf("%s is written for none", k)
		}
	}
	second := raw["clusters"].([]any)[1].(map[string]any)
	if second["geocoded_at"] != "2026-02-10T12:00:00Z" || second["city"] != "Paris" || second["geocode_status"] != "resolved" {
		t.Errorf("second %v", second)
	}
	// A user lists their own.
	do(h, "GET", "/api/v1/locations/clusters", "bob", "")
	if u, ok := api.gotScope.User(); !ok || u != bob {
		t.Errorf("bob's scope %v", api.gotScope)
	}
	// The query as the router read it.
	repo := id.Nth(12).String()
	do(h, "GET", "/api/v1/locations/clusters?limit=2&offset=4&geohash=%20xn76ggr%20&repository_id="+strings.ToUpper(repo), "admin", "")
	if q := api.gotQuery; q.Limit != 2 || q.Offset != 4 || q.Geohash != "xn76ggr" || q.Repository != repo {
		t.Errorf("query %+v", q)
	}
	// Nothing found is an empty list, never null.
	api.clusters = store.ClusterPage{}
	rec = do(h, "GET", "/api/v1/locations/clusters?geohash=zzzzzzz", "admin", "")
	if !strings.Contains(rec.Body.String(), `"clusters":[]`) || *decode[LocationClusterListResponseDTO](t, rec).Total != 0 {
		t.Errorf("empty %s", rec.Body.String())
	}
	// The contract's bounds: limit 1..1000, offset 0..10000000, a uuid repository.
	for _, bad := range []string{"limit=0", "limit=1001", "offset=-1", "offset=10000001", "repository_id=nope", "limit=x"} {
		if rec := do(h, "GET", "/api/v1/locations/clusters?"+bad, "admin", ""); rec.Code != 400 || rec.Header().Get("Content-Type") != "application/problem+json" {
			t.Errorf("%s: %d", bad, rec.Code)
		}
	}
	if rec := do(h, "GET", "/api/v1/locations/clusters?limit=1000&offset=10000000", "admin", ""); rec.Code != 200 {
		t.Errorf("the bounds themselves: %d", rec.Code)
	}
	// An error of the operations is a 500 problem.
	api.err = errors.New("boom")
	if rec := do(h, "GET", "/api/v1/locations/clusters", "admin", ""); rec.Code != 500 || rec.Header().Get("Content-Type") != "application/problem+json" {
		t.Errorf("error: %d", rec.Code)
	}
}

func TestListPlaces(t *testing.T) {
	latest := time.Date(2026, 11, 18, 10, 0, 0, 0, time.UTC)
	api := &fakeAPI{places: store.PlacesResult{GeocodingEnabled: true, PlacesPage: store.PlacesPage{Total: 12, Places: []place.Summary{
		{Key: place.EncodeKey("Kyoto", "Kyoto Prefecture", "Japan"), Name: "Kyoto", Region: str("Kyoto Prefecture"), Country: str("Japan"), AssetCount: 42,
			CoverAsset: str("a1"), Latitude: 35.0116, Longitude: 135.7681, LatestTakenAt: &latest},
		{Key: "k2", Name: "Tokyo", AssetCount: 1},
	}}}}
	h := newHandler(t, api)
	rec := do(h, "GET", "/api/v1/locations/places", "admin", "")
	got := decode[PlaceListResponseDTO](t, rec)
	if rec.Code != 200 || got.Total != 12 || got.Limit != 100 || got.Offset != 0 || !got.GeocodingEnabled || len(got.Places) != 2 {
		t.Fatalf("%d %+v", rec.Code, got)
	}
	p := got.Places[0]
	if p.Name != "Kyoto" || p.AssetCount != 42 || p.Country == nil || *p.Country != "Japan" || p.CoverAssetID == nil || *p.CoverAssetID != "a1" || p.LatestTakenAt == nil || !p.LatestTakenAt.Equal(latest) {
		t.Errorf("place %+v", p)
	}
	var raw map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &raw)
	for _, k := range []string{"region", "country", "cover_asset_id", "latest_taken_at"} {
		if _, ok := raw["places"].([]any)[1].(map[string]any)[k]; ok {
			t.Errorf("%s is written for none", k)
		}
	}
	if q := api.gotPlaces; q.Limit != 100 || q.Offset != 0 || q.Query != "" || q.Repository != "" || !api.gotScope.IsEveryone() {
		t.Errorf("query %+v", q)
	}
	do(h, "GET", "/api/v1/locations/places?q=%20tokyo%20&limit=500&offset=3", "bob", "")
	if u, ok := api.gotScope.User(); !ok || u != bob || api.gotPlaces.Query != "tokyo" || api.gotPlaces.Limit != 500 || api.gotPlaces.Offset != 3 {
		t.Errorf("query %+v scope %v", api.gotPlaces, api.gotScope)
	}
	api.places = store.PlacesResult{}
	rec = do(h, "GET", "/api/v1/locations/places", "admin", "")
	if !strings.Contains(rec.Body.String(), `"places":[]`) || !strings.Contains(rec.Body.String(), `"geocoding_enabled":false`) {
		t.Errorf("empty %s", rec.Body.String())
	}
	for _, bad := range []string{"limit=0", "limit=501", "offset=-1", "repository_id=nope"} {
		if rec := do(h, "GET", "/api/v1/locations/places?"+bad, "admin", ""); rec.Code != 400 {
			t.Errorf("%s: %d", bad, rec.Code)
		}
	}
	api.err = errors.New("boom")
	if rec := do(h, "GET", "/api/v1/locations/places", "admin", ""); rec.Code != 500 {
		t.Errorf("error: %d", rec.Code)
	}
}

// Amendment 567 (B2): the two lists need a signed-in caller. No header and a
// token the verifier refuses are anonymous on these OptionalUser routes and
// answer 401 auth/authentication-required before any read, a valid query or
// not (huma's 400 still comes first); a user reads in owner.Of(user), an
// administrator in owner.Everyone().
func TestListsNeedACaller(t *testing.T) {
	const needAuth = "https://lumilio.org/problems/auth/authentication-required"
	for _, path := range []string{"/api/v1/locations/clusters", "/api/v1/locations/places"} {
		api := &fakeAPI{}
		h := newHandler(t, api)
		for _, as := range []string{"", "junk"} {
			for _, q := range []string{"", "?repository_id=" + id.Nth(12).String()} {
				rec := do(h, "GET", path+q, as, "")
				if rec.Code != 401 || rec.Header().Get("Content-Type") != "application/problem+json" {
					t.Fatalf("%s%s as %q: %d %s", path, q, as, rec.Code, rec.Body.String())
				}
				if got := decode[map[string]any](t, rec)["type"]; got != needAuth {
					t.Errorf("%s as %q: type %v", path, as, got)
				}
			}
		}
		if rec := do(h, "GET", path+"?limit=0", "", ""); rec.Code != 400 {
			t.Errorf("%s anonymous, bad limit: %d", path, rec.Code)
		}
		if api.reads != 0 {
			t.Fatalf("%s: a refused caller reached the reads %d times", path, api.reads)
		}
		if rec := do(h, "GET", path, "bob", ""); rec.Code != 200 {
			t.Fatalf("%s bob: %d %s", path, rec.Code, rec.Body.String())
		}
		if u, ok := api.gotScope.User(); !ok || u != bob || api.gotScope.IsEveryone() {
			t.Errorf("%s bob's scope %v", path, api.gotScope)
		}
		if rec := do(h, "GET", path, "admin", ""); rec.Code != 200 {
			t.Fatalf("%s admin: %d %s", path, rec.Code, rec.Body.String())
		}
		if !api.gotScope.IsEveryone() {
			t.Errorf("%s admin's scope %v", path, api.gotScope)
		}
		if api.reads != 2 {
			t.Errorf("%s: %d reads for two signed-in calls", path, api.reads)
		}
	}
}

func TestRebuild(t *testing.T) {
	api := &fakeAPI{rebuilt: store.Rebuilt{Receipt: id.Nth(21), Scopes: 1}}
	h := newHandler(t, api)
	repo := id.Nth(12).String()

	rec := do(h, "POST", "/api/v1/locations/rebuild", "admin", `{}`)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	got := decode[RebuildLocationClustersResponseDTO](t, rec)
	if got.Status != "queued" || got.Message != "Location cluster rebuild queued successfully" || got.ReceiptID != id.Nth(21).String() || got.RepositoryID != nil {
		t.Errorf("%+v", got)
	}
	if api.gotRepo != "" || !api.gotScope.IsEveryone() {
		t.Errorf("asked %q for %v", api.gotRepo, api.gotScope)
	}
	// One Repository: the text, trimmed, is asked for and echoed as given.
	got = decode[RebuildLocationClustersResponseDTO](t, do(h, "POST", "/api/v1/locations/rebuild", "admin", `{"repository_id":" `+repo+` "}`))
	if got.RepositoryID == nil || *got.RepositoryID != repo || api.gotRepo != repo {
		t.Errorf("%+v asked %q", got, api.gotRepo)
	}
	// A blank repository is none.
	got = decode[RebuildLocationClustersResponseDTO](t, do(h, "POST", "/api/v1/locations/rebuild", "admin", `{"repository_id":"  "}`))
	if got.RepositoryID != nil || api.gotRepo != "" {
		t.Errorf("blank: %+v asked %q", got, api.gotRepo)
	}
	// The refusals of the recordings: each asks nothing of the operations.
	before := api.rebuilds
	for name, c := range map[string]struct {
		as, body string
		code     int
	}{
		"not a uuid":   {"admin", `{"repository_id":"nope"}`, 400},
		"no body":      {"admin", ``, 400},
		"not an admin": {"bob", `{}`, 403},
		"anonymous":    {"", `{}`, 401},
		"extra member": {"admin", `{"repository":"x"}`, 400},
	} {
		if rec := do(h, "POST", "/api/v1/locations/rebuild", c.as, c.body); rec.Code != c.code {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
	if api.rebuilds != before {
		t.Error("a refused request reached the operations")
	}
	api.err = errors.New("boom")
	if rec := do(h, "POST", "/api/v1/locations/rebuild", "admin", `{}`); rec.Code != 500 {
		t.Errorf("error: %d", rec.Code)
	}
}
