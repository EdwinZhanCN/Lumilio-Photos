package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
)

// normalize is a stand-in for config.NormalizeOrigin.
func normalize(raw string) (string, *url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.Path != "" || u.User != nil {
		return "", nil, errors.New("bad origin")
	}
	out := strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host)
	nu, _ := url.Parse(out)
	return out, nu, nil
}

// world is the facts the guards read, as a test sets them.
type world struct {
	ready        bool
	readyErr     error
	agentOn      bool
	agentErr     error
	tokens       map[string]Principal
	authCalls    int
	readyCalls   int
	agentChecked int
}

func (w *world) deps() GateDeps {
	return GateDeps{
		Ready: func(wait.Deadline) (bool, error) { w.readyCalls++; return w.ready, w.readyErr },
		Authenticate: func(_ wait.Deadline, token string) (Principal, error) {
			w.authCalls++
			p, ok := w.tokens[token]
			if !ok {
				return Principal{}, errors.New("bad token")
			}
			return p, nil
		},
		AgentEnabled: func(wait.Deadline) (bool, error) { w.agentChecked++; return w.agentOn, w.agentErr },
	}
}

func newWorld() *world {
	return &world{tokens: map[string]Principal{
		"user":  {User: 7},
		"admin": {User: 1, Admin: true},
	}}
}

func baseConfig(w *world, regs ...Registration) Config {
	return Config{
		Registrations: regs,
		Deps:          w.deps(),
		Origin:        testOrigin(),
		Clock:         clock.NewFake(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)),
		IDs:           &id.Sequence{},
	}
}

func mustBind(t *testing.T, cfg Config) http.Handler {
	t.Helper()
	if requireComplete {
		// With the tag release a gap stops startup; a test that registers a
		// few operations fills the rest with a stub.
		api := NewSpecAPI()
		for _, reg := range cfg.Registrations {
			reg(api)
		}
		have := map[string]bool{}
		for _, key := range api.Operations() {
			have[key] = true
		}
		for _, op := range contractOpsOf(t) {
			if !have[op.Key()] {
				cfg.Registrations = append(cfg.Registrations, stub(op, nil))
			}
		}
	}
	h, err := Bind(cfg)
	if err != nil {
		t.Fatalf("Bind: %v", err)
	}
	return h
}

// contractOpsOf is the contract's operations.
func contractOpsOf(t testing.TB) []contractOp {
	t.Helper()
	if loadedOpsErr != nil {
		t.Fatal(loadedOpsErr)
	}
	return loadedOps
}

// byKeyOf is the contract's operations by key.
func byKeyOf(t testing.TB) map[string]contractOp {
	t.Helper()
	m, err := contractIndex()
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// opWithGate finds the first contract operation whose gate is exactly gate,
// outside unboundedBodies: on those the router refuses nobody after the gate
// (amendment 571), which body_test.go checks, so they do not show a gate alone.
func opWithGate(t *testing.T, gate string) contractOp {
	t.Helper()
	for _, op := range contractOpsOf(t) {
		if unboundedBodies[op.Key()] {
			continue
		}
		if strings.Join(guardNames(op.Gate), "|") == gate || (gate == "Open" && len(op.Gate) == 0) {
			return op
		}
	}
	t.Fatalf("no operation has gate %q", gate)
	return contractOp{}
}

func guardNames(g []Guard) []string {
	out := make([]string, len(g))
	for i, x := range g {
		out[i] = string(x)
	}
	return out
}

// accessOf is the access an operation's method has.
func accessOf(op contractOp) Access {
	if op.Method == http.MethodGet || op.Method == http.MethodHead {
		return Read
	}
	return Write
}

// sampleUUID is a value a uuid format accepts.
const sampleUUID = "00000000-0000-4000-8000-000000000001"

// none is the input and the output of a stub operation.
type none struct{}

// stub registers op with no parameters, no body and a 204: h runs with the
// request's Call, and its error is the operation's; nil h answers 204.
func stub(op contractOp, h func(c *Call) error) Registration {
	return stubWith(op, accessOf(op), h)
}

func stubWith(op contractOp, access Access, h func(c *Call) error) Registration {
	return func(api *API) {
		Register(api, Operation{Method: op.Method, Path: op.Path, Access: access, Status: http.StatusNoContent},
			func(c *Call, _ *none) (*none, error) {
				if h == nil {
					return nil, nil
				}
				return nil, h(c)
			})
	}
}

// targetOf is op's path with every parameter set to "1".
func targetOf(op contractOp) string {
	out := op.Path
	for {
		i := strings.IndexByte(out, '{')
		if i < 0 {
			return out
		}
		j := strings.IndexByte(out[i:], '}')
		out = out[:i] + "1" + out[i+j+1:]
	}
}

// doStub sends a request to op's path.
func doStub(h http.Handler, op contractOp, header http.Header) *httptest.ResponseRecorder {
	return do(h, op.Method, targetOf(op), header, "")
}

func do(h http.Handler, method, path string, header http.Header, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	for k, v := range header {
		r.Header[k] = v
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func hdr(kv ...string) http.Header {
	h := http.Header{}
	for i := 0; i+1 < len(kv); i += 2 {
		h.Add(kv[i], kv[i+1])
	}
	return h
}

// problemOf decodes an answer's body as a Problem.
func problemOf(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("content type %q, status %d, body %q", ct, rec.Code, rec.Body.String())
	}
	var m map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// testOrigin is a stand-in for auth.Origin and auth.TrustedSessionOrigin with
// the same observable rules the router depends on.
func testOrigin() OriginPolicy {
	norm := func(raw string) (string, error) {
		s, _, err := normalize(raw)
		return s, err
	}
	return OriginPolicy{
		Resolve: func(f Facts) (Origin, error) {
			scheme := "http"
			if f.TLS {
				scheme = "https"
			}
			o := Origin{TargetOrigin: scheme + "://" + strings.ToLower(f.Host)}
			o.BrowserOrigin = o.TargetOrigin
			if len(f.Origin) > 1 {
				return o, errors.New("two origins")
			}
			if len(f.Origin) == 1 {
				raw := strings.TrimSpace(f.Origin[0])
				if raw == "" || strings.EqualFold(raw, "null") {
					return o, errors.New("bad browser origin")
				}
				n, err := norm(raw)
				if err != nil {
					return o, err
				}
				o.BrowserOrigin = n
			}
			return o, nil
		},
		Trusted: func(f Facts, resolved *Origin) error {
			origin := ""
			if len(f.Origin) > 0 {
				origin = strings.TrimSpace(f.Origin[0])
			}
			if origin == "" && f.Referer != "" {
				u, err := url.Parse(f.Referer)
				if err != nil || u.Scheme == "" || u.Host == "" {
					return errors.New("untrusted")
				}
				origin = u.Scheme + "://" + u.Host
			}
			if origin == "" {
				if strings.EqualFold(f.SecFetchSite, "cross-site") {
					return errors.New("untrusted")
				}
				return nil
			}
			n, err := norm(origin)
			if err != nil || resolved == nil || (n != resolved.TargetOrigin && n != "https://app.example.com") {
				return errors.New("untrusted")
			}
			return nil
		},
		Normalize:   norm,
		CORSAllowed: func(n string) bool { return n == "https://app.example.com" },
	}
}
