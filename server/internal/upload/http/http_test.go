package http

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"mime/multipart"
	nethttp "net/http"
	"net/http/httptest"
	"reflect"
	"slices"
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
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/repofs/repofstest"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/upload"
	"lumilio.dev/server/internal/upload/compose"
	"lumilio.dev/server/internal/upload/ops"
)

// fake is both values of the routes; what it answers is set by a test.
type fake struct {
	config   ops.ChunkConfig
	statuses []upload.Operation
	progress ops.Progress
	err      error

	single   ops.SingleOut
	batch    []ops.BatchResult
	snapshot ops.Snapshot
	matches  []*compose.Match

	gotSingle   ops.SingleIn
	singleBody  string
	gotBatch    ops.BatchRequest
	gotCreate   ops.CreateIn
	gotUser     owner.UserID
	gotIDs      []id.ID
	gotProgress struct {
		user string
		ids  []string
		all  bool
	}
	gotPrecheck struct {
		scope      owner.Scope
		repository string
		files      []compose.File
	}
	reads int
	// calls counts the calls of every method but Config and Operations.
	calls int
}

func (f *fake) Config() ops.ChunkConfig { return f.config }

func (f *fake) Operations(_ *catalog.Reader, _ wait.Deadline, user owner.UserID, ids []id.ID) ([]upload.Operation, error) {
	f.reads++
	f.gotUser, f.gotIDs = user, ids
	return f.statuses, f.err
}

func (f *fake) Progress(user string, ids []string, all bool) ops.Progress {
	f.calls++
	f.gotProgress.user, f.gotProgress.ids, f.gotProgress.all = user, ids, all
	return f.progress
}

func (f *fake) UploadOne(_ ops.Request, in ops.SingleIn) (ops.SingleOut, error) {
	f.calls++
	f.gotSingle = in
	b, _ := io.ReadAll(in.Body)
	f.singleBody = string(b)
	return f.single, f.err
}

func (f *fake) Batch(_ ops.Request, req ops.BatchRequest) ([]ops.BatchResult, error) {
	f.calls++
	f.gotBatch = req
	return f.batch, f.err
}

func (f *fake) CreateSession(_ ops.Request, in ops.CreateIn) (ops.Snapshot, error) {
	f.calls++
	f.gotCreate = in
	return f.snapshot, f.err
}

func (f *fake) Precheck(_ ops.Request, sc owner.Scope, repository string, files []compose.File) (ops.PrecheckOut, error) {
	f.calls++
	f.gotPrecheck.scope, f.gotPrecheck.repository, f.gotPrecheck.files = sc, repository, files
	return ops.PrecheckOut{Matches: f.matches}, f.err
}

var epoch = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

const admin, alice = owner.UserID(1), owner.UserID(2)

func newHandler(t *testing.T, f *fake) nethttp.Handler {
	t.Helper()
	return bindHandler(t, f, f)
}

// bindHandler is the routes over reads and writes, admin and alice signed in
// by their tokens.
func bindHandler(t *testing.T, reads Reads, writes Writes) nethttp.Handler {
	t.Helper()
	tokens := map[string]httpapi.Principal{"admin": {User: admin, Admin: true}, "alice": {User: alice}}
	h, err := httpapi.Bind(httpapi.Config{
		Registrations: []httpapi.Registration{func(a *httpapi.API) { Register(a, reads, writes) }},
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
		Clock: clock.NewFake(epoch), IDs: &id.Sequence{},
	})
	if err != nil {
		t.Fatalf("bind: %v", err)
	}
	return h
}

func serve(h nethttp.Handler, req *nethttp.Request, as string) *httptest.ResponseRecorder {
	if as != "" {
		req.Header.Set("Authorization", "Bearer "+as)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func get(h nethttp.Handler, path, as string) *httptest.ResponseRecorder {
	return serve(h, httptest.NewRequest(nethttp.MethodGet, path, nil), as)
}

func postJSON(h nethttp.Handler, path, as, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(nethttp.MethodPost, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	return serve(h, r, as)
}

type mpart struct{ field, filename, data string }

func postForm(h nethttp.Handler, path, as string, parts ...mpart) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for _, p := range parts {
		if p.filename == "" {
			_ = w.WriteField(p.field, p.data)
			continue
		}
		fw, _ := w.CreateFormFile(p.field, p.filename)
		_, _ = fw.Write([]byte(p.data))
	}
	_ = w.Close()
	r := httptest.NewRequest(nethttp.MethodPost, path, &buf)
	r.Header.Set("Content-Type", w.FormDataContentType())
	return serve(h, r, as)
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

// What is registered documents itself as the contract does.
func TestRegistrationIsTheContractsFragment(t *testing.T) {
	f := &fake{}
	httpapitest.Fragment(t, func(a *httpapi.API) { Register(a, f, f) })
}

// The eight operations in the old registration order (legacy: uploads.go:28-35).
func TestRegistersTheEightOperationsInTheOldOrder(t *testing.T) {
	f := &fake{}
	api := httpapi.NewSpecAPI()
	Register(api, f, f)
	if err := api.Err(); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"POST /api/v1/assets", "POST /api/v1/assets/batch", "GET /api/v1/assets/batch/config", "POST /api/v1/assets/batch/sessions",
		"GET /api/v1/assets/batch/progress", "POST /api/v1/assets/precheck", "GET /api/v1/assets/batch/operations",
		"GET /api/v1/assets/batch/operations/stream",
	}
	if got := api.Operations(); !slices.Equal(got, want) {
		t.Errorf("operations = %v, want %v", got, want)
	}
}

// Every POST is a write and every GET a read (DESIGN 9.3): the Access each
// operation was registered with, read from the binding huma keeps.
func TestThePostsAreTheWrites(t *testing.T) {
	f := &fake{}
	api := httpapi.NewSpecAPI()
	Register(api, f, f)
	if err := api.Err(); err != nil {
		t.Fatal(err)
	}
	want := map[string]httpapi.Access{
		"POST /api/v1/assets": httpapi.Write, "POST /api/v1/assets/batch": httpapi.Write,
		"POST /api/v1/assets/batch/sessions": httpapi.Write, "POST /api/v1/assets/precheck": httpapi.Write,
		"GET /api/v1/assets/batch/config": httpapi.Read, "GET /api/v1/assets/batch/progress": httpapi.Read,
		"GET /api/v1/assets/batch/operations": httpapi.Read, "GET /api/v1/assets/batch/operations/stream": httpapi.Read,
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

// A part whose metadata differs from its live session's is the old 400 (the
// upload-core hand-off): the batch operation answers ErrInvalidUpload wrapping
// the mismatch, and the edge maps it like any invalid upload, never to a 500.
func TestBatchMetadataMismatchIsABadRequest(t *testing.T) {
	f := &fake{err: fmt.Errorf("%w: %w", ops.ErrInvalidUpload, fmt.Errorf("%w: chunk filename", upload.ErrMetadataMismatch))}
	h := newHandler(t, f)
	rec := postForm(h, "/api/v1/assets/batch", "alice", mpart{"chunk_s1_0_2", "b.jpg", "x"})
	if status, typ := problemOf(t, rec); rec.Code != 400 || status != 400 || typ != "about:blank" {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}

// The gate is Initialized and OptionalUser: an anonymous caller reaches the
// configuration, and the receipts answer nobody 400 as before.
func TestAnonymousAndBadTokens(t *testing.T) {
	f := &fake{}
	h := newHandler(t, f)
	for _, as := range []string{"", "junk"} {
		if rec := get(h, "/api/v1/assets/batch/config", as); rec.Code != 200 {
			t.Errorf("config as %q: %d", as, rec.Code)
		}
		if rec := get(h, "/api/v1/assets/batch/operations?receipt_ids="+id.Nth(1).String(), as); rec.Code != 400 {
			t.Errorf("receipts as %q: %d", as, rec.Code)
		}
	}
}

// countingBody is a request body that counts the bytes read from it.
type countingBody struct {
	r io.Reader
	n int
}

func (b *countingBody) Read(p []byte) (int, error) {
	n, err := b.r.Read(p)
	b.n += n
	return n, err
}

// formBody is a multipart body of one file part, and its content type.
func formBody(t *testing.T, field, filename, data string) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	fw, err := w.CreateFormFile(field, filename)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write([]byte(data))
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes(), w.FormDataContentType()
}

const authenticationRequired = "https://lumilio.org/problems/auth/authentication-required"

// The five upload routes need a signed-in caller (DESIGN 9.2, amendment 571):
// with no header and with a token the verifier refuses, each answers 401
// auth/authentication-required with no operation called; the two multipart
// uploads read not one byte of their body. The session and the precheck take a
// JSON body that huma validates first, so {} stays 400 for nobody.
func TestTheUploadRoutesRefuseNobody(t *testing.T) {
	single, singleType := formBody(t, "file", "p.jpg", "photo")
	many, manyType := formBody(t, "single_"+id.Nth(1).String(), "a.jpg", "x")
	for _, as := range []string{"", "junk"} {
		for _, c := range []struct {
			name, method, path, contentType string
			body                            []byte
			multipart                       bool
		}{
			{"single", nethttp.MethodPost, "/api/v1/assets", singleType, single, true},
			{"batch", nethttp.MethodPost, "/api/v1/assets/batch", manyType, many, true},
			{"session", nethttp.MethodPost, "/api/v1/assets/batch/sessions", "application/json", []byte(`{"filename":"a.jpg","total_chunks":1,"total_size":10}`), false},
			{"progress", nethttp.MethodGet, "/api/v1/assets/batch/progress", "", nil, false},
			{"precheck", nethttp.MethodPost, "/api/v1/assets/precheck", "application/json", []byte(`{"files":[{"hash":"h","size":1}]}`), false},
		} {
			f := &fake{}
			h := newHandler(t, f)
			body := &countingBody{r: bytes.NewReader(c.body)}
			req := httptest.NewRequest(c.method, c.path, body)
			if c.contentType != "" {
				req.Header.Set("Content-Type", c.contentType)
			}
			rec := serve(h, req, as)
			if status, typ := problemOf(t, rec); rec.Code != 401 || status != 401 || typ != authenticationRequired {
				t.Errorf("%s as %q: %d %s", c.name, as, rec.Code, rec.Body)
			}
			if f.calls != 0 || f.reads != 0 {
				t.Errorf("%s as %q: the operations were called %d times", c.name, as, f.calls+f.reads)
			}
			if c.multipart && body.n != 0 {
				t.Errorf("%s as %q: read %d bytes of the body", c.name, as, body.n)
			}
		}
		f := &fake{}
		h := newHandler(t, f)
		for _, path := range []string{"/api/v1/assets/batch/sessions", "/api/v1/assets/precheck"} {
			if rec := postJSON(h, path, as, `{}`); rec.Code != 400 {
				t.Errorf("%s {} as %q: %d %s", path, as, rec.Code, rec.Body)
			}
		}
		if f.calls != 0 {
			t.Errorf("{} as %q: the operations were called %d times", as, f.calls)
		}
	}
}

func TestConfig(t *testing.T) {
	f := &fake{config: ops.ChunkConfig{ChunkSize: 5, MaxConcurrent: 3, MemoryBuffer: 7, MergeConcurrency: 2, MaxInFlightRequests: 4}}
	rec := get(newHandler(t, f), "/api/v1/assets/batch/config", "alice")
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != `{"chunk_size":5,"max_concurrent":3,"memory_buffer":7,"merge_concurrency":2,"max_in_flight_requests":4}` {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}

// The receipts are the signed-in caller's, an administrator's included; the ids
// are checked as the old handler did, and the answer lists none as [].
func TestOperations(t *testing.T) {
	r1, r2 := id.Nth(11), id.Nth(12)
	f := &fake{statuses: []upload.Operation{
		{ReceiptID: r1.String(), Filename: "a.jpg", Status: upload.StatusCompleted},
		{ReceiptID: r2.String(), Filename: "b.jpg", Status: upload.StatusFailed},
	}}
	h := newHandler(t, f)
	rec := get(h, "/api/v1/assets/batch/operations?receipt_ids="+r1.String()+"%2C"+r2.String(), "admin")
	if rec.Code != 200 || f.gotUser != admin || len(f.gotIDs) != 2 || f.gotIDs[0] != r1 {
		t.Fatalf("%d %s user %v ids %v", rec.Code, rec.Body, f.gotUser, f.gotIDs)
	}
	var out struct {
		Operations []struct {
			ReceiptID string `json:"receipt_id"`
			Status    string `json:"status"`
			Terminal  bool   `json:"terminal"`
			Success   bool   `json:"success"`
			Problem   *struct {
				Type      string `json:"type"`
				Instance  string `json:"instance"`
				Retryable bool   `json:"retryable"`
			} `json:"problem"`
		} `json:"operations"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || len(out.Operations) != 2 {
		t.Fatalf("%s %v", rec.Body, err)
	}
	if o := out.Operations[0]; o.Status != "completed" || !o.Terminal || !o.Success || o.Problem != nil {
		t.Errorf("first = %+v", o)
	}
	o := out.Operations[1]
	if o.Status != "failed" || !o.Terminal || o.Success || o.Problem == nil || !o.Problem.Retryable ||
		o.Problem.Type != "https://lumilio.org/problems/upload/processing-failed" {
		t.Errorf("failed = %+v", o)
	}
	// The instance of a receipt's problem is its own, the same on every read.
	again := get(h, "/api/v1/assets/batch/operations?receipt_ids="+r2.String(), "alice")
	if !strings.Contains(again.Body.String(), o.Problem.Instance) {
		t.Errorf("instance is not stable: %s vs %s", again.Body, o.Problem.Instance)
	}
	f.statuses = nil
	if rec := get(h, "/api/v1/assets/batch/operations?receipt_ids="+r1.String(), "alice"); strings.TrimSpace(rec.Body.String()) != `{"operations":[]}` {
		t.Errorf("none = %s", rec.Body)
	}
}

func TestOperationsRefusals(t *testing.T) {
	f := &fake{}
	h := newHandler(t, f)
	many := strings.TrimSuffix(strings.Repeat(id.Nth(1).String()+",", 101), ",")
	for name, c := range map[string]struct{ path, as string }{
		"malformed":   {"/api/v1/assets/batch/operations?receipt_ids=abc", "alice"},
		"empty":       {"/api/v1/assets/batch/operations?receipt_ids=", "alice"},
		"missing":     {"/api/v1/assets/batch/operations", "alice"},
		"101 ids":     {"/api/v1/assets/batch/operations?receipt_ids=" + many, "alice"},
		"anonymous":   {"/api/v1/assets/batch/operations?receipt_ids=" + id.Nth(1).String(), ""},
		"stream abc":  {"/api/v1/assets/batch/operations/stream?receipt_ids=abc", "alice"},
		"stream 101":  {"/api/v1/assets/batch/operations/stream?receipt_ids=" + many, "alice"},
		"stream none": {"/api/v1/assets/batch/operations/stream", "alice"},
	} {
		rec := get(h, c.path, c.as)
		if status, typ := problemOf(t, rec); rec.Code != 400 || status != 400 || typ != "about:blank" {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if f.reads != 0 {
		t.Errorf("a refused request read the catalog %d times", f.reads)
	}
}

// The stream sends the state of the receipts and ends with done once every one
// is terminal; an anonymous caller gets one error event; a stream whose client
// has left ends after its first event.
func TestOperationsStream(t *testing.T) {
	r1 := id.Nth(11)
	f := &fake{statuses: []upload.Operation{{ReceiptID: r1.String(), Filename: "a.jpg", Status: upload.StatusCompleted}}}
	h := newHandler(t, f)
	path := "/api/v1/assets/batch/operations/stream?receipt_ids=" + r1.String()
	rec := get(h, path, "alice")
	if ct := rec.Header().Get("Content-Type"); rec.Code != 200 || ct != "text/event-stream" {
		t.Fatalf("%d %s", rec.Code, ct)
	}
	events := eventsOf(rec.Body.String())
	if len(events) != 2 || events[0] != "operations" || events[1] != "done" {
		t.Errorf("events = %v\n%s", events, rec.Body)
	}
	rec = get(h, path, "")
	if events := eventsOf(rec.Body.String()); len(events) != 1 || events[0] != "error" ||
		!strings.Contains(rec.Body.String(), `"retryable":true`) {
		t.Errorf("anonymous: %s", rec.Body)
	}
	// Pending receipts are not done; the client's leaving ends the stream.
	f.statuses = []upload.Operation{{ReceiptID: r1.String(), Filename: "a.jpg", Status: upload.StatusPending}}
	ctx, cancel := wait.ReadSnapshot.Start(clock.NewFake(epoch)).Context()
	cancel()
	rec = serve(h, httptest.NewRequest(nethttp.MethodGet, path, nil).WithContext(ctx), "alice")
	if events := eventsOf(rec.Body.String()); len(events) != 1 || events[0] != "operations" {
		t.Errorf("left: %v", events)
	}
	// Another user's receipt is not in the answer, and never completes the stream.
	f.statuses = nil
	rec = serve(h, httptest.NewRequest(nethttp.MethodGet, path, nil).WithContext(ctx), "alice")
	if !strings.Contains(rec.Body.String(), `"operations":[]`) || strings.Contains(rec.Body.String(), "event: done") {
		t.Errorf("empty: %s", rec.Body)
	}
}

func eventsOf(body string) []string {
	var out []string
	for _, line := range strings.Split(body, "\n") {
		if name, ok := strings.CutPrefix(line, "event: "); ok {
			out = append(out, name)
		}
	}
	return out
}

func TestProgress(t *testing.T) {
	f := &fake{progress: ops.Progress{Active: 3, Sessions: []ops.Snapshot{{
		ID: "s1", Filename: "a.jpg", State: upload.SessionUploading, TotalSize: 1000, TotalChunks: 2, Received: []int{0}, BytesReceived: 22237, Last: epoch,
	}}}}
	h := newHandler(t, f)
	// Sessions are looked up by the text as sent, in any spelling of the id.
	upper := strings.ToUpper(id.Nth(1).String())
	rec := get(h, "/api/v1/assets/batch/progress?session_ids="+upper+"%2Cx", "alice")
	if rec.Code != 200 || f.gotProgress.user != "2" || f.gotProgress.all || !slices.Equal(f.gotProgress.ids, []string{upper, "x"}) {
		t.Fatalf("%d %s %+v", rec.Code, rec.Body, f.gotProgress)
	}
	want := `{"sessions":[{"session_id":"s1","filename":"a.jpg","status":"uploading","progress":0.5,"received_chunks":1,"total_chunks":2,"bytes_done":22237,"bytes_total":1000,"last_activity":"2026-03-04T05:06:07Z","completed_chunks":[0]}],"summary":{"total_sessions":1,"active_sessions":3,"completed_files":0,"failed_sessions":0,"overall_progress":22.237}}`
	if got := strings.TrimSpace(rec.Body.String()); got != want {
		t.Errorf("body = %s", got)
	}
	// An administrator's progress is their own sessions (DESIGN 9.2,
	// amendment 571): the session memory is not an owner table.
	f.progress = ops.Progress{}
	rec = get(h, "/api/v1/assets/batch/progress", "admin")
	if f.gotProgress.user != ops.User(admin) || f.gotProgress.user != "1" || !f.gotProgress.all ||
		strings.TrimSpace(rec.Body.String()) != `{"sessions":[],"summary":{"total_sessions":0,"active_sessions":0,"completed_files":0,"failed_sessions":0,"overall_progress":0}}` {
		t.Errorf("%+v %s", f.gotProgress, rec.Body)
	}
}

func TestSingleUpload(t *testing.T) {
	rid := id.Nth(21)
	f := &fake{single: ops.SingleOut{Receipt: rid, Filename: "p.jpg", ContentHash: "abc", Repository: "Primary"}}
	h := newHandler(t, f)
	rec := postForm(h, "/api/v1/assets", "alice", mpart{"file", "p.jpg", "photo"}, mpart{"repository_id", "", "r-1"})
	want := `{"receipt_id":"` + rid.String() + `","status":"processing","file_name":"p.jpg","size":5,"content_hash":"abc","message":"File received and queued for processing in repository 'Primary'"}`
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != want {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if f.gotSingle.Repository != "r-1" || f.gotSingle.Filename != "p.jpg" || f.gotSingle.User != alice || f.singleBody != "photo" {
		t.Errorf("got %+v %q", f.gotSingle, f.singleBody)
	}
	// No file part, a wrong field name and a body that is not a form are 400.
	for name, rec := range map[string]*httptest.ResponseRecorder{
		"no file":    postForm(h, "/api/v1/assets", "alice", mpart{"repository_id", "", "x"}),
		"wrong name": postForm(h, "/api/v1/assets", "alice", mpart{"upload", "p.jpg", "x"}),
		"json":       postJSON(h, "/api/v1/assets", "alice", `{"file":"x"}`),
	} {
		if status, typ := problemOf(t, rec); rec.Code != 400 || status != 400 || typ != "about:blank" {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	// The operation's own refusal of no owner is still answered 401
	// about:blank (unreachable through the route, which refused nobody).
	f.err = ops.ErrNoOwner
	if status, typ := problemOf(t, postForm(h, "/api/v1/assets", "admin", mpart{"file", "p.jpg", "x"})); status != 401 || typ != "about:blank" ||
		f.gotSingle.User != admin {
		t.Errorf("no owner: %d %s user %v", status, typ, f.gotSingle.User)
	}
}

func TestBatchResults(t *testing.T) {
	rcpt, status, size, msg := "rid", "processing", int64(9), "queued"
	progress, message := "uploading", "Upload in progress: 50.0% complete"
	f := &fake{batch: []ops.BatchResult{
		{Success: true, SessionID: "s1", Filename: "a.jpg", ContentHash: "h", ReceiptID: &rcpt, Status: &status, Size: &size, Message: &msg},
		{Success: true, SessionID: "s2", Filename: "b.jpg", Status: &progress, Message: &message},
		{SessionID: "s3", Filename: "c.jpg", Failed: true, Retryable: true},
	}}
	h := newHandler(t, f)
	rec := postForm(h, "/api/v1/assets/batch?repository_id=%20r-2%20", "alice", mpart{"single_x", "a.jpg", "x"})
	if rec.Code != 200 || f.gotBatch.User != "2" || f.gotBatch.Repository != "r-2" {
		t.Fatalf("%d %s %+v", rec.Code, rec.Body, f.gotBatch)
	}
	var out struct {
		Results []map[string]any `json:"results"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || len(out.Results) != 3 {
		t.Fatalf("%s %v", rec.Body, err)
	}
	if out.Results[0]["receipt_id"] != "rid" || out.Results[0]["size"] != float64(9) || out.Results[0]["problem"] != nil {
		t.Errorf("accepted = %v", out.Results[0])
	}
	if _, ok := out.Results[1]["receipt_id"]; ok || out.Results[1]["content_hash"] != "" {
		t.Errorf("in progress = %v", out.Results[1])
	}
	pr, _ := out.Results[2]["problem"].(map[string]any)
	if out.Results[2]["success"] != false || pr["retryable"] != true || pr["type"] != "https://lumilio.org/problems/upload/processing-failed" ||
		!strings.HasPrefix(fmt.Sprint(pr["instance"]), "urn:lumilio:problem:") {
		t.Errorf("failed = %v", out.Results[2])
	}
	// A batch whose sessions all vanished reports null, as before; an
	// administrator's sessions are their own user id's.
	f.batch = nil
	rec = postForm(h, "/api/v1/assets/batch", "admin", mpart{"single_x", "a.jpg", "x"})
	if strings.TrimSpace(rec.Body.String()) != `{"results":null}` || f.gotBatch.User != "1" {
		t.Errorf("%s user %s", rec.Body, f.gotBatch.User)
	}
	f.err = fmt.Errorf("%w: no files provided", ops.ErrInvalidUpload)
	if rec := postJSON(h, "/api/v1/assets/batch", "alice", `{}`); rec.Code != 400 {
		t.Errorf("json: %d", rec.Code)
	}
}

func TestCreateSession(t *testing.T) {
	f := &fake{snapshot: ops.Snapshot{ID: "s1", State: upload.SessionPending, TotalChunks: 2}}
	h := newHandler(t, f)
	rec := postJSON(h, "/api/v1/assets/batch/sessions", "alice", `{"filename":"multi.jpg","session_id":"s1","total_chunks":2,"total_size":1000,"client_fingerprint":"fp"}`)
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != `{"session_id":"s1","status":"pending","total_chunks":2,"received_chunks":null,"bytes_received":0}` {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if g := f.gotCreate; g.ID != "s1" || g.User != "2" || g.Filename != "multi.jpg" || g.TotalSize != 1000 || g.TotalChunks != 2 || g.Fingerprint != "fp" {
		t.Errorf("got %+v", g)
	}
	for name, body := range map[string]string{
		"no filename": `{"total_chunks":1,"total_size":10}`, "zero size": `{"filename":"a.jpg","total_chunks":1,"total_size":0}`,
		"zero chunks": `{"filename":"a.jpg","total_chunks":0,"total_size":10}`, "empty": ``,
	} {
		if rec := postJSON(h, "/api/v1/assets/batch/sessions", "alice", body); rec.Code != 400 {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
}

// The three upload fields 9.1 counts as exceptions to INV-73 answer null when
// empty, whatever the operation hands over (amendment 523): results (legacy:
// server/internal/api/uploads/uploads.go:280-283), received_chunks (:356,
// server/internal/ingest/upload/session_manager.go:334) and completed_chunks
// (uploads.go:399). An httpapi.List in their place answers [] and fails here.
func TestEmptyUploadListsAreNull(t *testing.T) {
	f := &fake{
		batch:    []ops.BatchResult{},
		snapshot: ops.Snapshot{ID: "s1", State: upload.SessionPending, TotalChunks: 2, Received: []int{}},
		progress: ops.Progress{Sessions: []ops.Snapshot{{ID: "s1", Filename: "a.jpg", State: upload.SessionPending, TotalChunks: 2, Received: []int{}, Last: epoch}}},
	}
	h := newHandler(t, f)
	fields := func(rec *httptest.ResponseRecorder) map[string]json.RawMessage {
		t.Helper()
		var out map[string]json.RawMessage
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("%d %s: %v", rec.Code, rec.Body, err)
		}
		return out
	}
	if got := fields(postForm(h, "/api/v1/assets/batch", "alice", mpart{"single_x", "a.jpg", "x"}))["results"]; string(got) != "null" {
		t.Errorf("results = %s", got)
	}
	created := postJSON(h, "/api/v1/assets/batch/sessions", "alice", `{"filename":"a.jpg","session_id":"s1","total_chunks":2,"total_size":10}`)
	if got, ok := fields(created)["received_chunks"]; !ok || string(got) != "null" {
		t.Errorf("received_chunks = %s (%v)", got, ok)
	}
	var progress struct {
		Sessions []map[string]json.RawMessage `json:"sessions"`
	}
	rec := get(h, "/api/v1/assets/batch/progress", "alice")
	if err := json.Unmarshal(rec.Body.Bytes(), &progress); err != nil || len(progress.Sessions) != 1 {
		t.Fatalf("%d %s: %v", rec.Code, rec.Body, err)
	}
	if got, ok := progress.Sessions[0]["completed_chunks"]; !ok || string(got) != "null" {
		t.Errorf("completed_chunks = %s (%v)", got, ok)
	}
}

func TestPrecheck(t *testing.T) {
	f := &fake{matches: []*compose.Match{nil, {AssetID: "a1", Filename: "known.jpg"}}}
	h := newHandler(t, f)
	rec := postJSON(h, "/api/v1/assets/precheck", "alice", `{"repository_id":"r","files":[{"hash":"h1","size":1},{"hash":"h2","size":2,"is_quick":true,"fingerprint_version":"v"}]}`)
	want := `{"results":[{"hash":"h1","duplicate":false,"candidate":false},{"hash":"h2","duplicate":false,"candidate":true,"asset_id":"a1","file_name":"known.jpg"}],"duplicate_count":1}`
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != want {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if f.gotPrecheck.repository != "r" || len(f.gotPrecheck.files) != 2 || !f.gotPrecheck.files[1].IsQuick || *f.gotPrecheck.files[1].FingerprintVersion != "v" {
		t.Errorf("got %+v", f.gotPrecheck)
	}
	// The caller's own scope, an administrator's too, never every owner's
	// (DESIGN 6.3, amendment 571, B-571a).
	if f.gotPrecheck.scope != owner.Of(alice) {
		t.Errorf("alice's scope = %v", f.gotPrecheck.scope)
	}
	if rec := postJSON(h, "/api/v1/assets/precheck", "admin", `{"files":[{"hash":"h1","size":1}]}`); rec.Code != 200 ||
		f.gotPrecheck.scope != owner.Of(admin) || f.gotPrecheck.scope == owner.Everyone() {
		t.Errorf("admin: %d %s scope %v", rec.Code, rec.Body, f.gotPrecheck.scope)
	}
	for name, body := range map[string]string{
		"no files": `{"files":[]}`, "zero size": `{"files":[{"hash":"h","size":0}]}`, "no hash": `{"files":[{"hash":"","size":1}]}`,
	} {
		if rec := postJSON(h, "/api/v1/assets/precheck", "alice", body); rec.Code != 400 {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
}

// The answers of the upload operations to a Repository they cannot use.
func TestFail(t *testing.T) {
	re := func(err error) error { return &ops.RepositoryError{Err: err} }
	for name, c := range map[string]struct {
		err    error
		status int
		typ    string
	}{
		"invalid id":     {re(ops.ErrInvalidRepositoryID), 400, "about:blank"},
		"no repository":  {re(ops.ErrNoRepository), 400, "about:blank"},
		"not found":      {re(ops.ErrRepositoryNotFound), 404, "about:blank"},
		"offline":        {re(storage.ErrRepositoryOffline), 409, "about:blank"},
		"identity":       {re(storage.ErrRepositoryIdentityError), 409, "about:blank"},
		"recovery":       {re(storage.ErrRepositoryRecoveryRequired), 409, "about:blank"},
		"paused":         {re(storage.ErrRepositoryUploadPaused), 409, "about:blank"},
		"low space":      {re(storage.ErrRepositoryUploadLowSpace), 409, "about:blank"},
		"read only":      {re(storage.ErrRepositoryReadOnly), 409, "about:blank"},
		"busy admission": {re(storage.ErrRepositoryBusy), 503, "https://lumilio.org/problems/repository/busy"},
		"barrier":        {fmt.Errorf("stage: %w", repofs.ErrBusy), 503, "https://lumilio.org/problems/repository/busy"},
		"busy session":   {fmt.Errorf("%w: claimed", upload.ErrBusy), 503, "https://lumilio.org/problems/repository/busy"},
		"invalid upload": {fmt.Errorf("%w: no files", ops.ErrInvalidUpload), 400, "about:blank"},
		"no owner":       {ops.ErrNoOwner, 401, "about:blank"},
		"no space":       {storage.ErrInsufficientSpace, 507, "about:blank"},
	} {
		var ref problem.Refusal
		if err := fail(c.err); !errors.As(err, &ref) {
			t.Errorf("%s: %v", name, err)
			continue
		}
		rec := httptest.NewRecorder()
		httpapi.WriteProblem(rec, httptest.NewRequest(nethttp.MethodGet, "/", nil), ref)
		if status, typ := problemOf(t, rec); status != c.status || typ != c.typ {
			t.Errorf("%s: %d %s", name, status, typ)
		}
	}
	other := errors.New("boom")
	if !errors.Is(fail(other), other) || fail(nil) != nil {
		t.Error("an unmapped error is passed through")
	}
}

// A refusal of a handle's open is answered as the old one was, from the real
// errors repofs returns (DESIGN 11, amendment 529; legacy: httpx/problem.go:31-40,
// uploads.go:113-126): a barrier is repository/busy whatever the row reads,
// since the admission comes first; a row in maintenance is busy too; any other
// row, and a Repo made from no row, is the open's offline, which no upload
// route maps ("No other caller maps it"): it is passed through, a 500.
func TestAHandlesRefusalIsAnsweredAsTheOldOpen(t *testing.T) {
	const busy = "https://lumilio.org/problems/repository/busy"
	for _, row := range []string{"active", "maintenance", "offline", "identity_error", "recovery_required", ""} {
		for _, barrier := range []bool{false, true} {
			t.Run(fmt.Sprintf("%q barrier %v", row, barrier), func(t *testing.T) {
				coord := access.New(clock.NewFake(epoch))
				fx := repofstest.New(t, repofs.StrategyFlat, "", func(e *repofs.Env) { e.Admit = coord })
				repo := fx.Repo
				repo.Reachability = row
				if barrier {
					b := coord.Enter(repo.ID)
					defer b.Leave()
				}
				err := fx.Gen.Upload.RemoveSession(repo, id.Nth(77))
				wantBusy := barrier || row == "maintenance"
				switch {
				case wantBusy:
					if !errors.Is(err, repofs.ErrBusy) || errors.Is(err, repofs.ErrOffline) {
						t.Fatalf("open: %v", err)
					}
				case row == "active":
					if err != nil {
						t.Fatalf("open: %v", err)
					}
					return
				default:
					if !errors.Is(err, repofs.ErrOffline) {
						t.Fatalf("open: %v", err)
					}
				}
				f := &fake{err: fmt.Errorf("stage: %w", err)}
				rec := postForm(newHandler(t, f), "/api/v1/assets", "alice", mpart{"file", "p.jpg", "x"})
				var ref problem.Refusal
				mapped := errors.As(fail(f.err), &ref)
				if wantBusy {
					if status, typ := problemOf(t, rec); !mapped || rec.Code != 503 || status != 503 || typ != busy {
						t.Errorf("%d %s", rec.Code, rec.Body)
					}
					return
				}
				if mapped || rec.Code != 500 {
					t.Errorf("mapped %v: %d %s", mapped, rec.Code, rec.Body)
				}
			})
		}
	}
}
