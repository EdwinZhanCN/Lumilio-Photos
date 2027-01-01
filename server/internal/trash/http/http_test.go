package http

import (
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
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/httpapitest"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/trash"
	"lumilio.dev/server/internal/trash/ops"
)

const admin, alice = owner.UserID(1), owner.UserID(2)

var (
	a1, a2 = id.Nth(11), id.Nth(12)
	repo   = id.Nth(20)
)

// fakeReads and fakeWrites script what the operations answer and record what an
// operation asked.
type fakeReads struct {
	err          error
	availability ops.Availability
	held         []id.ID

	calls      []string
	readers    []*catalog.Reader
	scope      owner.Scope
	repository id.ID
}

func (f *fakeReads) call(name string, r *catalog.Reader) {
	f.calls, f.readers = append(f.calls, name), append(f.readers, r)
}

func (f *fakeReads) Authorize(r *catalog.Reader, _ wait.Deadline, _ trash.Caller, ids []id.ID) (ops.Selected, error) {
	f.call("authorize", r)
	return ops.Of(owner.Everyone(), ids), f.err
}

func (f *fakeReads) Availability(r *catalog.Reader, _ wait.Deadline, _ trash.Caller, _ id.ID) (ops.Availability, error) {
	f.call("availability", r)
	return f.availability, f.err
}

func (f *fakeReads) RetentionDays() int { return 30 }

func (f *fakeReads) Held(r *catalog.Reader, _ wait.Deadline, sc owner.Scope, repository id.ID) ([]id.ID, error) {
	f.call("held", r)
	f.scope, f.repository = sc, repository
	return f.held, f.err
}

type fakeWrites struct {
	err       error
	authorize func(ids []id.ID) error
	check     error

	calls      []string
	who        trash.Caller
	ids        []id.ID
	key        string
	repository id.ID
	scope      owner.Scope
	meta       ops.Meta
}

func (f *fakeWrites) Authorize(_ wait.Deadline, who trash.Caller, ids []id.ID) (ops.Selected, error) {
	f.calls, f.who, f.ids = append(f.calls, "authorize"), who, ids
	if f.authorize != nil {
		if err := f.authorize(ids); err != nil {
			return ops.Selected{}, err
		}
	}
	return ops.Of(owner.Everyone(), ids), nil
}

func (f *fakeWrites) CheckRepository(_ wait.Deadline, rid id.ID) error {
	f.calls, f.repository = append(f.calls, "check-repository"), rid
	return f.check
}

func (f *fakeWrites) Impact(_ wait.Deadline, who trash.Caller, ids []id.ID) (ops.Impact, error) {
	f.calls, f.who, f.ids = append(f.calls, "impact"), who, ids
	return ops.Impact{Assets: len(ids), RetentionDays: 30}, f.err
}

func (f *fakeWrites) Delete(_ wait.Deadline, who trash.Caller, ids []id.ID, key string) (ops.DeleteResult, error) {
	f.calls, f.who, f.ids, f.key = append(f.calls, "delete"), who, ids, key
	return ops.DeleteResult{Assets: len(ids), Files: len(ids)}, f.err
}

func (f *fakeWrites) Restore(_ wait.Deadline, who trash.Caller, ids []id.ID, key string) (ops.RestoreResult, error) {
	f.calls, f.who, f.ids, f.key = append(f.calls, "restore"), who, ids, key
	return ops.RestoreResult{Files: len(ids)}, f.err
}

func (f *fakeWrites) DeletePermanently(_ wait.Deadline, sel ops.Selected, m ops.Meta) (ops.PurgeResult, error) {
	f.calls, f.ids, f.meta = append(f.calls, "delete-permanently"), sel.IDs, m
	return ops.PurgeResult{}, f.err
}

func (f *fakeWrites) EmptyTrash(_ wait.Deadline, sc owner.Scope, repository id.ID, m ops.Meta) (ops.PurgeResult, error) {
	f.calls, f.scope, f.repository, f.meta = append(f.calls, "empty-trash"), sc, repository, m
	return ops.PurgeResult{}, f.err
}

func (f *fakeWrites) RemoveMissing(_ wait.Deadline, sel ops.Selected, repository id.ID, sc owner.Scope, m ops.Meta) (ops.PurgeResult, error) {
	f.calls, f.ids, f.repository, f.scope, f.meta = append(f.calls, "remove-missing"), sel.IDs, repository, sc, m
	return ops.PurgeResult{}, f.err
}

func (f *fakeWrites) AcceptRetention(_ wait.Deadline, sel ops.Selected, repository id.ID, sc owner.Scope, m ops.Meta) (int64, error) {
	f.calls, f.ids, f.repository, f.scope, f.meta = append(f.calls, "accept-retention"), sel.IDs, repository, sc, m
	return 0, f.err
}

// testReader is the generation reader the router is bound with; a Read
// operation must pass it on.
var testReader = &catalog.Reader{}

func newHandler(t *testing.T, r *fakeReads, w *fakeWrites) nethttp.Handler {
	t.Helper()
	tokens := map[string]httpapi.Principal{"admin": {User: admin, Admin: true}, "alice": {User: alice}}
	h, err := httpapi.Bind(httpapi.Config{
		Registrations: []httpapi.Registration{func(a *httpapi.API) { Register(a, r, w) }},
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

func newPair(t *testing.T) (nethttp.Handler, *fakeReads, *fakeWrites) {
	r, w := &fakeReads{}, &fakeWrites{}
	return newHandler(t, r, w), r, w
}

func do(h nethttp.Handler, method, path, as, body string, headers ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if as != "" {
		r.Header.Set("Authorization", "Bearer "+as)
	}
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

const base = "/api/v1/assets"

// The eleven operations in the old registration order (legacy:
// lifecycle.go:75-358).
var operations = []string{
	"GET " + base + "/{id}/availability",
	"POST " + base + "/delete-impact",
	"POST " + base + "/trash",
	"POST " + base + "/restore",
	"POST " + base + "/delete-permanently",
	"POST " + base + "/remove-missing",
	"POST " + base + "/empty-trash",
	"GET " + base + "/trash-holds",
	"POST " + base + "/accept-retention",
	"DELETE " + base + "/{id}",
	"POST " + base + "/{id}/restore",
}

// What Register documents is the contract's fragment of the eleven
// operations, byte for byte.
func TestRegistrationIsTheContractsFragment(t *testing.T) {
	httpapitest.Fragment(t, func(a *httpapi.API) { Register(a, &fakeReads{}, &fakeWrites{}) })
}

func TestRegistersTheElevenOperationsInTheOldOrder(t *testing.T) {
	api := httpapi.NewSpecAPI()
	Register(api, &fakeReads{}, &fakeWrites{})
	if err := api.Err(); err != nil {
		t.Fatal(err)
	}
	if got := api.Operations(); !slices.Equal(got, operations) {
		t.Errorf("operations = %v, want %v", got, operations)
	}
}

// The two GETs are Read and the nine others Write (DESIGN 9.3), the preview
// too. httpapi.Register refuses only a read marked Write, so the access each
// operation was registered with is read back from what huma recorded.
func TestTheGETsAreReadAndTheOthersWrite(t *testing.T) {
	api := httpapi.NewSpecAPI()
	Register(api, &fakeReads{}, &fakeWrites{})
	if err := api.Err(); err != nil {
		t.Fatal(err)
	}
	n := 0
	for path, item := range api.OpenAPI().Paths {
		for method, op := range map[string]*huma.Operation{
			nethttp.MethodGet: item.Get, nethttp.MethodHead: item.Head, nethttp.MethodPost: item.Post, nethttp.MethodPut: item.Put,
			nethttp.MethodPatch: item.Patch, nethttp.MethodDelete: item.Delete, nethttp.MethodOptions: item.Options, nethttp.MethodTrace: item.Trace,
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
		t.Errorf("%d operations", n)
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

// Every operation, called once: a GET asks the read value, on the request's own
// reader, and nothing of the writes; any other asks the writes and nothing of
// the read value.
func TestEveryOperationReachesItsSideOnly(t *testing.T) {
	selection := fmt.Sprintf(`{"asset_ids":[%q]}`, a1)
	purge := fmt.Sprintf(`{"asset_ids":[%q],"confirm":true}`, a1)
	for _, c := range []struct{ method, path, body string }{
		{"GET", base + "/" + a1.String() + "/availability", ""},
		{"POST", base + "/delete-impact", selection},
		{"POST", base + "/trash", selection},
		{"POST", base + "/restore", selection},
		{"POST", base + "/delete-permanently", purge},
		{"POST", base + "/remove-missing", purge},
		{"POST", base + "/empty-trash", `{"confirm":true}`},
		{"GET", base + "/trash-holds", ""},
		{"POST", base + "/accept-retention", purge},
		{"DELETE", base + "/" + a1.String(), ""},
		{"POST", base + "/" + a1.String() + "/restore", ""},
	} {
		h, r, w := newPair(t)
		rec := do(h, c.method, c.path, "alice", c.body)
		if rec.Code != nethttp.StatusOK {
			t.Errorf("%s %s: %d %s", c.method, c.path, rec.Code, rec.Body)
			continue
		}
		if c.method == nethttp.MethodGet {
			if len(r.calls) == 0 || len(w.calls) != 0 {
				t.Errorf("%s %s: reads %v, writes %v", c.method, c.path, r.calls, w.calls)
			}
			for _, rd := range r.readers {
				if rd != testReader {
					t.Errorf("%s %s: a read ran on a reader the request did not carry", c.method, c.path)
				}
			}
			continue
		}
		if len(r.calls) != 0 || len(w.calls) == 0 {
			t.Errorf("%s %s: reads %v, writes %v", c.method, c.path, r.calls, w.calls)
		}
	}
}

// The Idempotency-Key names the journal request, trimmed (legacy:
// trashRequest), and a confirmed purge records the explicit confirmation.
func TestTheRequestKeyAndTheConfirmationReachTheOperation(t *testing.T) {
	h, _, w := newPair(t)
	if rec := do(h, "POST", base+"/trash", "alice", fmt.Sprintf(`{"asset_ids":[%q]}`, a1), "Idempotency-Key", "  k-1 "); rec.Code != 200 {
		t.Fatalf("trash: %d %s", rec.Code, rec.Body)
	}
	if w.key != "k-1" || !slices.Equal(w.ids, []id.ID{a1}) || w.who != (trash.Caller{Signed: true, User: alice}) {
		t.Errorf("delete got key %q ids %v who %+v", w.key, w.ids, w.who)
	}
	if rec := do(h, "POST", base+"/delete-permanently", "alice", fmt.Sprintf(`{"asset_ids":[%q],"confirm":true}`, a1), "Idempotency-Key", "k-2"); rec.Code != 200 {
		t.Fatalf("delete-permanently: %d %s", rec.Code, rec.Body)
	}
	if w.meta.Confirmation != trash.ConfirmationExplicit || w.meta.RequestID != "k-2" {
		t.Errorf("meta %+v", w.meta)
	}
}

// INV-08 and the old purgeRequest: the first refusal wins, in the old order,
// and none reaches the operation. (An about:blank Problem carries no detail;
// the texts are TestSelectionFailuresAreTheOldStatuses'.)
func TestPurgeRefusalsAreInTheOldOrder(t *testing.T) {
	repoID := repo.String()
	for _, c := range []struct {
		name, path, as, body string
		check                error
		status               int
		calls                []string
	}{
		{"no confirm", "/delete-permanently", "admin", fmt.Sprintf(`{"asset_ids":[%q],"repository_id":"bad","confirm":false}`, a1), nil, 400, nil},
		{"both", "/remove-missing", "alice", fmt.Sprintf(`{"asset_ids":[%q],"repository_id":"bad","confirm":true}`, a1), nil, 400, nil},
		{"neither", "/accept-retention", "admin", `{"confirm":true}`, nil, 400, nil},
		{"a selection to empty", "/empty-trash", "admin", fmt.Sprintf(`{"asset_ids":[%q],"confirm":true}`, a1), nil, 400, nil},
		{"a user's repository", "/remove-missing", "alice", `{"repository_id":"bad","confirm":true}`, nil, 403, nil},
		{"nobody's repository", "/accept-retention", "", `{"repository_id":"bad","confirm":true}`, nil, 403, nil},
		{"nobody's repository to empty", "/empty-trash", "", `{"repository_id":"bad","confirm":true}`, nil, 401, nil},
		{"a malformed repository", "/remove-missing", "admin", `{"repository_id":"bad","confirm":true}`, nil, 400, nil},
		{"an unknown repository", "/empty-trash", "admin", fmt.Sprintf(`{"repository_id":%q,"confirm":true}`, repoID), storage.ErrRepositoryNotFound, 404, []string{"check-repository"}},
		{"a repository to delete permanently", "/delete-permanently", "admin", fmt.Sprintf(`{"repository_id":%q,"confirm":true}`, repoID), nil, 400, []string{"check-repository", "authorize"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			h, r, w := newPair(t)
			w.check = c.check
			rec := do(h, "POST", base+c.path, c.as, c.body)
			if rec.Code != c.status {
				t.Fatalf("%d %s", rec.Code, rec.Body)
			}
			if !slices.Equal(w.calls, c.calls) || len(r.calls) != 0 {
				t.Errorf("calls %v %v", w.calls, r.calls)
			}
		})
	}
}

// The old authorizeSelection loop: an Asset that fails its check before a
// malformed id answers its own refusal; the malformed id answers 400 only when
// everything before it passed.
func TestSelectedIdsAreCheckedInOrder(t *testing.T) {
	forbidden := problem.Refuse(problem.AboutForbidden, errors.New("not yours"))
	for _, c := range []struct {
		name   string
		ids    string
		refuse bool
		status int
	}{
		{"refused before the malformed id", fmt.Sprintf(`[%q,"bad"]`, a1), true, 403},
		{"the malformed id after the accepted ones", fmt.Sprintf(`[%q,"bad"]`, a1), false, 400},
		{"every id accepted", fmt.Sprintf(`[%q,%q]`, a1, a2), false, 200},
	} {
		t.Run(c.name, func(t *testing.T) {
			h, _, w := newPair(t)
			w.authorize = func(ids []id.ID) error {
				if !slices.Equal(ids[:1], []id.ID{a1}) {
					t.Errorf("authorized %v", ids)
				}
				if c.refuse {
					return forbidden
				}
				return nil
			}
			rec := do(h, "POST", base+"/remove-missing", "alice", `{"asset_ids":`+c.ids+`,"confirm":true}`)
			if rec.Code != c.status {
				t.Fatalf("%d %s", rec.Code, rec.Body)
			}
			if got := slices.Contains(w.calls, "remove-missing"); got != (c.status == 200) {
				t.Errorf("calls %v", w.calls)
			}
		})
	}
}

// The held Assets: a blank repository_id is none, and the scope is the
// caller's.
func TestTrashHoldsReadsTheCallersScope(t *testing.T) {
	h, r, _ := newPair(t)
	r.held = []id.ID{a1}
	rec := do(h, "GET", base+"/trash-holds?repository_id="+repo.String(), "alice", "")
	if rec.Code != 200 || r.repository != repo || r.scope != owner.Of(alice) {
		t.Fatalf("%d %s: repository %v scope %v", rec.Code, rec.Body, r.repository, r.scope)
	}
	var got AssetTrashHoldsDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.RetentionDays != 30 || got.Count != 1 || len(got.AssetIDs) != 1 || got.AssetIDs[0] != a1.String() {
		t.Errorf("body %s %v", rec.Body, err)
	}
	rec = do(h, "GET", base+"/trash-holds", "admin", "")
	if rec.Code != 200 || !r.repository.IsZero() {
		t.Fatalf("%d: repository %v", rec.Code, r.repository)
	}
}

// The availability is a message when available and the Asset Problem of the
// reason otherwise (legacy: lifecycle.go:96-118).
func TestAvailabilityAnswersTheAssetProblem(t *testing.T) {
	for _, c := range []struct {
		got    ops.Availability
		status int
		code   string
	}{
		{ops.Available, 200, ""},
		{ops.Offline, 409, string(problem.AssetOffline)},
		{ops.Trashed, 409, string(problem.AssetTrashed)},
		{ops.Missing, 409, string(problem.AssetMissing)},
	} {
		h, r, _ := newPair(t)
		r.availability = c.got
		rec := do(h, "GET", base+"/"+a1.String()+"/availability", "alice", "")
		if rec.Code != c.status {
			t.Errorf("%q: %d %s", c.got, rec.Code, rec.Body)
			continue
		}
		if c.code != "" && !strings.Contains(rec.Body.String(), c.code) {
			t.Errorf("%q: %s", c.got, rec.Body)
		}
	}
}

func refusal(t *testing.T, err error) problem.Refusal {
	t.Helper()
	var r problem.Refusal
	if !errors.As(err, &r) {
		t.Fatalf("not a refusal: %v", err)
	}
	return r
}

// legacy: trashFailure. A refused move is the typed Problem of its reason; a
// changed file or a refused move is repository/conflict with its conflict type
// and the actions the Web may offer.
func TestFailMapsEachRejectionToItsProblem(t *testing.T) {
	rid := id.Nth(9)
	for _, c := range []struct {
		reason  string
		code    problem.Code
		actions []string
	}{
		{trash.ReasonRepositoryOffline, problem.AssetOffline, nil},
		{trash.ReasonAssetMissing, problem.AssetMissing, nil},
		{trash.ReasonTrashFileMissing, problem.AssetMissing, nil},
		{trash.ReasonFileChanged, problem.RepositoryConflict, []string{"rescan"}},
		{trash.ReasonNotTrashed, problem.RepositoryConflict, []string{}},
		{trash.ReasonMoveFailed, problem.RepositoryConflict, []string{}},
	} {
		got := refusal(t, fail(&trash.Rejection{Reason: c.reason, Repository: rid, Path: "d/a.jpg", Cause: errors.New("x")}))
		if got.Code != c.code {
			t.Errorf("%s: code %s", c.reason, got.Code)
		}
		if c.code == problem.RepositoryConflict {
			if got.ConflictType == nil || *got.ConflictType != c.reason || got.RepositoryID != rid.String() || !slices.Equal(got.Actions, c.actions) {
				t.Errorf("%s: %+v", c.reason, got)
			}
		}
	}
}

// A Repository a storage command holds is busy, not offline; so is a claim
// another action holds, a running journal, a refused handle and a stopping
// server.
func TestFailAnswersBusyWhereTheRepositoryIsBusy(t *testing.T) {
	for name, err := range map[string]error{
		"a claim":      fmt.Errorf("%w: another Trash action holds entry:1", storage.ErrRepositoryBusy),
		"stopping":     ops.ErrStopped,
		"a journal":    fmt.Errorf("%w: entry 1", trash.ErrJournalRunning),
		"a handle":     repofs.ErrBusy,
		"a generation": repofs.ErrStopped,
		"a maintained repository": &trash.Rejection{Reason: trash.ReasonRepositoryOffline,
			Cause: fmt.Errorf("%w: reachability is maintenance", storage.ErrRepositoryBusy)},
	} {
		if got := refusal(t, fail(err)); got.Code != problem.RepositoryBusy {
			t.Errorf("%s: %s", name, got.Code)
		}
	}
	plain := errors.New("boom")
	if !errors.Is(fail(plain), plain) {
		t.Error("an error that is no refusal stays the plain error")
	}
	if fail(nil) != nil {
		t.Error("nil is nil")
	}
	already := problem.Refuse(problem.AboutNotFound, errors.New("x"))
	if got := refusal(t, fail(fmt.Errorf("wrapped: %w", already))); got.Code != problem.AboutNotFound {
		t.Errorf("a refusal passes: %s", got.Code)
	}
}

// INV-08, the body half: the first failure wins, in the old order.
func TestSelectionFailuresAreTheOldStatuses(t *testing.T) {
	admin := trash.Caller{User: 1, Signed: true, Admin: true}
	user := trash.Caller{User: 2, Signed: true}
	rid := id.Nth(3)
	for _, c := range []struct {
		name string
		who  trash.Caller
		sel  trash.Selection
		code problem.Code
	}{
		{"no confirm", admin, trash.Selection{Assets: []id.ID{{}}}, problem.AboutBadRequest},
		{"no target", admin, trash.Selection{Confirm: true}, problem.AboutBadRequest},
		{"both", admin, trash.Selection{Confirm: true, Assets: []id.ID{{}}, HasRepository: true}, problem.AboutBadRequest},
		{"empty with a selection", admin, trash.Selection{Confirm: true, Empty: true, Assets: []id.ID{{}}}, problem.AboutBadRequest},
		{"a user's repository", user, trash.Selection{Confirm: true, HasRepository: true, Repository: rid}, problem.AboutForbidden},
		{"nobody's repository", trash.Caller{}, trash.Selection{Confirm: true, HasRepository: true}, problem.AboutForbidden},
	} {
		err := trash.AuthorizeSelection(c.who, c.sel)
		if err == nil {
			t.Errorf("%s: accepted", c.name)
			continue
		}
		if got := refusal(t, selectionFailure(err)); got.Code != c.code {
			t.Errorf("%s: %s", c.name, got.Code)
		}
	}
	if err := trash.AuthorizeSelection(admin, trash.Selection{Confirm: true, Empty: true}); err != nil {
		t.Errorf("an empty trash names nothing: %v", err)
	}
	got := refusal(t, selectionFailure(trash.ErrAdminRequired))
	if got.Cause == nil || got.Cause.Error() != trash.AdminRequiredMessage {
		t.Errorf("the 403 text: %v", got.Cause)
	}
}

// The scope of a Repository-wide action takes the signed-in caller, never the
// Call (amendment 567): an administrator (B4) empties every owner's trash, a
// user their own; the held Assets are read in the same scope.
func TestScopeOfIsTheOldOwnerScope(t *testing.T) {
	admin := httpapi.Principal{User: 1, Admin: true}
	if sc := scopeOf(admin); sc != owner.Everyone() {
		t.Errorf("administrator: %v", sc)
	}
	if sc := readScopeOf(admin); sc != owner.Everyone() {
		t.Errorf("administrator's holds: %v", sc)
	}
	user := httpapi.Principal{User: 7}
	if sc := scopeOf(user); sc != owner.Of(7) {
		t.Errorf("user: %v", sc)
	}
	if sc := readScopeOf(user); sc != owner.Of(7) {
		t.Errorf("user's holds: %v", sc)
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

// Amendment 567 (B1 fixed): empty-trash and trash-holds need a signed-in
// caller. No header and a token the verifier refuses ("Bearer junk") are
// anonymous on these OptionalUser routes and answer 401
// auth/authentication-required as the handler's first statement: before the
// body's checks, the parameter's parsing or any call, so nothing is purged and
// nothing is read. A body huma refuses (no `confirm: true`) keeps its 400.
func TestEmptyTrashAndTrashHoldsNeedACaller(t *testing.T) {
	for _, as := range []string{"", "junk"} {
		for _, body := range []string{
			`{"confirm":true}`,
			fmt.Sprintf(`{"repository_id":%q,"confirm":true}`, repo),
			`{"repository_id":"bad","confirm":true}`,
			fmt.Sprintf(`{"asset_ids":[%q],"confirm":true}`, a1),
		} {
			h, r, w := newPair(t)
			authRequired(t, fmt.Sprintf("empty-trash %s as %q", body, as), do(h, "POST", base+"/empty-trash", as, body))
			if len(w.calls) != 0 || len(r.calls) != 0 {
				t.Errorf("empty-trash %s as %q reached %v %v", body, as, w.calls, r.calls)
			}
		}
		for _, query := range []string{"", "?repository_id=" + repo.String(), "?repository_id="} {
			h, r, w := newPair(t)
			authRequired(t, fmt.Sprintf("trash-holds%s as %q", query, as), do(h, "GET", base+"/trash-holds"+query, as, ""))
			if len(r.calls) != 0 || len(w.calls) != 0 {
				t.Errorf("trash-holds%s as %q reached %v %v", query, as, r.calls, w.calls)
			}
		}
	}
	for _, body := range []string{`{}`, `{"confirm":false}`, fmt.Sprintf(`{"asset_ids":[%q]}`, a1)} {
		h, r, w := newPair(t)
		if rec := do(h, "POST", base+"/empty-trash", "", body); rec.Code != nethttp.StatusBadRequest {
			t.Errorf("anonymous empty-trash %s: %d %s", body, rec.Code, rec.Body)
		}
		if len(w.calls) != 0 || len(r.calls) != 0 {
			t.Errorf("anonymous empty-trash %s reached %v %v", body, w.calls, r.calls)
		}
	}
	// A repository_id huma refuses keeps its 400 too.
	h, r, _ := newPair(t)
	if rec := do(h, "GET", base+"/trash-holds?repository_id=nope", "", ""); rec.Code != nethttp.StatusBadRequest || len(r.calls) != 0 {
		t.Errorf("anonymous trash-holds of a malformed id: %d %s, reads %v", rec.Code, rec.Body, r.calls)
	}
}

// Amendment 567: a signed-in caller empties and lists in their own scope, an
// administrator in every owner's (B4).
func TestEmptyTrashAndTrashHoldsReadTheCallersScope(t *testing.T) {
	for as, want := range map[string]owner.Scope{"alice": owner.Of(alice), "admin": owner.Everyone()} {
		h, r, w := newPair(t)
		if rec := do(h, "POST", base+"/empty-trash", as, `{"confirm":true}`); rec.Code != 200 {
			t.Fatalf("empty-trash as %q: %d %s", as, rec.Code, rec.Body)
		}
		if !slices.Equal(w.calls, []string{"authorize", "empty-trash"}) || w.scope != want || !w.repository.IsZero() {
			t.Errorf("empty-trash as %q: calls %v scope %v (want %v) repository %v", as, w.calls, w.scope, want, w.repository)
		}
		if rec := do(h, "GET", base+"/trash-holds", as, ""); rec.Code != 200 || r.scope != want {
			t.Errorf("trash-holds as %q: %d scope %v (want %v)", as, rec.Code, r.scope, want)
		}
	}
}

// remove-missing and accept-retention keep the recorded order (amendment 567):
// the body's checks refuse nobody first, 401 for a selection (the Asset's own
// check) and 403 for a Repository (an administrator's), and nothing is purged
// (trash-validation-refusals "anonymous: remove-missing", "anonymous:
// accept-retention of a repository").
func TestAnonymousSelectionsKeepTheirRecordedRefusals(t *testing.T) {
	selection := fmt.Sprintf(`{"asset_ids":[%q],"confirm":true}`, a1)
	repository := fmt.Sprintf(`{"repository_id":%q,"confirm":true}`, repo)
	for _, c := range []struct {
		path, body string
		status     int
		code       string
		calls      []string
	}{
		{"/remove-missing", selection, 401, "https://lumilio.org/problems/auth/authentication-required", []string{"authorize"}},
		{"/accept-retention", selection, 401, "https://lumilio.org/problems/auth/authentication-required", []string{"authorize"}},
		{"/remove-missing", repository, 403, "about:blank", nil},
		{"/accept-retention", repository, 403, "about:blank", nil},
	} {
		for _, as := range []string{"", "junk"} {
			h, r, w := newPair(t)
			// The Asset's own check, as trash/ops answers it for nobody
			// (asset.Authorize).
			w.authorize = func([]id.ID) error {
				if w.who.Signed {
					return nil
				}
				return problem.Refuse(problem.AuthAuthenticationRequired, errors.New("authentication required"))
			}
			rec := do(h, "POST", base+c.path, as, c.body)
			var got map[string]any
			_ = json.Unmarshal(rec.Body.Bytes(), &got)
			if rec.Code != c.status || got["type"] != c.code {
				t.Errorf("%s %s as %q: %d %s", c.path, c.body, as, rec.Code, rec.Body)
			}
			if !slices.Equal(w.calls, c.calls) || len(r.calls) != 0 {
				t.Errorf("%s %s as %q: calls %v %v", c.path, c.body, as, w.calls, r.calls)
			}
		}
	}
	// A signed-in caller passes the same checks and acts in scopeOf(p).
	for as, want := range map[string]owner.Scope{"alice": owner.Of(alice), "admin": owner.Everyone()} {
		for _, path := range []string{"/remove-missing", "/accept-retention"} {
			h, _, w := newPair(t)
			if rec := do(h, "POST", base+path, as, selection); rec.Code != 200 || w.scope != want {
				t.Errorf("%s as %q: %d %s scope %v (want %v)", path, as, rec.Code, rec.Body, w.scope, want)
			}
		}
	}
}

// INV-73: a list field is [], never null.
func TestEmptyListsEncodeAsArrays(t *testing.T) {
	for name, v := range map[string]any{
		"result":  purgeDTO(ops.PurgeResult{}).Body,
		"restore": restoreDTO(ops.RestoreResult{}).Body,
		"holds":   AssetTrashHoldsDTO{},
		"impact":  AssetDeleteImpactDTO{},
	} {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		for k, f := range m {
			if f == nil {
				t.Errorf("%s: %s is null", name, k)
			}
		}
	}
	b, _ := json.Marshal(restoreDTO(ops.RestoreResult{Files: 2, Renamed: []ops.Renamed{{Asset: id.Nth(1), Original: "a.jpg", Restored: "a (restored).jpg"}}}).Body)
	var got AssetLifecycleResultDTO
	if err := json.Unmarshal(b, &got); err != nil || got.Files != 2 || len(got.Renamed) != 1 || got.Renamed[0].RestoredPath != "a (restored).jpg" {
		t.Errorf("restore DTO: %s %v", b, err)
	}
}
