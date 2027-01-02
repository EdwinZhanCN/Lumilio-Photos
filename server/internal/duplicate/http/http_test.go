package http

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	nethttp "net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/duplicate"
	"lumilio.dev/server/internal/duplicate/ops"
	"lumilio.dev/server/internal/duplicate/store"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/httpapitest"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/trash"
)

var (
	epoch = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	gid   = id.Nth(30)
	repo  = id.Nth(31)
	keep  = id.Nth(32)
	dup   = id.Nth(33)
)

const admin, alice = owner.UserID(1), owner.UserID(2)

// requestReader stands for the reader a Read operation's scope carries.
var requestReader = &catalog.Reader{}

// fake is both values of the routes; what it answers is set by a test.
type fake struct {
	listing ops.Listing
	group   ops.Group
	sum     duplicate.Summary
	detect  ops.Detection
	merged  store.Merged
	err     error

	calls   []string
	readers []*catalog.Reader
	scope   owner.Scope
	filter  ops.Filter
	repo    id.ID
	gid     id.ID
	mergeIn ops.MergeIn
	user    owner.UserID
}

func (f *fake) Groups(r *catalog.Reader, _ wait.Deadline, sc owner.Scope, fl ops.Filter) (ops.Listing, error) {
	f.calls, f.readers, f.scope, f.filter = append(f.calls, "groups"), append(f.readers, r), sc, fl
	return f.listing, f.err
}

func (f *fake) Group(r *catalog.Reader, _ wait.Deadline, sc owner.Scope, g id.ID) (ops.Group, error) {
	f.calls, f.readers, f.scope, f.gid = append(f.calls, "group"), append(f.readers, r), sc, g
	return f.group, f.err
}

func (f *fake) Summary(rd *catalog.Reader, _ wait.Deadline, sc owner.Scope, r id.ID) (duplicate.Summary, error) {
	f.calls, f.readers, f.scope, f.repo = append(f.calls, "summary"), append(f.readers, rd), sc, r
	return f.sum, f.err
}

func (f *fake) Detect(_ wait.Deadline, sc owner.Scope, r id.ID) (ops.Detection, error) {
	f.calls, f.scope, f.repo = append(f.calls, "detect"), sc, r
	return f.detect, f.err
}

func (f *fake) Merge(_ wait.Deadline, sc owner.Scope, in ops.MergeIn) (store.Merged, error) {
	f.calls, f.scope, f.mergeIn = append(f.calls, "merge"), sc, in
	return f.merged, f.err
}

func (f *fake) Dismiss(_ wait.Deadline, sc owner.Scope, g id.ID) error {
	f.calls, f.scope, f.gid = append(f.calls, "dismiss"), sc, g
	return f.err
}

func (f *fake) Undo(_ wait.Deadline, sc owner.Scope, g id.ID, user owner.UserID) error {
	f.calls, f.scope, f.gid, f.user = append(f.calls, "undo"), sc, g, user
	return f.err
}

func newHandler(t *testing.T, f *fake) nethttp.Handler {
	t.Helper()
	tokens := map[string]httpapi.Principal{"admin": {User: admin, Admin: true}, "alice": {User: alice}}
	h, err := httpapi.Bind(httpapi.Config{
		Registrations: []httpapi.Registration{func(a *httpapi.API) { Register(a, f, f) }},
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
			Resolve: func(fa httpapi.Facts) (httpapi.Origin, error) {
				return httpapi.Origin{TargetOrigin: "http://" + fa.Host, BrowserOrigin: "http://" + fa.Host}, nil
			},
			Trusted:     func(httpapi.Facts, *httpapi.Origin) error { return nil },
			Normalize:   func(s string) (string, error) { return s, nil },
			CORSAllowed: func(string) bool { return false },
		},
		Reader: requestReader, Clock: clock.NewFake(epoch), IDs: &id.Sequence{},
	})
	if err != nil {
		t.Fatalf("bind: %v", err)
	}
	return h
}

func do(h nethttp.Handler, method, path, as, body string, headers ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	if as != "" {
		r.Header.Set("Authorization", "Bearer "+as)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func problemOf(t *testing.T, rec *httptest.ResponseRecorder) (int, string) {
	t.Helper()
	var p struct {
		Status int    `json:"status"`
		Type   string `json:"type"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatalf("body %q: %v", rec.Body.String(), err)
	}
	return p.Status, p.Type
}

func jsonOf(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("body %q: %v", rec.Body.String(), err)
	}
	return v
}

func aGroup() ops.Group {
	rating, w := int64(0), int64(640)
	taken := epoch.Add(-time.Hour)
	a := assetstore.Asset{
		ID: keep, Owner: alice, ContentID: id.Nth(40), Type: asset.Photo, OriginalFilename: "a.jpg", MimeType: "image/jpeg",
		Width: &w, UploadTime: epoch, TakenTime: &taken, Lifecycle: asset.LifecycleActive, Rating: &rating,
		SpecificMetadata: `{"camera_make":"Canon"}`, Status: `{"state":"completed"}`,
	}
	return ops.Group{
		Detail: duplicate.Detail{
			Group: duplicate.Group{
				ID: gid, Repository: repo, Owner: alice, Method: duplicate.MethodPHash, Status: duplicate.Pending, AssetCount: 2, TotalSize: 50,
				Recommended: keep, DetectionVersion: "duplicates-v2", DetectedAt: epoch,
			},
			Members: []duplicate.Member{{Asset: keep, Role: duplicate.RoleKeeper, FileSize: 30}, {Asset: dup, Role: duplicate.RoleCandidate, FileSize: 20}},
			Edges:   []duplicate.Edge{{A: dup, B: keep, Method: duplicate.MethodPHash, Distance: 1, Confidence: 0.984375}},
		},
		// dup has no Asset any more: left out.
		Assets: map[id.ID]assetstore.Asset{keep: a},
	}
}

// What is registered documents itself as the contract does.
func TestRegistrationIsTheContractsFragment(t *testing.T) {
	httpapitest.Fragment(t, func(a *httpapi.API) { Register(a, &fake{}, &fake{}) })
}

func TestRegistersTheSevenOperationsInOrder(t *testing.T) {
	api := httpapi.NewSpecAPI()
	Register(api, &fake{}, &fake{})
	if err := api.Err(); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"GET /api/v1/duplicates/summary", "GET /api/v1/duplicates/groups", "GET /api/v1/duplicates/groups/{id}",
		"POST /api/v1/duplicates/detect", "POST /api/v1/duplicates/groups/{id}/merge", "POST /api/v1/duplicates/groups/{id}/dismiss",
		"POST /api/v1/duplicates/groups/{id}/undo",
	}
	if got := api.Operations(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("operations = %v, want %v", got, want)
	}
}

// The three GETs are Read and detect, merge, dismiss and undo are the Writes
// (DESIGN 9.3). httpapi.Register refuses only a read marked Write, so the
// access each operation was registered with is read back from what huma
// recorded.
func TestTheReadsAreReadAndTheResolutionsWrite(t *testing.T) {
	api := httpapi.NewSpecAPI()
	Register(api, &fake{}, &fake{})
	if err := api.Err(); err != nil {
		t.Fatal(err)
	}
	want := map[string]httpapi.Access{
		"GET /api/v1/duplicates/summary": httpapi.Read, "GET /api/v1/duplicates/groups": httpapi.Read,
		"GET /api/v1/duplicates/groups/{id}": httpapi.Read, "POST /api/v1/duplicates/detect": httpapi.Write,
		"POST /api/v1/duplicates/groups/{id}/merge": httpapi.Write, "POST /api/v1/duplicates/groups/{id}/dismiss": httpapi.Write,
		"POST /api/v1/duplicates/groups/{id}/undo": httpapi.Write,
	}
	got := map[string]httpapi.Access{}
	for path, item := range api.OpenAPI().Paths {
		for method, op := range map[string]*huma.Operation{
			nethttp.MethodGet: item.Get, nethttp.MethodHead: item.Head, nethttp.MethodPost: item.Post, nethttp.MethodPut: item.Put,
			nethttp.MethodPatch: item.Patch, nethttp.MethodDelete: item.Delete, nethttp.MethodOptions: item.Options, nethttp.MethodTrace: item.Trace,
		} {
			if op != nil {
				got[method+" "+path] = registeredAccess(t, op)
			}
		}
	}
	if !maps.Equal(got, want) {
		t.Errorf("access = %v, want %v (Read %d, Write %d)", got, want, httpapi.Read, httpapi.Write)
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

// The three reads are given the request's reader, which only a Read
// operation carries (DESIGN 9.3).
func TestTheReadsReadOnTheRequestsReader(t *testing.T) {
	f := &fake{group: aGroup()}
	h := newHandler(t, f)
	for _, path := range []string{"/api/v1/duplicates/summary", "/api/v1/duplicates/groups", "/api/v1/duplicates/groups/" + gid.String()} {
		if rec := do(h, "GET", path, "alice", ""); rec.Code != 200 {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
		}
	}
	if len(f.readers) != 3 {
		t.Fatalf("readers = %v", f.readers)
	}
	for _, r := range f.readers {
		if r != requestReader {
			t.Errorf("a read on %p, not the request's reader", r)
		}
	}
}

// Anonymous callers are refused every route and a user the detection
// (sweep-duplicates-roles); the handlers are not reached.
func TestGates(t *testing.T) {
	f := &fake{}
	h := newHandler(t, f)
	gs := "/api/v1/duplicates/groups/" + gid.String()
	for _, c := range []struct{ method, path, body string }{
		{"GET", "/api/v1/duplicates/summary", ""}, {"GET", "/api/v1/duplicates/groups", ""}, {"GET", gs, ""},
		{"POST", "/api/v1/duplicates/detect", `{"repository_id":"` + repo.String() + `"}`},
		{"POST", gs + "/merge", `{"keeper_asset_id":"` + keep.String() + `"}`}, {"POST", gs + "/dismiss", ""}, {"POST", gs + "/undo", ""},
	} {
		if rec := do(h, c.method, c.path, "", c.body); rec.Code != nethttp.StatusUnauthorized {
			t.Errorf("%s %s anonymous: %d", c.method, c.path, rec.Code)
		}
	}
	rec := do(h, "POST", "/api/v1/duplicates/detect", "alice", `{"repository_id":"`+repo.String()+`"}`)
	if st, typ := problemOf(t, rec); st != 403 || !strings.HasSuffix(typ, "auth/permission-denied") {
		t.Errorf("a user's detection: %d %s", st, typ)
	}
	if len(f.calls) != 0 {
		t.Errorf("handlers were reached: %v", f.calls)
	}
}

func TestListShapeScopeAndPaging(t *testing.T) {
	f := &fake{listing: ops.Listing{Groups: []ops.Group{aGroup()}, Total: 1, Limit: 20, Offset: 0}}
	h := newHandler(t, f)
	rec := do(h, "GET", "/api/v1/duplicates/groups?repository_id="+repo.String()+"&status=merged&limit=5&offset=2", "alice", "")
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if f.scope != owner.Of(alice) || f.filter.Repository != repo || f.filter.Status != duplicate.Merged || f.filter.Limit != 5 || f.filter.Offset != 2 {
		t.Errorf("scope %v filter %+v", f.scope, f.filter)
	}
	body := jsonOf(t, rec)
	if body["total"] != float64(1) || body["limit"] != float64(20) || body["offset"] != float64(0) {
		t.Errorf("%v", body)
	}
	g := body["groups"].([]any)[0].(map[string]any)
	if g["recoverable_bytes"] != float64(20) || g["detection_version"] != "duplicates-v2" || g["recommended_keeper_asset_id"] != keep.String() ||
		g["status"] != "pending" || g["method"] != "phash" || g["asset_count"] != float64(2) || g["total_size"] != float64(50) {
		t.Errorf("group %v", g)
	}
	for _, absent := range []string{"edges", "keeper_asset_id", "resolved_at"} {
		if _, ok := g[absent]; ok {
			t.Errorf("a pending listed group has %s", absent)
		}
	}
	assets := g["assets"].([]any)
	if len(assets) != 1 {
		t.Fatalf("a member without an Asset is left out: %v", assets)
	}
	m := assets[0].(map[string]any)
	a := m["asset"].(map[string]any)
	if m["role"] != "keeper" || m["file_size"] != float64(30) || a["asset_id"] != keep.String() || a["rating"] != float64(0) || a["liked"] != false ||
		a["status"].(map[string]any)["state"] != "completed" || a["specific_metadata"].(map[string]any)["camera_make"] != "Canon" ||
		a["width"] != float64(640) || a["height"] != nil || a["duration"] != nil || a["owner_id"] != float64(alice) || a["type"] != "PHOTO" {
		t.Errorf("asset %v", a)
	}

	// An administrator's scope is everyone; an empty page is [] and not null.
	f.listing = ops.Listing{Limit: 20}
	rec = do(h, "GET", "/api/v1/duplicates/groups", "admin", "")
	if f.scope != owner.Everyone() || !strings.Contains(rec.Body.String(), `"groups":[]`) {
		t.Errorf("scope %v body %s", f.scope, rec.Body)
	}
	if f.filter.Status != "" || f.filter.Limit != 20 || f.filter.Offset != 0 {
		t.Errorf("defaults %+v", f.filter)
	}
}

func TestListRefusals(t *testing.T) {
	f := &fake{}
	h := newHandler(t, f)
	for _, q := range []string{"status=open", "repository_id=nope", "limit=x"} {
		rec := do(h, "GET", "/api/v1/duplicates/groups?"+q, "alice", "")
		if st, typ := problemOf(t, rec); st != 400 || typ != "about:blank" {
			t.Errorf("%s: %d %s", q, st, typ)
		}
	}
	if rec := do(h, "GET", "/api/v1/duplicates/summary?repository_id=nope", "alice", ""); rec.Code != 400 {
		t.Errorf("summary bad repository: %d", rec.Code)
	}
	if len(f.calls) != 0 {
		t.Errorf("handlers were reached: %v", f.calls)
	}
}

func TestGroupDetailHasEdges(t *testing.T) {
	g := aGroup()
	g.Detail.Group.Status = duplicate.Merged
	g.Detail.Group.Keeper = keep
	resolved := epoch.Add(time.Minute)
	g.Detail.Group.ResolvedAt = &resolved
	f := &fake{group: g}
	h := newHandler(t, f)
	rec := do(h, "GET", "/api/v1/duplicates/groups/"+gid.String(), "alice", "")
	if rec.Code != 200 || f.gid != gid || f.scope != owner.Of(alice) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	body := jsonOf(t, rec)
	edges := body["edges"].([]any)
	e := edges[0].(map[string]any)
	if len(edges) != 1 || e["asset_id_a"] != dup.String() || e["method"] != "phash" || e["distance"] != float64(1) || e["confidence"] != 0.984375 {
		t.Errorf("edges %v", edges)
	}
	if body["keeper_asset_id"] != keep.String() || body["resolved_at"] != "2026-03-04T05:07:07Z" || body["detected_at"] != "2026-03-04T05:06:07Z" {
		t.Errorf("%v", body)
	}

	f.err = duplicate.ErrNotFound
	if rec := do(h, "GET", "/api/v1/duplicates/groups/"+gid.String(), "alice", ""); rec.Code != 404 {
		t.Errorf("unknown group: %d", rec.Code)
	}
	if rec := do(h, "GET", "/api/v1/duplicates/groups/nope", "alice", ""); rec.Code != 400 {
		t.Errorf("malformed group: %d", rec.Code)
	}
}

func TestSummary(t *testing.T) {
	last := epoch
	f := &fake{sum: duplicate.Summary{PendingGroups: 1, MergedGroups: 2, DismissedGroups: 3, PendingAssets: 4, RecoverableAssets: 5, RecoverableBytes: 6, LastDetectedAt: &last}}
	h := newHandler(t, f)
	rec := do(h, "GET", "/api/v1/duplicates/summary?repository_id="+repo.String(), "alice", "")
	want := `{"pending_groups":1,"merged_groups":2,"dismissed_groups":3,"pending_assets":4,"recoverable_assets":5,"recoverable_bytes":6,"last_detected_at":"2026-03-04T05:06:07Z"}`
	if strings.TrimSpace(rec.Body.String()) != want || f.repo != repo || f.scope != owner.Of(alice) {
		t.Errorf("%s repo %v scope %v", rec.Body, f.repo, f.scope)
	}
	f.sum.LastDetectedAt = nil
	rec = do(h, "GET", "/api/v1/duplicates/summary", "admin", "")
	if strings.Contains(rec.Body.String(), "last_detected_at") || !f.repo.IsZero() || f.scope != owner.Everyone() {
		t.Errorf("%s repo %v scope %v", rec.Body, f.repo, f.scope)
	}
}

func TestDetect(t *testing.T) {
	f := &fake{detect: ops.Detection{Result: duplicate.Result{Groups: 1, PHash: 1, AssetsAffected: 2}, GeneratedAt: epoch}}
	h := newHandler(t, f)
	rec := do(h, "POST", "/api/v1/duplicates/detect", "admin", `{"repository_id":"`+repo.String()+`"}`)
	want := `{"groups":1,"exact_groups":0,"phash_groups":1,"mixed_groups":0,"assets_affected":2,"generated_at":"2026-03-04T05:06:07Z"}`
	if strings.TrimSpace(rec.Body.String()) != want || f.repo != repo || f.scope != owner.Everyone() {
		t.Errorf("%s repo %v scope %v", rec.Body, f.repo, f.scope)
	}
	for _, body := range []string{`{}`, `{"repository_id":"nope"}`} {
		if rec := do(h, "POST", "/api/v1/duplicates/detect", "admin", body); rec.Code != 400 {
			t.Errorf("%s: %d", body, rec.Code)
		}
	}
}

func TestDismiss(t *testing.T) {
	f := &fake{}
	h := newHandler(t, f)
	rec := do(h, "POST", "/api/v1/duplicates/groups/"+gid.String()+"/dismiss", "alice", "")
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != `{"message":"Duplicate group dismissed"}` || f.scope != owner.Of(alice) || f.gid != gid {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
	for err, code := range map[error]int{duplicate.ErrNotFound: 404, duplicate.ErrAlreadyResolved: 409, errors.New("boom"): 500} {
		f.err = err
		if rec := do(h, "POST", "/api/v1/duplicates/groups/"+gid.String()+"/dismiss", "alice", ""); rec.Code != code {
			t.Errorf("%v: %d", err, rec.Code)
		}
	}
	if rec := do(h, "POST", "/api/v1/duplicates/groups/nope/dismiss", "alice", ""); rec.Code != 400 {
		t.Errorf("malformed group: %d", rec.Code)
	}
}

func TestUndo(t *testing.T) {
	f := &fake{}
	h := newHandler(t, f)
	path := "/api/v1/duplicates/groups/" + gid.String() + "/undo"
	rec := do(h, "POST", path, "alice", "")
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != `{"message":"Duplicate merge undone"}` || f.scope != owner.Of(alice) || f.gid != gid || f.user != alice {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
	for err, code := range map[error]int{
		duplicate.ErrNotFound: 404, duplicate.ErrNotMerged: 409, duplicate.ErrUndoGone: 409, duplicate.ErrSuperseded: 409, errors.New("boom"): 500,
		duplicate.RefuseRestore(&trash.Rejection{Reason: trash.ReasonRepositoryOffline}): 409,
	} {
		f.err = err
		if rec := do(h, "POST", path, "alice", ""); rec.Code != code {
			t.Errorf("%v: %d", err, rec.Code)
		}
	}
	if rec := do(h, "POST", "/api/v1/duplicates/groups/nope/undo", "alice", ""); rec.Code != 400 {
		t.Errorf("malformed group: %d", rec.Code)
	}
}

func TestMerge(t *testing.T) {
	f := &fake{merged: store.Merged{Group: gid, Keeper: keep, Duplicates: []id.ID{dup}, Recovered: 20}}
	h := newHandler(t, f)
	path := "/api/v1/duplicates/groups/" + gid.String() + "/merge"
	rec := do(h, "POST", path, "alice", `{"keeper_asset_id":"`+keep.String()+`","duplicate_asset_ids":["`+dup.String()+`"],"policy":{"tags":false,"faces":true}}`,
		"Idempotency-Key", "  key-7 ")
	want := fmt.Sprintf(`{"group_id":%q,"keeper_asset_id":%q,"merged_duplicates":[%q],"recovered_bytes":20}`, gid, keep, dup)
	if strings.TrimSpace(rec.Body.String()) != want {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	in := f.mergeIn
	wantPolicy := duplicate.DefaultPolicy()
	wantPolicy.Tags, wantPolicy.Faces = false, true
	if in.Request.Group != gid || in.Request.Keeper != keep || len(in.Request.Duplicates) != 1 || in.Request.Duplicates[0] != dup ||
		in.Request.Policy != wantPolicy || in.RequestID != "key-7" || in.User != alice || f.scope != owner.Of(alice) {
		t.Errorf("merge in %+v scope %v", in, f.scope)
	}

	// No policy is the default policy; no duplicates is none named.
	do(h, "POST", path, "admin", `{"keeper_asset_id":"`+keep.String()+`"}`)
	if f.mergeIn.Request.Policy != duplicate.DefaultPolicy() || len(f.mergeIn.Request.Duplicates) != 0 || f.mergeIn.RequestID != "" || f.scope != owner.Everyone() {
		t.Errorf("%+v scope %v", f.mergeIn, f.scope)
	}
	for _, body := range []string{`{}`, `{"keeper_asset_id":"nope"}`, `{"keeper_asset_id":"` + keep.String() + `","duplicate_asset_ids":["nope"]}`} {
		if rec := do(h, "POST", path, "alice", body); rec.Code != 400 {
			t.Errorf("%s: %d", body, rec.Code)
		}
	}
}

func TestMergeFailures(t *testing.T) {
	f := &fake{}
	h := newHandler(t, f)
	path := "/api/v1/duplicates/groups/" + gid.String() + "/merge"
	body := `{"keeper_asset_id":"` + keep.String() + `"}`
	for _, c := range []struct {
		err    error
		status int
		typ    string
	}{
		{duplicate.ErrNotFound, 404, "about:blank"},
		{duplicate.ErrAlreadyResolved, 409, "about:blank"},
		{duplicate.ErrKeeperInvalid, 400, "about:blank"},
		{ops.ErrNoTrash, 500, "about:blank"},
		{&trash.Rejection{Reason: trash.ReasonRepositoryOffline, Asset: dup, Repository: repo}, 409, "asset/offline"},
		{&trash.Rejection{Reason: trash.ReasonAssetMissing, Asset: dup}, 409, "asset/missing"},
		{&trash.Rejection{Reason: trash.ReasonTrashFileMissing, Asset: dup}, 409, "asset/missing"},
		{&trash.Rejection{Reason: trash.ReasonFileChanged, Asset: dup, Repository: repo, Path: "a.jpg"}, 409, "repository/conflict"},
		{&trash.Rejection{Reason: trash.ReasonMoveFailed, Asset: dup, Repository: repo}, 409, "repository/conflict"},
	} {
		f.err = c.err
		rec := do(h, "POST", path, "alice", body)
		st, typ := problemOf(t, rec)
		if st != c.status || !strings.HasSuffix(typ, c.typ) {
			t.Errorf("%v: %d %s", c.err, st, typ)
		}
	}
	f.err = &trash.Rejection{Reason: trash.ReasonFileChanged, Asset: dup, Repository: repo}
	got := jsonOf(t, do(h, "POST", path, "alice", body))
	if got["conflict_type"] != "file_changed" || got["repository_id"] != repo.String() || fmt.Sprint(got["actions"]) != "[rescan]" {
		t.Errorf("conflict members %v", got)
	}
	f.err = &trash.Rejection{Reason: trash.ReasonMoveFailed, Asset: dup}
	got = jsonOf(t, do(h, "POST", path, "alice", body))
	if _, ok := got["repository_id"]; ok || got["conflict_type"] != "move_failed" {
		t.Errorf("a rejection without a Repository: %v", got)
	}
}

// The decisions' own refusals, wrapped as they reach the edge (the error and
// the cell's *table.Refusal): an Absent group 404, a resolved one 409, a group
// a detection replaced during the merge 409 (E89), a write that failed after
// the Delete 500 (E90), a selection the group cannot take 400, a Delete the
// trash refused its rejection's Problem.
func TestMergeDecisionRefusals(t *testing.T) {
	f := &fake{}
	h := newHandler(t, f)
	path := "/api/v1/duplicates/groups/" + gid.String() + "/merge"
	body := `{"keeper_asset_id":"` + keep.String() + `"}`
	req := duplicate.MergeRequest{Group: gid, Keeper: keep}
	pending := duplicate.MergeFacts{Visible: true, Status: duplicate.Pending, Members: []duplicate.Member{{Asset: keep}, {Asset: dup}}}
	decide := func(f duplicate.MergeFacts) error {
		_, err := duplicate.DecideMerge(f, req)
		return err
	}
	write := func(f duplicate.WriteFacts) error {
		_, err := duplicate.DecideMergeWrite(f)
		return err
	}
	stranger := pending
	stranger.Members = []duplicate.Member{{Asset: dup}}
	for _, c := range []struct {
		name   string
		err    error
		status int
		typ    string
	}{
		{"absent", decide(duplicate.MergeFacts{}), 404, "about:blank"},
		{"merged", decide(duplicate.MergeFacts{Visible: true, Status: duplicate.Merged}), 409, "about:blank"},
		{"dismissed", decide(duplicate.MergeFacts{Visible: true, Status: duplicate.Dismissed}), 409, "about:blank"},
		{"keeper not a member", decide(stranger), 400, "about:blank"},
		{"no trash", decide(pending), 500, "about:blank"},
		{"replaced (E89)", write(duplicate.WriteFacts{}), 409, "about:blank"},
		{"resolved meanwhile", write(duplicate.WriteFacts{Visible: true, Status: duplicate.Merged}), 409, "about:blank"},
		{"write failed (E90)", write(duplicate.WriteFacts{Visible: true, Status: duplicate.Pending, DuplicatesPresent: true}), 500, "about:blank"},
		{"delete refused", duplicate.RefuseDelete(&trash.Rejection{Reason: trash.ReasonRepositoryOffline, Asset: dup, Repository: repo}), 409, "asset/offline"},
	} {
		if !duplicate.Refused(c.err) {
			t.Fatalf("%s: not a cell's refusal: %v", c.name, c.err)
		}
		f.err = c.err
		st, typ := problemOf(t, do(h, "POST", path, "alice", body))
		if st != c.status || !strings.HasSuffix(typ, c.typ) {
			t.Errorf("%s (%v): %d %s", c.name, c.err, st, typ)
		}
	}
	if err := write(duplicate.WriteFacts{Visible: true, Status: duplicate.Pending}); !errors.Is(err, duplicate.ErrMergeFailed) {
		t.Fatalf("E90 is ErrMergeFailed: %v", err)
	}
}

// A dismissal's refusals as the decision wraps them: Absent 404, resolved 409.
func TestDismissDecisionRefusals(t *testing.T) {
	f := &fake{}
	h := newHandler(t, f)
	path := "/api/v1/duplicates/groups/" + gid.String() + "/dismiss"
	for _, c := range []struct {
		visible bool
		status  duplicate.State
		code    int
	}{{false, duplicate.Absent, 404}, {true, duplicate.Merged, 409}, {true, duplicate.Dismissed, 409}} {
		_, f.err = duplicate.DecideDismiss(c.visible, c.status)
		if !duplicate.Refused(f.err) {
			t.Fatalf("%v: not a cell's refusal: %v", c.status, f.err)
		}
		if st, _ := problemOf(t, do(h, "POST", path, "alice", "")); st != c.code {
			t.Errorf("%v %v: %d", c.visible, c.status, st)
		}
	}
}
