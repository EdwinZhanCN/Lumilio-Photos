package http

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/ops"
	"lumilio.dev/server/internal/storage/policy"
	"lumilio.dev/server/internal/storage/store"
)

var now = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

// fakeAPI scripts what the operations answer and records what a route asked.
type fakeAPI struct {
	renamed ops.Renamed
	receipt ops.Receipt
	err     error

	filter   store.Filter
	req      ops.Request
	gotID    id.ID
	gotName  string
	gotRead  []*catalog.Reader
	redacted []bool
	view     ops.View
	records  []storage.AuditRecord

	intent     policy.Intent
	assessed   ops.Assessed
	spec       ops.CreateSpec
	created    ops.Created
	consent    ops.Consent
	resolution string
	registered ops.Registered
	inventory  ops.Inventory
	item       ops.RecoveryItem
	content    string
}

func (f *fakeAPI) Targets(r *catalog.Reader, _ wait.Deadline) ([]ops.Target, error) {
	f.gotRead = append(f.gotRead, r)
	return []ops.Target{{ID: id.Nth(1), Name: "Primary", Role: storage.RolePrimary, Read: storage.Decision{Allowed: true}, Upload: storage.Decision{Reasons: []storage.Reason{storage.ReasonOffline}}}}, f.err
}
func (f *fakeAPI) View(*catalog.Reader, wait.Deadline) (ops.View, error) { return f.view, f.err }
func (f *fakeAPI) Audit(_ *catalog.Reader, _ wait.Deadline, fl store.Filter) ([]storage.AuditRecord, error) {
	f.filter = fl
	return f.records, f.err
}
func (f *fakeAPI) Candidates(*catalog.Reader, wait.Deadline) ([]ops.Candidate, error) {
	return []ops.Candidate{{DirectoryName: "x", Class: storage.CandidateEmptyWritable, CanCreate: true}}, f.err
}
func (f *fakeAPI) Diagnostics(_ *catalog.Reader, _ wait.Deadline, redact bool) ([]ops.Diagnostic, error) {
	f.redacted = append(f.redacted, redact)
	return nil, f.err
}
func (f *fakeAPI) LocationDetachImpact(_ *catalog.Reader, _ wait.Deadline, lid id.ID) (ops.LocationImpact, error) {
	f.gotID = lid
	return ops.LocationImpact{Location: storage.Location{ID: lid, Name: "Archive", Kind: storage.LocationKindExternal}, CanRemove: true, FilesPreserved: true}, f.err
}
func (f *fakeAPI) RepositoryDetachImpact(_ *catalog.Reader, _ wait.Deadline, rid id.ID) (ops.RepositoryImpact, error) {
	f.gotID = rid
	return ops.RepositoryImpact{}, f.err
}
func (f *fakeAPI) DetachLocation(_ wait.Deadline, req ops.Request, lid id.ID) error {
	f.req, f.gotID = req, lid
	return f.err
}
func (f *fakeAPI) DetachRepository(_ wait.Deadline, req ops.Request, rid id.ID, name string) (ops.Receipt, error) {
	f.req, f.gotID, f.gotName = req, rid, name
	return f.receipt, f.err
}
func (f *fakeAPI) Rename(_ wait.Deadline, req ops.Request, rid id.ID, name string) (ops.Renamed, error) {
	f.req, f.gotID, f.gotName = req, rid, name
	return f.renamed, f.err
}
func (f *fakeAPI) Now() time.Time { return now }

func (f *fakeAPI) Assess(_ wait.Deadline, intent policy.Intent, lid id.ID, dir string) (ops.Assessed, error) {
	f.intent, f.gotID, f.gotName = intent, lid, dir
	return f.assessed, f.err
}
func (f *fakeAPI) CreateRepository(_ wait.Deadline, req ops.Request, spec ops.CreateSpec) (ops.Created, error) {
	f.req, f.spec = req, spec
	return f.created, f.err
}
func (f *fakeAPI) OpenCandidate(_ wait.Deadline, req ops.Request, dir string, c ops.Consent) (ops.Registered, error) {
	f.req, f.gotName, f.consent = req, dir, c
	return f.registered, f.err
}
func (f *fakeAPI) ResolveCandidate(_ wait.Deadline, req ops.Request, dir, resolution string, c ops.Consent) (ops.Registered, error) {
	f.req, f.gotName, f.resolution, f.consent = req, dir, resolution, c
	return f.registered, f.err
}
func (f *fakeAPI) Inventory(_ wait.Deadline, rid id.ID) (ops.Inventory, error) {
	f.gotID = rid
	return f.inventory, f.err
}
func (f *fakeAPI) ExportItem(_ wait.Deadline, rid id.ID, item string, begin func(ops.RecoveryItem) (io.Writer, error)) error {
	f.gotID, f.gotName = rid, item
	if f.err != nil {
		return f.err
	}
	w, err := begin(f.item)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, strings.NewReader(f.content))
	return err
}
func (f *fakeAPI) DeleteItem(_ wait.Deadline, req ops.Request, rid id.ID, item string) (ops.RecoveryItem, error) {
	f.req, f.gotID, f.gotName = req, rid, item
	return f.item, f.err
}

const admin, alice = owner.UserID(1), owner.UserID(2)

func newHandler(t *testing.T, api *fakeAPI) nethttp.Handler {
	t.Helper()
	tokens := map[string]httpapi.Principal{"admin": {User: admin, Admin: true}, "alice": {User: alice}}
	h, err := httpapi.Bind(httpapi.Config{
		Registrations: []httpapi.Registration{func(a *httpapi.API) { Register(a, api, api) }},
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
		Clock: clock.NewFake(now), IDs: &id.Sequence{},
	})
	if err != nil {
		t.Fatalf("bind: %v", err)
	}
	return h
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

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("body %q: %v", rec.Body.String(), err)
	}
	return v
}

var rid = id.Nth(7)

// The eighteen operations document themselves as the contract does (DESIGN
// 9.1, amendment 483).
func TestFragmentIsTheContracts(t *testing.T) {
	httpapitest.Fragment(t, func(a *httpapi.API) { Register(a, &fakeAPI{}, &fakeAPI{}) })
}

func TestTargetsAreForEverySignedInUser(t *testing.T) {
	api := &fakeAPI{}
	rec := do(newHandler(t, api), "GET", "/api/v1/storage/targets", "alice", "")
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	got := decode[StorageTargetsResponseDTO](t, rec)
	if len(got.Targets) != 1 || got.Targets[0].Role != "primary" || !got.Targets[0].Read.Allowed || got.Targets[0].Read.Reasons == nil ||
		got.Targets[0].Upload.Allowed || len(got.Targets[0].Upload.Reasons) != 1 {
		t.Fatalf("%+v", got)
	}
	if !strings.Contains(rec.Body.String(), `"reasons":[]`) {
		t.Errorf("an unrestricted decision names no reasons as an empty array: %s", rec.Body)
	}
}

func TestAdminRoutesRefuseAUser(t *testing.T) {
	h := newHandler(t, &fakeAPI{})
	for _, p := range []string{"/api/v1/storage/view", "/api/v1/storage/audit", "/api/v1/storage/diagnostics", "/api/v1/storage/candidates"} {
		if rec := do(h, "GET", p, "alice", ""); rec.Code != nethttp.StatusForbidden {
			t.Errorf("%s as a user: %d", p, rec.Code)
		}
	}
}

func TestAuditPassesTheFilterAndDefaultsTheLimit(t *testing.T) {
	api := &fakeAPI{records: []storage.AuditRecord{{EventID: "e1", OccurredAt: now, AuditInput: storage.AuditInput{Actor: "web:user:1", Action: "rename_repository", TargetType: "repository", Source: "web", ConfirmationType: "none", Result: "succeeded", TargetName: "Family"}, ActorName: "Mina"}}}
	rec := do(newHandler(t, api), "GET", "/api/v1/storage/audit?target_type=repository&target_id="+rid.String(), "admin", "")
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if api.filter.TargetType != "repository" || api.filter.TargetID != rid.String() || api.filter.Limit != 100 {
		t.Fatalf("filter %+v", api.filter)
	}
	if got := decode[ListLifecycleAuditEventsResponseDTO](t, rec); len(got.Events) != 1 || got.Events[0].EventID != "e1" ||
		got.Events[0].ActorName != "Mina" || got.Events[0].TargetName != "Family" {
		t.Fatalf("%+v", got)
	}
	api.err = store.ErrFilter
	if rec := do(newHandler(t, api), "GET", "/api/v1/storage/audit", "admin", ""); rec.Code != nethttp.StatusBadRequest {
		t.Errorf("a bad filter: %d", rec.Code)
	}
}

func TestSupportBundleIsRedactedAndAnAttachment(t *testing.T) {
	api := &fakeAPI{records: []storage.AuditRecord{{AuditInput: storage.AuditInput{Action: "x", OldPath: "/home/me/p", NewPath: "/home/me/q", Result: "succeeded"}, ActorName: "Mina", DetailsJSON: []byte(`{"p":"/home/me/p"}`)}}}
	rec := do(newHandler(t, api), "GET", "/api/v1/storage/support-bundle", "admin", "")
	if rec.Code != 200 || !strings.Contains(rec.Header().Get("Content-Disposition"), "lumilio-storage-support.json") {
		t.Fatalf("%d %v", rec.Code, rec.Header())
	}
	if len(api.redacted) != 1 || !api.redacted[0] {
		t.Errorf("diagnostics asked redacted=%v", api.redacted)
	}
	if strings.Contains(rec.Body.String(), "/home/me") {
		t.Errorf("a path leaked into the bundle: %s", rec.Body)
	}
	if strings.Contains(rec.Body.String(), "Mina") {
		t.Errorf("a person is named in the bundle: %s", rec.Body)
	}
	if got := decode[StorageSupportBundleDTO](t, rec); !got.PathsRedacted || len(got.AuditEvents) != 1 {
		t.Errorf("%+v", got)
	}
}

func TestRenameAnswersTheRepositoryAndTheReceipt(t *testing.T) {
	api := &fakeAPI{renamed: ops.Renamed{
		Repository: store.Repo{Repository: storage.Repository{ID: rid, Name: "New", Path: "/data/new", Role: storage.RoleRegular, Reachability: storage.ReachActive, Activity: storage.ActivityIdle, Location: id.Nth(3)}},
		Receipt:    ops.Receipt{OperationID: "op", RequestID: "key-1", Kind: "rename_repository", Status: "completed"},
	}}
	rec := do(newHandler(t, api), "POST", "/api/v1/storage/repositories/"+rid.String()+"/rename", "admin", `{"name":"New"}`, "Idempotency-Key", "key-1")
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if rec.Header().Get("Idempotency-Key") != "key-1" {
		t.Errorf("Idempotency-Key %q", rec.Header().Get("Idempotency-Key"))
	}
	got := decode[RenameRepositoryResponseDTO](t, rec)
	if got.Repository.Name != "New" || got.Repository.ID != rid.String() || got.Operation.Kind != "rename_repository" || got.Operation.Replayed {
		t.Fatalf("%+v", got)
	}
	if api.gotID != rid || api.gotName != "New" || api.req.RequestID != "key-1" || api.req.Actor != "web:user:1" || api.req.ActorUserID == nil || *api.req.ActorUserID != 1 {
		t.Errorf("asked %v %q %+v", api.gotID, api.gotName, api.req)
	}
}

// A malformed Repository id is answered 400 with a generated Idempotency-Key
// (legacy api/storage/repositories.go: the id reaches RenameRepository after
// requestKey, and the refusal is keyed).
func TestRenameMalformedIDIsKeyed(t *testing.T) {
	rec := do(newHandler(t, &fakeAPI{}), "POST", "/api/v1/storage/repositories/zzz/rename", "admin", `{"name":"New"}`)
	if rec.Code != 400 || rec.Header().Get("Idempotency-Key") == "" {
		t.Fatalf("%d key %q", rec.Code, rec.Header().Get("Idempotency-Key"))
	}
}

// Each refusal of a journaled command carries the Idempotency-Key it ran under
// and the Problem the old transport answered.
func TestCommandRefusalsAreTheOldProblems(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		status int
		code   string
	}{
		{"not found", storage.ErrRepositoryNotFound, 404, "about/not-found"},
		{"unavailable", &policy.Unavailable{Subject: "repository", Action: policy.ActionRename, Blockers: []policy.Blocker{policy.BlockerPrimaryProtected}, Alternatives: []policy.Alternative{policy.AlternativeDefaultConfiguration}}, 409, "storage/action-unavailable"},
		{"busy", storage.ErrRepositoryBusy, 409, "storage/busy"},
		{"running", ops.ErrLifecycleOperationRunning, 409, "storage/busy"},
		{"conflict", storage.ErrLifecycleRequestConflict, 409, "about/conflict"},
		{"mismatch", ops.ErrRepositoryIDMismatch, 409, "storage/identity-mismatch"},
		{"recovery", ops.ErrLifecycleRecoveryRequired, 409, "storage/recovery-required"},
		{"offline", storage.ErrRepositoryOffline, 503, "repository/unavailable"},
		{"invalid name", ops.ErrInvalidName, 400, "about/bad-request"},
	}
	for _, c := range cases {
		api := &fakeAPI{err: c.err}
		rec := do(newHandler(t, api), "POST", "/api/v1/storage/repositories/"+rid.String()+"/rename", "admin", `{"name":"x"}`, "Idempotency-Key", "k")
		if rec.Code != c.status || (!strings.HasPrefix(c.code, "about/") && !strings.Contains(rec.Body.String(), c.code)) {
			t.Errorf("%s: %d %s", c.name, rec.Code, rec.Body)
		}
		if rec.Header().Get("Idempotency-Key") != "k" {
			t.Errorf("%s: the refusal lost its Idempotency-Key", c.name)
		}
	}
	// The unavailable refusal names the action and its blockers.
	rec := do(newHandler(t, &fakeAPI{err: cases[1].err}), "POST", "/api/v1/storage/repositories/"+rid.String()+"/rename", "admin", `{"name":"x"}`)
	var body struct {
		Action       string   `json:"action"`
		Blockers     []string `json:"blockers"`
		Alternatives []string `json:"alternatives"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Action != "rename" || len(body.Blockers) != 1 || body.Blockers[0] != "primary_protected" || len(body.Alternatives) != 1 {
		t.Errorf("members: %+v %v", body, err)
	}
}

func TestDetachRepository(t *testing.T) {
	api := &fakeAPI{receipt: ops.Receipt{OperationID: "op", RequestID: "k", Kind: "detach_repository", Status: "completed", Replayed: true}}
	h := newHandler(t, api)
	rec := do(h, "POST", "/api/v1/storage/repositories/"+rid.String()+"/detach", "admin", `{"confirmation_name":"Archive"}`, "Idempotency-Key", "k")
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	got := decode[DetachRepositoryResponseDTO](t, rec)
	if !got.FilesPreserved || !got.Operation.Replayed || api.gotName != "Archive" {
		t.Fatalf("%+v name %q", got, api.gotName)
	}
	api.err = ops.ErrConfirmationMismatch
	if rec := do(h, "POST", "/api/v1/storage/repositories/"+rid.String()+"/detach", "admin", `{"confirmation_name":"x"}`); rec.Code != 400 {
		t.Errorf("a wrong confirmation: %d", rec.Code)
	}
	api.err = fmt.Errorf("disk on fire")
	if rec := do(h, "POST", "/api/v1/storage/repositories/"+rid.String()+"/detach", "admin", `{"confirmation_name":"x"}`); rec.Code != 500 {
		t.Errorf("an unnamed failure of a detach: %d", rec.Code)
	}
}

func TestDetachLocationAndImpact(t *testing.T) {
	api := &fakeAPI{}
	h := newHandler(t, api)
	rec := do(h, "POST", "/api/v1/storage/locations/"+rid.String()+"/detach", "admin", "", "Idempotency-Key", "kk")
	if rec.Code != 200 || rec.Header().Get("Idempotency-Key") != "kk" || !strings.Contains(rec.Body.String(), "files were preserved") {
		t.Fatalf("%d %v %s", rec.Code, rec.Header(), rec.Body)
	}
	api.err = storage.ErrStorageLocationNotRemovable
	if rec := do(h, "POST", "/api/v1/storage/locations/"+rid.String()+"/detach", "admin", ""); rec.Code != 409 {
		t.Errorf("the default location: %d", rec.Code)
	}
	api.err = storage.ErrStorageLocationNotFound
	if rec := do(h, "POST", "/api/v1/storage/locations/"+rid.String()+"/detach", "admin", ""); rec.Code != 404 {
		t.Errorf("an unknown location is a 404 (legacy: notFoundOr): %d", rec.Code)
	}
	api.err = fmt.Errorf("%w: Storage Location has an active lifecycle operation", storage.ErrRepositoryBusy)
	rec = do(h, "POST", "/api/v1/storage/locations/"+rid.String()+"/detach", "admin", "", "Idempotency-Key", "kk")
	if rec.Code != 503 || rec.Header().Get("Retry-After") != "5" || rec.Header().Get("Idempotency-Key") != "kk" ||
		!strings.Contains(rec.Body.String(), "repository/busy") {
		t.Errorf("a busy location is repository/busy: %d %v %s", rec.Code, rec.Header(), rec.Body)
	}
	api.err = nil
	rec = do(h, "POST", "/api/v1/storage/locations/"+rid.String()+"/detach-impact", "admin", "")
	if got := decode[StorageLocationRemovalImpactDTO](t, rec); rec.Code != 200 || !got.CanRemove || got.Kind != "external" {
		t.Fatalf("%d %+v", rec.Code, got)
	}
	api.err = storage.ErrStorageLocationNotFound
	if rec := do(h, "POST", "/api/v1/storage/locations/"+rid.String()+"/detach-impact", "admin", ""); rec.Code != 404 {
		t.Errorf("impact of an unknown location: %d", rec.Code)
	}
	if rec := do(h, "POST", "/api/v1/storage/repositories/"+rid.String()+"/detach-impact", "admin", ""); rec.Code != 404 {
		t.Errorf("impact of a failed load is a 404 (legacy): %d", rec.Code)
	}
}

// A malformed id of a detach or a detach preview names nothing: 404, as an
// unknown one.
func TestMalformedIDsAnswerNotFound(t *testing.T) {
	h := newHandler(t, &fakeAPI{})
	for _, c := range []struct {
		path string
		code int
	}{
		{"/api/v1/storage/repositories/nope/detach-impact", 404},
		{"/api/v1/storage/repositories/nope/detach", 404},
		{"/api/v1/storage/locations/nope/detach-impact", 404},
	} {
		if rec := do(h, "POST", c.path, "admin", `{"confirmation_name":"x"}`); rec.Code != c.code {
			t.Errorf("%s: %d %s", c.path, rec.Code, rec.Body)
		}
	}
}

// A role is matched exactly (legacy: optionalOneOf), and an unknown
// storage_location_id of a create or an assessment is a 400.
func TestRoleIsExactAndAnUnknownLocationIsA400(t *testing.T) {
	api := &fakeAPI{}
	h := newHandler(t, api)
	for _, role := range []string{"Regular", " regular", "PRIMARY"} {
		body := `{"name":"X","directory_name":"x","role":"` + role + `"}`
		if rec := do(h, "POST", "/api/v1/storage/repositories", "admin", body); rec.Code != 400 {
			t.Errorf("role %q: %d", role, rec.Code)
		}
	}
	if rec := do(h, "POST", "/api/v1/storage/repositories", "admin", `{"name":"X","directory_name":"x","role":"regular"}`); rec.Code != 200 {
		t.Errorf("role regular: %d %s", rec.Code, rec.Body)
	}
	api.err = storage.ErrStorageLocationNotFound
	for _, path := range []string{"/api/v1/storage/repositories", "/api/v1/storage/assessments"} {
		rec := do(h, "POST", path, "admin", `{"name":"X","directory_name":"x","intent":"create"}`)
		if rec.Code != 400 {
			t.Errorf("%s: unknown location: %d %s", path, rec.Code, rec.Body)
		}
	}
}

func TestViewCarriesTheRecoveryItemCount(t *testing.T) {
	api := &fakeAPI{view: ops.View{Repositories: []ops.RepositoryView{{
		Repository:        store.Repo{Repository: storage.Repository{ID: id.Nth(1), Name: "Primary", Role: storage.RolePrimary}},
		RecoveryItemCount: 3,
	}}}}
	rec := do(newHandler(t, api), "GET", "/api/v1/storage/view", "admin", "")
	got := decode[StorageViewResponseDTO](t, rec)
	if rec.Code != 200 || len(got.Repositories) != 1 || got.Repositories[0].RecoveryItemCount != 3 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

func TestViewCarriesWhereAStorageLocationIsAndWhenARepositoryWasScanned(t *testing.T) {
	api := &fakeAPI{view: ops.View{
		Locations: []ops.LocationView{{
			Impact:  ops.LocationImpact{Location: storage.Location{ID: id.Nth(2), Name: "Backup", Kind: storage.LocationKindExternal, Path: "/mnt/backup", Status: storage.LocationStatusActive}},
			GroupID: "1",
		}},
		Repositories: []ops.RepositoryView{{Repository: store.Repo{Repository: storage.Repository{ID: id.Nth(1)}}, LastScanAt: &now}},
	}}
	rec := do(newHandler(t, api), "GET", "/api/v1/storage/view", "admin", "")
	got := decode[StorageViewResponseDTO](t, rec)
	if rec.Code != 200 || len(got.StorageLocations) != 1 || len(got.Repositories) != 1 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if l := got.StorageLocations[0]; l.Path != "/mnt/backup" || l.Reachability != "active" || l.CapacityGroupID != "1" {
		t.Errorf("location %+v", l)
	}
	if at := got.Repositories[0].LastScanAt; at == nil || !at.Equal(now) {
		t.Errorf("last scan %v", at)
	}
}

// The commands this unit has not built answer the one refusal that writes nothing.
