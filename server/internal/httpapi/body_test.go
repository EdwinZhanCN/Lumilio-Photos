package httpapi

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
)

// jsonBody is a JSON object of exactly n bytes: {"x":"aaa…"}.
func jsonBody(n int) string {
	const frame = len(`{"x":""}`)
	return `{"x":"` + strings.Repeat("a", n-frame) + `"}`
}

// bodyInput is an operation input whose body huma reads.
type bodyInput struct {
	Body struct {
		X string `json:"x,omitempty" required:"false"`
	}
}

// jsonOp registers op with a body huma reads and limit as its MaxBodyBytes;
// calls counts the handler's runs.
func jsonOp(op contractOp, limit int64, calls *int) Registration {
	return func(api *API) {
		Register(api, Operation{Method: op.Method, Path: op.Path, Access: accessOf(op), Status: http.StatusNoContent, MaxBodyBytes: limit},
			func(_ *Call, _ *bodyInput) (*none, error) { *calls++; return nil, nil })
	}
}

// A JSON operation that sets no limit refuses a body of exactly
// DefaultMaxBodyBytes with huma's 413, answered about/request-entity-too-large,
// and accepts one byte less (DESIGN 9.1, amendment 566).
func TestDefaultBodyCap(t *testing.T) {
	if DefaultMaxBodyBytes != 8<<20 {
		t.Fatalf("DefaultMaxBodyBytes %d", DefaultMaxBodyBytes)
	}
	w := newWorld()
	w.ready = true
	op := byKeyOf(t)["POST /api/v1/albums"]
	calls := 0
	h := mustBind(t, baseConfig(w, jsonOp(op, 0, &calls)))
	auth := hdr("Authorization", "Bearer user", "Content-Type", "application/json")

	rec := do(h, op.Method, op.Path, auth, jsonBody(int(DefaultMaxBodyBytes)))
	p := problemOf(t, rec)
	if rec.Code != http.StatusRequestEntityTooLarge || p["type"] != "about:blank" || p["status"] != float64(413) ||
		rec.Header().Get("Retry-After") != "" || calls != 0 {
		t.Fatalf("at the cap: %d %v %v, calls %d", rec.Code, p, rec.Header(), calls)
	}
	rec = do(h, op.Method, op.Path, auth, jsonBody(int(DefaultMaxBodyBytes)-1))
	if rec.Code != http.StatusNoContent || calls != 1 {
		t.Fatalf("one byte under the cap: %d %s, calls %d", rec.Code, rec.Body.String(), calls)
	}
}

// The refusal is the registry's row: about/request-entity-too-large.
func TestBodyCapIsTheRegistryRow(t *testing.T) {
	if humaCode(http.StatusRequestEntityTooLarge) != problem.AboutRequestEntityTooLarge {
		t.Fatalf("huma's 413 is %s", humaCode(http.StatusRequestEntityTooLarge))
	}
}

// A positive MaxBodyBytes replaces the default.
func TestOperationBodyLimitReplacesTheDefault(t *testing.T) {
	w := newWorld()
	w.ready = true
	op := byKeyOf(t)["POST /api/v1/albums"]
	calls := 0
	h := mustBind(t, baseConfig(w, jsonOp(op, 64, &calls)))
	auth := hdr("Authorization", "Bearer user", "Content-Type", "application/json")
	if rec := do(h, op.Method, op.Path, auth, jsonBody(64)); rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("at 64: %d", rec.Code)
	}
	if rec := do(h, op.Method, op.Path, auth, jsonBody(63)); rec.Code != http.StatusNoContent || calls != 1 {
		t.Fatalf("at 63: %d, calls %d", rec.Code, calls)
	}
}

// An Open route caps an anonymous caller's body too.
func TestOpenRouteCapsAnAnonymousBody(t *testing.T) {
	op := byKeyOf(t)["POST /api/v1/auth/login/options"]
	if op.Path == "" || len(op.Gate) != 0 {
		t.Fatalf("POST /api/v1/auth/login/options is not an Open operation: %v", op.Gate)
	}
	calls := 0
	h := mustBind(t, baseConfig(newWorld(), jsonOp(op, 0, &calls)))
	ct := hdr("Content-Type", "application/json")
	rec := do(h, op.Method, op.Path, ct, jsonBody(int(DefaultMaxBodyBytes)))
	if p := problemOf(t, rec); rec.Code != http.StatusRequestEntityTooLarge || p["type"] != "about:blank" || calls != 0 {
		t.Fatalf("%d %v, calls %d", rec.Code, p, calls)
	}
	if rec := do(h, op.Method, op.Path, ct, `{"x":"a"}`); rec.Code != http.StatusNoContent || calls != 1 {
		t.Fatalf("a small body: %d, calls %d", rec.Code, calls)
	}
}

// countingReader counts the bytes read from it.
type countingReader struct {
	r    io.Reader
	read int
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.read += n
	return n, err
}

// A User route answers an anonymous caller 401 from its gate, before huma
// reads a byte of the body.
func TestUserRouteRefusesAnonymousBeforeTheBody(t *testing.T) {
	w := newWorld()
	w.ready = true
	op := byKeyOf(t)["POST /api/v1/albums"]
	calls := 0
	h := mustBind(t, baseConfig(w, jsonOp(op, 0, &calls)))
	body := &countingReader{r: strings.NewReader(jsonBody(int(DefaultMaxBodyBytes)))}
	r := httptest.NewRequest(op.Method, op.Path, body)
	r.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	if rec.Code != http.StatusUnauthorized || body.read != 0 || calls != 0 {
		t.Fatalf("%d, %d bytes read, calls %d", rec.Code, body.read, calls)
	}
}

// ownBody is what an operation that reads its body itself saw: how often its
// handler ran, how many body bytes it read and the error of its read.
type ownBody struct {
	calls int
	read  int64
	err   error
}

// ownBodyOp registers op as an operation that reads its body itself, with
// limit as its MaxBodyBytes; the handler reads the whole body into seen.
func ownBodyOp(op contractOp, limit int64, seen *ownBody) Registration {
	return func(api *API) {
		Register(api, Operation{
			Method: op.Method, Path: op.Path, Access: accessOf(op), Status: http.StatusNoContent,
			Request:      &huma.RequestBody{Content: map[string]*huma.MediaType{"application/octet-stream": {}}},
			MaxBodyBytes: limit,
		}, func(c *Call, _ *none) (*none, error) {
			seen.calls++
			seen.read, seen.err = io.Copy(io.Discard, c.R.Body)
			return nil, nil
		})
	}
}

// -1, no limit, is allowed only for the operations of unboundedBodies, and
// no other negative limit is; the binding of exactly those operations is
// signed-in only, whatever their Operation sets (DESIGN 9.1, amendment 571).
func TestRegisterRefusesBodyLimitsOutsideTheirPlace(t *testing.T) {
	listed := byKeyOf(t)["POST /api/v1/assets"]
	unlisted := byKeyOf(t)["POST /api/v1/albums"]
	var seen ownBody
	for _, c := range []struct {
		name string
		reg  Registration
		want string
	}{
		{"-1 unlisted", jsonOp(unlisted, -1, new(int)), "only the operations of unboundedBodies"},
		{"-1 unlisted, own body", ownBodyOp(unlisted, -1, &seen), "only the operations of unboundedBodies"},
		{"-2 listed", ownBodyOp(listed, -2, &seen), "it is 0, positive or -1"},
	} {
		api := NewSpecAPI()
		c.reg(api)
		if err := api.Err(); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
	}
	if len(unboundedBodies) != 2 || !unboundedBodies["POST /api/v1/assets"] || !unboundedBodies["POST /api/v1/assets/batch"] {
		t.Fatalf("unboundedBodies %v", unboundedBodies)
	}
	for _, key := range []string{"POST /api/v1/assets", "POST /api/v1/assets/batch"} {
		for _, limit := range []int64{-1, 0} {
			api := NewSpecAPI()
			ownBodyOp(byKeyOf(t)[key], limit, &seen)(api)
			if err := api.Err(); err != nil {
				t.Fatalf("%s with MaxBodyBytes %d: %v", key, limit, err)
			}
			if b := api.ops[key]; b == nil || !b.signedInOnly {
				t.Errorf("%s with MaxBodyBytes %d: binding %+v, want signed-in only", key, limit, b)
			}
		}
	}
	for _, key := range []string{"POST /api/v1/assets/search/by-image", "POST /api/v1/assets/precheck", "POST /api/v1/albums"} {
		api := NewSpecAPI()
		ownBodyOp(byKeyOf(t)[key], 0, &seen)(api)
		if err := api.Err(); err != nil {
			t.Fatalf("%s: %v", key, err)
		}
		if b := api.ops[key]; b == nil || b.signedInOnly {
			t.Errorf("%s: binding %+v, want not signed-in only", key, b)
		}
	}
}

// expiringWorld is a world whose verifier refuses the token "expired" as an
// expired session.
func expiringWorld() (*world, Config) {
	w := newWorld()
	w.ready = true
	cfg := baseConfig(w)
	verify := cfg.Deps.Authenticate
	cfg.Deps.Authenticate = func(dl wait.Deadline, token string) (Principal, error) {
		p, err := verify(dl, token)
		if token == "expired" {
			return Principal{}, errors.New("token is expired")
		}
		return p, err
	}
	return w, cfg
}

// An operation of unboundedBodies answers a caller with no header, with
// `Bearer junk` and with an expired token 401 auth/authentication-required
// from the router: its handler is not called and not one byte of its body is
// read, though the body is larger than DefaultMaxBodyBytes (DESIGN 9.1,
// amendment 571, B-566b).
func TestUnboundedBodyRefusesNobodyBeforeTheBody(t *testing.T) {
	for _, key := range []string{"POST /api/v1/assets", "POST /api/v1/assets/batch"} {
		op := byKeyOf(t)[key]
		if got := strings.Join(guardNames(op.Gate), "|"); got != "Initialized|OptionalUser" {
			t.Fatalf("%s has gate %s", key, got)
		}
		for _, header := range []http.Header{
			nil,
			hdr("Authorization", "Bearer junk"),
			hdr("Authorization", "Bearer expired"),
		} {
			w, cfg := expiringWorld()
			var seen ownBody
			cfg.Registrations = []Registration{ownBodyOp(op, -1, &seen)}
			h := mustBind(t, cfg)
			body := &countingReader{r: strings.NewReader(strings.Repeat("a", int(DefaultMaxBodyBytes)+1))}
			r := httptest.NewRequest(op.Method, op.Path, body)
			r.Header.Set("Content-Type", "multipart/form-data; boundary=x")
			for k, v := range header {
				r.Header[k] = v
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, r)
			p := problemOf(t, rec)
			if rec.Code != http.StatusUnauthorized || p["type"] != needAuth || p["status"] != float64(401) {
				t.Errorf("%s %v: %d %v", key, header, rec.Code, p)
			}
			if seen.calls != 0 || body.read != 0 {
				t.Errorf("%s %v: handler calls %d, %d body bytes read", key, header, seen.calls, body.read)
			}
			if header != nil && w.authCalls != 1 {
				t.Errorf("%s %v: the verifier ran %d times", key, header, w.authCalls)
			}
		}
	}
}

// Signed in, an operation of unboundedBodies reaches its handler, which reads
// a body larger than DefaultMaxBodyBytes whole, for a user and an
// administrator.
func TestUnboundedBodySignedInIsRead(t *testing.T) {
	n := int(DefaultMaxBodyBytes) + 1
	for _, key := range []string{"POST /api/v1/assets", "POST /api/v1/assets/batch"} {
		op := byKeyOf(t)[key]
		for _, token := range []string{"user", "admin"} {
			_, cfg := expiringWorld()
			var seen ownBody
			cfg.Registrations = []Registration{ownBodyOp(op, -1, &seen)}
			h := mustBind(t, cfg)
			rec := do(h, op.Method, op.Path, hdr("Authorization", "Bearer "+token), strings.Repeat("a", n))
			if rec.Code != http.StatusNoContent || seen.calls != 1 || seen.err != nil || seen.read != int64(n) {
				t.Errorf("%s as %s: %d %s, %+v", key, token, rec.Code, rec.Body.String(), seen)
			}
		}
	}
}

// An OptionalUser operation outside unboundedBodies still reaches its
// handler with nobody, an invalid or expired token included: its refusal,
// if any, is its handler's (DESIGN 9.2).
func TestOptionalUserOutsideUnboundedBodiesReachesItsHandler(t *testing.T) {
	op := byKeyOf(t)["POST /api/v1/assets/search/by-image"]
	if got := strings.Join(guardNames(op.Gate), "|"); got != "Initialized|OptionalUser" || unboundedBodies[op.Key()] {
		t.Fatalf("%s: gate %s, unbounded %v", op.Key(), got, unboundedBodies[op.Key()])
	}
	for _, header := range []http.Header{nil, hdr("Authorization", "Bearer junk"), hdr("Authorization", "Bearer expired")} {
		_, cfg := expiringWorld()
		var seen ownBody
		cfg.Registrations = []Registration{ownBodyOp(op, 0, &seen)}
		h := mustBind(t, cfg)
		rec := do(h, op.Method, op.Path, header, "abc")
		if rec.Code != http.StatusNoContent || seen.calls != 1 || seen.err != nil || seen.read != 3 {
			t.Errorf("%v: %d %s, %+v", header, rec.Code, rec.Body.String(), seen)
		}
	}
	// A huma-read operation of the same gate, too.
	op = byKeyOf(t)["POST /api/v1/assets/precheck"]
	calls := 0
	_, cfg := expiringWorld()
	cfg.Registrations = []Registration{jsonOp(op, 0, &calls)}
	h := mustBind(t, cfg)
	if rec := do(h, op.Method, op.Path, hdr("Content-Type", "application/json"), `{"x":"a"}`); rec.Code != http.StatusNoContent || calls != 1 {
		t.Fatalf("%s for nobody: %d %s, calls %d", op.Key(), rec.Code, rec.Body.String(), calls)
	}
}

// An operation that reads its body itself with no limit set gets the
// default cap through Call.R too.
func TestOwnBodyDefaultCap(t *testing.T) {
	w := newWorld()
	w.ready = true
	op := byKeyOf(t)["POST /api/v1/assets/search/by-image"]
	var seen ownBody
	h := mustBind(t, baseConfig(w, ownBodyOp(op, 0, &seen)))
	rec := do(h, op.Method, op.Path, nil, strings.Repeat("a", int(DefaultMaxBodyBytes)+1))
	var mbe *http.MaxBytesError
	if rec.Code != http.StatusNoContent || !errors.As(seen.err, &mbe) || mbe.Limit != DefaultMaxBodyBytes {
		t.Fatalf("%d %v", rec.Code, seen.err)
	}
	seen = ownBody{}
	if rec := do(h, op.Method, op.Path, nil, strings.Repeat("a", int(DefaultMaxBodyBytes))); rec.Code != http.StatusNoContent || seen.err != nil {
		t.Fatalf("at the cap: %d %v", rec.Code, seen.err)
	}
}

// An operation that reads its body itself with a positive MaxBodyBytes gets
// that limit through Call.R in place of the default cap: a signed-in caller's
// body past it is cut there, and one at it is read whole (DESIGN 9.1).
func TestOwnBodyLimitReplacesTheDefault(t *testing.T) {
	w := newWorld()
	w.ready = true
	op := byKeyOf(t)["POST /api/v1/assets"]
	var seen ownBody
	h := mustBind(t, baseConfig(w, ownBodyOp(op, 5, &seen)))
	signedIn := hdr("Authorization", "Bearer user")
	rec := do(h, op.Method, op.Path, signedIn, strings.Repeat("a", 6))
	var mbe *http.MaxBytesError
	if rec.Code != http.StatusNoContent || seen.calls != 1 || !errors.As(seen.err, &mbe) || mbe.Limit != 5 {
		t.Fatalf("past the operation limit: %d %s, %+v", rec.Code, rec.Body.String(), seen)
	}
	seen = ownBody{}
	rec = do(h, op.Method, op.Path, signedIn, strings.Repeat("a", 5))
	if rec.Code != http.StatusNoContent || seen.calls != 1 || seen.err != nil || seen.read != 5 {
		t.Fatalf("at the operation limit: %d %s, %+v", rec.Code, rec.Body.String(), seen)
	}
}

func TestLogPath(t *testing.T) {
	for in, want := range map[string]string{
		"/api/v1/public/shares/abc/assets/x/web-video": "/api/v1/public/shares/{token}/assets/x/web-video",
		"/api/v1/public/shares/abc":                    "/api/v1/public/shares/{token}",
		"/s/abc/x":                                     "/s/{token}/x",
		"/s/abc":                                       "/s/{token}",
		"/api/v1/assets":                               "/api/v1/assets",
		"/api/v1/public/shares/":                       "/api/v1/public/shares/",
		"/x/s/abc":                                     "/x/s/abc",
		"/api/v1/public/sharesabc":                     "/api/v1/public/sharesabc",
	} {
		if got := logPath(in); got != want {
			t.Errorf("logPath(%q) = %q, want %q", in, got, want)
		}
	}
}

// A refused share request logs its path with {token} in place of the token,
// on a public share route and on the web client's share page.
func TestRequestLogHoldsNoShareToken(t *testing.T) {
	w := newWorld()
	w.ready = true
	op := byKeyOf(t)["GET /api/v1/public/shares/{token}"]
	if op.Path == "" {
		t.Fatal("GET /api/v1/public/shares/{token} is not in the contract")
	}
	var logs bytes.Buffer
	cfg := baseConfig(w, stubWith(op, Write, func(*Call) error {
		return problem.Refuse(problem.AboutNotFound, errors.New("no such link"))
	}))
	cfg.Log = slog.New(slog.NewTextHandler(&logs, nil))
	h := mustBind(t, cfg)
	const token = "SeCrEtToKeN_123"
	for _, c := range []struct{ path, want string }{
		{"/api/v1/public/shares/" + token, "path=/api/v1/public/shares/{token}"},
		{"/s/" + token + "/" + sampleUUID, "path=/s/{token}/" + sampleUUID},
	} {
		logs.Reset()
		rec := do(h, http.MethodGet, c.path, nil, "")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s: %d", c.path, rec.Code)
		}
		out := logs.String()
		if strings.Contains(out, token) || !strings.Contains(out, c.want) {
			t.Errorf("%s: log %s", c.path, out)
		}
	}
}
