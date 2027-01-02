package http

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	nethttp "net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	authops "lumilio.dev/server/internal/auth/ops"
	"lumilio.dev/server/internal/browse"
	browseops "lumilio.dev/server/internal/browse/ops"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/dto"
	"lumilio.dev/server/internal/httpapi/httpapitest"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/people"
	"lumilio.dev/server/internal/people/ops"
	peoplestore "lumilio.dev/server/internal/people/store"
	"lumilio.dev/server/internal/repofs"
)

var epoch = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

const admin, alice = owner.UserID(1), owner.UserID(2)

// fake is every dependency of the routes; what it answers is set by a test.
type fake struct {
	person  people.Person
	located ops.Located
	err     error
	file    []byte
	mtimeNs int64
	openErr error

	calls     []string
	scope     owner.Scope
	scopes    []owner.Scope
	galleryAt time.Time
}

func (f *fake) note(name string, sc owner.Scope) {
	f.calls, f.scope, f.scopes = append(f.calls, name), sc, append(f.scopes, sc)
}

func (f *fake) List(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, _ peoplestore.ListQuery) (peoplestore.Page, error) {
	f.note("list", sc)
	return peoplestore.Page{People: []people.Person{f.person}, Total: 1}, f.err
}

func (f *fake) Get(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, _ people.ClusterID, _ id.ID) (people.Person, error) {
	f.note("get", sc)
	return f.person, f.err
}

func (f *fake) Faces(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, _ people.ClusterID, _ id.ID, _, _ int) (peoplestore.FacePage, error) {
	f.note("faces", sc)
	return peoplestore.FacePage{}, f.err
}

func (f *fake) Cover(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, _ people.ClusterID, _ id.ID) (ops.Located, error) {
	f.note("cover", sc)
	return f.located, f.err
}

func (f *fake) Crop(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, _ people.ClusterID, _ people.FaceID, _ id.ID) (ops.Located, error) {
	f.note("crop", sc)
	return f.located, f.err
}

func (f *fake) Rebuild(_ ops.Request, sc owner.Scope, _ id.ID) (ops.Result, error) {
	f.note("rebuild", sc)
	return ops.Result{CandidateFaces: 4, ClusteredFaces: 3, NoiseFaces: 1}, f.err
}

func (f *fake) Rename(_ ops.Request, sc owner.Scope, _ people.ClusterID, _ string) (people.Person, error) {
	f.note("rename", sc)
	return f.person, f.err
}

func (f *fake) SetHidden(_ ops.Request, sc owner.Scope, _ people.ClusterID, _ bool) (people.Person, error) {
	f.note("hidden", sc)
	return f.person, f.err
}

func (f *fake) corrected(name string, sc owner.Scope) (*people.Person, error) {
	f.note(name, sc)
	if f.err != nil {
		return nil, f.err
	}
	return &f.person, nil
}

func (f *fake) SetCover(_ ops.Request, sc owner.Scope, _ people.ClusterID, _ people.FaceID) (*people.Person, error) {
	return f.corrected("cover", sc)
}

func (f *fake) Merge(_ ops.Request, sc owner.Scope, _ people.ClusterID, _ []people.ClusterID) (*people.Person, error) {
	return f.corrected("merge", sc)
}

func (f *fake) Move(_ ops.Request, sc owner.Scope, _ people.ClusterID, _ people.FaceID, _ people.ClusterID) (*people.Person, error) {
	return f.corrected("move", sc)
}

func (f *fake) Remove(_ ops.Request, sc owner.Scope, _ people.ClusterID, _ people.FaceID) (*people.Person, error) {
	return f.corrected("remove", sc)
}

func (f *fake) WithStream(_ repofs.Repo, _ repofs.Path, fn func(io.ReadSeeker, int64, int64) error) error {
	f.calls = append(f.calls, "open")
	if f.openErr != nil {
		return f.openErr
	}
	return fn(bytes.NewReader(f.file), int64(len(f.file)), f.mtimeNs)
}

type noBrowse struct{}

func (noBrowse) List(*catalog.Reader, wait.Deadline, owner.Scope, browse.Request) (browseops.ListResult, error) {
	return browseops.ListResult{}, nil
}

// gallery is the gallery's list noted on the fake.
type gallery struct{ f *fake }

func (g gallery) List(_ *catalog.Reader, dl wait.Deadline, sc owner.Scope, _ browse.Request) (browseops.ListResult, error) {
	g.f.note("browse", sc)
	g.f.galleryAt = dl.At()
	return browseops.ListResult{}, nil
}

// mediaTokens: "mt-alice" is alice's media token, anything else is refused.
func mediaTokens(_ *catalog.Reader, _ wait.Deadline, token string) (authops.MediaClaims, error) {
	if token == "mt-alice" {
		return authops.MediaClaims{User: alice, Role: "user"}, nil
	}
	return authops.MediaClaims{}, errors.New("bad media token")
}

func deps(f *fake) Deps {
	return Deps{Reads: f, Writes: f, Browse: noBrowse{}, MediaToken: mediaTokens, Streams: f}
}

func newHandler(t *testing.T, d Deps) nethttp.Handler {
	t.Helper()
	return newLoggedHandler(t, d, nil)
}

// newLoggedHandler is newHandler whose request log, when logs is not nil,
// is written to logs: a refusal's problem_code is there.
func newLoggedHandler(t *testing.T, d Deps, logs *bytes.Buffer) nethttp.Handler {
	t.Helper()
	var log *slog.Logger
	if logs != nil {
		log = slog.New(slog.NewTextHandler(logs, nil))
	}
	tokens := map[string]httpapi.Principal{"admin": {User: admin, Admin: true}, "alice": {User: alice}}
	h, err := httpapi.Bind(httpapi.Config{
		Registrations: []httpapi.Registration{func(a *httpapi.API) { Register(a, d) }},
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
		Reader: &catalog.Reader{}, Clock: clock.NewFake(epoch), IDs: &id.Sequence{}, Log: log,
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

func problemOf(t *testing.T, rec *httptest.ResponseRecorder) (int, string, string) {
	t.Helper()
	var p struct {
		Status int    `json:"status"`
		Type   string `json:"type"`
		Detail string `json:"detail"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatalf("body %q: %v", rec.Body.String(), err)
	}
	return p.Status, p.Type, p.Detail
}

// What is registered documents itself as the contract does.
func TestRegistrationIsTheContractsFragment(t *testing.T) {
	httpapitest.Fragment(t, func(a *httpapi.API) { Register(a, deps(&fake{})) })
}

func TestRegistersTheThirteenOperationsInTheOldOrder(t *testing.T) {
	api := httpapi.NewSpecAPI()
	Register(api, deps(&fake{}))
	if err := api.Err(); err != nil {
		t.Fatal(err)
	}
	if got := api.Operations(); len(got) != 13 || got[0] != "GET /api/v1/people" || got[1] != "POST /api/v1/people/rebuild" {
		t.Errorf("operations = %v", got)
	}
}

// A rebuild is the caller's: every owner for an administrator, the caller
// alone otherwise. One while another is active is 409 (amendment 563).
func TestRebuildScopeAndConflict(t *testing.T) {
	f := &fake{}
	h := newHandler(t, deps(f))
	for as, want := range map[string]owner.Scope{"admin": owner.Everyone(), "alice": owner.Of(alice)} {
		rec := do(h, "POST", "/api/v1/people/rebuild", as, "")
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", as, rec.Code, rec.Body)
		}
		if f.scope != want {
			t.Errorf("%s: scope %v, want %v", as, f.scope, want)
		}
		if !strings.Contains(rec.Body.String(), `"algorithm":"`+ops.Algorithm+`"`) {
			t.Errorf("%s: body %s", as, rec.Body)
		}
	}
	f.err = fmt.Errorf("busy: %w", people.ErrConflict)
	if rec := do(h, "POST", "/api/v1/people/rebuild", "alice", ""); rec.Code != 409 {
		t.Errorf("concurrent rebuild: %d %s", rec.Code, rec.Body)
	}
}

// The refusals of the corrections, in the old order: the body is checked
// before the caller's person is touched. Each answers the problem code named,
// as the request log records it (a merge with no source left is
// person/merge-into-self, 400).
func TestCorrectionRefusals(t *testing.T) {
	cases := []struct {
		name, method, path, body string
		err                      error
		status                   int
		code                     string
		calls                    int
	}{
		{"blank name", "PATCH", "/api/v1/people/5", `{"name":"  "}`, nil, 400, "about/bad-request", 0},
		{"rename gone", "PATCH", "/api/v1/people/5", `{"name":"Ann"}`, people.ErrNotFound, 404, "about/not-found", 1},
		{"merge nothing", "POST", "/api/v1/people/5/merge", `{"source_person_ids":[]}`, nil, 400, "about/bad-request", 0},
		{"merge into self", "POST", "/api/v1/people/5/merge", `{"source_person_ids":[5]}`, fmt.Errorf("merge: %w", people.ErrMergeNoSource), 400, "person/merge-into-self", 1},
		{"merge across owners", "POST", "/api/v1/people/5/merge", `{"source_person_ids":[6]}`, people.ErrCrossOwner, 400, "about/bad-request", 1},
		{"merge gone", "POST", "/api/v1/people/5/merge", `{"source_person_ids":[6]}`, people.ErrNotFound, 404, "about/not-found", 1},
		{"merge broken", "POST", "/api/v1/people/5/merge", `{"source_person_ids":[6]}`, errors.New("disk"), 500, "about/internal-server-error", 1},
		{"cover without face", "PUT", "/api/v1/people/5/cover", `{"face_id":0}`, nil, 400, "about/bad-request", 0},
		{"move nowhere", "POST", "/api/v1/people/5/faces/9/move", `{"target_person_id":0}`, nil, 400, "about/bad-request", 0},
		{"move to itself", "POST", "/api/v1/people/5/faces/9/move", `{"target_person_id":5}`, nil, 400, "about/bad-request", 0},
		{"move gone", "POST", "/api/v1/people/5/faces/9/move", `{"target_person_id":6}`, people.ErrNotFound, 404, "about/not-found", 1},
		{"move across owners", "POST", "/api/v1/people/5/faces/9/move", `{"target_person_id":6}`, people.ErrCrossOwner, 400, "about/bad-request", 1},
		{"remove gone", "POST", "/api/v1/people/5/faces/9/remove", "", people.ErrNotFound, 404, "about/not-found", 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := &fake{err: c.err}
			var logs bytes.Buffer
			rec := do(newLoggedHandler(t, deps(f), &logs), c.method, c.path, "alice", c.body)
			status, _, _ := problemOf(t, rec)
			if rec.Code != c.status || status != c.status {
				t.Fatalf("status %d (%d), want %d: %s", rec.Code, status, c.status, rec.Body)
			}
			if !strings.Contains(logs.String(), "problem_code="+c.code+" ") {
				t.Errorf("logged %q, want problem_code=%s", logs.String(), c.code)
			}
			if len(f.calls) != c.calls {
				t.Errorf("calls %v, want %d", f.calls, c.calls)
			}
		})
	}
}

// peopleReads are the four people reads of amendment 567 and what each calls
// for a signed-in caller.
var peopleReads = []struct {
	method, path, body string
	calls              []string
}{
	{"GET", "/api/v1/people", "", []string{"list"}},
	{"GET", "/api/v1/people/5", "", []string{"get"}},
	{"GET", "/api/v1/people/5/faces", "", []string{"faces"}},
	{"POST", "/api/v1/people/5/assets/list", "{}", []string{"get", "browse"}},
}

// Amendment 567 (B2 fixed): the four people reads need a signed-in caller.
// No header and a token the verifier refuses ("Bearer junk") are anonymous
// on these OptionalUser routes and answer 401 auth/authentication-required
// before anything is read, so an unknown person id is 401, not 404, and a
// gallery request the handler would refuse (a bad search_type) is 401 too.
func TestAnonymousPeopleReadsAreRefused(t *testing.T) {
	routes := append(slices.Clone(peopleReads),
		struct {
			method, path, body string
			calls              []string
		}{"POST", "/api/v1/people/5/assets/list", `{"search_type":"nope","filter":{"event_id":"e1"}}`, nil})
	for _, r := range routes {
		for _, as := range []string{"", "junk"} {
			t.Run(r.method+" "+r.path+" "+r.body+" as "+as, func(t *testing.T) {
				// The person is unknown: a read would answer 404.
				f := &fake{err: people.ErrNotFound}
				d := deps(f)
				d.Browse = gallery{f}
				var logs bytes.Buffer
				rec := do(newLoggedHandler(t, d, &logs), r.method, r.path, as, r.body)
				status, typ, _ := problemOf(t, rec)
				if rec.Code != 401 || status != 401 || typ != "https://lumilio.org/problems/auth/authentication-required" {
					t.Fatalf("%d %s", rec.Code, rec.Body)
				}
				if !strings.Contains(logs.String(), "problem_code=auth/authentication-required ") {
					t.Errorf("logged %q", logs.String())
				}
				if len(f.calls) != 0 {
					t.Errorf("an anonymous request read %v", f.calls)
				}
			})
		}
	}
}

// A signed-in caller reads in its own scope (c.Read.Scope): a user's
// people, every owner's for an administrator. A person's Assets look the
// person up and list the gallery in that scope.
func TestPeopleReadsAreTheCallers(t *testing.T) {
	callers := []struct {
		as   string
		want owner.Scope
	}{
		{"alice", owner.Of(alice)},
		{"admin", owner.Everyone()},
	}
	for _, r := range peopleReads {
		for _, c := range callers {
			t.Run(r.method+" "+r.path+" as "+c.as, func(t *testing.T) {
				f := &fake{}
				d := deps(f)
				d.Browse = gallery{f}
				rec := do(newHandler(t, d), r.method, r.path, c.as, r.body)
				if rec.Code != 200 {
					t.Fatalf("status %d: %s", rec.Code, rec.Body)
				}
				if !slices.Equal(f.calls, r.calls) {
					t.Fatalf("calls %v, want %v", f.calls, r.calls)
				}
				for i, sc := range f.scopes {
					if sc != c.want {
						t.Errorf("%s read in %v, want %v", f.calls[i], sc, c.want)
					}
				}
			})
		}
	}
}

// A signed-in caller's person gallery filtered by an Event is its own
// Assets, an administrator's included (owner.Of(p.User)); the person lookup
// stays in the caller's scope. A blank Event is no Event.
func TestPersonGalleryEventScope(t *testing.T) {
	cases := []struct {
		as, body        string
		person, gallery owner.Scope
	}{
		{"alice", `{"filter":{"event_id":"e1"}}`, owner.Of(alice), owner.Of(alice)},
		{"admin", `{"filter":{"event_id":"e1"}}`, owner.Everyone(), owner.Of(admin)},
		{"admin", `{"filter":{"region_id":"m1"}}`, owner.Everyone(), owner.Of(admin)},
		{"admin", `{"filter":{"event_id":"  "}}`, owner.Everyone(), owner.Everyone()},
	}
	for _, c := range cases {
		f := &fake{}
		d := deps(f)
		d.Browse = gallery{f}
		rec := do(newHandler(t, d), "POST", "/api/v1/people/5/assets/list", c.as, c.body)
		if rec.Code != 200 || len(f.scopes) != 2 {
			t.Fatalf("%s %s: status %d, calls %v: %s", c.as, c.body, rec.Code, f.calls, rec.Body)
		}
		if f.scopes[0] != c.person || f.scopes[1] != c.gallery {
			t.Errorf("%s %s: person in %v, gallery in %v, want %v, %v", c.as, c.body, f.scopes[0], f.scopes[1], c.person, c.gallery)
		}
		// The gallery is read within the request's ReadSnapshot (DESIGN 6.5,
		// 9.3), not a search request's budget.
		if at := wait.ReadSnapshot.Start(clock.NewFake(epoch)).At(); !f.galleryAt.Equal(at) {
			t.Errorf("%s: gallery read by %v, want ReadSnapshot's %v", c.as, f.galleryAt, at)
		}
	}
}

// assetScope takes the signed-in caller, never the Call (amendment 567).
func TestAssetScopeTakesThePrincipal(t *testing.T) {
	ev, blank := "e1", " "
	for _, c := range []struct {
		p     httpapi.Principal
		event *string
		want  owner.Scope
	}{
		{httpapi.Principal{User: alice}, nil, owner.Of(alice)},
		{httpapi.Principal{User: alice}, &ev, owner.Of(alice)},
		{httpapi.Principal{User: admin, Admin: true}, nil, owner.Everyone()},
		{httpapi.Principal{User: admin, Admin: true}, &blank, owner.Everyone()},
		{httpapi.Principal{User: admin, Admin: true}, &ev, owner.Of(admin)},
	} {
		if got := assetScope(c.p, dto.AssetFilterDTO{EventID: c.event}); got != c.want {
			t.Errorf("%+v %v: %v, want %v", c.p, c.event, got, c.want)
		}
	}
}

// A correction that leaves no person answers no person field (legacy:
// api/people/types.go:92-94, omitempty).
func TestCorrectionOfTheLastFaceAnswersNull(t *testing.T) {
	f := &fake{}
	h := newHandler(t, Deps{Reads: f, Writes: nilWrites{f}, Browse: noBrowse{}, MediaToken: mediaTokens, Streams: f})
	rec := do(h, "POST", "/api/v1/people/5/faces/9/remove", "alice", "")
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != "{}" {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

type nilWrites struct{ *fake }

func (nilWrites) Remove(ops.Request, owner.Scope, people.ClusterID, people.FaceID) (*people.Person, error) {
	return nil, nil
}

// An image request is a session's, else a media token's (DESIGN 9.5).
func TestCropAuthentication(t *testing.T) {
	cases := []struct {
		name, as, query string
		status          int
		scope           owner.Scope
	}{
		{"nobody", "", "", 401, owner.Scope{}},
		{"blank token", "", "?mt=%20", 401, owner.Scope{}},
		{"bad token", "", "?mt=nope", 401, owner.Scope{}},
		{"token", "", "?mt=mt-alice", 200, owner.Of(alice)},
		{"session", "admin", "?mt=nope", 200, owner.Everyone()},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := &fake{file: []byte("webp"), mtimeNs: epoch.UnixNano(), located: ops.Located{Face: 9, Name: "0-abc.webp"}}
			rec := do(newHandler(t, deps(f)), "GET", "/api/v1/people/5/faces/9/crop"+c.query, c.as, "")
			if rec.Code != c.status {
				t.Fatalf("status %d, want %d: %s", rec.Code, c.status, rec.Body)
			}
			if c.status == 200 && f.scope != c.scope {
				t.Errorf("scope %v, want %v", f.scope, c.scope)
			}
			if c.status != 200 && len(f.calls) != 0 {
				t.Errorf("an unauthenticated request reached %v", f.calls)
			}
		})
	}
	f := &fake{}
	d := deps(f)
	d.MediaToken = nil
	if rec := do(newHandler(t, d), "GET", "/api/v1/people/5/cover?mt=mt-alice", "", ""); rec.Code != 401 {
		t.Errorf("no token check: %d %s", rec.Code, rec.Body)
	}
}

// A person's cover and a face's crop are served with their validator and
// cache headers, private to caches (DESIGN 9.5, amendment 571 (c)); the same
// ETag again is 304 without a body and with the same headers (legacy:
// people.go:657-694, which answered public).
func TestCropServingAndRevalidation(t *testing.T) {
	const private = "private, max-age=86400, must-revalidate"
	for _, path := range []string{"/api/v1/people/5/cover", "/api/v1/people/5/faces/9/crop"} {
		t.Run(path, func(t *testing.T) {
			f := &fake{file: []byte("RIFFwebp"), mtimeNs: epoch.UnixNano(), located: ops.Located{Face: 9, Name: "0-abc.webp"}}
			h := newHandler(t, deps(f))
			rec := do(h, "GET", path, "alice", "")
			if rec.Code != 200 || rec.Body.String() != "RIFFwebp" {
				t.Fatalf("%d %q", rec.Code, rec.Body)
			}
			etag := fmt.Sprintf(`"5-9-%d"`, epoch.Unix())
			for k, v := range map[string]string{"ETag": etag, "Cache-Control": private, "Vary": "Accept-Encoding", "Content-Type": "image/webp"} {
				if got := rec.Header().Get(k); got != v {
					t.Errorf("%s = %q, want %q", k, got, v)
				}
			}
			rec = do(h, "GET", path, "alice", "", "If-None-Match", etag)
			if rec.Code != 304 || rec.Body.Len() != 0 || rec.Header().Get("ETag") != etag {
				t.Fatalf("revalidation: %d %q %v", rec.Code, rec.Body, rec.Header())
			}
			if got := rec.Header().Get("Cache-Control"); got != private {
				t.Errorf("304 Cache-Control = %q, want %q", got, private)
			}
			rec = do(h, "GET", path+"?mt=mt-alice", "", "")
			if rec.Code != 200 || rec.Header().Get("Cache-Control") != private {
				t.Errorf("by media token: %d Cache-Control %q, want 200 %q", rec.Code, rec.Header().Get("Cache-Control"), private)
			}
			rec = do(h, "GET", path, "alice", "", "If-None-Match", `"5-9-1"`)
			if rec.Code != 200 {
				t.Fatalf("stale validator: %d", rec.Code)
			}
		})
	}
}

func TestCropFailures(t *testing.T) {
	// A crop path that does not parse is the plain path error, not
	// fs.ErrNotExist: legacy's notFoundFile passed it on and answered 500
	// (people.go:665-668, 696-701).
	badPath := fmt.Errorf("people: the crop path of face 9: %w", repofs.ErrPathInvalid)
	cases := []struct {
		name    string
		route   string
		err     error
		openErr error
		status  int
	}{
		{"no person", "cover", people.ErrNotFound, nil, 404},
		{"no cover", "cover", ops.ErrNoCover, nil, 404},
		{"cover path does not parse", "cover", badPath, nil, 500},
		{"crop path does not parse", "crop", badPath, nil, 500},
		{"cover read broken", "cover", errors.New("disk"), nil, 500},
		{"file gone", "cover", nil, fmt.Errorf("open: %w", errNotExist), 404},
		{"crop file gone", "crop", nil, fmt.Errorf("open: %w", errNotExist), 404},
		{"busy", "cover", nil, fmt.Errorf("barrier: %w", repofs.ErrBusy), 503},
		{"broken", "cover", nil, errors.New("disk"), 500},
	}
	paths := map[string]string{"cover": "/api/v1/people/5/cover", "crop": "/api/v1/people/5/faces/9/crop"}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := &fake{err: c.err, openErr: c.openErr, located: ops.Located{Face: 9}}
			var logs bytes.Buffer
			rec := do(newLoggedHandler(t, deps(f), &logs), "GET", paths[c.route], "alice", "")
			if rec.Code != c.status {
				t.Fatalf("status %d, want %d: %s", rec.Code, c.status, rec.Body)
			}
			if status, typ, _ := problemOf(t, rec); status != c.status || (c.status == 404 || c.status == 500) && typ != "about:blank" {
				t.Errorf("problem %d %q, want %d", status, typ, c.status)
			}
			// An unraised error is the about:blank 500 every route answers,
			// logged as an internal error.
			if c.status == 500 && !strings.Contains(logs.String(), "problem_code=about/internal-server-error ") {
				t.Errorf("logged %q, want problem_code=about/internal-server-error", logs.String())
			}
		})
	}
}

var errNotExist = fs.ErrNotExist
