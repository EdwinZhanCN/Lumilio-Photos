package http

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net"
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
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/run"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/search"
	"lumilio.dev/server/internal/search/compose"
	"lumilio.dev/server/internal/search/ops"
	searchstore "lumilio.dev/server/internal/search/store"
)

const admin, alice = owner.UserID(1), owner.UserID(2)

var testReader = &catalog.Reader{}

// fake scripts what the operations answer and records what each was asked.
type fake struct {
	err      error
	rebuilt  ops.Rebuilt
	rebuilds []ops.RebuildRequest
	searches []ops.SearchRequest
	images   []ops.ImageRequest
	result   ops.SearchResult
	readers  []*catalog.Reader
	status   searchstore.Status
}

func (f *fake) Stats(r *catalog.Reader, _ wait.Deadline, _ id.ID) (compose.Stats, error) {
	f.readers = append(f.readers, r)
	return compose.Stats{PhotoTotal: 3}, f.err
}

func (f *fake) Receipt(r *catalog.Reader, _ wait.Deadline, _ id.ID) (searchstore.Status, error) {
	f.readers = append(f.readers, r)
	return f.status, f.err
}

func (f *fake) Rebuild(_ wait.Deadline, in ops.RebuildRequest) (ops.Rebuilt, error) {
	f.rebuilds = append(f.rebuilds, in)
	return f.rebuilt, f.err
}

func (f *fake) Search(_ wait.Deadline, req ops.SearchRequest) (ops.SearchResult, error) {
	f.searches = append(f.searches, req)
	return f.result, f.err
}

func (f *fake) SearchByImage(_ wait.Deadline, req ops.ImageRequest) (ops.SearchResult, error) {
	f.images = append(f.images, req)
	return f.result, f.err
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
			Resolve: func(f httpapi.Facts) (httpapi.Origin, error) {
				return httpapi.Origin{TargetOrigin: "http://" + f.Host, BrowserOrigin: "http://" + f.Host}, nil
			},
			Trusted:     func(httpapi.Facts, *httpapi.Origin) error { return nil },
			Normalize:   func(s string) (string, error) { return s, nil },
			CORSAllowed: func(string) bool { return false },
		},
		Clock: clock.NewFake(time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)), IDs: &id.Sequence{}, Reader: testReader,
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

// What Register documents is the contract's fragment of the five operations.
func TestRegistrationIsTheContractsFragment(t *testing.T) {
	httpapitest.Fragment(t, func(a *httpapi.API) { Register(a, &fake{}, &fake{}) })
}

// The rebuild route refuses a Repository id that is not one and an unknown
// task before the service is asked; a semantic reset of one Repository is a
// bad request; every task off is "skipped".
func TestRebuildRefusals(t *testing.T) {
	f := &fake{}
	h := newHandler(t, f)
	for _, body := range []string{`{"repository_id":"nope"}`, `{"tasks":["nonsense"]}`} {
		if rec := do(h, "POST", "/api/v1/assets/indexing/rebuild", "admin", body); rec.Code != 400 {
			t.Errorf("%s: %d %s", body, rec.Code, rec.Body)
		}
	}
	if len(f.rebuilds) != 0 {
		t.Errorf("the service was asked: %v", f.rebuilds)
	}
	f.err = search.ErrResetNeedsGlobalScope
	if rec := do(h, "POST", "/api/v1/assets/indexing/rebuild", "admin", `{"reset_semantic":true,"repository_id":"`+id.Nth(4).String()+`"}`); rec.Code != 400 {
		t.Errorf("reset of one repository: %d", rec.Code)
	}
	f.err = search.ErrNoTasks
	if rec := do(h, "POST", "/api/v1/assets/indexing/rebuild", "admin", `{}`); rec.Code != 400 {
		t.Errorf("no known task: %d", rec.Code)
	}
	f.err = nil
	rec := do(h, "POST", "/api/v1/assets/indexing/rebuild", "admin", `{"tasks":["face"]}`)
	if rec.Code != 200 {
		t.Fatalf("skipped: %d %s", rec.Code, rec.Body)
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out["status"] != "skipped" {
		t.Errorf("status = %v", out["status"])
	}
	if last := f.rebuilds[len(f.rebuilds)-1]; !last.MissingOnly {
		t.Error("missing_only defaults to true")
	}
}

// The receipt route: an id that is not one is a bad request, an unknown
// receipt is not found.
func TestReceiptRefusals(t *testing.T) {
	f := &fake{}
	h := newHandler(t, f)
	if rec := do(h, "GET", "/api/v1/assets/indexing/rebuild/nope", "admin", ""); rec.Code != 400 {
		t.Errorf("bad id: %d", rec.Code)
	}
	f.err = search.ErrNotFound
	if rec := do(h, "GET", "/api/v1/assets/indexing/rebuild/"+id.Nth(5).String(), "admin", ""); rec.Code != 404 {
		t.Errorf("unknown receipt: %d", rec.Code)
	}
	for _, r := range f.readers {
		if r != testReader {
			t.Error("a Read route did not read on the generation's reader")
		}
	}
}

// A search's scope (amendment 567): a signed-in caller its scope, and an
// Event-filtered search the caller's own Assets, an administrator's included;
// the caller the service is handed is the signed-in one.
func TestSearchScopes(t *testing.T) {
	f := &fake{}
	h := newHandler(t, f)
	ev := id.Nth(8).String()
	cases := []struct {
		as, body string
		want     owner.Scope
		caller   ops.Caller
	}{
		{"alice", `{"query":"x"}`, owner.Of(alice), ops.Caller{Signed: true, User: alice}},
		{"alice", `{"query":"x","filter":{"event_id":"` + ev + `"}}`, owner.Of(alice), ops.Caller{Signed: true, User: alice}},
		{"admin", `{"query":"x"}`, owner.Everyone(), ops.Caller{Signed: true, User: admin, Admin: true}},
		{"admin", `{"query":"x","filter":{"event_id":"` + ev + `"}}`, owner.Of(admin), ops.Caller{Signed: true, User: admin, Admin: true}},
		{"admin", `{"query":"x","filter":{"region_id":"` + ev + `"}}`, owner.Of(admin), ops.Caller{Signed: true, User: admin, Admin: true}},
		{"admin", `{"query":"x","filter":{"event_id":"  "}}`, owner.Everyone(), ops.Caller{Signed: true, User: admin, Admin: true}},
	}
	for _, c := range cases {
		f.searches = nil
		rec := do(h, "POST", "/api/v1/assets/search", c.as, c.body)
		if rec.Code != 200 || len(f.searches) != 1 {
			t.Errorf("%s %s: %d %s", c.as, c.body, rec.Code, rec.Body)
			continue
		}
		if got := f.searches[0]; got.Scope != c.want || got.Caller != c.caller {
			t.Errorf("%s %s: scope %+v caller %+v, want %+v %+v", c.as, c.body, got.Scope, got.Caller, c.want, c.caller)
		} else if region := got.Filter.RegionID; strings.Contains(c.body, "region_id") != (region != nil && *region == ev) {
			t.Errorf("%s: region %v", c.body, region)
		}
	}
}

// scopeOf takes the signed-in caller, never the Call (amendment 567).
func TestScopeOfTakesThePrincipal(t *testing.T) {
	for _, c := range []struct {
		p        httpapi.Principal
		personal bool
		want     owner.Scope
	}{
		{httpapi.Principal{User: alice}, false, owner.Of(alice)},
		{httpapi.Principal{User: alice}, true, owner.Of(alice)},
		{httpapi.Principal{User: admin, Admin: true}, false, owner.Everyone()},
		{httpapi.Principal{User: admin, Admin: true}, true, owner.Of(admin)},
	} {
		if got := scopeOf(c.p, c.personal); got != c.want {
			t.Errorf("%+v %v: %+v, want %+v", c.p, c.personal, got, c.want)
		}
	}
}

// authRequired checks rec is the 401 of RequirePrincipal.
func authRequired(t *testing.T, what string, rec *httptest.ResponseRecorder) {
	t.Helper()
	if rec.Code != nethttp.StatusUnauthorized || rec.Header().Get("Content-Type") != "application/problem+json" {
		t.Errorf("%s: %d %s", what, rec.Code, rec.Body)
		return
	}
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got["type"] != "https://lumilio.org/problems/auth/authentication-required" {
		t.Errorf("%s: %s %v", what, rec.Body, err)
	}
}

// Amendment 567 (B2 fixed): a text search, a similar search naming another
// owner's Asset (recorded 404) and an Event-filtered search need a signed-in
// caller. No header and a token the verifier refuses ("Bearer junk") are
// anonymous on this OptionalUser route and answer 401
// auth/authentication-required before the service is asked, so nothing is
// embedded or looked up.
func TestAnonymousSearchIsRefused(t *testing.T) {
	ev := id.Nth(8).String()
	for _, as := range []string{"", "junk"} {
		for _, body := range []string{
			`{"query":"x"}`,
			`{"query":"x","enhancement_mode":"top_results"}`,
			`{"similar_to_asset_id":"` + id.Nth(9).String() + `"}`,
			`{"query":"x","filter":{"event_id":"` + ev + `"}}`,
			`{"query":"x","filter":{"owner_id":1}}`,
		} {
			f := &fake{}
			authRequired(t, fmt.Sprintf("search %s as %q", body, as), do(newHandler(t, f), "POST", "/api/v1/assets/search", as, body))
			if len(f.searches) != 0 || len(f.images) != 0 {
				t.Errorf("search %s as %q reached the service: %+v", body, as, f.searches)
			}
		}
	}
}

// readSpy is a request body that records whether it was read.
type readSpy struct {
	r    io.Reader
	read bool
}

func (s *readSpy) Read(p []byte) (int, error) {
	s.read = true
	return s.r.Read(p)
}

// imageForm is a multipart body holding a valid image and a page.
func imageForm(t *testing.T) (string, []byte) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	part, err := w.CreateFormFile("file", "q.png")
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	if err := png.Encode(part, img); err != nil {
		t.Fatal(err)
	}
	if err := w.WriteField("limit", "5"); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return w.FormDataContentType(), buf.Bytes()
}

func doImage(h nethttp.Handler, as, contentType string, body io.Reader) *httptest.ResponseRecorder {
	r := httptest.NewRequest(nethttp.MethodPost, "/api/v1/assets/search/by-image", body)
	r.Header.Set("Content-Type", contentType)
	if as != "" {
		r.Header.Set("Authorization", "Bearer "+as)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

// Amendment 567 (B2 fixed): an anonymous image search, with no header or a
// token the verifier refuses, answers 401 before a byte of its body is read
// (the recorded 400 of sweep-assets-roles becomes 401): nothing is parsed,
// thumbnailed or embedded. A signed-in caller's search reads the form and
// searches in their scope, an Event-filtered one in their own Assets.
func TestImageSearchNeedsACallerBeforeItsBody(t *testing.T) {
	contentType, form := imageForm(t)
	for _, as := range []string{"", "junk"} {
		for _, c := range []struct {
			name, contentType string
			body              []byte
		}{
			{"a valid image", contentType, form},
			{"no form", "application/octet-stream", []byte("not a form")},
		} {
			f := &fake{}
			spy := &readSpy{r: bytes.NewReader(c.body)}
			authRequired(t, fmt.Sprintf("by-image %s as %q", c.name, as), doImage(newHandler(t, f), as, c.contentType, spy))
			if spy.read {
				t.Errorf("by-image %s as %q: the body was read", c.name, as)
			}
			if len(f.images) != 0 || len(f.searches) != 0 {
				t.Errorf("by-image %s as %q reached the service: %+v", c.name, as, f.images)
			}
		}
	}
	for as, want := range map[string]owner.Scope{"alice": owner.Of(alice), "admin": owner.Everyone()} {
		f := &fake{}
		spy := &readSpy{r: bytes.NewReader(form)}
		rec := doImage(newHandler(t, f), as, contentType, spy)
		if rec.Code != 200 || len(f.images) != 1 || !spy.read {
			t.Fatalf("by-image as %q: %d %s, %d searches", as, rec.Code, rec.Body, len(f.images))
		}
		if got := f.images[0]; got.Scope != want || len(got.Image) == 0 || got.Filename != "q.png" || got.Limit != 5 {
			t.Errorf("by-image as %q: scope %+v (want %+v), %d bytes, %q, limit %d", as, got.Scope, want, len(got.Image), got.Filename, got.Limit)
		}
	}
	// An Event-filtered image search of an administrator reads their own.
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	part, _ := w.CreateFormFile("file", "q.png")
	_ = png.Encode(part, image.NewRGBA(image.Rect(0, 0, 4, 4)))
	_ = w.WriteField("filter", `{"event_id":"`+id.Nth(8).String()+`"}`)
	_ = w.Close()
	f := &fake{}
	if rec := doImage(newHandler(t, f), "admin", w.FormDataContentType(), &buf); rec.Code != 200 || len(f.images) != 1 || f.images[0].Scope != owner.Of(admin) {
		t.Errorf("admin's Event image search: %d %s %+v", rec.Code, rec.Body, f.images)
	}
}

// A search's failures map to the old answers.
func TestSearchFailures(t *testing.T) {
	cases := []struct {
		err  error
		code int
	}{
		{search.ErrSemanticUnavailable, 503},
		{search.ErrEmbeddingMissing, 409},
	}
	for _, c := range cases {
		h := newHandler(t, &fake{err: c.err})
		if rec := do(h, "POST", "/api/v1/assets/search", "alice", `{"query":"x"}`); rec.Code != c.code {
			t.Errorf("%v: %d %s", c.err, rec.Code, rec.Body)
		}
	}
}

// serveTransport serves h through httpapi.StartTransport, the module's one
// http.Server with bodyEdge outermost, on clk, and stops it at the test's
// end.
func serveTransport(t *testing.T, h nethttp.Handler, clk clock.Clock) string {
	t.Helper()
	group := run.NewGroup(clk)
	d := wait.Shutdown.Start(clk)
	tr, err := httpapi.StartTransport(group, "127.0.0.1:0", h, clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := tr.Shutdown(d); err != nil {
			t.Errorf("shutdown: %v", err)
		}
		if err := tr.Wait(d); err != nil {
			t.Errorf("wait: %v", err)
		}
	})
	return tr.Addr().String()
}

// stallImageSearch writes, on a fresh connection to addr, alice's image
// search header declaring a form of declared bytes, closes the client's
// write half (no byte of the body ever comes) and reads the answer.
func stallImageSearch(t *testing.T, addr string, declared int) (*nethttp.Response, []byte) {
	t.Helper()
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	// A bound on the test's own connection, so a server that never answers
	// fails the test rather than hanging it; every answer here is at once.
	_ = conn.SetDeadline(clock.System().Now().Add(30 * time.Second))
	head := fmt.Sprintf("POST /api/v1/assets/search/by-image HTTP/1.1\r\nHost: photos.test\r\n"+
		"Authorization: Bearer alice\r\nContent-Type: multipart/form-data; boundary=stalled\r\n"+
		"Content-Length: %d\r\n\r\n", declared)
	if _, err := io.WriteString(conn, head); err != nil {
		t.Fatal(err)
	}
	if err := conn.(*net.TCPConn).CloseWrite(); err != nil {
		t.Fatal(err)
	}
	res, err := nethttp.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	return res, body
}

// Amendments 569 and 570 (DESIGN 9.1): the image search reads its own body
// under bodyEdge's stall rule, and a body that stalls answers 408
// about/request-timeout, checked before the 256 MiB check, without reaching
// the service. Through the real transport: on a clock behind real time by
// twice BodyStallWindow every deadline bodyEdge sets is already past, so the
// first read of the body fails on it at once. On real time the same request
// meets the half-close instead and answers an unexpected end (400), which
// proves the 408 is the deadline's and not the missing body's. No sleep.
func TestAStalledImageSearchBodyIsARequestTimeout(t *testing.T) {
	const declared = 512 << 10
	for _, c := range []struct {
		name   string
		clk    clock.Clock
		status int
		typ    string
	}{
		{"past every deadline", clock.NewFake(clock.System().Now().Add(-2 * httpapi.BodyStallWindow)), nethttp.StatusRequestTimeout, "about:blank"},
		{"on real time", clock.System(), nethttp.StatusBadRequest, "about:blank"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := &fake{}
			addr := serveTransport(t, newHandler(t, f), c.clk)
			res, body := stallImageSearch(t, addr, declared)
			var p map[string]any
			if err := json.Unmarshal(body, &p); err != nil {
				t.Fatalf("%d %q: %v", res.StatusCode, body, err)
			}
			if res.StatusCode != c.status || p["type"] != c.typ || p["status"] != float64(c.status) {
				t.Fatalf("%d %s", res.StatusCode, body)
			}
			if len(f.images) != 0 || len(f.searches) != 0 {
				t.Fatalf("reached the service: %+v", f.images)
			}
		})
	}
}

// bodyFailure without the stalled mark: past MaxBodyBytes an image over
// 256 MiB, any other failure itself, both bad requests. The stalled mark,
// checked first, is TestAStalledImageSearchBodyIsARequestTimeout's.
func TestBodyFailureWithoutAStall(t *testing.T) {
	c := &httpapi.Call{R: httptest.NewRequest(nethttp.MethodPost, "/", nil)}
	for _, tc := range []struct {
		err, cause error
	}{
		{&nethttp.MaxBytesError{Limit: 1}, errFileTooLarge},
		{io.ErrUnexpectedEOF, io.ErrUnexpectedEOF},
	} {
		var r problem.Refusal
		if err := bodyFailure(c, tc.err); !errors.As(err, &r) || r.Code != problem.AboutBadRequest || !errors.Is(r.Cause, tc.cause) {
			t.Errorf("%v: %v", tc.err, err)
		}
	}
}
