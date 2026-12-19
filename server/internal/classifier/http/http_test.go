package http

import (
	"encoding/json"
	"errors"
	"fmt"
	nethttp "net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/classifier"
	"lumilio.dev/server/internal/classifier/ops"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/httpapitest"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/search"
)

// The operation documents itself as the contract does (DESIGN 9.1,
// amendment 483).
func TestFragmentIsTheContracts(t *testing.T) {
	httpapitest.Fragment(t, func(a *httpapi.API) { Register(a, &fakeAPI{}) })
}

var start = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

type fakeAPI struct {
	matches []classifier.Match
	err     error
	got     ops.PreviewRequest
	dl      wait.Deadline
	scope   owner.Scope
	calls   int
}

func (f *fakeAPI) Preview(dl wait.Deadline, sc owner.Scope, req ops.PreviewRequest) ([]classifier.Match, error) {
	f.calls++
	f.dl, f.scope, f.got = dl, sc, req
	return f.matches, f.err
}

var tokens = map[string]httpapi.Principal{
	"admin": {User: 1, Admin: true},
	"bob":   {User: 2},
}

func newHandler(t *testing.T, api *fakeAPI) nethttp.Handler {
	t.Helper()
	h, err := httpapi.Bind(httpapi.Config{
		Registrations: []httpapi.Registration{func(a *httpapi.API) { Register(a, api) }},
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
		Clock: clock.NewFake(start), IDs: &id.Sequence{},
	})
	if err != nil {
		t.Fatalf("bind: %v", err)
	}
	return h
}

func post(h nethttp.Handler, token, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(nethttp.MethodPost, "/api/v1/classifiers/preview", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	h.ServeHTTP(rec, req)
	return rec
}

func problemType(rec *httptest.ResponseRecorder) string {
	var body map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	s, _ := body["type"].(string)
	return s
}

// The refusals in the old order (sweep classifier, "Refusals"): the gates
// (anonymous 401, non-admin 403), then the body's form and minItems (400),
// then an empty string among the positive prompts (400; a blank one passes),
// all before the service is asked.
func TestRefusals(t *testing.T) {
	for _, c := range []struct {
		name, token, body string
		want              int
	}{
		{"anonymous", "", `{"positive_prompts":["a cat"]}`, 401},
		{"non-admin", "bob", `{"positive_prompts":["a cat"]}`, 403},
		{"empty list", "admin", `{"positive_prompts":[]}`, 400},
		{"missing list", "admin", `{}`, 400},
		{"wrong type", "admin", `{"positive_prompts":"a cat"}`, 400},
		{"not json", "admin", `{`, 400},
		{"empty prompt", "admin", `{"positive_prompts":["a cat",""]}`, 400},
	} {
		api := &fakeAPI{}
		rec := post(newHandler(t, api), c.token, c.body)
		if rec.Code != c.want || rec.Header().Get("Content-Type") != "application/problem+json" || api.calls != 0 {
			t.Errorf("%s: %d %s (%d calls)", c.name, rec.Code, rec.Body.String(), api.calls)
		}
	}
	api := &fakeAPI{}
	if rec := post(newHandler(t, api), "admin", `{"positive_prompts":["   "]}`); rec.Code != 200 || api.calls != 1 {
		t.Errorf("blank prompt: %d %s", rec.Code, rec.Body.String())
	}
}

// The answer: the request as the service gets it, the matches in order with
// their count, and an empty list as [] on the wire; the deadline is
// SearchRequest from the request's start, exactly (DESIGN 6.5, amendment 565
// decision 4); the scope is the administrator's, owner.Everyone().
func TestAnswer(t *testing.T) {
	api := &fakeAPI{matches: []classifier.Match{{Asset: "b", Score: 0.25}, {Asset: "a", Score: 0}}}
	rec := post(newHandler(t, api), "admin", `{"positive_prompts":["a cat"],"negative_prompts":["a house"],"threshold":-0.5,"limit":1000}`)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	want := ops.PreviewRequest{Positive: []string{"a cat"}, Negative: []string{"a house"}, Threshold: -0.5, Limit: 1000}
	if fmt.Sprint(api.got) != fmt.Sprint(want) {
		t.Errorf("request %+v, want %+v", api.got, want)
	}
	if got := strings.TrimSpace(rec.Body.String()); got != `{"count":2,"matches":[{"asset_id":"b","score":0.25},{"asset_id":"a","score":0}]}` {
		t.Errorf("body %s", got)
	}
	if want := wait.SearchRequest.Start(clock.NewFake(start)).At(); !api.dl.At().Equal(want) {
		t.Errorf("deadline %v, want SearchRequest from the request's start, %v", api.dl.At(), want)
	}
	if api.scope != owner.Everyone() {
		t.Errorf("scope %v, want the administrator's", api.scope)
	}
	api = &fakeAPI{}
	rec = post(newHandler(t, api), "admin", `{"positive_prompts":["a cat"]}`)
	if got := strings.TrimSpace(rec.Body.String()); rec.Code != 200 || got != `{"count":0,"matches":[]}` {
		t.Errorf("no match: %d %s", rec.Code, got)
	}
}

// Semantic unavailability is the 503 about:blank; any other failure the 500.
func TestFailures(t *testing.T) {
	for name, c := range map[string]struct {
		err  error
		want int
	}{
		"unavailable": {fmt.Errorf("%w: semantic text embedding unavailable", search.ErrSemanticUnavailable), 503},
		"embed":       {errors.New("embed prompt: boom"), 500},
	} {
		rec := post(newHandler(t, &fakeAPI{err: c.err}), "admin", `{"positive_prompts":["a cat"]}`)
		if rec.Code != c.want || rec.Header().Get("Content-Type") != "application/problem+json" {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
		if c.want == 503 && problemType(rec) != "about:blank" {
			t.Errorf("%s: type %q", name, problemType(rec))
		}
	}
}
