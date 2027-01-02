package http

import (
	"encoding/json"
	"errors"
	"maps"
	nethttp "net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/httpapitest"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/processing"
)

type fakeAPI struct {
	summary    processing.Summary
	deliveries processing.Deliveries
	page       processing.ItemsPage
	retry      processing.RetryResult
	err        error

	own      processing.MediaFacts
	gotOwner owner.UserID

	gotErrorSamples int
	gotItems        struct {
		id     processing.StageID
		state  processing.ItemState
		limit  int
		cursor string
	}
	retries []processing.StageID
	reads   int
	readers []*catalog.Reader
}

func (f *fakeAPI) Of(r *catalog.Reader, _ wait.Deadline, user owner.UserID) (processing.MediaFacts, error) {
	f.reads++
	f.readers = append(f.readers, r)
	f.gotOwner = user
	return f.own, f.err
}

func (f *fakeAPI) Summary(r *catalog.Reader, _ wait.Deadline) (processing.Summary, error) {
	f.reads++
	f.readers = append(f.readers, r)
	return f.summary, f.err
}

func (f *fakeAPI) Deliveries(n int) processing.Deliveries {
	f.reads++
	f.gotErrorSamples = n
	return f.deliveries
}

func (f *fakeAPI) Items(r *catalog.Reader, _ wait.Deadline, sid processing.StageID, st processing.ItemState, limit int, cursor string) (processing.ItemsPage, error) {
	f.reads++
	f.readers = append(f.readers, r)
	f.gotItems.id, f.gotItems.state, f.gotItems.limit, f.gotItems.cursor = sid, st, limit, cursor
	return f.page, f.err
}

func (f *fakeAPI) Retry(_ wait.Deadline, sid processing.StageID) (processing.RetryResult, error) {
	f.retries = append(f.retries, sid)
	return f.retry, f.err
}

const admin, bob = owner.UserID(1), owner.UserID(2)

// requestReader stands for the reader a Read operation's scope carries.
var requestReader = &catalog.Reader{}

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
		Reader: requestReader, Clock: clock.NewFake(time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)), IDs: &id.Sequence{},
	})
	if err != nil {
		t.Fatalf("bind: %v", err)
	}
	return h
}

func do(h nethttp.Handler, method, path, as string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(""))
	if as != "" {
		r.Header.Set("Authorization", "Bearer "+as)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func problemOf(t *testing.T, rec *httptest.ResponseRecorder) (status int, typ string) {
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

func at(sec int64) *time.Time { v := time.Unix(sec, 0).UTC(); return &v }

// Everyone signed in reads how their own files stand; nobody else's.
func TestOwnState(t *testing.T) {
	for _, c := range []struct {
		own  processing.MediaFacts
		want string
	}{
		{processing.MediaFacts{}, `{"state":"idle","waiting":0,"failed":0}`},
		{processing.MediaFacts{InProgress: 3}, `{"state":"busy","waiting":3,"failed":0}`},
		{processing.MediaFacts{InProgress: 3, Failed: 1}, `{"state":"attention","waiting":3,"failed":1}`},
	} {
		api := &fakeAPI{own: c.own}
		rec := do(newHandler(t, api), "GET", "/api/v1/processing", "bob")
		if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != c.want || api.gotOwner != bob {
			t.Errorf("%+v: %d %s for %v", c.own, rec.Code, rec.Body, api.gotOwner)
		}
	}
	if rec := do(newHandler(t, &fakeAPI{}), "GET", "/api/v1/processing", ""); rec.Code != nethttp.StatusUnauthorized {
		t.Errorf("nobody: %d", rec.Code)
	}
}

// The recorded scenario processing-refusals: the gates of the four operations,
// the router's own refusals of the state, and the stage refusals.
func TestRefusals(t *testing.T) {
	for _, c := range []struct {
		method, path, as string
		status           int
		typ              string
	}{
		{"GET", "/api/v1/admin/processing", "bob", 403, "https://lumilio.org/problems/auth/permission-denied"},
		{"GET", "/api/v1/admin/processing/diagnostics", "bob", 403, "https://lumilio.org/problems/auth/permission-denied"},
		{"GET", "/api/v1/admin/processing/stages/metadata/items?state=failed", "bob", 403, "https://lumilio.org/problems/auth/permission-denied"},
		{"POST", "/api/v1/admin/processing/stages/metadata/retry", "bob", 403, "https://lumilio.org/problems/auth/permission-denied"},
		{"GET", "/api/v1/admin/processing", "", 401, "https://lumilio.org/problems/auth/session-expired"},
		{"GET", "/api/v1/admin/processing/stages/nope/items?state=failed", "admin", 404, "about:blank"},
		{"GET", "/api/v1/admin/processing/stages/metadata/items?state=done", "admin", 400, "about:blank"},
		{"GET", "/api/v1/admin/processing/stages/metadata/items", "admin", 400, "about:blank"},
		{"POST", "/api/v1/admin/processing/stages/nope/retry", "admin", 404, "about:blank"},
		{"POST", "/api/v1/admin/processing/stages/import/retry", "admin", 409, "about:blank"},
		{"POST", "/api/v1/admin/processing/stages/scan/retry", "admin", 409, "about:blank"},
		{"POST", "/api/v1/admin/processing/stages/backup/retry", "admin", 409, "about:blank"},
	} {
		// The fake answers like ops does: the stage refusals are the model's errors.
		api := &fakeAPI{}
		switch {
		case strings.Contains(c.path, "/nope/"):
			api.err = processing.ErrUnknownStage
		case c.method == "POST":
			api.err = processing.ErrNotRetryable
		}
		rec := do(newHandler(t, api), c.method, c.path, c.as)
		status, typ := problemOf(t, rec)
		if rec.Code != c.status || status != c.status || typ != c.typ {
			t.Errorf("%s %s as %q: %d %d %s", c.method, c.path, c.as, rec.Code, status, typ)
		}
		if c.status == 403 || c.status == 401 || c.status == 400 {
			if api.reads != 0 || len(api.retries) != 0 {
				t.Errorf("%s %s: the operations ran", c.method, c.path)
			}
		}
	}
}

func TestSummaryWireForm(t *testing.T) {
	done := int64(3)
	api := &fakeAPI{summary: processing.Summary{
		GeneratedAt: *at(100),
		Overview:    processing.Overview{MediaTotal: 3, MediaInProgress: 1, Running: 2, FailedMedia: 1, CatalogPending: 4, AwaitingNode: 1, LastActivityAt: at(90)},
		Stages: []processing.StageSummary{
			{ID: processing.StageImport, Group: processing.GroupMedia, Unit: processing.UnitFiles, Status: processing.StatusIdle},
			{ID: processing.StageMetadata, Group: processing.GroupMedia, Unit: processing.UnitFiles, Status: processing.StatusAttention, Remaining: 2, Queued: 1, Running: 1, Failed: 1,
				Done: &done, Sources: map[string]int64{"retry": 1}, OldestQueuedAt: at(50), LastActivityAt: at(60), Retryable: true},
		},
	}}
	rec := do(newHandler(t, api), "GET", "/api/v1/admin/processing", "admin")
	if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("%d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	stages := got["stages"].([]any)
	idle := stages[0].(map[string]any)
	// A card with nothing to say carries only the required members.
	for _, k := range []string{"done", "sources", "oldest_queued_at", "last_activity_at"} {
		if _, has := idle[k]; has {
			t.Errorf("idle import carries %s", k)
		}
	}
	for _, k := range []string{"id", "group", "unit", "status", "remaining", "queued", "running", "retrying", "failed", "retryable"} {
		if _, has := idle[k]; !has {
			t.Errorf("idle import lacks %s", k)
		}
	}
	m := stages[1].(map[string]any)
	if m["id"] != "metadata" || m["status"] != "attention" || m["done"] != float64(3) || m["retryable"] != true ||
		m["oldest_queued_at"] != "1970-01-01T00:00:50Z" || m["sources"].(map[string]any)["retry"] != float64(1) {
		t.Errorf("metadata = %v", m)
	}
	o := got["overview"].(map[string]any)
	if o["media_total"] != float64(3) || o["catalog_pending"] != float64(4) || o["awaiting_node"] != float64(1) || o["last_activity_at"] != "1970-01-01T00:01:30Z" || got["generated_at"] != "1970-01-01T00:01:40Z" {
		t.Errorf("overview = %v, generated_at = %v", o, got["generated_at"])
	}
}

func TestEmptySummaryHasAnEmptyListNotNull(t *testing.T) {
	rec := do(newHandler(t, &fakeAPI{}), "GET", "/api/v1/admin/processing", "admin")
	if !strings.Contains(rec.Body.String(), `"stages":[]`) {
		t.Errorf("body = %s", rec.Body.String())
	}
}

func TestDiagnosticsAsksForTheErrorLimitAndKeepsTheWireForm(t *testing.T) {
	lat := int64(12)
	api := &fakeAPI{deliveries: processing.Deliveries{
		Available: 1, Completed: 22, Retryable: 1,
		Queues: []processing.QueueActivity{{
			Name: "catalog_macro", TotalJobs: 23, ProcessedJobs: 22, RemainingJobs: 1, AttentionJobs: 1, AverageLatencyMs: &lat, LatestActivityAt: at(5),
			ErrorSamples: []processing.DeliveryError{{JobID: 4, Kind: "analyze_asset", State: "retryable", Attempt: 2, MaxAttempts: 8, LastError: "boom", CreatedAt: *at(1), ScheduledAt: *at(2), AttemptedAt: at(3)}},
		}, {Name: "other"}},
	}}
	h := newHandler(t, api)
	for _, c := range []struct {
		query string
		want  int
	}{{"", 5}, {"?error_limit=0", 0}, {"?error_limit=-1", -1}, {"?error_limit=99", 99}} {
		rec := do(h, "GET", "/api/v1/admin/processing/diagnostics"+c.query, "admin")
		if rec.Code != 200 || api.gotErrorSamples != c.want {
			t.Errorf("%q: %d, asked %d, want %d", c.query, rec.Code, api.gotErrorSamples, c.want)
		}
	}
	rec := do(h, "GET", "/api/v1/admin/processing/diagnostics", "admin")
	var got struct {
		Available, Completed int64
		Queues               []map[string]any
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.Completed != 22 || len(got.Queues) != 2 {
		t.Fatalf("%v %s", err, rec.Body.String())
	}
	q := got.Queues[0]
	s := q["error_samples"].([]any)[0].(map[string]any)
	if q["average_latency_ms"] != float64(12) || q["latest_activity_at"] != "1970-01-01T00:00:05Z" || s["job_id"] != float64(4) || s["last_error"] != "boom" || s["attempted_at"] != "1970-01-01T00:00:03Z" {
		t.Errorf("queue = %v", q)
	}
	if _, has := s["finalized_at"]; has {
		t.Error("an unfinished sample carries finalized_at")
	}
	for _, k := range []string{"error_samples", "average_latency_ms", "average_runtime_ms", "oldest_remaining_at"} {
		if _, has := got.Queues[1][k]; has {
			t.Errorf("an idle queue carries %s", k)
		}
	}
}

func TestItemsPassTheParametersAndEncodeThePage(t *testing.T) {
	aid, attempts, reason := "asset-1", int64(2), processing.ReasonUnsupportedMedia
	api := &fakeAPI{page: processing.ItemsPage{
		Items:      []processing.Item{{SubjectID: "s1", AssetID: &aid, Label: "a.jpg", ReasonCode: &reason, Attempts: &attempts, UpdatedAt: *at(10)}, {SubjectID: "s2", Label: "b", UpdatedAt: *at(11)}},
		NextCursor: "11000000:s2",
	}}
	h := newHandler(t, api)
	rec := do(h, "GET", "/api/v1/admin/processing/stages/metadata/items?state=failed&limit=0&cursor=garbage", "admin")
	g := api.gotItems
	if rec.Code != 200 || g.id != processing.StageMetadata || g.state != processing.ItemsFailed || g.limit != 0 || g.cursor != "garbage" {
		t.Errorf("%d %+v", rec.Code, g)
	}
	do(h, "GET", "/api/v1/admin/processing/stages/places/items?state=queued", "admin")
	if g := api.gotItems; g.id != processing.StagePlaces || g.state != processing.ItemsQueued || g.limit != 50 || g.cursor != "" {
		t.Errorf("defaults: %+v", g)
	}
	var got ItemsPage
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || len(got.Items) != 2 || got.NextCursor != "11000000:s2" {
		t.Fatalf("%v %s", err, rec.Body.String())
	}
	if it := got.Items[0]; *it.AssetID != "asset-1" || *it.ReasonCode != "unsupported_media" || *it.Attempts != 2 || !it.UpdatedAt.Equal(*at(10)) {
		t.Errorf("item = %+v", it)
	}
	if it := got.Items[1]; it.AssetID != nil || it.ReasonCode != nil || it.Attempts != nil {
		t.Errorf("item = %+v", it)
	}
	api.page = processing.ItemsPage{}
	if rec := do(h, "GET", "/api/v1/admin/processing/stages/backup/items?state=queued", "admin"); !strings.Contains(rec.Body.String(), `"items":[]`) || strings.Contains(rec.Body.String(), "next_cursor") {
		t.Errorf("empty page = %s", rec.Body.String())
	}
}

func TestRetryEncodesTheResult(t *testing.T) {
	api := &fakeAPI{retry: processing.RetryResult{Accepted: 2, Remaining: 1, ReceiptID: "r-1"}}
	h := newHandler(t, api)
	rec := do(h, "POST", "/api/v1/admin/processing/stages/metadata/retry", "admin")
	if rec.Code != 200 || len(api.retries) != 1 || api.retries[0] != processing.StageMetadata {
		t.Fatalf("%d %v", rec.Code, api.retries)
	}
	var got map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if got["accepted"] != float64(2) || got["remaining"] != float64(1) || got["receipt_id"] != "r-1" {
		t.Errorf("body = %v", got)
	}
	api.retry = processing.RetryResult{}
	rec = do(h, "POST", "/api/v1/admin/processing/stages/events/retry", "admin")
	if strings.TrimSpace(rec.Body.String()) != `{"accepted":0,"remaining":0}` {
		t.Errorf("an empty retry = %s", rec.Body.String())
	}
}

func TestAnUnexpectedErrorIsAnInternalError(t *testing.T) {
	rec := do(newHandler(t, &fakeAPI{err: errors.New("disk")}), "GET", "/api/v1/admin/processing", "admin")
	if rec.Code != 500 {
		t.Errorf("status = %d", rec.Code)
	}
}

// What is registered documents itself as the contract does.
func TestRegistrationIsTheContractsFragment(t *testing.T) {
	httpapitest.Fragment(t, func(a *httpapi.API) { Register(a, &fakeAPI{}, &fakeAPI{}) })
}

func TestRegistersTheOperationsInTheOldOrder(t *testing.T) {
	api := httpapi.NewSpecAPI()
	Register(api, &fakeAPI{}, &fakeAPI{})
	if err := api.Err(); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"GET /api/v1/processing", "GET /api/v1/admin/processing", "GET /api/v1/admin/processing/diagnostics",
		"GET /api/v1/admin/processing/stages/{stage}/items", "POST /api/v1/admin/processing/stages/{stage}/retry",
	}
	if got := api.Operations(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("operations = %v, want %v", got, want)
	}
}

// The summary, the diagnostics and the items are Read and the retry is the
// one Write (DESIGN 9.3). httpapi.Register refuses only a read marked Write,
// and neither the retry nor the diagnostics touch the ReadScope, so the access
// each operation was registered with is read back from what huma recorded.
func TestTheRetryIsTheOneWrite(t *testing.T) {
	api := httpapi.NewSpecAPI()
	Register(api, &fakeAPI{}, &fakeAPI{})
	if err := api.Err(); err != nil {
		t.Fatal(err)
	}
	want := map[string]httpapi.Access{
		"GET /api/v1/processing":       httpapi.Read,
		"GET /api/v1/admin/processing": httpapi.Read, "GET /api/v1/admin/processing/diagnostics": httpapi.Read,
		"GET /api/v1/admin/processing/stages/{stage}/items":  httpapi.Read,
		"POST /api/v1/admin/processing/stages/{stage}/retry": httpapi.Write,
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

// The summary and the items are reads: their handler is given the request's
// reader, which only a Read operation carries (DESIGN 9.3). The retry is the
// one write.
func TestTheReadsReadOnTheRequestsReader(t *testing.T) {
	api := &fakeAPI{}
	h := newHandler(t, api)
	for _, path := range []string{"/api/v1/admin/processing", "/api/v1/admin/processing/stages/metadata/items?state=queued"} {
		if rec := do(h, "GET", path, "admin"); rec.Code != 200 {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
		}
	}
	if len(api.readers) != 2 || api.readers[0] != requestReader || api.readers[1] != requestReader {
		t.Fatalf("readers = %v", api.readers)
	}
}
