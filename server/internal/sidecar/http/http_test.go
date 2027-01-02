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
	"lumilio.dev/server/internal/httpapi/httpapitest"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/sidecar/ops"
	"lumilio.dev/server/internal/sidecar/store"
)

var now = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

// fakeAPI scripts what the operations answer and records what a route asked.
type fakeAPI struct {
	locateErr error
	stored    []byte
	readErr   error
	writeErr  error

	page     store.EditedPage
	gotScope owner.Scope
	gotQuery store.EditedQuery

	gotWho   asset.Caller
	gotAsset id.ID
	gotReads ops.StudioReads
	// located and writeLocated count the two entry points: a PUT reaches the
	// write one, which needs no request reader.
	located, writeLocated int
	written               [][]byte
}

func (f *fakeAPI) Locate(_ *catalog.Reader, _ ops.Originals, dl wait.Deadline, who asset.Caller, a id.ID) (ops.Located, error) {
	f.located++
	return f.locate(dl, who, a)
}

func (f *fakeAPI) LocateForWrite(dl wait.Deadline, who asset.Caller, a id.ID) (ops.Located, error) {
	f.writeLocated++
	return f.locate(dl, who, a)
}

func (f *fakeAPI) locate(_ wait.Deadline, who asset.Caller, a id.ID) (ops.Located, error) {
	f.gotWho, f.gotAsset = who, a
	if f.locateErr != nil {
		return ops.Located{}, f.locateErr
	}
	w, h := int32(6000), int32(4000)
	return ops.Located{Asset: a, Source: ops.Source{
		OriginalFilename: "IMG_0001.jpg", StoragePath: "inbox/IMG_0001.jpg", MimeType: "image/jpeg", FileSize: 1048576, Hash: "abcd", Width: &w, Height: &h,
	}}, nil
}

func (f *fakeAPI) ReadStudio(reads ops.StudioReads, _ wait.Deadline, _ ops.Located) ([]byte, error) {
	f.gotReads = reads
	return f.stored, f.readErr
}

func (f *fakeAPI) WriteStudio(_ wait.Deadline, _ ops.Located, data []byte) error {
	f.written = append(f.written, data)
	return f.writeErr
}

func (f *fakeAPI) EditedAssets(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, q store.EditedQuery) (store.EditedPage, error) {
	f.gotScope, f.gotQuery = sc, q
	return f.page, f.readErr
}

func (f *fakeAPI) Now() time.Time { return now }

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

var asset5 = id.Nth(5)

func path() string { return "/api/v1/assets/" + asset5.String() + "/sidecar" }

// The two operations document themselves as the contract does (DESIGN 9.1).
func TestFragmentIsTheContracts(t *testing.T) {
	httpapitest.Fragment(t, func(a *httpapi.API) { Register(a, &fakeAPI{}, &fakeAPI{}) })
}

// A record never written reads as the server's own description of the
// original, exists false, version 1 (legacy: registerSidecar, GET).
func TestGetWithNoRecord(t *testing.T) {
	api := &fakeAPI{}
	rec := do(newHandler(t, api), "GET", path(), "alice", "")
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	got := decode[AssetSidecarResponseDTO](t, rec)
	if got.AssetID != asset5.String() || got.Exists || got.Sidecar.Version != 1 || got.Sidecar.AssetID != asset5.String() || !got.Sidecar.UpdatedAt.Equal(now) {
		t.Fatalf("%+v", got)
	}
	s := got.Sidecar.Source
	if s.OriginalFilename != "IMG_0001.jpg" || s.StoragePath != "inbox/IMG_0001.jpg" || s.MimeType != "image/jpeg" || s.FileSize != 1048576 ||
		s.Hash == nil || *s.Hash != "abcd" || s.Width == nil || *s.Width != 6000 || s.Height == nil || *s.Height != 4000 {
		t.Fatalf("source %+v", s)
	}
	if api.gotWho != (asset.Caller{Signed: true, User: alice}) || api.gotAsset != asset5 {
		t.Fatalf("asked as %+v for %v", api.gotWho, api.gotAsset)
	}
}

// A stored record is read over the defaults, a missing version is 1 and a
// missing asset id is the asset's.
func TestGetWithARecord(t *testing.T) {
	api := &fakeAPI{stored: []byte(`{"source":{"original_filename":"stored.jpg","storage_path":"old/stored.jpg","mime_type":"image/png","file_size":7},"adjustments":{"exposure":0.5,"crop":{"x":1,"y":2,"width":3,"height":4}},"layers":[{"id":"l1","type":"text","x":0.5,"y":0.9,"rotation":0,"opacity":1,"fromTemplate":true,"text":"X-T5"}],"updated_at":"2026-01-02T03:04:05Z"}`)}
	rec := do(newHandler(t, api), "GET", path(), "admin", "")
	got := decode[AssetSidecarResponseDTO](t, rec)
	if rec.Code != 200 || !got.Exists || got.Sidecar.Version != 1 || got.Sidecar.AssetID != asset5.String() ||
		got.Sidecar.Adjustments.Exposure != 0.5 || got.Sidecar.Adjustments.Crop == nil || got.Sidecar.Adjustments.Crop.Height != 4 ||
		len(got.Sidecar.Layers) != 1 || got.Sidecar.Layers[0].Text == nil || *got.Sidecar.Layers[0].Text != "X-T5" ||
		!got.Sidecar.UpdatedAt.Equal(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)) {
		t.Fatalf("%d %+v", rec.Code, got)
	}
	// the source is the stored one, not the server's: the unmarshal is over the
	// server's description, and what the record says replaces it (legacy:
	// assets.go:468-478); what it leaves out stays the server's
	s := got.Sidecar.Source
	if s.OriginalFilename != "stored.jpg" || s.StoragePath != "old/stored.jpg" || s.MimeType != "image/png" || s.FileSize != 7 ||
		s.Hash == nil || *s.Hash != "abcd" {
		t.Fatalf("source %+v", s)
	}
	if !api.gotWho.Admin {
		t.Fatalf("who %+v", api.gotWho)
	}
}

func TestGetOfAnAnonymousCallerAsksAsNobody(t *testing.T) {
	api := &fakeAPI{locateErr: problem.Refuse(problem.AuthAuthenticationRequired, errors.New("authentication required"))}
	rec := do(newHandler(t, api), "GET", path(), "", "")
	if rec.Code != 401 || (api.gotWho != asset.Caller{}) {
		t.Fatalf("%d %s, who %+v", rec.Code, rec.Body.String(), api.gotWho)
	}
}

func TestRefusalsAreTheirRows(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want int
	}{
		{problem.Refuse(problem.AboutNotFound, errors.New("no")), 404},
		{problem.Refuse(problem.AuthPermissionDenied, errors.New("no")), 403},
		{problem.Refuse(problem.AboutConflict, errors.New("offline")), 409},
		{problem.Refuse(problem.RepositoryBusy, errors.New("busy")), 503},
		{errors.New("unavailable"), 500},
	} {
		rec := do(newHandler(t, &fakeAPI{locateErr: tc.err}), "GET", path(), "alice", "")
		if rec.Code != tc.want {
			t.Errorf("%v: %d", tc.err, rec.Code)
		}
	}
}

func TestGetOfAnUnreadableRecordIsInternal(t *testing.T) {
	rec := do(newHandler(t, &fakeAPI{stored: []byte(`{not json`)}), "GET", path(), "alice", "")
	if rec.Code != 500 {
		t.Fatalf("%d", rec.Code)
	}
	rec = do(newHandler(t, &fakeAPI{readErr: problem.Refuse(problem.RepositoryBusy, errors.New("busy"))}), "GET", path(), "alice", "")
	if rec.Code != 503 {
		t.Fatalf("%d", rec.Code)
	}
}

// The server fills in version, asset_id, source and updated_at, so a client may
// leave them out; the edit fields stay as sent (SkipValidateBody).
func TestPutStoresTheEditAndFillsInTheRest(t *testing.T) {
	api := &fakeAPI{}
	body := `{"version": 9, "asset_id": "other", "adjustments": {"exposure": 1.5, "flipHorizontal": true}, "canvas": {"pad": {"bottom": 0.18}, "background": {"kind": "solid", "color": "#fff"}}, "unknown": 1}`
	rec := do(newHandler(t, api), "PUT", path(), "alice", body)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	got := decode[AssetSidecarResponseDTO](t, rec)
	if !got.Exists || got.AssetID != asset5.String() || got.Sidecar.Version != 1 || got.Sidecar.AssetID != asset5.String() ||
		!got.Sidecar.UpdatedAt.Equal(now) || got.Sidecar.Source.StoragePath != "inbox/IMG_0001.jpg" ||
		got.Sidecar.Adjustments.Exposure != 1.5 || !got.Sidecar.Adjustments.FlipHorizontal ||
		got.Sidecar.Canvas == nil || got.Sidecar.Canvas.Pad.Bottom != 0.18 {
		t.Fatalf("%+v", got)
	}
	// a Write route carries no request reader, so the PUT must not use the GET's entry point
	if api.located != 0 || api.writeLocated != 1 {
		t.Fatalf("locate %d, locate for write %d", api.located, api.writeLocated)
	}
	if len(api.written) != 1 {
		t.Fatalf("%d writes", len(api.written))
	}
	// the bytes are the response's sidecar, two-space indented (legacy: MarshalIndent)
	var stored LumilioSidecarV1DTO
	if err := json.Unmarshal(api.written[0], &stored); err != nil || stored.Version != 1 || stored.AssetID != asset5.String() {
		t.Fatalf("stored %s: %v", api.written[0], err)
	}
	if !strings.HasPrefix(string(api.written[0]), "{\n  \"version\": 1,\n  \"asset_id\": \"") || strings.HasSuffix(string(api.written[0]), "\n") {
		t.Fatalf("encoding %q", api.written[0])
	}
}

func TestPutRefusesWhatItCannotRead(t *testing.T) {
	api := &fakeAPI{}
	h := newHandler(t, api)
	for name, body := range map[string]string{"no body": "", "not json": "{nope", "wrong shape": `{"version": "one"}`} {
		if rec := do(h, "PUT", path(), "alice", body); rec.Code != 400 {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
	if len(api.written) != 0 || api.gotAsset != (id.ID{}) {
		t.Fatalf("a refused body reached the operations: %+v", api)
	}
}

func TestPutAnswersTheRefusalsOfTheOperations(t *testing.T) {
	for _, tc := range []struct {
		api  *fakeAPI
		want int
	}{
		{&fakeAPI{locateErr: problem.Refuse(problem.AboutNotFound, errors.New("no"))}, 404},
		{&fakeAPI{writeErr: problem.Refuse(problem.RepositoryBusy, errors.New("busy"))}, 503},
		{&fakeAPI{writeErr: errors.New("disk")}, 500},
	} {
		if rec := do(newHandler(t, tc.api), "PUT", path(), "alice", `{}`); rec.Code != tc.want {
			t.Errorf("%d, want %d", rec.Code, tc.want)
		}
	}
}

func TestAnInvalidAssetIDIsBadRequest(t *testing.T) {
	rec := do(newHandler(t, &fakeAPI{}), "GET", "/api/v1/assets/not-a-uuid/sidecar", "alice", "")
	if rec.Code != 400 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}

// The recorded refusals of a body that does not decode and of an id that is
// no UUID are one about:blank 400 Problem with no extension member, and reach
// no operation (judge/recordings/sidecar-studio-edit-restart.json, steps with
// "adjustments": "bright" and /assets/nope/sidecar).
func TestBadRequestsAreTheRecordedProblem(t *testing.T) {
	for name, tc := range map[string]struct{ method, path, body string }{
		"a body of the wrong shape": {"PUT", path(), `{"adjustments": "bright"}`},
		"a PUT of a bad id":         {"PUT", "/api/v1/assets/nope/sidecar", `{"adjustments": {}}`},
		"a GET of a bad id":         {"GET", "/api/v1/assets/nope/sidecar", ""},
	} {
		api := &fakeAPI{}
		rec := do(newHandler(t, api), tc.method, tc.path, "admin", tc.body)
		if rec.Code != 400 || rec.Header().Get("Content-Type") != "application/problem+json" {
			t.Errorf("%s: %d %q %s", name, rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
			continue
		}
		got := decode[map[string]any](t, rec)
		if got["type"] != "about:blank" || got["status"] != float64(400) || len(got) != 3 {
			t.Errorf("%s: %v", name, got)
		}
		if api.located+api.writeLocated != 0 || len(api.written) != 0 {
			t.Errorf("%s reached the operations", name)
		}
	}
}

func TestEdited(t *testing.T) {
	api := &fakeAPI{page: store.EditedPage{Total: 3, Assets: []store.Edited{{Asset: asset5, OriginalFilename: "a.jpg", EditedAt: now}}}}
	h := newHandler(t, api)
	rec := do(h, "GET", "/api/v1/assets/edited?limit=5&offset=2&repository_id="+id.Nth(9).String(), "alice", "")
	got := decode[EditedAssetsResponseDTO](t, rec)
	if rec.Code != 200 || got.Total != 3 || got.Limit != 5 || got.Offset != 2 || len(got.Assets) != 1 ||
		got.Assets[0] != (EditedAssetDTO{AssetID: asset5.String(), OriginalFilename: "a.jpg", EditedAt: now}) {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if api.gotScope != owner.Of(alice) || api.gotQuery != (store.EditedQuery{Repository: id.Nth(9), Limit: 5, Offset: 2}) {
		t.Errorf("asked %+v in %+v", api.gotQuery, api.gotScope)
	}
	if rec := do(h, "GET", "/api/v1/assets/edited?limit=500&offset=-1", "admin", ""); rec.Code != 200 || api.gotScope != owner.Everyone() || api.gotQuery != (store.EditedQuery{Limit: 20}) {
		t.Errorf("%d, asked %+v in %+v", rec.Code, api.gotQuery, api.gotScope)
	}
	if rec := do(h, "GET", "/api/v1/assets/edited?repository_id=x", "alice", ""); rec.Code != 400 && rec.Code != 422 {
		t.Errorf("a bad Repository: %d", rec.Code)
	}
	if rec := do(h, "GET", "/api/v1/assets/edited", "", ""); rec.Code != 401 {
		t.Errorf("nobody: %d", rec.Code)
	}
	api.page = store.EditedPage{}
	if rec := do(h, "GET", "/api/v1/assets/edited", "alice", ""); !strings.Contains(rec.Body.String(), `"assets":[]`) {
		t.Errorf("none: %s", rec.Body.String())
	}
}
