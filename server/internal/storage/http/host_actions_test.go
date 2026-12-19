package http

import (
	"errors"
	"fmt"
	nethttp "net/http"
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
	"lumilio.dev/server/internal/kernel/table"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/ops"
	"lumilio.dev/server/internal/storage/policy"
	"lumilio.dev/server/internal/storage/store"
)

type fakeHostReads struct {
	native  bool
	list    []storage.HostAction
	got     storage.HostAction
	err     error
	user    int64
	readers []*catalog.Reader
	calls   []string
}

func (f *fakeHostReads) Capability() bool {
	f.calls = append(f.calls, "capability")
	return f.native
}
func (f *fakeHostReads) ForActor(r *catalog.Reader, _ wait.Deadline, u int64) ([]storage.HostAction, error) {
	f.user, f.readers, f.calls = u, append(f.readers, r), append(f.calls, "list")
	return f.list, f.err
}
func (f *fakeHostReads) Get(r *catalog.Reader, _ wait.Deadline, _ string, u int64) (storage.HostAction, error) {
	f.user, f.readers, f.calls = u, append(f.readers, r), append(f.calls, "get")
	return f.got, f.err
}

type fakeHostWrites struct {
	create   storage.HostActionCreate
	created  store.Created
	createEr error
	resolved storage.HostAction
	resEr    error
	cancel   storage.HostAction
	cancelEr error
	resolve  string
	acked    []string
	id       string
	by       storage.HostCaller
	calls    []string
}

func (f *fakeHostWrites) Create(_ wait.Deadline, in storage.HostActionCreate) (store.Created, error) {
	f.create, f.calls = in, append(f.calls, "create")
	return f.created, f.createEr
}
func (f *fakeHostWrites) Resolve(_ wait.Deadline, aid string, by storage.HostCaller, r string, a []string) (storage.HostAction, error) {
	f.id, f.by, f.resolve, f.acked, f.calls = aid, by, r, a, append(f.calls, "resolve")
	return f.resolved, f.resEr
}
func (f *fakeHostWrites) Cancel(_ wait.Deadline, aid string, by storage.HostCaller) (storage.HostAction, error) {
	f.id, f.by, f.calls = aid, by, append(f.calls, "cancel")
	return f.cancel, f.cancelEr
}

// hostReader stands for the reader a Read operation's scope carries.
var hostReader = &catalog.Reader{}

func hostHandler(t *testing.T, r HostReads, w HostWrites) nethttp.Handler {
	t.Helper()
	h, err := httpapi.Bind(httpapi.Config{
		Registrations: []httpapi.Registration{func(a *httpapi.API) { RegisterHostActions(a, r, w) }},
		Deps: httpapi.GateDeps{
			Ready: func(wait.Deadline) (bool, error) { return true, nil },
			Authenticate: func(_ wait.Deadline, token string) (httpapi.Principal, error) {
				switch token {
				case "admin":
					return httpapi.Principal{User: admin, Admin: true}, nil
				case "admin2":
					return httpapi.Principal{User: 9, Admin: true}, nil
				case "alice":
					return httpapi.Principal{User: alice}, nil
				}
				return httpapi.Principal{}, errors.New("bad token")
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
		Reader: hostReader, Clock: clock.NewFake(now), IDs: &id.Sequence{},
	})
	if err != nil {
		t.Fatalf("bind: %v", err)
	}
	return h
}

var taskID = id.Nth(41).String()

func task(status storage.HostActionState) storage.HostAction {
	uid := int64(admin)
	return storage.HostAction{
		ActionID: taskID, RequestID: "req-1", Kind: storage.HostActionOpenRepository, Actor: "web:user:1", ActorUserID: &uid,
		Summary: storage.HostActionSummary{Name: "External", Purpose: "open"}, Nonce: "secret-nonce", SelectedPath: "/secret/path",
		State: status, Status: status.Status(), ExpiresAt: now.Add(time.Hour), CreatedAt: now, UpdatedAt: now,
	}
}

// The six operations document themselves as the contract does (DESIGN 9.1,
// amendment 483).
func TestHostActionFragmentIsTheContracts(t *testing.T) {
	httpapitest.Fragment(t, func(a *httpapi.API) { RegisterHostActions(a, &fakeHostReads{}, &fakeHostWrites{}) })
}

// The six operations in the old order, each GET a Read and each POST a Write,
// read from the binding huma keeps (DESIGN 9.3).
func TestHostActionOperationsAreTheContractsSixInTheOldOrder(t *testing.T) {
	api := httpapi.NewSpecAPI()
	RegisterHostActions(api, &fakeHostReads{}, &fakeHostWrites{})
	if err := api.Err(); err != nil {
		t.Fatal(err)
	}
	const base = "/api/v1/storage/native-"
	want := []string{
		"GET " + base + "capability", "GET " + base + "tasks", "POST " + base + "tasks", "GET " + base + "tasks/{id}",
		"POST " + base + "tasks/{id}/resolve", "POST " + base + "tasks/{id}/cancel",
	}
	if got := api.Operations(); !slices.Equal(got, want) {
		t.Errorf("operations = %v, want %v", got, want)
	}
	for path, item := range api.OpenAPI().Paths {
		for method, op := range map[string]*huma.Operation{nethttp.MethodGet: item.Get, nethttp.MethodPost: item.Post} {
			if op == nil {
				continue
			}
			want := httpapi.Write
			if method == nethttp.MethodGet {
				want = httpapi.Read
			}
			if got := hostAccess(t, op); got != want {
				t.Errorf("%s %s: access %d, want %d", method, path, got, want)
			}
		}
	}
}

// hostAccess is the Access httpapi.Register gave op: the access field of the
// binding it keeps in the operation's metadata for the adapter.
func hostAccess(t *testing.T, op *huma.Operation) httpapi.Access {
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

// Every operation is sent past its gate: each GET reads on the request's
// reader; each POST reaches the write value, which takes no reader (DESIGN 9.3).
func TestEveryHostReadIsOnTheRequestsReader(t *testing.T) {
	routes := []struct{ method, path, body, call string }{
		{"GET", "/api/v1/storage/native-capability", "", "capability"},
		{"GET", "/api/v1/storage/native-tasks", "", "list"},
		{"GET", "/api/v1/storage/native-tasks/" + taskID, "", "get"},
		{"POST", "/api/v1/storage/native-tasks", `{"kind":"open_repository"}`, "create"},
		{"POST", "/api/v1/storage/native-tasks/" + taskID + "/resolve", `{"resolution":"confirm_risk"}`, "resolve"},
		{"POST", "/api/v1/storage/native-tasks/" + taskID + "/cancel", "", "cancel"},
	}
	for _, r := range routes {
		rd, wr := &fakeHostReads{got: task(storage.HostActionPending)}, &fakeHostWrites{}
		rec := do(hostHandler(t, rd, wr), r.method, r.path, "admin", r.body)
		calls := append(rd.calls, wr.calls...)
		if rec.Code != 200 || len(calls) != 1 || calls[0] != r.call {
			t.Errorf("%s %s: %d %v %s", r.method, r.path, rec.Code, calls, rec.Body)
			continue
		}
		for _, got := range rd.readers {
			if got != hostReader {
				t.Errorf("%s %s read on %p, want the request's reader", r.method, r.path, got)
			}
		}
	}
}

func TestHostActionRoutesAreForAdministrators(t *testing.T) {
	for _, c := range [][2]string{{"GET", "/native-capability"}, {"GET", "/native-tasks"}, {"POST", "/native-tasks"}, {"GET", "/native-tasks/" + taskID},
		{"POST", "/native-tasks/" + taskID + "/cancel"}, {"POST", "/native-tasks/" + taskID + "/resolve"}} {
		for who, want := range map[string]int{"": 401, "alice": 403} {
			rd, wr := &fakeHostReads{}, &fakeHostWrites{}
			if rec := do(hostHandler(t, rd, wr), c[0], "/api/v1/storage"+c[1], who, ""); rec.Code != want || len(rd.calls)+len(wr.calls) != 0 {
				t.Errorf("%s %s as %q: %d %v %v", c[0], c[1], who, rec.Code, rd.calls, wr.calls)
			}
		}
	}
}

func TestCapabilityAnswersTheReadValue(t *testing.T) {
	for _, native := range []bool{false, true} {
		rec := do(hostHandler(t, &fakeHostReads{native: native}, &fakeHostWrites{}), "GET", "/api/v1/storage/native-capability", "admin", "")
		if got := decode[NativeHostCapabilityDTO](t, rec); rec.Code != 200 || got.Available != native {
			t.Fatalf("%d %+v", rec.Code, got)
		}
	}
}

func TestListIsTheAdministratorsOwnAndAnArray(t *testing.T) {
	r := &fakeHostReads{}
	rec := do(hostHandler(t, r, &fakeHostWrites{}), "GET", "/api/v1/storage/native-tasks", "admin", "")
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != "[]" || r.user != int64(admin) {
		t.Fatalf("%d %q as %d", rec.Code, rec.Body, r.user)
	}
	r.list = []storage.HostAction{task(storage.HostActionPending)}
	rec = do(hostHandler(t, r, &fakeHostWrites{}), "GET", "/api/v1/storage/native-tasks", "admin", "")
	got := decode[[]HostActionDTO](t, rec)
	if len(got) != 1 || got[0].ID != taskID || got[0].Status != "pending" || got[0].Actor != "web:user:1" || got[0].Name != "External" {
		t.Fatalf("%+v", got)
	}
	for _, secret := range []string{"secret-nonce", "/secret/path", "nonce", "selected"} {
		if strings.Contains(rec.Body.String(), secret) {
			t.Errorf("the answer carries %q: %s", secret, rec.Body)
		}
	}
}

func TestCreateWithoutANativeHostIsAConflict(t *testing.T) {
	w := &fakeHostWrites{createEr: ops.ErrNativeHostUnavailable}
	h := hostHandler(t, &fakeHostReads{}, w)
	rec := do(h, "POST", "/api/v1/storage/native-tasks", "admin", `{"kind":"open_repository"}`)
	if rec.Code != nethttp.StatusConflict || rec.Header().Get("Idempotency-Key") != "" {
		t.Fatalf("%d %s %v", rec.Code, rec.Body, rec.Header())
	}
	// The router refuses what the contract does: a missing or unknown kind.
	for _, body := range []string{`{}`, `{"kind":"zzz"}`} {
		if rec := do(h, "POST", "/api/v1/storage/native-tasks", "admin", body); rec.Code != nethttp.StatusBadRequest {
			t.Errorf("%s: %d", body, rec.Code)
		}
	}
}

func TestCreateAnswersTheTaskUnderItsKey(t *testing.T) {
	w := &fakeHostWrites{created: store.Created{Action: task(storage.HostActionPending)}}
	h := hostHandler(t, &fakeHostReads{}, w)
	rec := do(h, "POST", "/api/v1/storage/native-tasks", "admin",
		`{"kind":"authorize_storage_location","session_id":" s ","name":" N ","purpose":"P","storage_location_id":"x","expected_version":3,"expires_in_seconds":60}`,
		"Idempotency-Key", "key-1")
	if rec.Code != 200 || rec.Header().Get("Idempotency-Key") != "key-1" {
		t.Fatalf("%d %s %v", rec.Code, rec.Body, rec.Header())
	}
	in := w.create
	if in.RequestID != "key-1" || in.Kind != storage.HostActionAuthorizeStorageLocation || in.Actor != "web:user:1" || in.ActorUserID == nil || *in.ActorUserID != 1 ||
		in.SessionID != "s" || in.Summary.Name != "N" || in.ExpectedVersion != 3 || in.TTL != time.Minute {
		t.Fatalf("%+v", in)
	}
	for err, want := range map[error]int{storage.ErrHostActionConflict: 409, storage.ErrHostActionInvalid: 400, errors.New("x"): 400} {
		w.createEr = err
		rec := do(h, "POST", "/api/v1/storage/native-tasks", "admin", `{"kind":"open_repository"}`, "Idempotency-Key", "key-2")
		if rec.Code != want || rec.Header().Get("Idempotency-Key") != "key-2" {
			t.Errorf("%v: %d %v", err, rec.Code, rec.Header())
		}
	}
}

func TestGetOwnershipAndMissingTasks(t *testing.T) {
	r := &fakeHostReads{got: task(storage.HostActionRunning)}
	h := hostHandler(t, r, &fakeHostWrites{})
	if rec := do(h, "GET", "/api/v1/storage/native-tasks/"+taskID, "admin", ""); rec.Code != 200 || decode[HostActionDTO](t, rec).Status != "running" {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	for err, want := range map[error]int{ops.ErrHostActionNotOwned: 403, storage.ErrHostActionNotFound: 404, errors.New("x"): 400} {
		r.err = err
		if rec := do(h, "GET", "/api/v1/storage/native-tasks/"+taskID, "admin", ""); rec.Code != want {
			t.Errorf("%v: %d", err, rec.Code)
		}
	}
	if rec := do(h, "GET", "/api/v1/storage/native-tasks/zzz", "admin", ""); rec.Code != 400 {
		t.Errorf("not a uuid: %d", rec.Code)
	}
}

// storeRefusal is a refusal as the store answers it: the sentinel joined with
// the cell's refusal (storage.StepRefusal, StepAbsent).
func storeRefusal(sentinel error) error {
	return fmt.Errorf("%w: %w", sentinel, &table.Refusal{Machine: "host-action", State: "pending", Event: "E", Reason: "refused"})
}

// The resolve raises its event as the calling administrator; the store's
// refusals of the read are the old ownership failures (a missing task 404,
// another's 403), mapped before the decision's own (amendment 534).
func TestResolveRaisesTheEventAsTheAdministratorAndMapsTheRefusals(t *testing.T) {
	w := &fakeHostWrites{resolved: task(storage.HostActionRunning)}
	h := hostHandler(t, &fakeHostReads{}, w)
	path := "/api/v1/storage/native-tasks/" + taskID + "/resolve"
	rec := do(h, "POST", path, "admin2", `{"resolution":"confirm_risk","acknowledged_risks":["removable_storage"]}`)
	if rec.Code != 200 || w.id != taskID || w.by != storage.AdminCaller(9) || w.resolve != "confirm_risk" || len(w.acked) != 1 {
		t.Fatalf("%d %s: %q by %+v %q %v", rec.Code, rec.Body, w.id, w.by, w.resolve, w.acked)
	}
	for _, body := range []string{`{"resolution":"zzz"}`, `{"resolution":""}`, `{}`} {
		w.calls = nil
		if rec := do(h, "POST", path, "admin", body); rec.Code != 400 || len(w.calls) != 0 {
			t.Errorf("%s: %d %v", body, rec.Code, w.calls)
		}
	}
	w.calls = nil
	if rec := do(h, "POST", "/api/v1/storage/native-tasks/zzz/resolve", "admin", `{"resolution":"confirm_risk"}`); rec.Code != 400 || len(w.calls) != 0 {
		t.Errorf("not a uuid: %d %v", rec.Code, w.calls)
	}
	cases := []struct {
		err  error
		code int
		typ  string
	}{
		{storeRefusal(storage.ErrHostActionNotFound), 404, ""},
		{storeRefusal(storage.ErrHostActionNotOwned), 403, ""},
		{&storage.RiskConfirmationError{Risks: []string{"removable_storage"}}, 409, "storage/confirmation-required"},
		{&policy.Refusal{Stage: "assessment_stale", Problem: "storage/assessment-stale"}, 409, "storage/assessment-stale"},
		{storeRefusal(storage.ErrHostActionDecisionNeeded), 409, ""},
		{storage.ErrHostActionNotPending, 409, ""},
		{fmt.Errorf("%w: ", ops.ErrStorageLocationOriginalOnline), 409, "storage/original-online"},
		{&policy.Refusal{Stage: "storage_support", Problem: "storage/action-unavailable"}, 500, "storage/host-action-failed"},
		{storeRefusal(storage.ErrHostActionResolution), 500, "storage/host-action-failed"},
	}
	for _, c := range cases {
		w.resEr = c.err
		rec := do(h, "POST", path, "admin", `{"resolution":"update_location"}`)
		if rec.Code != c.code || (c.typ != "" && !strings.Contains(rec.Body.String(), c.typ)) {
			t.Errorf("%v: %d %s", c.err, rec.Code, rec.Body)
		}
	}
}

// The cancel raises its event as the calling administrator; a missing task is
// 404 and another's 403 (the store's refusals of the read), one no longer
// pending 409, anything else 400 (legacy hostactions.go:167-181).
func TestCancelRaisesTheEventAsTheAdministratorAndMapsTheRefusals(t *testing.T) {
	w := &fakeHostWrites{cancel: task(storage.HostActionCancelled)}
	h := hostHandler(t, &fakeHostReads{}, w)
	path := "/api/v1/storage/native-tasks/" + taskID + "/cancel"
	rec := do(h, "POST", path, "admin", "")
	if rec.Code != 200 || decode[HostActionDTO](t, rec).Status != "cancelled" || w.id != taskID || w.by != storage.AdminCaller(int64(admin)) {
		t.Fatalf("%d %s by %+v", rec.Code, rec.Body, w.by)
	}
	for err, want := range map[error]int{
		storeRefusal(storage.ErrHostActionNotPending): 409, storeRefusal(storage.ErrHostActionNotFound): 404,
		storeRefusal(storage.ErrHostActionNotOwned): 403, errors.New("x"): 400,
	} {
		w.cancelEr = err
		if rec := do(h, "POST", path, "admin", ""); rec.Code != want {
			t.Errorf("%v: %d", err, rec.Code)
		}
	}
	w.calls = nil
	if rec := do(h, "POST", "/api/v1/storage/native-tasks/zzz/cancel", "admin", ""); rec.Code != 400 || len(w.calls) != 0 {
		t.Errorf("not a uuid: %d %v", rec.Code, w.calls)
	}
}

func TestTheTaskDTOProjectsResultConflictAndProblems(t *testing.T) {
	failed := task(storage.HostActionFailed)
	failed.ErrorCode = "storage/action-unavailable"
	failed.Result = &storage.HostActionResult{Refusal: &storage.HostActionRefusal{Action: "reconnect", Blockers: []string{"original_available"}}}
	d := hostActionDTO(failed)
	if d.Status != "failed" || d.Problem == nil || !strings.HasSuffix(d.Problem.Type, "/storage/action-unavailable") || !d.Problem.Retryable ||
		d.Refusal == nil || d.Refusal.Action != "reconnect" || len(d.Refusal.Blockers) != 1 {
		t.Fatalf("%+v", d)
	}
	other := task(storage.HostActionFailed)
	other.ErrorCode = "open_repository_failed"
	if d := hostActionDTO(other); d.Problem == nil || !strings.HasSuffix(d.Problem.Type, "/storage/host-action-failed") {
		t.Fatalf("a code that names no Problem is the generic failure: %+v", d.Problem)
	}
	expired := task(storage.HostActionExpired)
	if d := hostActionDTO(expired); d.Status != "expired" || d.Problem == nil || !strings.HasSuffix(d.Problem.Type, "/storage/host-action-expired") {
		t.Fatalf("%+v", d)
	}
	deciding := task(storage.HostActionNeedsDecisionIdentity)
	deciding.Result = &storage.HostActionResult{Conflict: &storage.HostActionConflict{
		Type: "repository_identity", RepositoryID: "r", RegisteredPath: "/secret", Actions: []string{"relocate", "copy"}, Fingerprint: "fp",
	}}
	d = hostActionDTO(deciding)
	if d.Status != "needs_decision" || d.Result == nil || d.Result.Conflict == nil || len(d.Result.Conflict.AllowedResolutions) != 2 ||
		d.Result.Conflict.AllowedResolutions[0] != "update_location" || d.Result.Conflict.AllowedResolutions[1] != "add_separate" {
		t.Fatalf("%+v", d)
	}
}
