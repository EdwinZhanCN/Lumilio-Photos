package http

import (
	"encoding/json"
	"errors"
	nethttp "net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/album"
	"lumilio.dev/server/internal/album/ops"
	"lumilio.dev/server/internal/album/store"
	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/auth"
	authcompose "lumilio.dev/server/internal/auth/compose"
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

// fakeAPI scripts what the operations answer and records what a route asked.
type fakeAPI struct {
	summary album.Summary
	page    store.Page
	members []store.Member
	ms      []album.Membership
	users   store.UserListing
	queued  int
	err     error

	calls    []string
	who      asset.Caller
	aid      album.ID
	asset    id.ID
	position *int64
	moved    int64
	limit    int64
	offset   int64
	repo     id.ID
	repoText string
	create   ops.NewAlbum
	edit     ops.Edit
	scope    owner.Scope
	ulimit   [2]int
	readers  []*catalog.Reader
}

func (f *fakeAPI) rec(name string, who asset.Caller) { f.calls, f.who = append(f.calls, name), who }

func (f *fakeAPI) Create(_ wait.Deadline, who asset.Caller, n ops.NewAlbum) (album.Summary, error) {
	f.rec("create", who)
	f.create = n
	return f.summary, f.err
}

func (f *fakeAPI) List(r *catalog.Reader, _ wait.Deadline, who asset.Caller, repository id.ID, limit, offset int64) (store.Page, error) {
	f.rec("list", who)
	f.readers, f.repo, f.limit, f.offset = append(f.readers, r), repository, limit, offset
	return f.page, f.err
}

func (f *fakeAPI) Get(r *catalog.Reader, _ wait.Deadline, who asset.Caller, aid album.ID, repositoryID string) (album.Summary, error) {
	f.rec("get", who)
	f.readers, f.aid, f.repoText = append(f.readers, r), aid, repositoryID
	return f.summary, f.err
}

func (f *fakeAPI) Update(_ wait.Deadline, who asset.Caller, aid album.ID, e ops.Edit) (album.Summary, error) {
	f.rec("update", who)
	f.aid, f.edit = aid, e
	return f.summary, f.err
}

func (f *fakeAPI) Delete(_ wait.Deadline, who asset.Caller, aid album.ID) error {
	f.rec("delete", who)
	f.aid = aid
	return f.err
}

func (f *fakeAPI) Assets(r *catalog.Reader, _ wait.Deadline, who asset.Caller, aid album.ID, repository id.ID) ([]store.Member, error) {
	f.rec("assets", who)
	f.readers, f.aid, f.repo = append(f.readers, r), aid, repository
	return f.members, f.err
}

func (f *fakeAPI) AddAsset(_ wait.Deadline, who asset.Caller, aid album.ID, a id.ID, position *int64) error {
	f.rec("add", who)
	f.aid, f.asset, f.position = aid, a, position
	return f.err
}

func (f *fakeAPI) AddToAlbum(_ wait.Deadline, who asset.Caller, a id.ID, aid album.ID) error {
	f.rec("add-to-album", who)
	f.aid, f.asset = aid, a
	return f.err
}

func (f *fakeAPI) RemoveAsset(_ wait.Deadline, who asset.Caller, aid album.ID, a id.ID) error {
	f.rec("remove", who)
	f.aid, f.asset = aid, a
	return f.err
}

func (f *fakeAPI) MoveAsset(_ wait.Deadline, who asset.Caller, aid album.ID, a id.ID, position int64) error {
	f.rec("move", who)
	f.aid, f.asset, f.moved = aid, a, position
	return f.err
}

func (f *fakeAPI) Rebuild(_ wait.Deadline, who asset.Caller, aid album.ID) (int, error) {
	f.rec("rebuild", who)
	f.aid = aid
	return f.queued, f.err
}

func (f *fakeAPI) AssetAlbums(r *catalog.Reader, _ wait.Deadline, who asset.Caller, sc owner.Scope, a id.ID) ([]album.Membership, error) {
	f.rec("asset-albums", who)
	f.scope = sc
	f.readers, f.asset = append(f.readers, r), a
	return f.ms, f.err
}

func (f *fakeAPI) ListUsers(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, limit, offset int) (store.UserListing, error) {
	f.calls, f.scope, f.ulimit = append(f.calls, "list-users"), sc, [2]int{limit, offset}
	return f.users, f.err
}

const admin, alice = owner.UserID(1), owner.UserID(2)

func newHandler(t *testing.T, api *fakeAPI) nethttp.Handler {
	t.Helper()
	tokens := map[string]httpapi.Principal{"admin": {User: admin, Admin: true}, "alice": {User: alice}}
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

var (
	asset5 = id.Nth(5)
	cover  = id.Nth(6)
)

func summary() album.Summary {
	desc := "about"
	return album.Summary{
		Album:      album.Album{ID: 7, Owner: alice, Name: "Trip", Description: &desc, Cover: cover, Type: album.Bio, CreatedAt: now, UpdatedAt: now.Add(time.Hour)},
		AssetCount: 3, DisplayCover: asset5,
	}
}

// The operations document themselves as the contract does (DESIGN 9.1,
// amendment 483).
func TestFragmentIsTheContracts(t *testing.T) {
	httpapitest.Fragment(t, func(a *httpapi.API) { Register(a, &fakeAPI{}, &fakeAPI{}) })
}

func TestCreate(t *testing.T) {
	api := &fakeAPI{summary: summary()}
	h := newHandler(t, api)
	rec := do(h, "POST", "/api/v1/albums", "alice", `{"album_name":"Trip","description":"about","cover_asset_id":"c","album_type":"bio"}`)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	got := decode[GetAlbumResponseDTO](t, rec)
	if got.AlbumID != 7 || got.UserID != int32(alice) || got.AlbumName != "Trip" || *got.Description != "about" || *got.CoverAssetID != cover.String() ||
		got.AlbumType != "bio" || got.AssetCount != 3 || *got.DisplayCoverAssetID != asset5.String() || !got.CreatedAt.Equal(now) {
		t.Fatalf("%+v", got)
	}
	n := api.create
	if n.Name != "Trip" || *n.Description != "about" || *n.Cover != "c" || *n.Type != "bio" || api.who.User != alice {
		t.Errorf("asked %+v as %+v", n, api.who)
	}
	// The members a request leaves out are absent, not empty.
	api.calls = nil
	if rec = do(h, "POST", "/api/v1/albums", "alice", `{"album_name":"x"}`); rec.Code != 200 || api.create.Description != nil || api.create.Type != nil || api.create.Cover != nil {
		t.Fatalf("%d %+v", rec.Code, api.create)
	}
	// An album with no description, cover or display cover answers null and omits the display cover.
	api.summary = album.Summary{Album: album.Album{ID: 1, Owner: alice, Name: "n", Type: album.Default, CreatedAt: now, UpdatedAt: now}}
	rec = do(h, "POST", "/api/v1/albums", "alice", `{"album_name":"x"}`)
	if body := rec.Body.String(); !strings.Contains(body, `"description":null`) || !strings.Contains(body, `"cover_asset_id":null`) || strings.Contains(body, "display_cover_asset_id") || !strings.Contains(body, `"asset_count":0`) {
		t.Errorf("%s", body)
	}
}

func TestCreateRefusesWhatTheContractRefuses(t *testing.T) {
	api := &fakeAPI{}
	h := newHandler(t, api)
	for name, body := range map[string]string{
		"no body":       "",
		"not json":      "{nope",
		"no name":       `{}`,
		"empty name":    `{"album_name":""}`,
		"wrong type":    `{"album_name":5}`,
		"unknown field": `{"album_name":"x","x":1}`,
	} {
		if rec := do(h, "POST", "/api/v1/albums", "alice", body); rec.Code != 400 {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if rec := do(h, "POST", "/api/v1/albums", "", `{"album_name":"x"}`); rec.Code != 401 {
		t.Errorf("nobody: %d", rec.Code)
	}
	if len(api.calls) != 0 {
		t.Fatalf("a refused request reached the operations: %v", api.calls)
	}
}

func TestListClampsThePageAndPassesTheRepository(t *testing.T) {
	api := &fakeAPI{page: store.Page{Total: 9, Albums: []album.Summary{summary()}}}
	h := newHandler(t, api)
	for q, want := range map[string][2]int64{
		"":                     {20, 0},
		"?limit=0":             {20, 0},
		"?limit=-1":            {20, 0},
		"?limit=500&offset=-4": {100, 0},
		"?limit=2&offset=1":    {2, 1},
		"?offset=-4":           {20, 0},
		"?limit=5&offset=50":   {5, 50},
	} {
		rec := do(h, "GET", "/api/v1/albums"+q, "alice", "")
		if rec.Code != 200 || api.limit != want[0] || api.offset != want[1] {
			t.Fatalf("%q: %d, asked %d, %d", q, rec.Code, api.limit, api.offset)
		}
		body := decode[ListAlbumsResponseDTO](t, rec)
		if int64(body.Limit) != want[0] || int64(body.Offset) != want[1] || body.Total != 9 || len(body.Albums) != 1 || body.Albums[0].AlbumID != 7 {
			t.Fatalf("%q: %s", q, rec.Body)
		}
	}
	if api.who.User != alice || api.readers[0] != nil {
		t.Errorf("asked as %+v", api.who)
	}
	// An administrator lists as themselves: the route does not widen the scope.
	do(h, "GET", "/api/v1/albums", "admin", "")
	if api.who.User != admin || !api.who.Admin {
		t.Errorf("asked as %+v", api.who)
	}
	repo := id.Nth(40)
	if rec := do(h, "GET", "/api/v1/albums?repository_id="+repo.String(), "alice", ""); rec.Code != 200 || api.repo != repo {
		t.Errorf("repository: %d %v", rec.Code, api.repo)
	}
	for _, bad := range []string{"limit=many", "repository_id=nope"} {
		if rec := do(h, "GET", "/api/v1/albums?"+bad, "alice", ""); rec.Code != 400 {
			t.Errorf("%s: %d", bad, rec.Code)
		}
	}
	// An empty page is [], never null.
	api.page = store.Page{}
	rec := do(h, "GET", "/api/v1/albums", "alice", "")
	if !strings.Contains(rec.Body.String(), `"albums":[]`) {
		t.Errorf("%s", rec.Body)
	}
}

func TestGetPassesTheRepositoryTextAndTheAlbumID(t *testing.T) {
	api := &fakeAPI{summary: summary()}
	h := newHandler(t, api)
	text := id.Nth(41).String()
	if rec := do(h, "GET", "/api/v1/albums/7?repository_id="+text, "alice", ""); rec.Code != 200 || api.aid != 7 || api.repoText != text {
		t.Fatalf("%d %v %q", rec.Code, api.aid, api.repoText)
	}
	// Ids huma reads as integers and no album has are the operations'. huma
	// parses a path integer at 64 bits and sets the int32 field, so an id beyond
	// int32 wraps, as it did in the old server (its 404 of 4294967296 is album 0,
	// scenario albums-validation-refusals).
	for path, want := range map[string]album.ID{"0": 0, "-1": -1, "4294967296": 0, "2147483648": -2147483648} {
		if rec := do(h, "GET", "/api/v1/albums/"+path, "alice", ""); rec.Code != 200 || api.aid != want {
			t.Errorf("%s: %d %v", path, rec.Code, api.aid)
		}
	}
	if rec := do(h, "GET", "/api/v1/albums/abc", "alice", ""); rec.Code != 400 {
		t.Errorf("a text id: %d", rec.Code)
	}
}

func TestUpdatePassesWhatWasSentAndWhatWasNot(t *testing.T) {
	api := &fakeAPI{summary: summary()}
	h := newHandler(t, api)
	if rec := do(h, "PUT", "/api/v1/albums/7", "alice", `{}`); rec.Code != 200 || api.edit != (ops.Edit{}) || api.aid != 7 {
		t.Fatalf("%d %+v", rec.Code, api.edit)
	}
	rec := do(h, "PUT", "/api/v1/albums/7", "alice", `{"album_name":"","description":"d","album_type":"","cover_asset_id":""}`)
	e := api.edit
	if rec.Code != 200 || e.Name == nil || *e.Name != "" || *e.Description != "d" || e.Type == nil || *e.Type != "" || e.Cover == nil || *e.Cover != "" {
		t.Fatalf("%d %+v", rec.Code, e)
	}
	// A null is a field that was not sent.
	if rec = do(h, "PUT", "/api/v1/albums/7", "alice", `{"album_name":null,"cover_asset_id":null}`); rec.Code != 200 || api.edit.Name != nil || api.edit.Cover != nil {
		t.Fatalf("%d %+v", rec.Code, api.edit)
	}
	if rec = do(h, "PUT", "/api/v1/albums/7", "alice", ""); rec.Code != 400 {
		t.Errorf("no body: %d", rec.Code)
	}
}

func TestDelete(t *testing.T) {
	api := &fakeAPI{}
	rec := do(newHandler(t, api), "DELETE", "/api/v1/albums/7", "alice", "")
	if rec.Code != 200 || decode[dto.SuccessResponse](t, rec).Message != "Album deleted successfully" || api.aid != 7 || api.who.User != alice {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

func TestAlbumAssets(t *testing.T) {
	taken := now.Add(-time.Hour)
	w, h2, rating, lat := int64(640), int64(480), int64(0), 48.8584
	offset := int64(120)
	api := &fakeAPI{members: []store.Member{{
		Asset: assetstore.Asset{
			ID: asset5, Owner: alice, ContentID: cover, Type: asset.Photo, OriginalFilename: "a.jpg", MimeType: "image/jpeg",
			Width: &w, Height: &h2, UploadTime: now, TakenTime: &taken, CaptureOffsetMinutes: &offset, Lifecycle: asset.LifecycleActive,
			SpecificMetadata: `{"camera_make":"Canon"}`, Rating: &rating, Status: `{"state":"completed"}`, GPSLatitude: &lat,
		},
		Position: 4, AddedTime: now.Add(time.Minute),
	}}}
	h := newHandler(t, api)
	rec := do(h, "GET", "/api/v1/albums/7/assets?repository_id="+id.Nth(40).String(), "alice", "")
	if rec.Code != 200 || api.aid != 7 || api.repo != id.Nth(40) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var generic map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &generic); err != nil {
		t.Fatal(err)
	}
	if generic["album_id"] != float64(7) || generic["count"] != float64(1) {
		t.Fatalf("%s", rec.Body)
	}
	a := generic["assets"].([]any)[0].(map[string]any)
	for k, want := range map[string]any{
		"asset_id": asset5.String(), "owner_id": float64(alice), "content_id": cover.String(), "type": "PHOTO", "original_filename": "a.jpg",
		"mime_type": "image/jpeg", "width": float64(640), "height": float64(480), "duration": nil, "lifecycle_state": "active",
		"rating": float64(0), "liked": false, "capture_offset_minutes": float64(120), "gps_latitude": 48.8584, "position": float64(4),
		"taken_time": taken.Format(time.RFC3339), "upload_time": now.Format(time.RFC3339), "added_time": now.Add(time.Minute).Format(time.RFC3339),
	} {
		got, ok := a[k]
		if !ok || got != want {
			t.Errorf("%s = %v (present %v), want %v", k, got, ok, want)
		}
	}
	if sm, _ := a["specific_metadata"].(map[string]any); sm["camera_make"] != "Canon" {
		t.Errorf("specific_metadata = %v", a["specific_metadata"])
	}
	if st, _ := a["status"].(map[string]any); st["state"] != "completed" {
		t.Errorf("status = %v", a["status"])
	}
	// What the list never carries stays out.
	for _, k := range []string{"file_size", "hash", "species_predictions", "stack", "gps_longitude"} {
		if _, ok := a[k]; ok {
			t.Errorf("%s is present", k)
		}
	}
	// An Asset with no metadata, no status and no capture time.
	api.members = []store.Member{{Asset: assetstore.Asset{ID: asset5, UploadTime: now}}}
	rec = do(h, "GET", "/api/v1/albums/7/assets", "alice", "")
	if body := rec.Body.String(); !strings.Contains(body, `"specific_metadata":null`) || !strings.Contains(body, `"state":"processing"`) || strings.Contains(body, "taken_time") || strings.Contains(body, "added_time") {
		t.Errorf("%s", body)
	}
	// An empty album answers [].
	api.members = nil
	if rec = do(h, "GET", "/api/v1/albums/7/assets", "alice", ""); !strings.Contains(rec.Body.String(), `"assets":[]`) || !strings.Contains(rec.Body.String(), `"count":0`) {
		t.Errorf("%s", rec.Body)
	}
	if rec = do(h, "GET", "/api/v1/albums/7/assets?repository_id=nope", "alice", ""); rec.Code != 400 {
		t.Errorf("bad repository: %d", rec.Code)
	}
}

func TestStatusState(t *testing.T) {
	for raw, want := range map[string]string{
		`{"state":"completed"}`: "completed", `{"state":"failed"}`: "failed", `{"state":"processing"}`: "processing",
		`{"state":"weird"}`: "processing", `{}`: "processing", ``: "processing", `nope`: "processing", `null`: "processing", `[]`: "processing",
	} {
		if got := statusState(raw); got != want {
			t.Errorf("statusState(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestMembershipRoutes(t *testing.T) {
	api := &fakeAPI{}
	h := newHandler(t, api)
	a := asset5.String()

	rec := do(h, "POST", "/api/v1/albums/7/assets/"+a, "alice", "")
	if rec.Code != 200 || decode[dto.SuccessResponse](t, rec).Message != "Asset added to album successfully" || api.aid != 7 || api.asset != asset5 || api.position != nil {
		t.Fatalf("add without a body: %d %s %v", rec.Code, rec.Body, api.position)
	}
	if rec = do(h, "POST", "/api/v1/albums/7/assets/"+a, "alice", `{"position":-4}`); rec.Code != 200 || api.position == nil || *api.position != -4 {
		t.Fatalf("add at a position: %d", rec.Code)
	}
	if rec = do(h, "POST", "/api/v1/albums/7/assets/"+a, "alice", `{"position":null}`); rec.Code != 200 || api.position != nil {
		t.Fatalf("add at null: %d", rec.Code)
	}
	for name, body := range map[string]string{"text": `{"position":"first"}`, "fractional": `{"position":1.5}`, "beyond int32": `{"position":4294967296}`} {
		if rec = do(h, "POST", "/api/v1/albums/7/assets/"+a, "alice", body); rec.Code != 400 {
			t.Errorf("add %s: %d", name, rec.Code)
		}
	}
	rec = do(h, "DELETE", "/api/v1/albums/7/assets/"+a, "alice", "")
	if rec.Code != 200 || decode[dto.SuccessResponse](t, rec).Message != "Asset removed from album successfully" || api.calls[len(api.calls)-1] != "remove" {
		t.Fatalf("remove: %d %s", rec.Code, rec.Body)
	}
	rec = do(h, "PUT", "/api/v1/albums/7/assets/"+a+"/position", "alice", `{"position":9}`)
	if rec.Code != 200 || decode[dto.SuccessResponse](t, rec).Message != "Asset position updated successfully" || api.moved != 9 || api.asset != asset5 {
		t.Fatalf("move: %d %s", rec.Code, rec.Body)
	}
	for name, body := range map[string]string{"null": `{"position":null}`, "missing": `{}`, "text": `{"position":"x"}`, "fractional": `{"position":1.5}`, "beyond int32": `{"position":4294967296}`, "no body": ""} {
		if rec = do(h, "PUT", "/api/v1/albums/7/assets/"+a+"/position", "alice", body); rec.Code != 400 {
			t.Errorf("move %s: %d", name, rec.Code)
		}
	}
	n := len(api.calls)
	for _, p := range []string{"POST /api/v1/albums/7/assets/nope", "DELETE /api/v1/albums/7/assets/nope", "PUT /api/v1/albums/7/assets/nope/position"} {
		parts := strings.SplitN(p, " ", 2)
		if rec = do(h, parts[0], parts[1], "alice", `{"position":1}`); rec.Code != 400 {
			t.Errorf("%s: %d", p, rec.Code)
		}
	}
	if len(api.calls) != n {
		t.Fatalf("a malformed asset id reached the operations")
	}
	// The route of the Asset: the album is the other path member.
	rec = do(h, "POST", "/api/v1/assets/"+a+"/albums/3", "alice", "")
	if rec.Code != 200 || decode[dto.SuccessResponse](t, rec).Message != "Asset added to album successfully" || api.aid != 3 || api.asset != asset5 || api.calls[len(api.calls)-1] != "add-to-album" {
		t.Fatalf("add by asset: %d %s", rec.Code, rec.Body)
	}
	if rec = do(h, "POST", "/api/v1/assets/"+a+"/albums/abc", "alice", ""); rec.Code != 400 {
		t.Errorf("text album: %d", rec.Code)
	}
}

func TestRebuild(t *testing.T) {
	api := &fakeAPI{queued: 12}
	rec := do(newHandler(t, api), "POST", "/api/v1/albums/7/bioclip/rebuild", "alice", "")
	got := decode[RebuildAlbumBioClipResponseDTO](t, rec)
	if rec.Code != 200 || got.Status != "queued" || got.Message != "BioCLIP processing queued successfully" || got.QueuedAssets != 12 || api.aid != 7 {
		t.Fatalf("%d %+v", rec.Code, got)
	}
}

func TestAssetAlbums(t *testing.T) {
	api := &fakeAPI{ms: []album.Membership{{Album: summary().Album, Position: 2, AddedTime: now}, {Album: album.Album{ID: 8, Owner: alice, Name: "z", Type: album.Default, CreatedAt: now, UpdatedAt: now}}}}
	h := newHandler(t, api)
	rec := do(h, "GET", "/api/v1/assets/"+asset5.String()+"/albums", "alice", "")
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if u, one := api.scope.User(); !one || u != alice {
		t.Errorf("the list scope is not the caller's read scope: %v", api.scope)
	}
	got := decode[AssetAlbumsResponseDTO](t, rec)
	if got.AssetID != asset5.String() || got.Count != 2 || len(got.Albums) != 2 || got.Albums[0].AlbumID != 7 || *got.Albums[0].Position != 2 || got.Albums[0].AddedTime == nil {
		t.Fatalf("%+v", got)
	}
	// Each album comes with asset_count 0 and no display cover, as the old route did; a zero position is still sent.
	if body := rec.Body.String(); !strings.Contains(body, `"asset_count":0`) || strings.Contains(body, "display_cover_asset_id") || !strings.Contains(body, `"position":0`) {
		t.Errorf("%s", body)
	}
	if api.asset != asset5 || api.who.User != alice {
		t.Errorf("asked %v as %+v", api.asset, api.who)
	}
	api.ms = nil
	if rec = do(h, "GET", "/api/v1/assets/"+asset5.String()+"/albums", "alice", ""); !strings.Contains(rec.Body.String(), `"albums":[]`) {
		t.Errorf("%s", rec.Body)
	}
	// The route is open to an anonymous caller: the operations answer 401.
	api.err = problem.Refuse(problem.AuthAuthenticationRequired, errors.New("authentication required"))
	rec = do(h, "GET", "/api/v1/assets/"+asset5.String()+"/albums", "", "")
	if rec.Code != 401 || (api.who != asset.Caller{}) {
		t.Fatalf("anonymous: %d, who %+v", rec.Code, api.who)
	}
	if rec = do(h, "GET", "/api/v1/assets/nope/albums", "alice", ""); rec.Code != 400 {
		t.Errorf("malformed asset: %d", rec.Code)
	}
}

func TestRefusalsAreTheirRows(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want int
	}{
		{problem.Refuse(problem.AboutNotFound, errors.New("no")), 404},
		{problem.Refuse(problem.AuthPermissionDenied, errors.New("no")), 403},
		{problem.Refuse(problem.AboutForbidden, errors.New("cross-user")), 403},
		{problem.Refuse(problem.AboutBadRequest, errors.New("type")), 400},
		{problem.Refuse(problem.AboutServiceUnavailable, errors.New("bioclip")), 503},
		{problem.Refuse(problem.AlbumInvalid, errors.New("type")), 500},
		{errors.New("boom"), 500},
	} {
		rec := do(newHandler(t, &fakeAPI{err: tc.err}), "DELETE", "/api/v1/albums/7", "alice", "")
		if rec.Code != tc.want {
			t.Errorf("%v: %d", tc.err, rec.Code)
		}
	}
}

func TestAnUnknownAndAnInvalidPathAreTheRouters(t *testing.T) {
	api := &fakeAPI{}
	h := newHandler(t, api)
	for _, p := range []string{"/api/v1/albums/abc", "/api/v1/albums/abc/assets", "/api/v1/albums/1.5"} {
		if rec := do(h, "GET", p, "alice", ""); rec.Code != 400 {
			t.Errorf("%s: %d", p, rec.Code)
		}
	}
	if len(api.calls) != 0 {
		t.Fatalf("reached the operations: %v", api.calls)
	}
}

// The administrator's user list (amendment 456): the page is clamped as the old
// route clamped it, read in the scope of everyone, and encoded as the contract's
// ManagedUserDTO.
func TestListUsersClampsThePageAndReadsInTheScopeOfEveryone(t *testing.T) {
	api := &fakeAPI{}
	h := newHandler(t, api)
	for q, want := range map[string][2]int{
		"":                  {20, 0},
		"?limit=0":          {20, 0},
		"?limit=1000":       {100, 0},
		"?limit=2&offset=1": {2, 1},
		"?offset=-4":        {20, 0},
	} {
		rec := do(h, "GET", "/api/v1/users"+q, "admin", "")
		if rec.Code != 200 || api.ulimit != want || !api.scope.IsEveryone() {
			t.Fatalf("%q: %d %v %v", q, rec.Code, api.ulimit, api.scope)
		}
		body := decode[ListUsersResponseDTO](t, rec)
		if body.Limit != want[0] || body.Offset != want[1] || body.Users == nil || !strings.Contains(rec.Body.String(), `"users":[]`) {
			t.Fatalf("%q: body %s", q, rec.Body)
		}
	}
	n := len(api.calls)
	if rec := do(h, "GET", "/api/v1/users", "alice", ""); rec.Code != 403 {
		t.Fatalf("not an administrator: %d", rec.Code)
	}
	if rec := do(h, "GET", "/api/v1/users", "", ""); rec.Code != 401 {
		t.Fatalf("anonymous: %d", rec.Code)
	}
	if len(api.calls) != n {
		t.Fatalf("a refused caller reached the operations")
	}
}

func TestListUsersEncodesTheManagedUser(t *testing.T) {
	created := now.Add(-48 * time.Hour)
	api := &fakeAPI{users: store.UserListing{Total: 7, Users: []store.UserStats{
		{View: authcompose.View{User: auth.User{ID: 4, Username: "bob", DisplayName: "  ", Role: "ADMIN ", IsActive: true, CreatedAt: created, UpdatedAt: now, LastLogin: now}, Avatar: asset5.String()}, AssetCount: 11, AlbumCount: 3},
		{View: authcompose.View{User: auth.User{ID: 5, Username: "eve", DisplayName: "Eve", Role: "weird", CreatedAt: created, UpdatedAt: created}}},
	}}}
	rec := do(newHandler(t, api), "GET", "/api/v1/users", "admin", "")
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var generic struct {
		Users  []map[string]any `json:"users"`
		Total  int64            `json:"total"`
		Limit  int64            `json:"limit"`
		Offset int64            `json:"offset"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &generic); err != nil {
		t.Fatal(err)
	}
	if generic.Total != 7 || generic.Limit != 20 || generic.Offset != 0 || len(generic.Users) != 2 {
		t.Fatalf("%s", rec.Body)
	}
	b, e := generic.Users[0], generic.Users[1]
	for k, want := range map[string]any{
		"user_id": float64(4), "username": "bob", "display_name": "bob", "avatar_asset_id": asset5.String(), "is_active": true, "role": "admin",
		"asset_count": float64(11), "album_count": float64(3), "created_at": created.Format(time.RFC3339), "last_login": now.Format(time.RFC3339),
	} {
		if b[k] != want {
			t.Errorf("bob %s = %v, want %v", k, b[k], want)
		}
	}
	if perms, _ := b["permissions"].([]any); len(perms) == 0 {
		t.Errorf("an administrator has no permissions: %v", b["permissions"])
	}
	for k, want := range map[string]any{"display_name": "Eve", "role": "user", "is_active": false, "asset_count": float64(0), "album_count": float64(0)} {
		if e[k] != want {
			t.Errorf("eve %s = %v, want %v", k, e[k], want)
		}
	}
	for _, k := range []string{"avatar_asset_id", "last_login"} {
		if _, ok := e[k]; ok {
			t.Errorf("eve has %s", k)
		}
	}
	if _, ok := e["permissions"].([]any); !ok {
		t.Errorf("permissions of a user = %v, want a list", e["permissions"])
	}
}
