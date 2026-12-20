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
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/dto"
	"lumilio.dev/server/internal/httpapi/httpapitest"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/stack/store"
)

var now = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

// fakeAPI scripts what the operations answer and records what a route asked.
type fakeAPI struct {
	info    store.Info
	item    store.MediaItemInfo
	err     error
	created int

	gotWho    asset.Caller
	gotAsset  id.ID
	gotAssets []id.ID
	gotRepo   id.ID
	readers   []*catalog.Reader
	calls     []string
}

func (f *fakeAPI) Stack(r *catalog.Reader, _ wait.Deadline, who asset.Caller, a id.ID) (store.Info, error) {
	f.calls, f.gotWho, f.gotAsset = append(f.calls, "stack"), who, a
	f.readers = append(f.readers, r)
	return f.info, f.err
}

func (f *fakeAPI) MediaItem(r *catalog.Reader, _ wait.Deadline, who asset.Caller, a id.ID) (store.MediaItemInfo, error) {
	f.calls, f.gotWho, f.gotAsset = append(f.calls, "media-item"), who, a
	f.readers = append(f.readers, r)
	return f.item, f.err
}

func (f *fakeAPI) Create(_ wait.Deadline, who asset.Caller, assets []id.ID) (store.Info, error) {
	f.calls, f.gotWho, f.gotAssets = append(f.calls, "create"), who, assets
	return f.info, f.err
}

func (f *fakeAPI) Remove(_ wait.Deadline, who asset.Caller, a id.ID) error {
	f.calls, f.gotWho, f.gotAsset = append(f.calls, "remove"), who, a
	return f.err
}

func (f *fakeAPI) Detect(_ wait.Deadline, repository id.ID) (int, error) {
	f.calls, f.gotRepo = append(f.calls, "detect"), repository
	return f.created, f.err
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
	item1  = id.Nth(11)
	item2  = id.Nth(12)
	stack9 = id.Nth(9)
)

func stackPath() string { return "/api/v1/assets/" + asset5.String() + "/stack" }

// The five operations document themselves as the contract does (DESIGN
// 9.1, amendment 483).
func TestFragmentIsTheContracts(t *testing.T) {
	httpapitest.Fragment(t, func(a *httpapi.API) { Register(a, &fakeAPI{}, &fakeAPI{}) })
}

func TestGetStack(t *testing.T) {
	api := &fakeAPI{info: store.Info{ID: stack9, Kind: "burst", Members: []store.InfoMember{
		{Item: item1, Asset: asset5, Position: 0}, {Item: item2, Asset: id.Nth(6), Position: 1},
	}}}
	rec := do(newHandler(t, api), "GET", stackPath(), "alice", "")
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	got := decode[StackByAssetResponseDTO](t, rec)
	if got.AssetID != asset5.String() || got.Stack.StackID != stack9.String() || got.Stack.StackKind != "burst" || got.Stack.MemberCount != 2 ||
		len(got.Stack.Members) != 2 || got.Stack.Members[1].MediaItemID != item2.String() || got.Stack.Members[1].PrimaryAssetID != id.Nth(6).String() || got.Stack.Members[1].Position != 1 {
		t.Fatalf("%+v", got)
	}
	if api.gotWho != (asset.Caller{Signed: true, User: alice}) || api.gotAsset != asset5 {
		t.Errorf("asked as %+v for %v", api.gotWho, api.gotAsset)
	}
	if api.readers[0] != nil {
		t.Error("a read route handed the operations a reader it was not given")
	}
}

func TestAnEmptyStackAnswersAnEmptyArray(t *testing.T) {
	rec := do(newHandler(t, &fakeAPI{info: store.Info{ID: stack9, Kind: "manual"}}), "GET", stackPath(), "alice", "")
	if !strings.Contains(rec.Body.String(), `"members":[]`) || !strings.Contains(rec.Body.String(), `"member_count":0`) {
		t.Errorf("%s", rec.Body.String())
	}
}

func TestGetMediaItem(t *testing.T) {
	api := &fakeAPI{item: store.MediaItemInfo{ID: item1, Kind: "live_photo", Primary: asset5, Components: []store.Component{
		{Asset: asset5, Relation: "live_photo_still", Position: 0}, {Asset: id.Nth(6), Relation: "live_photo_video", Position: 1},
	}}}
	rec := do(newHandler(t, api), "GET", "/api/v1/assets/"+asset5.String()+"/media-item", "alice", "")
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	got := decode[MediaItemByAssetResponseDTO](t, rec)
	if got.AssetID != asset5.String() || got.MediaItem.MediaItemID != item1.String() || got.MediaItem.MediaKind != "live_photo" ||
		got.MediaItem.PrimaryAssetID != asset5.String() || len(got.MediaItem.Components) != 2 ||
		got.MediaItem.Components[1].Relation != "live_photo_video" || got.MediaItem.Components[1].Position != 1 {
		t.Fatalf("%+v", got)
	}
}

func TestReadOfAnAnonymousCallerAsksAsNobody(t *testing.T) {
	api := &fakeAPI{err: problem.Refuse(problem.AuthAuthenticationRequired, errors.New("authentication required"))}
	rec := do(newHandler(t, api), "GET", stackPath(), "", "")
	if rec.Code != 401 || (api.gotWho != asset.Caller{}) {
		t.Fatalf("%d %s, who %+v", rec.Code, rec.Body.String(), api.gotWho)
	}
}

func TestCreate(t *testing.T) {
	api := &fakeAPI{info: store.Info{ID: stack9, Kind: "manual", Members: []store.InfoMember{{Item: item1, Asset: asset5}}}}
	a, b := id.Nth(5), id.Nth(6)
	rec := do(newHandler(t, api), "POST", "/api/v1/assets/stacks", "alice", `{"asset_ids":["`+a.String()+`","`+b.String()+`"]}`)
	if rec.Code != 201 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	got := decode[StackDTO](t, rec)
	if got.StackID != stack9.String() || got.StackKind != "manual" || got.MemberCount != 1 {
		t.Fatalf("%+v", got)
	}
	if len(api.gotAssets) != 2 || api.gotAssets[0] != a || api.gotAssets[1] != b || api.gotWho.User != alice {
		t.Errorf("asked %v as %+v", api.gotAssets, api.gotWho)
	}
}

func TestCreateRefusesWhatItCannotRead(t *testing.T) {
	api := &fakeAPI{}
	h := newHandler(t, api)
	a := id.Nth(5).String()
	for name, body := range map[string]string{
		"no body":       "",
		"not json":      "{nope",
		"one id":        `{"asset_ids":["` + a + `"]}`,
		"no ids":        `{"asset_ids":[]}`,
		"no member":     `{}`,
		"a bad id":      `{"asset_ids":["` + a + `","nope"]}`,
		"unknown field": `{"asset_ids":["` + a + `","` + a + `"],"x":1}`,
	} {
		rec := do(h, "POST", "/api/v1/assets/stacks", "alice", body)
		if rec.Code != 400 || rec.Header().Get("Content-Type") != "application/problem+json" {
			t.Errorf("%s: %d %q %s", name, rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
			continue
		}
		// the recorded answer (stacks-manual-lifecycle): about:blank, its
		// status and instance, nothing else
		if got := decode[map[string]any](t, rec); got["type"] != "about:blank" || got["status"] != float64(400) || len(got) != 3 {
			t.Errorf("%s: %v", name, got)
		}
	}
	if len(api.calls) != 0 {
		t.Fatalf("a refused body reached the operations: %v", api.calls)
	}
}

func TestCreateNeedsASession(t *testing.T) {
	api := &fakeAPI{}
	a := id.Nth(5).String()
	rec := do(newHandler(t, api), "POST", "/api/v1/assets/stacks", "", `{"asset_ids":["`+a+`","`+a+`"]}`)
	if rec.Code != 401 || len(api.calls) != 0 {
		t.Fatalf("%d %v", rec.Code, api.calls)
	}
}

func TestRemove(t *testing.T) {
	api := &fakeAPI{}
	rec := do(newHandler(t, api), "DELETE", stackPath(), "alice", "")
	if rec.Code != 200 || decode[dto.SuccessResponse](t, rec).Message != "Asset removed from stack" {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if api.gotAsset != asset5 || api.gotWho.User != alice {
		t.Errorf("asked %v as %+v", api.gotAsset, api.gotWho)
	}
}

func TestDetectIsAnAdministrators(t *testing.T) {
	api := &fakeAPI{created: 3}
	h := newHandler(t, api)
	repository := id.Nth(7)
	path := "/api/v1/repositories/" + repository.String() + "/stacks/detect"
	rec := do(h, "POST", path, "admin", "")
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	got := decode[AutoDetectStacksResponseDTO](t, rec)
	if got.RepositoryID != repository.String() || got.StacksCreated != 3 || api.gotRepo != repository {
		t.Fatalf("%+v asked %v", got, api.gotRepo)
	}
	if rec := do(h, "POST", path, "alice", ""); rec.Code != 403 {
		t.Errorf("a user: %d", rec.Code)
	}
	if rec := do(h, "POST", path, "", ""); rec.Code != 401 {
		t.Errorf("nobody: %d", rec.Code)
	}
	if len(api.calls) != 1 {
		t.Errorf("a refused caller reached the operations: %v", api.calls)
	}
}

func TestRefusalsAreTheirRows(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want int
	}{
		{problem.Refuse(problem.AboutNotFound, errors.New("no")), 404},
		{problem.Refuse(problem.AuthPermissionDenied, errors.New("no")), 403},
		{problem.Refuse(problem.AboutConflict, errors.New("stacked")), 409},
		{problem.Refuse(problem.StackOwnersDiffer, errors.New("owners")), 400},
		{errors.New("boom"), 500},
	} {
		a := id.Nth(5).String()
		rec := do(newHandler(t, &fakeAPI{err: tc.err}), "POST", "/api/v1/assets/stacks", "alice", `{"asset_ids":["`+a+`","`+a+`"]}`)
		if rec.Code != tc.want {
			t.Errorf("%v: %d", tc.err, rec.Code)
		}
	}
}

func TestAnInvalidAssetIDIsBadRequest(t *testing.T) {
	for _, method := range []string{"GET", "DELETE"} {
		api := &fakeAPI{}
		rec := do(newHandler(t, api), method, "/api/v1/assets/not-a-uuid/stack", "alice", "")
		if rec.Code != 400 || len(api.calls) != 0 {
			t.Fatalf("%s: %d %s, calls %v", method, rec.Code, rec.Body.String(), api.calls)
		}
		if got := decode[map[string]any](t, rec); got["type"] != "about:blank" || len(got) != 3 {
			t.Errorf("%s: %v", method, got)
		}
	}
}
