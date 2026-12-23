package http

import (
	"encoding/json"
	"errors"
	"fmt"
	nethttp "net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"lumilio.dev/server/internal/album"
	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/asset/compose"
	"lumilio.dev/server/internal/asset/ops"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/httpapitest"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/storage"
)

var now = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

const admin, alice = owner.UserID(1), owner.UserID(2)

var a1 = id.Nth(11)

// fakeReads and fakeWrites script what the operations answer and record what a
// route asked.
type fakeReads struct {
	detail compose.Read
	exif   map[string]any
	tags   []assetstore.TagOn
	vocab  []assetstore.Tag
	err    error

	who     asset.Caller
	scope   owner.Scope
	query   string
	limit   int
	readers []*catalog.Reader
	calls   []string
}

func (f *fakeReads) Detail(r *catalog.Reader, _ wait.Deadline, who asset.Caller, _ id.ID) (compose.Read, error) {
	f.calls, f.who, f.readers = append(f.calls, "detail"), who, append(f.readers, r)
	return f.detail, f.err
}

func (f *fakeReads) Exif(r *catalog.Reader, _ wait.Deadline, who asset.Caller, _ id.ID) (map[string]any, error) {
	f.calls, f.who, f.readers = append(f.calls, "exif"), who, append(f.readers, r)
	return f.exif, f.err
}

func (f *fakeReads) Tags(r *catalog.Reader, _ wait.Deadline, who asset.Caller, _ id.ID) ([]assetstore.TagOn, error) {
	f.calls, f.who, f.readers = append(f.calls, "tags"), who, append(f.readers, r)
	return f.tags, f.err
}

func (f *fakeReads) Vocabulary(r *catalog.Reader, _ wait.Deadline, sc owner.Scope, query string, limit int) ([]assetstore.Tag, error) {
	f.calls, f.scope, f.query, f.limit, f.readers = append(f.calls, "vocabulary"), sc, query, limit, append(f.readers, r)
	return f.vocab, f.err
}

type fakeWrites struct {
	err error

	who     asset.Caller
	calls   []string
	raw     json.RawMessage
	rating  int64
	liked   bool
	text    string
	tagID   int64
	tasks   []string
	full    bool
	receipt id.ID
}

func (f *fakeWrites) UpdateSpecific(_ wait.Deadline, who asset.Caller, _ id.ID, raw json.RawMessage) error {
	f.calls, f.who, f.raw = append(f.calls, "specific"), who, raw
	return f.err
}

func (f *fakeWrites) Rate(_ wait.Deadline, who asset.Caller, _ id.ID, rating int64) error {
	f.calls, f.who, f.rating = append(f.calls, "rate"), who, rating
	return f.err
}

func (f *fakeWrites) Like(_ wait.Deadline, who asset.Caller, _ id.ID, liked bool) error {
	f.calls, f.who, f.liked = append(f.calls, "like"), who, liked
	return f.err
}

func (f *fakeWrites) RateAndLike(_ wait.Deadline, who asset.Caller, _ id.ID, rating int64, liked bool) error {
	f.calls, f.who, f.rating, f.liked = append(f.calls, "pair"), who, rating, liked
	return f.err
}

func (f *fakeWrites) Describe(_ wait.Deadline, who asset.Caller, _ id.ID, text string) error {
	f.calls, f.who, f.text = append(f.calls, "describe"), who, text
	return f.err
}

func (f *fakeWrites) AddTag(_ wait.Deadline, who asset.Caller, _ id.ID, name string) (assetstore.Tag, error) {
	f.calls, f.who, f.text = append(f.calls, "add-tag"), who, name
	return assetstore.Tag{ID: 4, Name: strings.TrimSpace(name), Category: "ignored"}, f.err
}

func (f *fakeWrites) RemoveTag(_ wait.Deadline, who asset.Caller, _ id.ID, tagID int64) error {
	f.calls, f.who, f.tagID = append(f.calls, "remove-tag"), who, tagID
	return f.err
}

func (f *fakeWrites) Reprocess(_ wait.Deadline, who asset.Caller, _ id.ID, tasks []string, full bool) (ops.Reprocessed, error) {
	f.calls, f.who, f.tasks, f.full = append(f.calls, "reprocess"), who, tasks, full
	return ops.Reprocessed{Receipt: f.receipt}, f.err
}

// testReader is the generation reader the router is bound with; a Read route
// must pass it on.
var testReader = &catalog.Reader{}

func newHandler(t *testing.T, r *fakeReads, w *fakeWrites) nethttp.Handler {
	t.Helper()
	tokens := map[string]httpapi.Principal{"admin": {User: admin, Admin: true}, "alice": {User: alice}}
	h, err := httpapi.Bind(httpapi.Config{
		Registrations: []httpapi.Registration{func(a *httpapi.API) { Register(a, r, w) }},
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
		Clock: clock.NewFake(now), IDs: &id.Sequence{}, Reader: testReader,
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

func body(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("body %q: %v", rec.Body.String(), err)
	}
	return v
}

func newPair(t *testing.T) (nethttp.Handler, *fakeReads, *fakeWrites) {
	r, w := &fakeReads{}, &fakeWrites{receipt: id.Nth(500)}
	return newHandler(t, r, w), r, w
}

var assetPath = "/api/v1/assets/" + a1.String()

// What Register documents is the contract's fragment of the twelve
// operations, byte for byte.
func TestRegistrationIsTheContractsFragment(t *testing.T) {
	httpapitest.Fragment(t, func(a *httpapi.API) { Register(a, &fakeReads{}, &fakeWrites{}) })
}

// The twelve operations are registered in the old order (legacy: assets.go:
// 186-197, the tag operations first).
func TestRegistersTheTwelveOperationsInTheOldOrder(t *testing.T) {
	api := httpapi.NewSpecAPI()
	Register(api, &fakeReads{}, &fakeWrites{})
	if err := api.Err(); err != nil {
		t.Fatal(err)
	}
	const base = "/api/v1/assets"
	want := []string{
		"GET " + base + "/tags", "GET " + base + "/{id}/tags", "POST " + base + "/{id}/tags", "DELETE " + base + "/{id}/tags/{tagId}",
		"GET " + base + "/{id}", "GET " + base + "/{id}/exif", "PUT " + base + "/{id}",
		"PUT " + base + "/{id}/rating", "PUT " + base + "/{id}/like", "PUT " + base + "/{id}/rating-and-like", "PUT " + base + "/{id}/description",
		"POST " + base + "/{id}/reprocess",
	}
	if got := api.Operations(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("operations = %v, want %v", got, want)
	}
}

// The four GETs are Read and the eight changes Write (DESIGN 9.3).
// httpapi.Register refuses only a read marked Write, so the access each
// operation was registered with is read back from what huma recorded.
func TestTheGETsAreReadAndTheChangesWrite(t *testing.T) {
	api := httpapi.NewSpecAPI()
	Register(api, &fakeReads{}, &fakeWrites{})
	if err := api.Err(); err != nil {
		t.Fatal(err)
	}
	n := 0
	for path, item := range api.OpenAPI().Paths {
		for method, op := range map[string]*huma.Operation{
			nethttp.MethodGet: item.Get, nethttp.MethodHead: item.Head, nethttp.MethodPost: item.Post, nethttp.MethodPut: item.Put,
			nethttp.MethodPatch: item.Patch, nethttp.MethodDelete: item.Delete, nethttp.MethodOptions: item.Options, nethttp.MethodTrace: item.Trace,
		} {
			if op == nil {
				continue
			}
			n++
			want := httpapi.Write
			if method == nethttp.MethodGet {
				want = httpapi.Read
			}
			if got := registeredAccess(t, op); got != want {
				t.Errorf("%s %s has access %v, want %v", method, path, got, want)
			}
		}
	}
	if n != 12 {
		t.Errorf("%d operations", n)
	}
}

// registeredAccess is the Access httpapi.Register gave op: the access field of
// the binding it keeps in the operation's metadata for the adapter.
func registeredAccess(t *testing.T, op *huma.Operation) httpapi.Access {
	t.Helper()
	for _, v := range op.Metadata {
		rv := reflect.ValueOf(v)
		if rv.Kind() != reflect.Pointer || rv.Elem().Kind() != reflect.Struct {
			continue
		}
		if f := rv.Elem().FieldByName("access"); f.IsValid() && f.Type() == reflect.TypeFor[httpapi.Access]() {
			return httpapi.Access(f.Uint())
		}
	}
	t.Fatalf("%s %s: no binding with an access in its metadata", op.Method, op.Path)
	return 0
}

// Every route takes an anonymous caller to the operation, which decides: the
// gate is Initialized with OptionalUser, as the old guards were.
func TestRoutesReachTheOperationAnonymously(t *testing.T) {
	for _, c := range []struct{ method, path, body string }{
		{"GET", assetPath, ""},
		{"GET", assetPath + "/exif", ""},
		{"GET", assetPath + "/tags", ""},
		{"PUT", assetPath, `{}`},
		{"PUT", assetPath + "/rating", `{"rating":2}`},
		{"PUT", assetPath + "/like", `{"liked":true}`},
		{"PUT", assetPath + "/rating-and-like", `{}`},
		{"PUT", assetPath + "/description", `{"description":"d"}`},
		{"POST", assetPath + "/tags", `{"tag_name":"x"}`},
		{"DELETE", assetPath + "/tags/4", ""},
		{"POST", assetPath + "/reprocess", ""},
	} {
		h, r, w := newPair(t)
		r.err = problem.Refuse(problem.AuthAuthenticationRequired, errors.New("authentication required"))
		w.err = r.err
		rec := do(h, c.method, c.path, "", c.body)
		if len(r.calls)+len(w.calls) != 1 || rec.Code != 401 {
			t.Errorf("%s %s: %d, calls %v %v", c.method, c.path, rec.Code, r.calls, w.calls)
		}
	}
}

func TestReadRoutesUseTheRequestsReader(t *testing.T) {
	h, r, _ := newPair(t)
	for _, p := range []string{"/api/v1/assets/tags", assetPath, assetPath + "/exif", assetPath + "/tags"} {
		r.exif = map[string]any{}
		if rec := do(h, "GET", p, "alice", ""); rec.Code != 200 {
			t.Errorf("%s: %d %s", p, rec.Code, rec.Body)
		}
	}
	if len(r.readers) != 4 {
		t.Fatalf("calls %v", r.calls)
	}
	// A Read route's handler holds only what its ReadScope gives it: the
	// request's own reader, the one the router was bound with.
	for _, rd := range r.readers {
		if rd != testReader {
			t.Error("a read ran on a reader the request did not carry")
		}
	}
}

func TestCallerOf(t *testing.T) {
	h, r, w := newPair(t)
	do(h, "GET", assetPath+"/tags", "alice", "")
	if r.who != (asset.Caller{Signed: true, User: alice}) {
		t.Errorf("user %+v", r.who)
	}
	do(h, "GET", assetPath+"/tags", "admin", "")
	if r.who != (asset.Caller{Signed: true, User: admin, Admin: true}) {
		t.Errorf("admin %+v", r.who)
	}
	do(h, "GET", assetPath+"/tags", "", "")
	if r.who != (asset.Caller{}) {
		t.Errorf("anonymous %+v", r.who)
	}
	do(h, "PUT", assetPath+"/like", "alice", `{"liked":true}`)
	if w.who != (asset.Caller{Signed: true, User: alice}) {
		t.Errorf("writer %+v", w.who)
	}
}

// The tag vocabulary is read in the caller's ReadScope (amendment 567, B3
// fixed): a user's own, every owner's for an administrator; the query and the
// limit as sent.
func TestVocabulary(t *testing.T) {
	h, r, _ := newPair(t)
	r.vocab = []assetstore.Tag{{ID: 2, Name: "PARIS"}, {ID: 1, Name: "paris", Category: "place"}}
	for as, want := range map[string]owner.Scope{"alice": owner.Of(alice), "admin": owner.Everyone()} {
		r.scope = owner.Scope{}
		rec := do(h, "GET", "/api/v1/assets/tags?q=par&limit=5", as, "")
		if rec.Code != 200 || r.scope != want || r.query != "par" || r.limit != 5 {
			t.Fatalf("%q: %d scope %v (want %v) query %q limit %d", as, rec.Code, r.scope, want, r.query, r.limit)
		}
	}
	rec := do(h, "GET", "/api/v1/assets/tags", "alice", "")
	if got := rec.Body.String(); strings.TrimSpace(got) != `{"tags":[{"tag_id":2,"tag_name":"PARIS"},{"tag_id":1,"tag_name":"paris","category":"place"}]}` {
		t.Errorf("body %s", got)
	}
	if r.limit != 20 {
		t.Errorf("the default limit is the contract's 20, got %d", r.limit)
	}
	r.vocab = nil
	if got := strings.TrimSpace(do(h, "GET", "/api/v1/assets/tags", "alice", "").Body.String()); got != `{"tags":[]}` {
		t.Errorf("empty: %s", got)
	}
}

// Amendment 567 (B3): the tag vocabulary needs a signed-in caller. No header
// and a token the verifier refuses ("Bearer junk") are anonymous on this
// OptionalUser route and answer 401 auth/authentication-required before the
// read; a query huma refuses keeps its 400.
func TestVocabularyNeedsACaller(t *testing.T) {
	h, r, _ := newPair(t)
	r.err = errors.New("the read was called")
	for _, as := range []string{"", "junk"} {
		for _, path := range []string{"/api/v1/assets/tags", "/api/v1/assets/tags?q=par&limit=5"} {
			rec := do(h, "GET", path, as, "")
			if rec.Code != 401 || rec.Header().Get("Content-Type") != "application/problem+json" {
				t.Errorf("%s as %q: %d %s", path, as, rec.Code, rec.Body)
				continue
			}
			if got := body(t, rec)["type"]; got != "https://lumilio.org/problems/auth/authentication-required" {
				t.Errorf("%s as %q: type %v", path, as, got)
			}
		}
	}
	if rec := do(h, "GET", "/api/v1/assets/tags?limit=x", "", ""); rec.Code != 400 {
		t.Errorf("a limit huma refuses, anonymous: %d %s", rec.Code, rec.Body)
	}
	if len(r.calls) != 0 {
		t.Fatalf("a refused caller reached the read: %v", r.calls)
	}
}

func TestAssetTags(t *testing.T) {
	h, r, _ := newPair(t)
	r.tags = []assetstore.TagOn{{Tag: assetstore.Tag{ID: 2, Name: "PARIS"}, Confidence: 1, Source: "user"}}
	got := strings.TrimSpace(do(h, "GET", assetPath+"/tags", "alice", "").Body.String())
	if got != `{"tags":[{"tag_id":2,"tag_name":"PARIS","confidence":1,"source":"user"}]}` {
		t.Errorf("body %s", got)
	}
	r.tags = nil
	if got := strings.TrimSpace(do(h, "GET", assetPath+"/tags", "alice", "").Body.String()); got != `{"tags":[]}` {
		t.Errorf("empty: %s", got)
	}
}

func TestExif(t *testing.T) {
	h, r, _ := newPair(t)
	r.exif = map[string]any{"Make": "Canon"}
	got := strings.TrimSpace(do(h, "GET", assetPath+"/exif", "alice", "").Body.String())
	if got != `{"asset_id":"`+a1.String()+`","exif_raw":{"Make":"Canon"}}` {
		t.Errorf("body %s", got)
	}
	r.exif = nil
	if got := do(h, "GET", assetPath+"/exif", "alice", "").Body.String(); !strings.Contains(got, `"exif_raw":null`) {
		t.Errorf("a stored null: %s", got)
	}
	r.err = problem.Refuse(problem.AboutNotFound, errors.New("none"))
	if rec := do(h, "GET", assetPath+"/exif", "alice", ""); rec.Code != 404 {
		t.Errorf("%d", rec.Code)
	}
}

func fixtureDetail() compose.Read {
	rating := int64(4)
	width := int64(640)
	taken := time.Date(2021, 6, 15, 8, 30, 0, 0, time.UTC)
	cluster := int64(5)
	name := "Ann"
	faceID := "x"
	timeMs := int64(7)
	return compose.Read{
		Row: compose.Row{
			ID: a1, Owner: alice, Content: id.Nth(12), Type: asset.Photo, OriginalFilename: "a.jpg", MimeType: "image/jpeg",
			Width: &width, UploadTime: now, TakenTime: &taken, Lifecycle: asset.LifecycleActive,
			SpecificMetadata: `{"camera_make":"Canon"}`, Rating: &rating, Liked: true, Status: `{"state":"completed"}`,
		},
		FileSize: 22237, Hash: "abc",
		Thumbnails:  []compose.Thumbnail{{ID: 1, Size: "small", MimeType: "image/webp"}},
		Tags:        []compose.Tag{{ID: 2, Name: "paris", Confidence: 1, Source: "user"}},
		Albums:      []album.Membership{{Album: album.Album{ID: 3, Name: "Trip"}, Position: 2, AddedTime: now}},
		Predictions: []compose.Prediction{{Label: "owl", Score: 0.5}},
		OCR: &compose.OCR{Model: "m", Total: 1, ProcessingTimeMs: &timeMs, CreatedAt: now, UpdatedAt: now,
			Items: []compose.TextItem{{ID: 1, Text: "hi", Confidence: 0.5, BoundingBox: json.RawMessage(`[{"x":0}]`), TextLength: 2}}},
		Faces: &compose.Faces{Model: "f", Total: 1, CreatedAt: now, UpdatedAt: now,
			Items: []compose.Face{{ID: 9, FaceID: &faceID, BoundingBox: json.RawMessage(`{"x":1}`), Confidence: 0.9, IsPrimary: true, ClusterID: &cluster, ClusterName: &name}}},
	}
}

func TestDetailShape(t *testing.T) {
	h, r, _ := newPair(t)
	r.detail = fixtureDetail()
	got := body(t, do(h, "GET", assetPath, "alice", ""))
	for _, k := range []string{"asset_id", "owner_id", "content_id", "type", "original_filename", "mime_type", "file_size", "hash", "width", "height",
		"duration", "upload_time", "taken_time", "rating", "liked", "lifecycle_state", "specific_metadata", "status", "thumbnails", "tags", "albums", "species_predictions"} {
		if _, ok := got[k]; !ok {
			t.Errorf("no %s in %v", k, got)
		}
	}
	for _, k := range []string{"ocr_result", "face_result", "stack", "gps_latitude", "capture_offset_minutes"} {
		if _, ok := got[k]; ok {
			t.Errorf("%s is present by default or never: %v", k, got[k])
		}
	}
	if got["height"] != nil || got["duration"] != nil || got["owner_id"] != float64(alice) || got["rating"] != float64(4) || got["liked"] != true {
		t.Errorf("body %v", got)
	}
	if got["status"].(map[string]any)["state"] != "completed" || got["specific_metadata"].(map[string]any)["camera_make"] != "Canon" {
		t.Errorf("body %v", got)
	}
	ref := got["albums"].([]any)[0].(map[string]any)
	if ref["album_id"] != float64(3) || ref["album_name"] != "Trip" || ref["position"] != float64(2) || ref["added_time"] != now.UTC().Format(time.RFC3339Nano) {
		t.Errorf("album %v", ref)
	}

	// The include flags choose the relations; the OCR and the faces are off by
	// default and on by request.
	got = body(t, do(h, "GET", assetPath+"?include_ocr=true&include_faces=true&include_tags=false&include_thumbnails=false&include_species=false&include_albums=false", "alice", ""))
	for _, k := range []string{"tags", "thumbnails", "species_predictions", "albums"} {
		if _, ok := got[k]; ok {
			t.Errorf("%s was not asked for", k)
		}
	}
	ocr := got["ocr_result"].(map[string]any)
	if ocr["model_id"] != "m" || ocr["total_count"] != float64(1) || ocr["processing_time_ms"] != float64(7) ||
		ocr["text_items"].([]any)[0].(map[string]any)["text_length"] != float64(2) {
		t.Errorf("ocr %v", ocr)
	}
	face := got["face_result"].(map[string]any)["faces"].([]any)[0].(map[string]any)
	if face["is_primary"] != true || face["cluster_id"] != float64(5) || face["cluster_name"] != "Ann" || face["face_id"] != "x" {
		t.Errorf("face %v", face)
	}
	if _, ok := got["face_result"].(map[string]any)["processing_time_ms"]; ok {
		t.Error("a face result with no processing time carries one")
	}

	// A bad status column counts as processing, and a NULL document is null.
	d := fixtureDetail()
	d.Row.Status, d.Row.SpecificMetadata = `{"state":"weird"}`, ""
	r.detail = d
	got = body(t, do(h, "GET", assetPath, "alice", ""))
	if got["status"].(map[string]any)["state"] != "processing" || got["specific_metadata"] != nil {
		t.Errorf("body %v", got)
	}
}

func TestStatusState(t *testing.T) {
	for in, want := range map[string]string{
		"": "processing", "not json": "processing", `{}`: "processing", `{"state":"completed"}`: "completed",
		`{"state":"failed"}`: "failed", `{"state":"processing","message":"x"}`: "processing", `{"state":"Completed"}`: "processing", `[]`: "processing",
	} {
		if got := statusState(in); got != want {
			t.Errorf("%q: %s, want %s", in, got, want)
		}
	}
}

func TestEdits(t *testing.T) {
	h, _, w := newPair(t)
	msg := func(rec *httptest.ResponseRecorder) string {
		t.Helper()
		if rec.Code != 200 {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		return body(t, rec)["message"].(string)
	}
	if m := msg(do(h, "PUT", assetPath+"/rating", "alice", `{"rating":4}`)); m != "Rating updated successfully" || w.rating != 4 {
		t.Errorf("rating: %s %d", m, w.rating)
	}
	if m := msg(do(h, "PUT", assetPath+"/rating", "alice", `{}`)); m != "Rating updated successfully" || w.rating != 0 {
		t.Errorf("an absent rating is 0: %s %d", m, w.rating)
	}
	if m := msg(do(h, "PUT", assetPath+"/like", "alice", `{"liked":true}`)); m != "Like status updated successfully" || !w.liked {
		t.Errorf("like: %s %v", m, w.liked)
	}
	if m := msg(do(h, "PUT", assetPath+"/like", "alice", `{}`)); m != "Like status updated successfully" || w.liked {
		t.Errorf("an absent like is false: %s %v", m, w.liked)
	}
	if m := msg(do(h, "PUT", assetPath+"/rating-and-like", "alice", `{"rating":3}`)); m != "Rating and like status updated successfully" || w.rating != 3 || w.liked {
		t.Errorf("pair: %s %d %v", m, w.rating, w.liked)
	}
	if m := msg(do(h, "PUT", assetPath+"/description", "alice", `{"description":""}`)); m != "Description updated successfully" || w.text != "" {
		t.Errorf("description: %s %q", m, w.text)
	}
	if m := msg(do(h, "DELETE", assetPath+"/tags/9999", "alice", "")); m != "Tag removed successfully" || w.tagID != 9999 {
		t.Errorf("remove: %s %d", m, w.tagID)
	}
	if m := msg(do(h, "PUT", assetPath, "alice", `{"specific_metadata":{"camera_make":"X","anything":[1]}}`)); m != "Asset updated successfully" ||
		string(w.raw) != `{"camera_make":"X","anything":[1]}` {
		t.Errorf("specific: %s %s", m, w.raw)
	}
	// The document is read as sent, whichever shape: a string reaches the
	// operation, which refuses it (the old answer was 500).
	do(h, "PUT", assetPath, "alice", `{"specific_metadata":"text"}`)
	if string(w.raw) != `"text"` {
		t.Errorf("a string: %s", w.raw)
	}
	do(h, "PUT", assetPath, "alice", `{}`)
	if len(w.raw) != 0 {
		t.Errorf("no document: %s", w.raw)
	}
}

// What the contract's schema refuses never reaches the operation.
func TestRefusedBodies(t *testing.T) {
	for _, c := range []struct{ method, path, body string }{
		{"PUT", "/rating", `{"rating":6}`},
		{"PUT", "/rating", `{"rating":-1}`},
		{"PUT", "/rating", `{"rating":"five"}`},
		{"PUT", "/rating", `{"rating":3,"stars":3}`},
		{"PUT", "/like", `{"liked":"yes"}`},
		{"PUT", "/rating-and-like", `{"liked":true,"rating":9}`},
		{"PUT", "/description", `{"description":5}`},
		{"POST", "/tags", `{"tag_name":""}`},
		{"POST", "/tags", `{}`},
		{"POST", "/tags", `{"confidence":1,"tag_name":"x"}`},
		{"DELETE", "/tags/paris", ``},
		{"PUT", "", ``},
	} {
		h, _, w := newPair(t)
		if rec := do(h, c.method, assetPath+c.path, "alice", c.body); rec.Code != 400 || len(w.calls) != 0 {
			t.Errorf("%s %s %s: %d, calls %v", c.method, c.path, c.body, rec.Code, w.calls)
		}
	}
	h, _, w := newPair(t)
	if rec := do(h, "PUT", "/api/v1/assets/not-a-uuid/rating", "alice", `{"rating":1}`); rec.Code != 400 || len(w.calls) != 0 {
		t.Errorf("a bad id: %d", rec.Code)
	}
}

func TestAddTag(t *testing.T) {
	h, _, w := newPair(t)
	rec := do(h, "POST", assetPath+"/tags", "alice", `{"tag_name":"  padded  "}`)
	if rec.Code != 200 || w.text != "  padded  " {
		t.Fatalf("%d asked %q", rec.Code, w.text)
	}
	if got := strings.TrimSpace(rec.Body.String()); got != `{"tag_id":4,"tag_name":"padded","source":"user"}` {
		t.Errorf("body %s", got)
	}
}

func TestReprocess(t *testing.T) {
	h, _, w := newPair(t)
	rec := do(h, "POST", assetPath+"/reprocess", "alice", "")
	if rec.Code != 200 || len(w.tasks) != 0 || w.full {
		t.Fatalf("no body: %d %v %v", rec.Code, w.tasks, w.full)
	}
	got := body(t, rec)
	if got["asset_id"] != a1.String() || got["receipt_id"] != id.Nth(500).String() || got["status"] != "queued" || got["message"] != "Reprocessing request accepted" {
		t.Errorf("body %v", got)
	}
	do(h, "POST", assetPath+"/reprocess", "alice", `{"tasks":["analyze","enrich"],"force_full_retry":true,"extra":1}`)
	if len(w.tasks) != 2 || w.tasks[1] != "enrich" || !w.full {
		t.Errorf("tasks %v full %v: unknown members are ignored", w.tasks, w.full)
	}
	do(h, "POST", assetPath+"/reprocess", "alice", `{"tasks":"analyze"}`)
	if len(w.calls) != 2 {
		t.Errorf("a body of the wrong shape reached the operation: %v", w.calls)
	}
	if rec := do(h, "POST", assetPath+"/reprocess", "alice", `{"tasks":"analyze"}`); rec.Code != 400 {
		t.Errorf("%d", rec.Code)
	}
}

// A Problem the operation raises is the answer, with its own status; the
// errors are the ones the operations' decisions return (internal/asset/ops).
func TestRefusalsAreAnswered(t *testing.T) {
	h, r, w := newPair(t)
	r.err = problem.Refuse(problem.AboutNotFound, fmt.Errorf("read an Asset: %w", compose.ErrNoAsset))
	if rec := do(h, "GET", assetPath, "alice", ""); rec.Code != 404 {
		t.Errorf("detail: %d", rec.Code)
	}
	r.err = problem.Refuse(problem.AuthAuthenticationRequired, errors.New("authentication required"))
	if rec := do(h, "GET", assetPath+"/tags", "", ""); rec.Code != 401 {
		t.Errorf("tags: %d", rec.Code)
	}
	w.err = problem.Refuse(problem.AuthPermissionDenied, errors.New("access denied"))
	if rec := do(h, "PUT", assetPath+"/like", "alice", `{"liked":true}`); rec.Code != 403 {
		t.Errorf("like: %d", rec.Code)
	}
	w.err = problem.Refuse(problem.AboutBadRequest, fmt.Errorf("%w: queue", ops.ErrInvalidStage))
	if rec := do(h, "POST", assetPath+"/reprocess", "alice", `{"tasks":["queue"]}`); rec.Code != 400 {
		t.Errorf("reprocess stage: %d", rec.Code)
	}
	w.err = problem.Refuse(problem.RepositoryBusy, fmt.Errorf("repository is unavailable or has active work: %w", storage.ErrRepositoryBusy))
	if rec := do(h, "POST", assetPath+"/reprocess", "alice", ""); rec.Code != 503 || rec.Header().Get("Retry-After") == "" {
		t.Errorf("reprocess busy: %d %v", rec.Code, rec.Header())
	}
	w.err = problem.Refuse(problem.AboutConflict, fmt.Errorf("%w: /repo", storage.ErrRepositoryOffline))
	if rec := do(h, "POST", assetPath+"/reprocess", "alice", ""); rec.Code != 409 {
		t.Errorf("reprocess offline: %d", rec.Code)
	}
	// The handle open's own refusals of the row's reachability, as locate
	// maps them (DESIGN 11, amendment 529): busy is 503, offline 409.
	w.err = problem.Refuse(problem.RepositoryBusy, fmt.Errorf("%w: repository is under maintenance", repofs.ErrBusy))
	if rec := do(h, "POST", assetPath+"/reprocess", "alice", ""); rec.Code != 503 || rec.Header().Get("Retry-After") == "" {
		t.Errorf("reprocess, an open refused busy: %d %v", rec.Code, rec.Header())
	}
	w.err = problem.Refuse(problem.AboutConflict, fmt.Errorf("%w: reachability=offline", repofs.ErrOffline))
	if rec := do(h, "POST", assetPath+"/reprocess", "alice", ""); rec.Code != 409 {
		t.Errorf("reprocess, an open refused offline: %d", rec.Code)
	}
	_, w.err = ops.NormalizeSpecific(asset.Photo, json.RawMessage(`"x"`))
	if !errors.Is(w.err, ops.ErrSpecificMetadata) {
		t.Fatalf("the decision's error: %v", w.err)
	}
	if rec := do(h, "PUT", assetPath, "alice", `{"specific_metadata":"x"}`); rec.Code != 500 {
		t.Errorf("a document the type cannot decode: %d", rec.Code)
	}
}
