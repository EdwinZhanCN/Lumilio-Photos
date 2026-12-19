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

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/dto"
	"lumilio.dev/server/internal/httpapi/httpapitest"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/setup"
	"lumilio.dev/server/internal/setup/ops"
	"lumilio.dev/server/internal/storage"
	storageops "lumilio.dev/server/internal/storage/ops"
	"lumilio.dev/server/internal/storage/policy"
	"lumilio.dev/server/internal/storage/store"
)

var now = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

// fakeAPI scripts what the operations answer and records what a route asked.
type fakeAPI struct {
	status  setup.Status
	ready   bool
	target  ops.Target
	created ops.Created
	adopted ops.Adopted
	err     error

	gotRead []*catalog.Reader
	req     storageops.Request
	create  ops.CreateSpec
	adopt   ops.AdoptSpec
	calls   int
}

func (f *fakeAPI) Status(r *catalog.Reader, _ wait.Deadline) (setup.Status, error) {
	f.gotRead = append(f.gotRead, r)
	return f.status, f.err
}
func (f *fakeAPI) Ready(wait.Deadline) (bool, error) { return f.ready, nil }
func (f *fakeAPI) PrimaryTarget(r *catalog.Reader, _ wait.Deadline) (ops.Target, error) {
	f.gotRead = append(f.gotRead, r)
	return f.target, f.err
}
func (f *fakeAPI) CreatePrimary(_ wait.Deadline, req storageops.Request, spec ops.CreateSpec) (ops.Created, error) {
	f.req, f.create = req, spec
	f.calls++
	return f.created, f.err
}
func (f *fakeAPI) AdoptPrimary(_ wait.Deadline, req storageops.Request, spec ops.AdoptSpec) (ops.Adopted, error) {
	f.req, f.adopt = req, spec
	f.calls++
	return f.adopted, f.err
}

const admin, alice = owner.UserID(1), owner.UserID(2)

// testReader is the generation reader the harness hands every Read route; a
// route must pass it on, never a nil.
var testReader = &catalog.Reader{}

func newHandler(t *testing.T, api *fakeAPI, ready bool) nethttp.Handler {
	t.Helper()
	tokens := map[string]httpapi.Principal{"admin": {User: admin, Admin: true}, "alice": {User: alice}}
	h, err := httpapi.Bind(httpapi.Config{
		Registrations: []httpapi.Registration{func(a *httpapi.API) { Register(a, api, api) }},
		Deps: httpapi.GateDeps{
			Ready: func(wait.Deadline) (bool, error) { return ready, nil },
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
		Clock: clock.NewFake(now), IDs: &id.Sequence{}, Reader: testReader,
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

type problemBody struct {
	Type         string   `json:"type"`
	Status       int      `json:"status"`
	ConflictType string   `json:"conflict_type"`
	RepositoryID string   `json:"repository_id"`
	Actions      []string `json:"actions"`
}

func TestFragmentIsTheContracts(t *testing.T) {
	httpapitest.Fragment(t, func(a *httpapi.API) { Register(a, &fakeAPI{}, &fakeAPI{}) })
}

func TestStatusIsPublicAndPhaseOnly(t *testing.T) {
	api := &fakeAPI{status: setup.Status{RuntimeState: "initializing", NextRegistrationRole: "admin"}}
	rec := do(newHandler(t, api, false), "GET", "/api/v1/setup/status", "", "")
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	got := decode[SetupStatusDTO](t, rec)
	if got != (SetupStatusDTO{RuntimeState: "initializing", NextRegistrationRole: "admin"}) {
		t.Fatalf("%+v", got)
	}
	if strings.Contains(rec.Body.String(), "runtime_reason") {
		t.Errorf("an empty reason is omitted: %s", rec.Body)
	}
	api.status = setup.Status{Initialized: true, AdminInitialized: true, PrimaryRepositoryInitialized: true, RuntimeState: "degraded", RuntimeReason: "storage_recovery_required", NextRegistrationRole: "user"}
	rec = do(newHandler(t, api, true), "GET", "/api/v1/setup/status", "", "")
	if got := decode[SetupStatusDTO](t, rec); got.RuntimeReason != "storage_recovery_required" || !got.Initialized {
		t.Fatalf("%+v", got)
	}
	if len(api.gotRead) != 2 || api.gotRead[0] != testReader || api.gotRead[1] != testReader {
		t.Fatal("the status is a Read route")
	}
}

func TestPrimaryTargetIsForAdministrators(t *testing.T) {
	h := newHandler(t, &fakeAPI{}, false)
	if rec := do(h, "GET", "/api/v1/setup/primary-target", "", ""); rec.Code != 401 {
		t.Fatalf("anonymous: %d", rec.Code)
	}
	if rec := do(h, "GET", "/api/v1/setup/primary-target", "alice", ""); rec.Code != 403 {
		t.Fatalf("a user: %d", rec.Code)
	}
}

func adoptableTarget() ops.Target {
	rid := id.Nth(9001)
	created := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	a := storageops.Assessed{Path: "/srv/primary"}
	a.Intent, a.Location, a.LocationKind, a.Directory, a.Token = policy.IntentSetupPrimary, id.Nth(1001), "default", "primary", "v1.abc"
	a.Class = policy.Classification{Support: policy.Supported, CanCreate: false}
	a.Facts.RepoMarker = policy.Marker{State: "valid", ID: rid.String()}
	return ops.Target{
		Defaults:       ops.Defaults{StorageLocation: "/srv", Strategy: "date", DuplicateHandling: "rename"},
		DefaultStorage: ops.DefaultStorage{ConfiguredPath: "/srv", Registered: true, State: storage.DefaultStorageReady, MarkerState: "valid"},
		Review: &ops.Review{
			Assessed: a, State: setup.PrimaryLayoutRepairable, Actions: setup.Actions(setup.PrimaryLayoutRepairable), LayoutMissing: []string{"inbox"},
			Existing: &ops.Existing{RepositoryID: rid.String(), Name: "Leftover", MarkerVersion: "1.0", CreatedAt: created},
			Recovery: &ops.Recovery{Receipts: 2, Receipt: repofs.Receipt{
				Trash: repofs.Summary{Files: 2, Bytes: 4096}, AssetSidecars: repofs.Summary{Files: 340}, Logs: repofs.Summary{Files: 2}, Derived: repofs.Summary{Files: 12},
				ItemsTruncated: 3,
				Items:          []repofs.RecoveryItem{{Class: repofs.ClassItemStudio}, {Class: repofs.ClassItemStaging}, {Class: repofs.ClassItemStaging}, {Class: repofs.ClassItemTemp}},
			}},
		},
	}
}

func TestPrimaryTargetDTO(t *testing.T) {
	api := &fakeAPI{target: adoptableTarget()}
	rec := do(newHandler(t, api, false), "GET", "/api/v1/setup/primary-target", "admin", "")
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	got := decode[SetupPrimaryTargetDTO](t, rec)
	if got.SetupComplete || got.NativeHost || got.RepositoryDefaults.Strategy != "date" || got.DefaultStorage.State != "ready" || got.DefaultStorage.Path != "/srv" {
		t.Fatalf("%+v", got)
	}
	tg := got.Target
	if tg == nil || tg.State != "layout_repairable" || len(tg.Actions) != 2 || tg.Actions[0] != "adopt" || tg.Actions[1] != "fresh_elsewhere" {
		t.Fatalf("target = %+v", tg)
	}
	if tg.Assessment.Token != "v1.abc" || tg.Assessment.Intent != "setup_primary" || tg.Assessment.ExistingRepositoryID != id.Nth(9001).String() || tg.Assessment.MarkerState != "valid" {
		t.Fatalf("assessment = %+v", tg.Assessment)
	}
	if len(tg.LayoutMissing) != 1 || tg.LayoutMissing[0] != "inbox" {
		t.Fatalf("layout = %v", tg.LayoutMissing)
	}
	if tg.Existing == nil || tg.Existing.Name != "Leftover" || tg.Existing.CreatedAt == nil || tg.Existing.RegisteredRole != "" {
		t.Fatalf("existing = %+v", tg.Existing)
	}
	// The counts are the old ToSetupPrimaryRecoveryDTO's: studio and staging by
	// class, every other item and every truncated one unknown.
	want := SetupPrimaryRecoveryDTO{TrashFiles: 2, TrashBytes: 4096, StudioRecords: 1, AssetSidecarFiles: 340, StagingFiles: 2, UnknownFiles: 4, LogFiles: 2, DerivedFiles: 12, Receipts: 2}
	if tg.Recovery == nil || *tg.Recovery != want {
		t.Fatalf("recovery = %+v, want %+v", tg.Recovery, want)
	}
	for _, key := range []string{`"path":"/srv/primary"`, "/srv/primary"} {
		if strings.Contains(rec.Body.String(), key) {
			t.Errorf("the target path left the server: %s", rec.Body)
		}
	}
}

func TestPrimaryTargetWhenSetupIsComplete(t *testing.T) {
	api := &fakeAPI{target: ops.Target{SetupComplete: true, Defaults: ops.Defaults{Strategy: "date", DuplicateHandling: "rename"},
		DefaultStorage: ops.DefaultStorage{ConfiguredPath: "/srv", State: storage.DefaultStorageReady}}}
	rec := do(newHandler(t, api, true), "GET", "/api/v1/setup/primary-target", "admin", "")
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	if _, has := raw["target"]; has || string(raw["setup_complete"]) != "true" {
		t.Fatalf("body = %s", rec.Body)
	}
}

func created() ops.Created {
	uid := owner.UserID(1)
	return ops.Created{
		Repository: store.Repo{Repository: storage.Repository{
			ID: id.Nth(5), Name: "Primary", Path: "/srv/primary", Role: storage.RolePrimary, Location: id.Nth(1001),
			Config: []byte(`{"storage_strategy":"date","local_settings":{"handle_duplicate_filenames":"rename"}}`), DefaultOwner: &uid,
		}},
		Acknowledged: []policy.Risk{policy.RiskRemovable},
	}
}

func TestCreatePrimaryRoute(t *testing.T) {
	api := &fakeAPI{created: created()}
	h := newHandler(t, api, false)
	rec := do(h, "POST", "/api/v1/setup/primary-repository", "admin",
		`{"name":"Primary","storage_strategy":"flat","assessment_token":"v1.t","acknowledged_risks":["removable_storage"]}`, "Idempotency-Key", "key-1")
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if rec.Header().Get("Idempotency-Key") != "key-1" {
		t.Errorf("Idempotency-Key = %q", rec.Header().Get("Idempotency-Key"))
	}
	got := decode[dto.CreateRepositoryResponseDTO](t, rec)
	if got.Repository.Role != "primary" || !got.Repository.IsPrimary || got.Repository.StorageStrategy != "date" ||
		got.Repository.LocalSettings.HandleDuplicateFilenames != "rename" || len(got.AcknowledgedRisks) != 1 {
		t.Fatalf("%+v", got)
	}
	if api.create.Name != "Primary" || api.create.Strategy != "flat" || api.create.Consent.Token != "v1.t" || api.create.Consent.TokenRequired {
		t.Fatalf("spec = %+v", api.create)
	}
	// The administrator is recorded as the actor.
	if api.req.RequestID != "key-1" || api.req.Actor != "web:user:1" || api.req.ActorUserID == nil || *api.req.ActorUserID != 1 {
		t.Fatalf("request = %+v", api.req)
	}
	// Without a key, one is minted.
	do(h, "POST", "/api/v1/setup/primary-repository", "admin", `{"name":"Primary"}`)
	if api.req.Actor != "web:user:1" || api.req.RequestID == "" || api.req.RequestID == "key-1" {
		t.Fatalf("admin request = %+v", api.req)
	}
}

// Amendment 567 decision 6 (B5): the Primary Repository needs an administrator.
// A plain user is the `Admin` guard's 403, before the readiness check and
// before the handler's own validation; the gate stays `User`, so nobody is its
// 401 and a body huma refuses is its 400.
func TestCreatePrimaryIsForAdministrators(t *testing.T) {
	const path = "/api/v1/setup/primary-repository"
	valid := `{"name":"Primary"}`
	for _, ready := range []bool{false, true} {
		api := &fakeAPI{ready: ready, created: created()}
		h := newHandler(t, api, false)
		for name, body := range map[string]string{"valid": valid, "handler-invalid": `{"name":" bad "}`} {
			rec := do(h, "POST", path, "alice", body, "Idempotency-Key", "k")
			if rec.Code != 403 {
				t.Fatalf("a user, ready=%v, %s body: %d %s", ready, name, rec.Code, rec.Body)
			}
			if p := decode[problemBody](t, rec); p.Type != "https://lumilio.org/problems/auth/permission-denied" || p.Status != 403 {
				t.Fatalf("a user, ready=%v: %+v", ready, p)
			}
			if rec.Header().Get("Idempotency-Key") != "" {
				t.Errorf("a user, ready=%v: the refusal ran under a key", ready)
			}
		}
		// The gate: nobody is the session refusal, never the 403.
		for _, as := range []string{"", "junk"} {
			rec := do(h, "POST", path, as, valid)
			if rec.Code != 401 {
				t.Fatalf("caller %q, ready=%v: %d %s", as, ready, rec.Code, rec.Body)
			}
			if p := decode[problemBody](t, rec); p.Type != "https://lumilio.org/problems/auth/session-expired" {
				t.Fatalf("caller %q, ready=%v: type %q", as, ready, p.Type)
			}
		}
		// huma's validation runs before the handler: a user's {} is 400.
		if rec := do(h, "POST", path, "alice", `{}`); rec.Code != 400 {
			t.Fatalf("a user's {}, ready=%v: %d %s", ready, rec.Code, rec.Body)
		}
		if api.calls != 0 {
			t.Fatalf("ready=%v: %d commands ran for a refused caller", ready, api.calls)
		}
	}
	// The administrator is unchanged: 200 before setup, the about 409 after.
	api := &fakeAPI{created: created()}
	h := newHandler(t, api, false)
	if rec := do(h, "POST", path, "admin", valid); rec.Code != 200 || api.calls != 1 {
		t.Fatalf("admin before setup: %d %s calls=%d", rec.Code, rec.Body, api.calls)
	}
	api.ready = true
	rec := do(h, "POST", path, "admin", valid)
	if rec.Code != 409 || api.calls != 1 {
		t.Fatalf("admin after setup: %d %s calls=%d", rec.Code, rec.Body, api.calls)
	}
	if p := decode[problemBody](t, rec); p.Type != "about:blank" {
		t.Fatalf("admin after setup: type %q", p.Type)
	}
}

func TestCreatePrimaryAfterSetupIsTheAboutConflictBeforeAnyValidation(t *testing.T) {
	api := &fakeAPI{ready: true}
	rec := do(newHandler(t, api, false), "POST", "/api/v1/setup/primary-repository", "admin", `{"name":" bad "}`)
	if rec.Code != 409 || api.calls != 0 {
		t.Fatalf("%d %s calls=%d", rec.Code, rec.Body, api.calls)
	}
	if p := decode[problemBody](t, rec); p.Type != "about:blank" {
		t.Fatalf("type = %q", p.Type)
	}
	if rec.Header().Get("Idempotency-Key") != "" {
		t.Error("the early refusal ran under no key")
	}
}

func TestCreatePrimaryValidation(t *testing.T) {
	api := &fakeAPI{created: created()}
	h := newHandler(t, api, false)
	for name, body := range map[string]string{
		"strategy":   `{"name":"P","storage_strategy":"tree"}`,
		"padded":     `{"name":" P"}`,
		"too long":   `{"name":"` + strings.Repeat("x", 81) + `"}`,
		"unexpected": `{"name":"P","role":"primary"}`,
	} {
		if rec := do(h, "POST", "/api/v1/setup/primary-repository", "admin", body); rec.Code != 400 {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if api.calls != 0 {
		t.Fatalf("%d commands ran for a refused request", api.calls)
	}
}

func TestCreatePrimaryRefusalsAreTheirProblems(t *testing.T) {
	cases := []struct {
		name string
		err  error
		code int
		typ  string
		conf string
	}{
		{"primary exists is the about 409", storage.ErrPrimaryRepositoryExists, 409, "about:blank", ""},
		{"no admin", setup.ErrAdminRequired, 409, "about:blank", ""},
		{"existing marker", &storageops.ExistingFound{RepositoryID: "x"}, 409, "https://lumilio.org/problems/repository/conflict", "existing_repository_found"},
		{"invalid marker", &storageops.MarkerInvalid{Cause: errors.New("bad")}, 409, "https://lumilio.org/problems/repository/conflict", "repository_marker_invalid"},
		{"identity", &storageops.RepositoryConflict{RepositoryID: "r", Actions: []string{"copy"}}, 409, "https://lumilio.org/problems/repository/conflict", "repository_identity"},
		{"target not empty", fmt.Errorf("%w: /data/primary", repofs.ErrNotEmpty), 409, "https://lumilio.org/problems/repository/conflict", "repository_target_not_empty"},
		{"invalid name", storageops.ErrInvalidName, 400, "about:blank", ""},
		{"busy", fmt.Errorf("%w: lease", storage.ErrRepositoryBusy), 503, "https://lumilio.org/problems/repository/busy", ""},
		{"confirmation", &policy.Refusal{Stage: "risk_confirmation", Problem: "storage/confirmation-required", Risks: []policy.Risk{policy.RiskRemovable}, Token: "v1.t"}, 409, "https://lumilio.org/problems/storage/confirmation-required", ""},
	}
	for _, c := range cases {
		api := &fakeAPI{err: c.err}
		rec := do(newHandler(t, api, false), "POST", "/api/v1/setup/primary-repository", "admin", `{"name":"P"}`, "Idempotency-Key", "k")
		if rec.Code != c.code {
			t.Errorf("%s: %d %s", c.name, rec.Code, rec.Body)
			continue
		}
		p := decode[problemBody](t, rec)
		if p.Type != c.typ || p.ConflictType != c.conf {
			t.Errorf("%s: type %q conflict %q", c.name, p.Type, p.ConflictType)
		}
		if rec.Header().Get("Idempotency-Key") != "k" {
			t.Errorf("%s: the refusal ran under no key", c.name)
		}
	}
}

func adopted() ops.Adopted {
	r := created().Repository
	return ops.Adopted{
		Repository: r, Acknowledged: nil, ReceiptID: id.Nth(3).String(), LayoutRepaired: []string{"inbox"}, Replayed: true,
		Receipt: &repofs.Receipt{Trash: repofs.Summary{Files: 1, Bytes: 7}, Items: []repofs.RecoveryItem{{Class: repofs.ClassItemStudio}}},
	}
}

func TestAdoptPrimaryRoute(t *testing.T) {
	api := &fakeAPI{adopted: adopted()}
	h := newHandler(t, api, false)
	body := `{"expected_repository_id":"` + id.Nth(9001).String() + `","assessment_token":"v1.t","acknowledged_risks":["removable_storage"]}`
	rec := do(h, "POST", "/api/v1/setup/primary-repository/adopt", "admin", body, "Idempotency-Key", "adopt-1")
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if rec.Header().Get("Idempotency-Key") != "adopt-1" {
		t.Errorf("Idempotency-Key = %q", rec.Header().Get("Idempotency-Key"))
	}
	got := decode[AdoptPrimaryRepositoryResponseDTO](t, rec)
	if !got.Replayed || got.RecoveryReceiptID != id.Nth(3).String() || len(got.LayoutRepaired) != 1 ||
		got.Recovery == nil || got.Recovery.TrashFiles != 1 || got.Recovery.StudioRecords != 1 || got.Recovery.Receipts != 0 {
		t.Fatalf("%+v", got)
	}
	if !strings.Contains(rec.Body.String(), `"acknowledged_risks":[]`) {
		t.Errorf("acknowledged risks are always a list: %s", rec.Body)
	}
	if api.adopt.ExpectedRepositoryID != id.Nth(9001).String() || api.adopt.Consent.Token != "v1.t" || api.req.ActorUserID == nil {
		t.Fatalf("spec = %+v req = %+v", api.adopt, api.req)
	}
	// The omitted parts are omitted.
	api.adopted = ops.Adopted{Repository: created().Repository}
	rec = do(h, "POST", "/api/v1/setup/primary-repository/adopt", "admin", body)
	for _, k := range []string{"recovery_receipt_id", "recovery\"", "layout_repaired"} {
		if strings.Contains(rec.Body.String(), k) {
			t.Errorf("%s is present on an adoption with nothing to report: %s", k, rec.Body)
		}
	}
}

func TestAdoptPrimaryIsForAdministrators(t *testing.T) {
	api := &fakeAPI{adopted: adopted()}
	h := newHandler(t, api, false)
	body := `{"expected_repository_id":"x","assessment_token":"t"}`
	if rec := do(h, "POST", "/api/v1/setup/primary-repository/adopt", "", body); rec.Code != 401 {
		t.Fatalf("anonymous: %d", rec.Code)
	}
	if rec := do(h, "POST", "/api/v1/setup/primary-repository/adopt", "alice", body); rec.Code != 403 {
		t.Fatalf("a user: %d", rec.Code)
	}
	if rec := do(h, "POST", "/api/v1/setup/primary-repository/adopt", "admin", `{"expected_repository_id":"x"}`); rec.Code != 400 {
		t.Fatalf("a body without the token: %d", rec.Code)
	}
	if api.calls != 0 {
		t.Fatalf("%d commands ran", api.calls)
	}
}

func TestAdoptPrimaryRefusalsAreTheirProblems(t *testing.T) {
	cases := []struct {
		name string
		err  error
		code int
		typ  string
	}{
		{"not adoptable is a stale review", fmt.Errorf("%w: target is registered", ops.ErrNotAdoptable), 409, "storage/assessment-stale"},
		{"another identity", ops.ErrAssessmentStale, 409, "storage/assessment-stale"},
		{"obstructed layout", fmt.Errorf("%w: trash", ops.ErrLayoutObstructed), 409, "storage/layout-obstructed"},
		{"ownership", fmt.Errorf("%w: held", storageops.ErrOwnershipUnavailable), 409, "storage/ownership-unavailable"},
		{"recovery required", storageops.ErrLifecycleRecoveryRequired, 409, "storage/recovery-required"},
		{"a reused key is the about 400, as the old adopt answered it", storage.ErrLifecycleRequestConflict, 400, "about:blank"},
		{"primary exists is the about 409", storage.ErrPrimaryRepositoryExists, 409, "about:blank"},
		{"identity registered", &storageops.RepositoryConflict{RepositoryID: "r"}, 409, "repository/conflict"},
		{"unsupported filesystem", &policy.Refusal{Stage: "storage_support", Problem: "storage/unsupported-filesystem"}, 409, "storage/unsupported-filesystem"},
	}
	for _, c := range cases {
		api := &fakeAPI{err: c.err}
		rec := do(newHandler(t, api, false), "POST", "/api/v1/setup/primary-repository/adopt", "admin",
			`{"expected_repository_id":"x","assessment_token":"t"}`, "Idempotency-Key", "k")
		if rec.Code != c.code {
			t.Errorf("%s: %d %s", c.name, rec.Code, rec.Body)
			continue
		}
		want := c.typ
		if want != "about:blank" {
			want = "https://lumilio.org/problems/" + want
		}
		if p := decode[problemBody](t, rec); p.Type != want {
			t.Errorf("%s: type %q, want %q", c.name, p.Type, want)
		}
		if rec.Header().Get("Idempotency-Key") != "k" {
			t.Errorf("%s: the refusal ran under no key", c.name)
		}
	}
}

func TestRecoveryCountsOfAnEmptyReceipt(t *testing.T) {
	if got := recoveryDTO(repofs.Receipt{}, 0); *got != (SetupPrimaryRecoveryDTO{}) {
		t.Fatalf("%+v", got)
	}
}
