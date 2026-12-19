package httpapi

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/danielgtaylor/huma/v2"

	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
)

func TestCORS(t *testing.T) {
	h := mustBind(t, baseConfig(newWorld()))
	rec := do(h, "OPTIONS", "/api/v1/anything", hdr("Origin", "https://app.example.com"), "")
	if rec.Code != 204 || rec.Header().Get("Access-Control-Allow-Origin") != "https://app.example.com" ||
		rec.Header().Get("Access-Control-Allow-Credentials") != "true" {
		t.Fatalf("configured origin: %d %v", rec.Code, rec.Header())
	}
	if got := rec.Header().Values("Vary"); len(got) != 3 {
		t.Fatalf("Vary %v", got)
	}
	if rec.Header().Get("Access-Control-Allow-Methods") != "GET, POST, PUT, PATCH, DELETE, OPTIONS, HEAD" ||
		rec.Header().Get("Access-Control-Allow-Headers") != "Content-Type, Authorization, X-Content-Hash, X-CSRF-Token, X-Upload-Fingerprint" {
		t.Fatalf("%v", rec.Header())
	}
	// An origin that is not configured gets a wildcard, never credentials.
	rec = do(h, "GET", "/api/v1/anything", hdr("Origin", "https://other.example"), "")
	if rec.Header().Get("Access-Control-Allow-Origin") != "*" || rec.Header().Get("Access-Control-Allow-Credentials") != "" {
		t.Fatalf("%v", rec.Header())
	}
	// With a cookie, only a configured origin is answered at all.
	rec = do(h, "GET", "/api/v1/anything", hdr("Origin", "https://other.example", "Cookie", "a=b"), "")
	if rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("%v", rec.Header())
	}
	rec = do(h, "OPTIONS", "/api/v1/anything", hdr("Origin", "https://other.example", "Cookie", "a=b"), "")
	if rec.Code != 204 || rec.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("a preflight is open: %v", rec.Header())
	}
	rec = do(h, "GET", "/api/v1/anything", nil, "")
	if rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("no Origin, no allow-origin: %v", rec.Header())
	}
}

// A request whose origin cannot be resolved is answered 400 before routing,
// whichever path it names.
func TestOriginPolicyRefusalIsBadRequest(t *testing.T) {
	h := mustBind(t, baseConfig(newWorld()))
	for _, c := range []struct {
		name, path string
		h          http.Header
	}{
		{"two origins", "/api/v1/x", hdr("Origin", "http://a.example", "Origin", "http://b.example")},
		{"null origin", "/", hdr("Origin", "null")},
		{"bad origin", "/api/v1/x", hdr("Origin", "ftp://a")},
	} {
		rec := do(h, "GET", c.path, c.h, "")
		p := problemOf(t, rec)
		if rec.Code != 400 || p["type"] != "about:blank" {
			t.Errorf("%s: %d %v", c.name, rec.Code, p)
		}
	}
}

func TestPanicIsInternalErrorAndLogged(t *testing.T) {
	w := newWorld()
	w.ready = true
	op := opWithGate(t, "Initialized")
	var logs bytes.Buffer
	cfg := baseConfig(w, stub(op, func(*Call) error {
		none := strings.Split("", "/")[:0]
		_ = none[len(os.Args)]
		return nil
	}))
	cfg.Log = slog.New(slog.NewTextHandler(&logs, nil))
	rec := doStub(mustBind(t, cfg), op, nil)
	p := problemOf(t, rec)
	if rec.Code != 500 || p["type"] != "about:blank" || strings.Contains(rec.Body.String(), "index out of range") {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(logs.String(), "level=ERROR") || !strings.Contains(logs.String(), "index out of range") ||
		!strings.Contains(logs.String(), "problem_code=about/internal-server-error") {
		t.Fatalf("log: %s", logs.String())
	}
}

func TestHandlerErrorsAreAnswered(t *testing.T) {
	w := newWorld()
	w.ready = true
	op := opWithGate(t, "Initialized")
	for _, c := range []struct {
		err    error
		status int
		typ    string
	}{
		{problem.Refuse(problem.AssetMissing, errors.New("gone")), 409, "https://lumilio.org/problems/asset/missing"},
		{errors.New("plain"), 500, "about:blank"},
		{BadRequest(errors.New("x")), 400, "about:blank"},
		{errors.Join(errors.New("ctx"), problem.Refuse(problem.AboutConflict, nil)), 409, "about:blank"},
	} {
		h := mustBind(t, baseConfig(w, stub(op, func(*Call) error { return c.err })))
		rec := doStub(h, op, nil)
		if rec.Code != c.status || problemOf(t, rec)["type"] != c.typ {
			t.Errorf("%v: %d %s", c.err, rec.Code, rec.Body.String())
		}
	}
}

// A handler that has begun its answer and then fails cannot be answered again.
func TestLateErrorIsOnlyLogged(t *testing.T) {
	w := newWorld()
	w.ready = true
	op := opWithGate(t, "Initialized")
	var logs bytes.Buffer
	cfg := baseConfig(w, stub(op, func(c *Call) error {
		c.W.WriteHeader(500)
		_, _ = c.W.Write([]byte("partial"))
		return errors.New("late")
	}))
	cfg.Log = slog.New(slog.NewTextHandler(&logs, nil))
	rec := doStub(mustBind(t, cfg), op, nil)
	if rec.Body.String() != "partial" || !strings.Contains(logs.String(), "late") {
		t.Fatalf("%q / %s", rec.Body.String(), logs.String())
	}
}

func TestRequestLogLinesOfFailuresOnly(t *testing.T) {
	var logs bytes.Buffer
	cfg := baseConfig(newWorld())
	cfg.Log = slog.New(slog.NewTextHandler(&logs, nil))
	h := mustBind(t, cfg)
	// Binding logs the operations that have no route; a request is what is
	// being read here.
	logs.Reset()
	// A successful request logs nothing (legacy router.go:69-72).
	if rec := do(h, "GET", "/api/openapi.json", nil, ""); rec.Code != 200 {
		t.Fatalf("%d", rec.Code)
	}
	if logs.Len() != 0 {
		t.Fatalf("a successful request was logged: %s", logs.String())
	}
	logs.Reset()
	do(h, "GET", "/api/v1/nope", nil, "")
	out := logs.String()
	for _, want := range []string{"level=WARN", "http request rejected", "status=404", "method=GET", "problem_code=about/not-found", "problem_type=about:blank", "problem_instance=urn:lumilio:problem:"} {
		if !strings.Contains(out, want) {
			t.Errorf("log lacks %q: %s", want, out)
		}
	}
}

func TestNoRouteAndSPA(t *testing.T) {
	cfg := baseConfig(newWorld())
	cfg.Web = fstest.MapFS{
		"index.html":    {Data: []byte("<html>index</html>")},
		"assets/app.js": {Data: []byte("js")},
	}
	spa := mustBind(t, cfg)
	api := mustBind(t, baseConfig(newWorld()))

	cases := []struct {
		name   string
		h      http.Handler
		method string
		path   string
		status int
		body   string
		typ    string
	}{
		{"api path", spa, "GET", "/api/v1/missing", 404, "", "about:blank"},
		{"api itself", spa, "GET", "/api", 404, "", "about:blank"},
		{"api other method", spa, "DELETE", "/api/v1/missing", 404, "", "about:blank"},
		{"other method outside api", spa, "POST", "/library", 404, "", "about:blank"},
		{"spa fallback", spa, "GET", "/library/albums", 200, "<html>index</html>", ""},
		{"spa file", spa, "GET", "/assets/app.js", 200, "js", ""},
		{"spa root", spa, "GET", "/", 200, "<html>index</html>", ""},
		{"spa head", spa, "HEAD", "/library/albums", 200, "", ""},
		// A directory of the bundle is a client-side route, never a listing.
		{"spa directory", spa, "GET", "/assets", 200, "<html>index</html>", ""},
		{"spa directory slash", spa, "GET", "/assets/", 200, "<html>index</html>", ""},
		// net/http refuses a path with a ".." element before it opens anything.
		{"traversal", spa, "GET", "/../secret.txt", 400, "", ""},
		{"encoded traversal", spa, "GET", "/%2e%2e/secret.txt", 400, "", ""},
		{"no bundle", api, "GET", "/library", 404, "404 page not found", ""},
		{"no bundle head", api, "HEAD", "/library", 404, "", ""},
		{"no bundle api", api, "GET", "/api/v1/missing", 404, "", "about:blank"},
	}
	for _, c := range cases {
		rec := do(c.h, c.method, c.path, nil, "")
		if rec.Code != c.status {
			t.Errorf("%s: status %d", c.name, rec.Code)
			continue
		}
		if c.typ != "" {
			if problemOf(t, rec)["type"] != c.typ {
				t.Errorf("%s: %s", c.name, rec.Body.String())
			}
		} else if c.body != "" && strings.TrimSpace(rec.Body.String()) != c.body {
			t.Errorf("%s: body %q", c.name, rec.Body.String())
		}
	}
	// gin's serveError: a plain-text body, none for HEAD (gin.go:764-776).
	rec := do(api, "GET", "/library", nil, "")
	if rec.Header().Get("Content-Type") != "text/plain" || rec.Body.String() != "404 page not found" {
		t.Fatalf("%v %q", rec.Header(), rec.Body.String())
	}
	// Over a connection, a HEAD answer keeps the header and has no body.
	srv := httptest.NewServer(api)
	defer srv.Close()
	res, err := srv.Client().Head(srv.URL + "/library")
	if err != nil {
		t.Fatal(err)
	}
	headBody, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusNotFound || res.Header.Get("Content-Type") != "text/plain" || len(headBody) != 0 {
		t.Fatalf("%d %v %q", res.StatusCode, res.Header, headBody)
	}
	rec = do(spa, "GET", "/library", nil, "")
	if rec.Header().Get("Cross-Origin-Opener-Policy") != "same-origin" || rec.Header().Get("Cross-Origin-Embedder-Policy") != "credentialless" {
		t.Fatalf("%v", rec.Header())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("index.html served as %q", ct)
	}
	if ct := do(spa, "GET", "/assets/app.js", nil, "").Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/javascript") {
		t.Fatalf("app.js served as %q", ct)
	}
	// index.html itself redirects to its directory, as net/http's file
	// server does, and the directory answers it.
	if rec := do(spa, "GET", "/index.html", nil, ""); rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != "./" {
		t.Fatalf("%d %v", rec.Code, rec.Header())
	}
}

// HEAD reaches no GET route: the old router registered each method alone.
func TestHeadIsNotGet(t *testing.T) {
	w := newWorld()
	w.ready = true
	var op contractOp
	for _, o := range contractOpsOf(t) {
		if o.Method == http.MethodGet && len(o.Gate) == 1 && o.Gate[0] == Initialized {
			op = o
			break
		}
	}
	if op.Path == "" {
		t.Fatal("no GET operation gated by Initialized alone")
	}
	h := mustBind(t, baseConfig(w, stub(op, nil)))
	target := targetOf(op)
	if rec := do(h, "HEAD", target, nil, ""); rec.Code != 404 {
		t.Fatalf("%d", rec.Code)
	}
	if rec := do(h, "GET", target, nil, ""); rec.Code != 204 {
		t.Fatalf("%d", rec.Code)
	}
}

// Bind joins the request context of every event-stream operation to the
// generation's stop context (amendment 160).
func TestStreamContextEndsWithTheGeneration(t *testing.T) {
	w := newWorld()
	w.ready, w.agentOn = true, true
	handled := 0
	for _, op := range contractOpsOf(t) {
		if !op.Stream {
			continue
		}
		stop, cancel := context.WithCancel(t.Context())
		var before, after error
		cfg := baseConfig(w, stub(op, func(c *Call) error {
			before = c.R.Context().Err()
			gate := wait.NewGate()
			context.AfterFunc(c.R.Context(), gate.Open)
			cancel()
			// The join runs on its own goroutine; the gate is the barrier.
			_ = gate.Wait(c.Deadline(wait.Lease))
			after = c.R.Context().Err()
			return nil
		}))
		cfg.Stop = stop
		doStub(mustBind(t, cfg), op, hdr("Authorization", "Bearer user"))
		if before != nil || !errors.Is(after, context.Canceled) {
			t.Errorf("%s: before %v after %v", op.Key(), before, after)
		}
		handled++
	}
	if handled != 3 {
		t.Fatalf("%d stream operations", handled)
	}
}

// A Stream body is written by its function once the handler has succeeded
// (legacy: server/internal/api/httpx/stream.go).
func TestEventStream(t *testing.T) {
	w := newWorld()
	w.ready = true
	op := byKeyOf(t)["GET /api/v1/assets/batch/operations/stream"]
	reg := func(api *API) {
		Register(api, Operation{Method: op.Method, Path: op.Path, Access: Read, Stream: []string{"text/event-stream"}},
			func(*Call, *none) (*huma.StreamResponse, error) {
				return EventStreamOptions{Header: http.Header{"X-Accel-Buffering": {"no"}}}.Stream(func(_ *http.Request, send func(string, any) bool) {
					send("progress", map[string]int{"n": 1})
					send("done", map[string]bool{"ok": true})
				}), nil
			})
	}
	h := mustBind(t, baseConfig(w, reg))
	rec := doStub(h, op, hdr("Authorization", "Bearer user"))
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "text/event-stream" || rec.Header().Get("Cache-Control") != "no-cache" ||
		rec.Header().Get("X-Accel-Buffering") != "no" {
		t.Fatalf("%d %v", rec.Code, rec.Header())
	}
	want := "event: progress\ndata: {\"n\":1}\n\nevent: done\ndata: {\"ok\":true}\n\n"
	if rec.Body.String() != want {
		t.Fatalf("%q", rec.Body.String())
	}
}

func TestJSONStreamRunsAfterTheAnswer(t *testing.T) {
	w := newWorld()
	w.ready = true
	op := opWithGate(t, "Initialized")
	var bodyBefore string
	var rec *httptest.ResponseRecorder
	reg := func(api *API) {
		Register(api, Operation{Method: op.Method, Path: op.Path, Access: accessOf(op), StreamJSON: map[string]string{}},
			func(*Call, *none) (*huma.StreamResponse, error) {
				return JSONStream(http.StatusAccepted, map[string]string{"status": "ok"}, func() { bodyBefore = rec.Body.String() }), nil
			})
	}
	h := mustBind(t, baseConfig(w, reg))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(op.Method, targetOf(op), nil))
	if rec.Code != http.StatusAccepted || rec.Header().Get("Content-Type") != "application/json" || bodyBefore != `{"status":"ok"}` {
		t.Fatalf("%d %v %q", rec.Code, rec.Header(), bodyBefore)
	}
}

// A writer that cannot flush is answered about/internal-server-error, and the
// operation releases what it started.
func TestEventStreamWithoutFlusher(t *testing.T) {
	var released bool
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/x", nil)
	c := &Call{W: noFlush{w}, R: r}
	s := EventStreamOptions{Unsupported: func(*http.Request) { released = true }}.Stream(func(*http.Request, func(string, any) bool) {
		t.Fatal("ran without a flusher")
	})
	s.Body(stubContext{ctx: context.WithValue(r.Context(), callKey{}, c)})
	if !released || w.Code != 500 || w.Header().Get("Content-Type") != problem.MediaType {
		t.Fatalf("%v %d %v", released, w.Code, w.Header())
	}
}

type noFlush struct{ w http.ResponseWriter }

func (n noFlush) Header() http.Header         { return n.w.Header() }
func (n noFlush) Write(p []byte) (int, error) { return n.w.Write(p) }
func (n noFlush) WriteHeader(s int)           { n.w.WriteHeader(s) }

// stubContext is a huma.Context of which Stream reads the request context only.
type stubContext struct {
	humaContext
	ctx context.Context
}

type humaContext = huma.Context

func (s stubContext) Context() context.Context { return s.ctx }
