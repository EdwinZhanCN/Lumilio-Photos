package http

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	nethttp "net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/event"
	"lumilio.dev/server/internal/event/compose"
	"lumilio.dev/server/internal/event/ops"
	eventstore "lumilio.dev/server/internal/event/store"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/httpapitest"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/share"
)

const admin, alice, bob = owner.UserID(1), owner.UserID(2), owner.UserID(3)

var ev1, ev2, repo1 = id.Nth(11), id.Nth(12), id.Nth(13)

// fake scripts what the operations answer and records what each was asked.
type fake struct {
	err error

	calls   []string
	readers []*catalog.Reader
	users   []owner.UserID

	list      []compose.Summary
	total     int64
	listQuery compose.ListQuery
	repo      string
	raw       string
	limit     int
	patch     event.Patch
	corrected ops.Corrected
	share     ops.ShareRequest
	scope     owner.Scope
	target    owner.UserID
	paused    bool
	caller    owner.UserID
	relation  string
	person    int64
	relations compose.Relations
	status    eventstore.RebuildStatus
	assets    compose.AssetsPage
	route     []compose.Point
}

func (f *fake) read(name string, r *catalog.Reader, user owner.UserID) {
	f.calls, f.readers, f.users = append(f.calls, name), append(f.readers, r), append(f.users, user)
}

func (f *fake) wrote(name string, user owner.UserID) {
	f.calls, f.users = append(f.calls, name), append(f.users, user)
}

func (f *fake) List(r *catalog.Reader, _ wait.Deadline, user owner.UserID, q compose.ListQuery) (compose.Listed, error) {
	f.read("list", r, user)
	f.listQuery = q
	return compose.Listed{Events: f.list, Total: f.total}, f.err
}

func (f *fake) Detail(r *catalog.Reader, _ wait.Deadline, user owner.UserID, ev string, repository string) (compose.Detail, error) {
	f.read("detail", r, user)
	f.raw, f.repo = ev, repository
	return compose.Detail{Summary: compose.Summary{Event: ev1, MediaCount: 1}, Pending: true}, f.err
}

func (f *fake) Assets(r *catalog.Reader, _ wait.Deadline, user owner.UserID, ev string, repository string, limit int) (compose.AssetsPage, error) {
	f.read("assets", r, user)
	f.raw, f.repo, f.limit = ev, repository, limit
	return f.assets, f.err
}

func (f *fake) Route(r *catalog.Reader, _ wait.Deadline, user owner.UserID, ev string) ([]compose.Point, error) {
	f.read("route", r, user)
	f.raw = ev
	return f.route, f.err
}

func (f *fake) EventRelations(r *catalog.Reader, _ wait.Deadline, user owner.UserID, ev string) (compose.Relations, error) {
	f.read("event relations", r, user)
	f.raw = ev
	return f.relations, f.err
}

func (f *fake) PersonRelations(r *catalog.Reader, _ wait.Deadline, user owner.UserID, person int64, relation string) (compose.Relations, error) {
	f.read("person relations", r, user)
	f.person, f.relation = person, relation
	return f.relations, f.err
}

func (f *fake) RebuildStatus(r *catalog.Reader, _ wait.Deadline, user owner.UserID) (eventstore.RebuildStatus, error) {
	f.read("status", r, user)
	return f.status, f.err
}

func (f *fake) Merge(_ wait.Deadline, user owner.UserID, _ []string, _ string) (ops.Corrected, error) {
	f.wrote("merge", user)
	return f.corrected, f.err
}

func (f *fake) Split(_ wait.Deadline, user owner.UserID, ev, _ string) (ops.Corrected, error) {
	f.wrote("split", user)
	f.raw = ev
	return f.corrected, f.err
}

func (f *fake) AddAssets(_ wait.Deadline, user owner.UserID, ev string, _ []string) (ops.Corrected, error) {
	f.wrote("add", user)
	f.raw = ev
	return f.corrected, f.err
}

func (f *fake) RemoveMember(_ wait.Deadline, user owner.UserID, ev, _ string) (ops.Corrected, error) {
	f.wrote("remove", user)
	f.raw = ev
	return f.corrected, f.err
}

func (f *fake) Patch(_ wait.Deadline, user owner.UserID, ev string, p event.Patch) (ops.Corrected, error) {
	f.wrote("patch", user)
	f.raw, f.patch = ev, p
	return f.corrected, f.err
}

func (f *fake) Share(_ wait.Deadline, user owner.UserID, ev string, in ops.ShareRequest) (share.Link, string, error) {
	f.wrote("share", user)
	f.raw, f.share = ev, in
	ref := "event:" + ev
	return share.Link{ID: id.Nth(99), Title: in.Title, SourceKind: share.SourceAssetSnapshot, SourceRef: &ref, AssetCount: 2, Status: "active"}, "tok", f.err
}

func (f *fake) RequestRebuild(_ wait.Deadline, sc owner.Scope, target owner.UserID) (eventstore.RebuildRequest, error) {
	f.wrote("rebuild", target)
	f.scope, f.target = sc, target
	return eventstore.RebuildRequest{Run: id.Nth(77), RequestedRevision: 4}, f.err
}

func (f *fake) PauseRebuilds(_ wait.Deadline, sc owner.Scope, target owner.UserID, paused bool, caller owner.UserID) (eventstore.RebuildStatus, error) {
	f.wrote("pause", target)
	f.scope, f.target, f.paused, f.caller = sc, target, paused, caller
	return f.status, f.err
}

// testReader is the generation reader the router is bound with; a Read
// operation must pass it on.
var testReader = &catalog.Reader{}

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

// The fifteen operations in the old registration order (legacy:
// events.go:122-558).
var operations = []string{
	"GET /api/v1/events",
	"GET /api/v1/events/rebuild/status",
	"POST /api/v1/events/rebuild",
	"PATCH /api/v1/events/rebuild/state",
	"POST /api/v1/events/merge",
	"GET /api/v1/events/{id}",
	"GET /api/v1/events/{id}/assets",
	"GET /api/v1/events/{id}/route",
	"GET /api/v1/events/{id}/relations",
	"PATCH /api/v1/events/{id}",
	"POST /api/v1/events/{id}/share",
	"POST /api/v1/events/{id}/split",
	"POST /api/v1/events/{id}/members",
	"DELETE /api/v1/events/{id}/members/{mediaItemId}",
	"GET /api/v1/people/{id}/events",
	"GET /api/v1/people/{id}/relations",
}

func TestRegistrationIsTheContractsFragment(t *testing.T) {
	httpapitest.Fragment(t, func(a *httpapi.API) { Register(a, &fake{}, &fake{}) })
}

func TestRegistersTheOperationsInTheOldOrder(t *testing.T) {
	api := httpapi.NewSpecAPI()
	Register(api, &fake{}, &fake{})
	if err := api.Err(); err != nil {
		t.Fatal(err)
	}
	if got := api.Operations(); !slices.Equal(got, operations) {
		t.Errorf("operations = %v, want %v", got, operations)
	}
}

// The GETs are Read and the others Write (DESIGN 9.3), read back from what
// huma recorded.
func TestTheGETsAreReadAndTheOthersWrite(t *testing.T) {
	api := httpapi.NewSpecAPI()
	Register(api, &fake{}, &fake{})
	if err := api.Err(); err != nil {
		t.Fatal(err)
	}
	n := 0
	for path, item := range api.OpenAPI().Paths {
		for method, op := range map[string]*huma.Operation{
			nethttp.MethodGet: item.Get, nethttp.MethodPost: item.Post, nethttp.MethodPut: item.Put,
			nethttp.MethodPatch: item.Patch, nethttp.MethodDelete: item.Delete,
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
	if n != len(operations) {
		t.Errorf("%d operations, want %d", n, len(operations))
	}
}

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

// call is one valid request of each operation.
type call struct {
	name, method, path, body string
	status                   int
}

func everyCall() []call {
	e := ev1.String()
	return []call{
		{"list", "GET", "/api/v1/events", "", 200},
		{"status", "GET", "/api/v1/events/rebuild/status", "", 200},
		{"rebuild", "POST", "/api/v1/events/rebuild", `{}`, 202},
		{"pause", "PATCH", "/api/v1/events/rebuild/state", `{"paused":true}`, 200},
		{"merge", "POST", "/api/v1/events/merge", `{"event_ids":["a","b"],"survivor_event_id":"a"}`, 200},
		{"detail", "GET", "/api/v1/events/" + e, "", 200},
		{"assets", "GET", "/api/v1/events/" + e + "/assets", "", 200},
		{"route", "GET", "/api/v1/events/" + e + "/route", "", 200},
		{"event relations", "GET", "/api/v1/events/" + e + "/relations", "", 200},
		{"patch", "PATCH", "/api/v1/events/" + e, `{"is_hidden":true}`, 200},
		{"share", "POST", "/api/v1/events/" + e + "/share", `{"title":"Trip"}`, 200},
		{"split", "POST", "/api/v1/events/" + e + "/split", `{"before_media_item_id":"m"}`, 200},
		{"add", "POST", "/api/v1/events/" + e + "/members", `{"asset_ids":["a"]}`, 200},
		{"remove", "DELETE", "/api/v1/events/" + e + "/members/m", "", 200},
		{"person relations", "GET", "/api/v1/people/5/events", "", 200},
		{"person relations", "GET", "/api/v1/people/5/relations?relation=co_occurs_with", "", 200},
	}
}

// Each operation calls its one operation as the signed-in user, a Read one on
// the request's reader; an anonymous caller is refused before any.
func TestEveryOperationCallsItsOperationAsTheUser(t *testing.T) {
	for _, c := range everyCall() {
		f := &fake{}
		h := newHandler(t, f)
		if rec := do(h, c.method, c.path, "", c.body); rec.Code != 401 || len(f.calls) != 0 {
			t.Errorf("%s %s anonymous = %d, calls %v", c.method, c.path, rec.Code, f.calls)
		}
		rec := do(h, c.method, c.path, "alice", c.body)
		if rec.Code != c.status {
			t.Errorf("%s %s = %d: %s", c.method, c.path, rec.Code, rec.Body)
			continue
		}
		if !slices.Equal(f.calls, []string{c.name}) || f.users[0] != alice {
			t.Errorf("%s %s calls %v as %v", c.method, c.path, f.calls, f.users)
		}
		if c.method == "GET" && (len(f.readers) != 1 || f.readers[0] == nil) {
			t.Errorf("%s %s read without the request's reader", c.method, c.path)
		}
	}
}

// fail, cell by cell: the old failure table (legacy: events.go:596-609), the
// read cell's 400s (amendment 545), and the correction routes' 409 rows.
func TestFailures(t *testing.T) {
	wrapped := func(err error) error { return fmt.Errorf("ctx: %w", err) }
	for _, c := range []struct {
		err        error
		read, corr problem.Code // "" is an unmapped error: a fault
	}{
		{wrapped(event.ErrNotFound), problem.AboutNotFound, problem.AboutNotFound},
		{wrapped(event.ErrConstraintConflict), problem.AboutConflict, problem.AboutConflict},
		{wrapped(event.ErrWouldBeEmpty), problem.AboutConflict, problem.AboutConflict},
		{wrapped(event.ErrPaused), problem.AboutConflict, problem.AboutConflict},
		{wrapped(event.ErrStaleRevision), problem.AboutConflict, problem.AboutConflict},
		{wrapped(event.ErrRepositoryInvalid), problem.AboutBadRequest, problem.AboutBadRequest},
		{wrapped(event.ErrBlankTitle), problem.AboutBadRequest, problem.AboutBadRequest},
		{wrapped(event.ErrCoverInvalid), problem.AboutBadRequest, problem.AboutBadRequest},
		{wrapped(event.ErrInvalid), "", ""},
		{wrapped(event.ErrAbsorbed), "", problem.EventAbsorbed},
		{wrapped(event.ErrMergeEmpty), "", problem.EventOperationFailed},
		{wrapped(event.ErrInactiveTarget), "", problem.EventOperationFailed},
		{wrapped(event.ErrCoverNotMember), "", problem.EventOperationFailed},
		{wrapped(event.ErrNotEmpty), "", problem.EventOperationFailed},
		{wrapped(event.ErrRedirect), "", problem.EventOperationFailed},
		{errors.New("disk"), "", ""},
	} {
		for _, got := range []struct {
			name string
			err  error
			want problem.Code
		}{{"fail", fail(c.err), c.read}, {"failCorrection", failCorrection(c.err), c.corr}} {
			var ref problem.Refusal
			isRef := errors.As(got.err, &ref)
			switch {
			case got.want == "" && isRef:
				t.Errorf("%s(%v) = refusal %s, want a fault", got.name, c.err, ref.Code)
			case got.want != "" && (!isRef || ref.Code != got.want):
				t.Errorf("%s(%v) = %v, want %s", got.name, c.err, got.err, got.want)
			}
			if !errors.Is(got.err, c.err) {
				t.Errorf("%s(%v) lost its cause", got.name, c.err)
			}
		}
	}
	if fail(nil) != nil {
		t.Error("fail(nil) is an error")
	}
}

func cursorOf(t *testing.T, c cursor) string {
	t.Helper()
	s, err := encodeCursor(c)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// The cursor's refusals, cell by cell (legacy: events.go:164-172).
func TestDecodeCursor(t *testing.T) {
	good := cursor{Version: 1, StartAt: 5, EventID: ev1.String(), RepositoryID: "r", IncludeHidden: true}
	raw := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	for _, c := range []struct {
		name string
		raw  string
		ok   bool
	}{
		{"empty is the first page", "", true},
		{"good", cursorOf(t, good), true},
		{"not base64", "!!!", false},
		{"padded base64", base64.URLEncoding.EncodeToString([]byte(`{"v":1}`)), false},
		{"not JSON", raw("nope"), false},
		{"version 2", cursorOf(t, cursor{Version: 2, EventID: ev1.String(), RepositoryID: "r", IncludeHidden: true}), false},
		{"no event", cursorOf(t, cursor{Version: 1, RepositoryID: "r", IncludeHidden: true}), false},
		{"event not a UUID", cursorOf(t, cursor{Version: 1, EventID: "x", RepositoryID: "r", IncludeHidden: true}), false},
		{"other repository", cursorOf(t, cursor{Version: 1, EventID: ev1.String(), RepositoryID: "s", IncludeHidden: true}), false},
		{"other include_hidden", cursorOf(t, cursor{Version: 1, EventID: ev1.String(), RepositoryID: "r"}), false},
	} {
		got, err := decodeCursor(c.raw, "r", true)
		if c.ok != (err == nil) {
			t.Errorf("%s: %v", c.name, err)
		}
		if err != nil {
			var ref problem.Refusal
			if !errors.As(err, &ref) || ref.Code != problem.AboutBadRequest {
				t.Errorf("%s: %v is not a 400", c.name, err)
			}
		}
		if c.name == "good" && got != good {
			t.Errorf("decoded %+v", got)
		}
	}
}

func TestListPagesAndContinues(t *testing.T) {
	f := &fake{total: 9, list: []compose.Summary{{Event: ev1, Start: 30}, {Event: ev2, Start: 20}, {Event: id.Nth(14), Start: 10}}}
	h := newHandler(t, f)
	rec := do(h, "GET", "/api/v1/events?limit=2&repository_id=%20"+strings.ToUpper(repo1.String())+"%20&include_hidden=true", "alice", "")
	if rec.Code != 200 {
		t.Fatalf("list = %d %s", rec.Code, rec.Body)
	}
	if f.listQuery.Limit != 3 || f.listQuery.Repository != repo1.String() || !f.listQuery.IncludeHidden || f.listQuery.AfterEvent != "" {
		t.Errorf("query = %+v", f.listQuery)
	}
	var page EventListPageDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil || len(page.Events) != 2 || page.Total != 9 || page.NextCursor == "" {
		t.Fatalf("page = %+v, %v", page, err)
	}
	next, err := decodeCursor(page.NextCursor, repo1.String(), true)
	if err != nil || next.EventID != ev2.String() || next.StartAt != 20 {
		t.Fatalf("next = %+v, %v", next, err)
	}
	// the cursor continues; a short page has none
	f.list = f.list[:1]
	rec = do(h, "GET", "/api/v1/events?limit=2&include_hidden=true&repository_id="+repo1.String()+"&cursor="+page.NextCursor, "alice", "")
	page = EventListPageDTO{}
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil || rec.Code != 200 || len(page.Events) != 1 || page.NextCursor != "" {
		t.Fatalf("second page = %d %+v, %v", rec.Code, page, err)
	}
	if f.listQuery.AfterEvent != ev2.String() || f.listQuery.AfterStart != 20 {
		t.Errorf("continued after %+v", f.listQuery)
	}
	// the repository is checked before the cursor, and neither reads
	f.calls = nil
	for _, q := range []string{"repository_id=nope&cursor=!!!", "cursor=" + page.NextCursor + "x", "cursor=!!!"} {
		if rec := do(h, "GET", "/api/v1/events?"+q, "alice", ""); rec.Code != 400 {
			t.Errorf("%s = %d", q, rec.Code)
		}
	}
	if len(f.calls) != 0 {
		t.Errorf("a refused list read: %v", f.calls)
	}
	// an empty list is [] and a failure of the list a 500
	f.list = nil
	if rec := do(h, "GET", "/api/v1/events", "alice", ""); !strings.Contains(rec.Body.String(), `"events":[]`) {
		t.Errorf("empty list = %s", rec.Body)
	}
	f.err = event.ErrNotFound
	if rec := do(h, "GET", "/api/v1/events", "alice", ""); rec.Code != 500 {
		t.Errorf("failed list = %d", rec.Code)
	}
}

func TestReadsPassTheTextAsSent(t *testing.T) {
	f := &fake{assets: compose.AssetsPage{Assets: []compose.OrderedAsset{{Position: 3, Media: "m", Asset: "a"}}, Total: 7}}
	h := newHandler(t, f)
	rec := do(h, "GET", "/api/v1/events/ABC?repository_id=%20x", "alice", "")
	if rec.Code != 200 || f.raw != "ABC" || f.repo != " x" {
		t.Errorf("detail = %d, raw %q repo %q", rec.Code, f.raw, f.repo)
	}
	var d EventDetailDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &d); err != nil || !d.PendingRebuild || d.AlgorithmVersion != event.AlgorithmVersion || d.EventID != ev1.String() {
		t.Errorf("detail body = %+v, %v", d, err)
	}
	rec = do(h, "GET", "/api/v1/events/ABC/assets?limit=3", "alice", "")
	if rec.Code != 200 || f.raw != "ABC" || f.repo != "" || f.limit != 3 {
		t.Errorf("assets = %d, %q %q %d", rec.Code, f.raw, f.repo, f.limit)
	}
	if !strings.Contains(rec.Body.String(), `"omitted_members":7`) || !strings.Contains(rec.Body.String(), `"asset_id":"a"`) {
		t.Errorf("assets body = %s", rec.Body)
	}
	f.calls = nil
	if rec := do(h, "GET", "/api/v1/events/ABC/assets?repository_id=nope", "alice", ""); rec.Code != 400 || len(f.calls) != 0 {
		t.Errorf("assets of a bad repository = %d, %v", rec.Code, f.calls)
	}
	f.assets = compose.AssetsPage{}
	if rec := do(h, "GET", "/api/v1/events/ABC/assets", "alice", ""); !strings.Contains(rec.Body.String(), `"assets":[]`) {
		t.Errorf("empty assets = %s", rec.Body)
	}
}

// A summary carries its contact sheet and its places, and a route its points;
// one with none answers empty arrays.
func TestSheetAndRoute(t *testing.T) {
	f := &fake{
		list:  []compose.Summary{{Event: ev1, Frames: []string{"a", "b"}, Places: []string{"Kyoto"}}, {Event: ev2}},
		route: []compose.Point{{Latitude: 46.5, Longitude: 7.9}},
	}
	h := newHandler(t, f)
	body := do(h, "GET", "/api/v1/events", "alice", "").Body.String()
	for _, want := range []string{`"frame_asset_ids":["a","b"]`, `"place_names":["Kyoto"]`, `"frame_asset_ids":[]`, `"place_names":[]`} {
		if !strings.Contains(body, want) {
			t.Errorf("list lacks %s: %s", want, body)
		}
	}
	rec := do(h, "GET", "/api/v1/events/ABC/route", "alice", "")
	if rec.Code != 200 || f.raw != "ABC" || !strings.Contains(rec.Body.String(), `"points":[{"latitude":46.5,"longitude":7.9}]`) {
		t.Errorf("route of %q = %d %s", f.raw, rec.Code, rec.Body)
	}
	f.route = nil
	if rec := do(h, "GET", "/api/v1/events/ABC/route", "alice", ""); !strings.Contains(rec.Body.String(), `"points":[]`) {
		t.Errorf("empty route = %s", rec.Body)
	}
}

func TestPatchRefusesSetAndClearBeforeTheWrite(t *testing.T) {
	f := &fake{corrected: ops.Corrected{Event: compose.Summary{Event: ev1}, Pending: false}}
	h := newHandler(t, f)
	for _, body := range []string{`{"title_override":"x","clear_title_override":true}`, `{"cover_media_item_id":"x","clear_cover_override":true}`} {
		if rec := do(h, "PATCH", "/api/v1/events/e", "alice", body); rec.Code != 400 || len(f.calls) != 0 {
			t.Errorf("%s = %d, %v", body, rec.Code, f.calls)
		}
	}
	rec := do(h, "PATCH", "/api/v1/events/e", "alice", `{"title_override":" T ","cover_media_item_id":"c","is_hidden":false}`)
	if rec.Code != 200 || f.patch.Title == nil || *f.patch.Title != " T " || f.patch.Cover == nil || *f.patch.Cover != "c" ||
		f.patch.Hidden == nil || *f.patch.Hidden || f.patch.ClearTitle || f.patch.ClearCover {
		t.Fatalf("patch = %d, %+v", rec.Code, f.patch)
	}
	// a patch answers the owner's pending state, a correction always pending
	var out EventMutationResponseDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.PendingRebuild || out.Event.EventID != ev1.String() {
		t.Errorf("patch body = %+v, %v", out, err)
	}
	rec = do(h, "POST", "/api/v1/events/e/split", "alice", `{"before_media_item_id":"m"}`)
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || !out.PendingRebuild {
		t.Errorf("split body = %+v, %v", out, err)
	}
}

func TestShare(t *testing.T) {
	f := &fake{}
	h := newHandler(t, f)
	rec := do(h, "POST", "/api/v1/events/e/share", "alice", `{"title":"Trip","expires_in_days":3,"allow_download":true}`)
	if rec.Code != 200 || f.raw != "e" || f.share.Title != "Trip" || f.share.ExpiresInDays != 3 || !f.share.AllowDownload {
		t.Fatalf("share = %d %s, %+v", rec.Code, rec.Body, f.share)
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out["token"] != "tok" || out["source_ref"] != "event:e" {
		t.Errorf("share body = %v, %v", out, err)
	}
	if _, ok := out["revoked_at"]; ok {
		t.Errorf("a new link is revoked: %v", out)
	}
	for _, c := range []struct {
		err    error
		status int
	}{
		{fmt.Errorf("x: %w", share.ErrTooLarge), 409},
		{fmt.Errorf("x: %w", share.ErrSourceEmpty), 400},
		{event.ErrNotFound, 404},
	} {
		f.err = c.err
		if rec := do(h, "POST", "/api/v1/events/e/share", "alice", `{"title":"Trip"}`); rec.Code != c.status {
			t.Errorf("%v = %d", c.err, rec.Code)
		}
	}
	for _, c := range []struct {
		err  error
		want problem.Code
	}{
		{share.ErrTooLarge, problem.AboutConflict},
		{share.ErrSourceEmpty, problem.ShareEventAllTrashed},
		{event.ErrNotFound, problem.AboutNotFound},
	} {
		var ref problem.Refusal
		if err := failShare(fmt.Errorf("x: %w", c.err)); !errors.As(err, &ref) || ref.Code != c.want {
			t.Errorf("failShare(%v) = %v", c.err, err)
		}
	}
}

// A merge naming an absorbed event, or leaving the survivor with no member,
// and a correction the integrity triggers refuse, are the client's conflicts:
// 409 on the wire, nothing written.
func TestCorrectionConflictsAre409(t *testing.T) {
	merge := `{"event_ids":["a","b"],"survivor_event_id":"a"}`
	for _, err := range []error{event.ErrAbsorbed, event.ErrMergeEmpty, event.ErrInactiveTarget} {
		f := &fake{err: fmt.Errorf("x: %w", err)}
		if rec := do(newHandler(t, f), "POST", "/api/v1/events/merge", "alice", merge); rec.Code != 409 {
			t.Errorf("merge refused with %v = %d %s", err, rec.Code, rec.Body)
		}
	}
}

// targetOwner, cell by cell (legacy: events.go:582-594); the status answered
// is the caller's.
func TestRebuildTargets(t *testing.T) {
	for _, c := range []struct {
		as, body string
		status   int
		target   owner.UserID
		everyone bool
	}{
		{"alice", `{}`, 202, alice, false},
		{"alice", `{"owner_id":2}`, 202, alice, false},
		{"alice", `{"owner_id":3}`, 403, 0, false},
		{"admin", `{"owner_id":3}`, 202, bob, true},
		{"admin", `{"owner_id":1}`, 202, admin, false},
		{"admin", `{}`, 202, admin, false},
	} {
		f := &fake{}
		h := newHandler(t, f)
		rec := do(h, "POST", "/api/v1/events/rebuild", c.as, c.body)
		if rec.Code != c.status {
			t.Errorf("%s %s = %d", c.as, c.body, rec.Code)
			continue
		}
		if c.status != 202 {
			if len(f.calls) != 0 {
				t.Errorf("%s %s wrote", c.as, c.body)
			}
			continue
		}
		if f.target != c.target || f.scope.IsEveryone() != c.everyone || (!c.everyone && !f.scope.Sees(c.target)) {
			t.Errorf("%s %s targets %v in %v", c.as, c.body, f.target, f.scope)
		}
		var out EventRebuildAcceptedDTO
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.OwnerID != int32(c.target) || out.RunID != id.Nth(77).String() || out.RequestedRevision != 4 {
			t.Errorf("accepted = %+v, %v", out, err)
		}
		// the state, with the same targets
		f.calls = nil
		rec = do(h, "PATCH", "/api/v1/events/rebuild/state", c.as, strings.Replace(c.body, "{", `{"paused":true,`, 1))
		if c.body == `{}` {
			rec = do(h, "PATCH", "/api/v1/events/rebuild/state", c.as, `{"paused":true}`)
		}
		caller := alice
		if c.as == "admin" {
			caller = admin
		}
		if rec.Code != 200 || f.target != c.target || !f.paused || f.caller != caller {
			t.Errorf("state %s %s = %d, %+v", c.as, c.body, rec.Code, f)
		}
	}
	f := &fake{status: eventstore.RebuildStatus{Initialized: true, AlgorithmVersion: "v", QueuedRun: id.Nth(5)}}
	rec := do(newHandler(t, f), "GET", "/api/v1/events/rebuild/status", "alice", "")
	var st EventRebuildStatusDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil || !st.Initialized || st.QueuedRunID != id.Nth(5).String() || st.RunningRunID != "" {
		t.Errorf("status = %+v, %v", st, err)
	}
	if strings.Contains(rec.Body.String(), "running_run_id") {
		t.Errorf("a zero run is written: %s", rec.Body)
	}
}

func TestRelations(t *testing.T) {
	f := &fake{relations: compose.Relations{Complete: true, SourceVersion: "events-v1", Relations: []compose.Relation{{
		From: compose.Ref{Kind: "person", ID: "5"}, Relation: "appears_in", To: compose.Ref{Kind: "event", ID: "e"},
		Origin: "face_assignment", Fact: compose.FactDistinctMedia, Count: 2,
	}}}}
	h := newHandler(t, f)
	rec := do(h, "GET", "/api/v1/people/5/events", "alice", "")
	if rec.Code != 200 || f.person != 5 || f.relation != "appears_in" {
		t.Fatalf("person events = %d, %d %q", rec.Code, f.person, f.relation)
	}
	want := `{"relations":[{"from":{"kind":"person","id":"5"},"relation":"appears_in","to":{"kind":"event","id":"e"},"origin":"face_assignment","facts":{"distinct_media_items":2}}],"complete":true,"source_version":"events-v1"}`
	if strings.TrimSpace(rec.Body.String()) != want {
		t.Errorf("body = %s", rec.Body)
	}
	if rec := do(h, "GET", "/api/v1/people/5/relations?relation=co_occurs_with", "alice", ""); rec.Code != 200 || f.relation != "co_occurs_with" {
		t.Errorf("relations = %d %q", rec.Code, f.relation)
	}
	f.relations = compose.Relations{}
	if rec := do(h, "GET", "/api/v1/events/e/relations", "alice", ""); !strings.Contains(rec.Body.String(), `"relations":[]`) {
		t.Errorf("empty relations = %s", rec.Body)
	}
}
