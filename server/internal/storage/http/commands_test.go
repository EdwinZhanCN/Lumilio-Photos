package http

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"lumilio.dev/server/internal/httpapi/dto"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/ops"
	"lumilio.dev/server/internal/storage/policy"
	"lumilio.dev/server/internal/storage/store"
)

type problemBody struct {
	Type         string   `json:"type"`
	Status       int      `json:"status"`
	ConflictType string   `json:"conflict_type"`
	RepositoryID string   `json:"repository_id"`
	Actions      []string `json:"actions"`
	Risks        []string `json:"risks"`
	Token        *string  `json:"assessment_token"`
	Blockers     []string `json:"blockers"`
	Action       string   `json:"action"`
}

func TestAssessAnswersTheReviewWithoutAPath(t *testing.T) {
	a := ops.Assessed{Path: "/secret/host/path/photos"}
	a.Assessment = policy.Assess(policy.IntentCreateRepository, id.Nth(1), "external", "photos", policy.TargetFacts{
		Path: a.Path, Access: policy.AccessAbsent, SamplePath: "/secret", Filesystem: "ext4", Platform: "linux", MountPath: "/secret",
		RepoMarker: policy.Marker{State: "valid", ID: id.Nth(5).String()},
	}, "", "")
	a.Token = "v1.abcd"
	api := &fakeAPI{assessed: a}
	rec := do(newHandler(t, api), "POST", "/api/v1/storage/assessments", "admin",
		`{"intent":"create_repository","storage_location_id":"`+id.Nth(1).String()+`","directory_name":"photos"}`)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	got := decode[dto.StorageAssessmentDTO](t, rec)
	if got.Token != "v1.abcd" || got.Intent != "create_repository" || got.StorageLocationKind != "external" || got.DirectoryName != "photos" ||
		got.Support != "supported" || len(got.Risks) != 1 || got.Risks[0] != "non_default_location" || got.CanCreate ||
		got.ExistingRepositoryID != id.Nth(5).String() || got.MarkerState != "valid" {
		t.Fatalf("%+v", got)
	}
	if strings.Contains(rec.Body.String(), "/secret") {
		t.Fatalf("a host path left the server: %s", rec.Body)
	}
	if api.intent != policy.IntentCreateRepository || api.gotID != id.Nth(1) || api.gotName != "photos" {
		t.Fatalf("asked %v %v %q", api.intent, api.gotID, api.gotName)
	}
	// A plain assessment has no risks as an empty array and no `problem`.
	a.Risks = nil
	api.assessed = a
	rec = do(newHandler(t, api), "POST", "/api/v1/storage/assessments", "admin", `{"intent":"open_repository","directory_name":"x"}`)
	if !strings.Contains(rec.Body.String(), `"risks":[]`) || strings.Contains(rec.Body.String(), `"problem"`) {
		t.Fatalf("%s", rec.Body)
	}
	if rec := do(newHandler(t, api), "POST", "/api/v1/storage/assessments", "admin", `{"intent":"create_repository","storage_location_id":"nope"}`); rec.Code != 400 {
		t.Errorf("bad location id: %d", rec.Code)
	}
	if rec := do(newHandler(t, api), "POST", "/api/v1/storage/assessments", "alice", `{"intent":"create_repository"}`); rec.Code != 403 {
		t.Errorf("a user: %d", rec.Code)
	}
}

func TestCreateRepositoryRoute(t *testing.T) {
	rid := id.Nth(7)
	api := &fakeAPI{created: ops.Created{
		Repository:   store.Repo{Repository: storage.Repository{ID: rid, Name: "Holiday", Path: "/x/holiday", Role: storage.RoleRegular, Location: id.Nth(1), Reachability: storage.ReachActive}},
		Acknowledged: []policy.Risk{policy.RiskNonDefault},
	}}
	h := newHandler(t, api)
	rec := do(h, "POST", "/api/v1/storage/repositories", "admin",
		`{"name":"Holiday","directory_name":"holiday","storage_strategy":"cas","assessment_token":"v1.t","acknowledged_risks":["non_default_location"]}`, "Idempotency-Key", "k1")
	if rec.Code != 200 || rec.Header().Get("Idempotency-Key") != "k1" {
		t.Fatalf("%d %s %v", rec.Code, rec.Body, rec.Header())
	}
	got := decode[dto.CreateRepositoryResponseDTO](t, rec)
	if got.Repository.ID != rid.String() || got.Repository.Name != "Holiday" || len(got.AcknowledgedRisks) != 1 {
		t.Fatalf("%+v", got)
	}
	want := ops.CreateSpec{Name: "Holiday", Directory: "holiday", Strategy: "cas", Consent: ops.Consent{Token: "v1.t", Acknowledged: []string{"non_default_location"}}}
	if api.spec.Name != want.Name || api.spec.Directory != want.Directory || api.spec.Strategy != want.Strategy ||
		api.spec.Consent.Token != "v1.t" || len(api.spec.Consent.Acknowledged) != 1 || api.req.RequestID != "k1" || api.req.Actor != "web:user:1" {
		t.Fatalf("asked %+v %+v", api.spec, api.req)
	}
	for name, body := range map[string]string{
		"primary role":     `{"name":"X","directory_name":"x","role":"primary"}`,
		"unknown role":     `{"name":"X","directory_name":"x","role":"boss"}`,
		"unknown strategy": `{"name":"X","directory_name":"x","storage_strategy":"zip"}`,
		"padded name":      `{"name":" X","directory_name":"x"}`,
		"bad directory":    `{"name":"X","directory_name":"a/b"}`,
		"no directory":     `{"name":"X"}`,
		"bad location":     `{"name":"X","directory_name":"x","storage_location_id":"zzz"}`,
	} {
		if rec := do(h, "POST", "/api/v1/storage/repositories", "admin", body); rec.Code != 400 {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	// The create commands are admin routes.
	if rec := do(h, "POST", "/api/v1/storage/repositories", "alice", `{"name":"X","directory_name":"x"}`); rec.Code != 403 {
		t.Errorf("a user: %d", rec.Code)
	}
}

var createOnly = map[string]bool{
	"primary exists": true, "primary required": true, "directory conflict": true, "target not empty": true,
	"location invalid": true, "location marker invalid": true, "existing found": true, "marker invalid": true,
}

type answer struct {
	status int
	typ    string
}

// createAnswers are the causes the create commands do not name (legacy:
// createFailure has no commandFailure branch): they are a 400, and a busy cause
// is the transport's repository/busy. location invalid is the unknown
// storage_location_id of a create or assessment (legacy: load storage
// location: sql.ErrNoRows).
var createAnswers = map[string]answer{
	"location invalid":       {400, "about/bad-request"},
	"original online":        {400, "about/bad-request"},
	"identity mismatch":      {400, "about/bad-request"},
	"ownership":              {400, "about/bad-request"},
	"volume unqualified":     {400, "about/bad-request"},
	"withheld by the policy": {400, "about/bad-request"},
	"busy":                   {503, "repository/busy"},
	"running":                {400, "about/bad-request"},
	"reused key":             {400, "about/bad-request"},
	"recovery required":      {400, "about/bad-request"},
}

// resolveAnswers: only open answers the identity conflict as 409 (legacy:
// candidates.go).
var resolveAnswers = map[string]answer{"identity conflict": {400, "about/bad-request"}}

func TestCreateAndCandidateRefusalsAreTheirProblems(t *testing.T) {
	rid := id.Nth(7)
	risky := &policy.Refusal{Stage: "risk_confirmation", Problem: problem.StorageConfirmationRequired, Risks: []policy.Risk{policy.RiskRemovable, policy.RiskCloudSync}, Token: "v1.tok"}
	cases := []struct {
		name   string
		err    error
		status int
		typ    string
		check  func(problemBody) string
	}{
		{"confirmation required", risky, 409, "storage/confirmation-required", func(p problemBody) string {
			if len(p.Risks) != 2 || p.Token == nil || *p.Token != "v1.tok" {
				return fmt.Sprintf("%+v", p)
			}
			return ""
		}},
		{"stale", &policy.Refusal{Stage: "assessment_stale", Problem: problem.StorageAssessmentStale}, 409, "storage/assessment-stale", nil},
		{"unsupported", &policy.Refusal{Stage: "storage_support", Problem: problem.StorageUnsupportedFilesystem}, 409, "storage/unsupported-filesystem", nil},
		{"not a mounted volume", &policy.Refusal{Stage: "storage_support", Problem: problem.StorageNotAMountedVolume}, 409, "storage/not-a-mounted-volume", nil},
		{"unknown", &policy.Refusal{Stage: "storage_support", Problem: problem.StorageObservationUnknown}, 409, "storage/observation-unknown", nil},
		{"denied", &policy.Refusal{Stage: "storage_support", Problem: problem.StoragePermissionDenied}, 409, "storage/permission-denied", nil},
		{"materialization", &policy.Refusal{Stage: "storage_support", Problem: problem.StorageMaterializationNeeded}, 409, "storage/materialization-required", nil},
		{"primary exists", storage.ErrPrimaryRepositoryExists, 409, "repository/conflict", func(p problemBody) string {
			if p.ConflictType != "primary_exists" {
				return p.ConflictType
			}
			return ""
		}},
		{"primary required", storage.ErrPrimaryRepositoryRequired, 409, "repository/conflict", func(p problemBody) string {
			if p.ConflictType != "primary_required" {
				return p.ConflictType
			}
			return ""
		}},
		{"directory conflict", ops.ErrDirectoryConflict, 409, "repository/conflict", func(p problemBody) string {
			if p.ConflictType != "repository_directory_conflict" {
				return p.ConflictType
			}
			return ""
		}},
		{"target not empty", fmt.Errorf("x: %w", repofs.ErrNotEmpty), 409, "repository/conflict", func(p problemBody) string {
			if p.ConflictType != "repository_target_not_empty" {
				return p.ConflictType
			}
			return ""
		}},
		{"location invalid", storage.ErrStorageLocationNotFound, 409, "repository/conflict", nil},
		{"location marker invalid", fmt.Errorf("%w: /srv", ops.ErrStorageLocationInvalid), 409, "repository/conflict", func(p problemBody) string {
			if p.ConflictType != "storage_location_invalid" {
				return p.ConflictType
			}
			return ""
		}},
		{"identity conflict", &ops.RepositoryConflict{RepositoryID: rid.String(), Actions: []string{"relocate", "copy"}}, 409, "repository/conflict", func(p problemBody) string {
			if p.ConflictType != "repository_identity" || p.RepositoryID != rid.String() || len(p.Actions) != 2 {
				return fmt.Sprintf("%+v", p)
			}
			return ""
		}},
		{"existing found", &ops.ExistingFound{RepositoryID: rid.String()}, 409, "repository/conflict", func(p problemBody) string {
			if p.ConflictType != "existing_repository_found" || len(p.Actions) != 1 || p.Actions[0] != "open" {
				return fmt.Sprintf("%+v", p)
			}
			return ""
		}},
		{"marker invalid", &ops.MarkerInvalid{Cause: errors.New("x")}, 409, "repository/conflict", func(p problemBody) string {
			if p.ConflictType != "repository_marker_invalid" || len(p.Actions) != 1 || p.Actions[0] != "diagnose" {
				return fmt.Sprintf("%+v", p)
			}
			return ""
		}},
		{"exists at path", storage.ErrRepositoryExistsAtPath, 400, "about/bad-request", nil},
		{"invalid directory", ops.ErrInvalidDirectory, 400, "about/bad-request", nil},
		{"original online", policy.ErrOriginalOnline, 409, "storage/original-online", nil},
		{"identity mismatch", ops.ErrRepositoryIDMismatch, 409, "storage/identity-mismatch", nil},
		{"ownership", ops.ErrOwnershipUnavailable, 409, "storage/ownership-unavailable", nil},
		{"busy", storage.ErrRepositoryBusy, 409, "storage/busy", nil},
		{"running", ops.ErrLifecycleOperationRunning, 409, "storage/busy", nil},
		{"reused key", storage.ErrLifecycleRequestConflict, 409, "about/conflict", nil},
		{"recovery required", ops.ErrLifecycleRecoveryRequired, 409, "storage/recovery-required", nil},
		{"volume unqualified", storage.ErrVolumeUnqualified, 409, "storage/volume-unqualified", nil},
		{"withheld by the policy", &policy.Unavailable{Subject: "repository", Action: policy.ActionReconnect, Blockers: []policy.Blocker{policy.BlockerPrimaryProtected}}, 409, "storage/action-unavailable", func(p problemBody) string {
			if p.Action != "reconnect" || len(p.Blockers) != 1 {
				return fmt.Sprintf("%+v", p)
			}
			return ""
		}},
		{"anything else", errors.New("boom"), 400, "about/bad-request", nil},
	}
	routes := []struct{ path, body string }{
		{"/api/v1/storage/repositories", `{"name":"X","directory_name":"x"}`},
		{"/api/v1/storage/candidates/open", `{"directory_name":"x"}`},
		{"/api/v1/storage/candidates/resolve", `{"directory_name":"x","resolution":"update_location"}`},
	}
	for _, c := range cases {
		for i, r := range routes {
			if i > 0 && createOnly[c.name] {
				continue // the candidates do not name the create-only conflicts
			}
			want := answer{c.status, c.typ}
			if a, ok := createAnswers[c.name]; ok && i == 0 {
				want = a
			}
			if a, ok := resolveAnswers[c.name]; ok && i == 2 {
				want = a
			}
			api := &fakeAPI{err: c.err}
			rec := do(newHandler(t, api), "POST", r.path, "admin", r.body, "Idempotency-Key", "kk")
			if rec.Code != want.status {
				t.Errorf("%s %s: %d %s", c.name, r.path, rec.Code, rec.Body)
				continue
			}
			if rec.Header().Get("Idempotency-Key") != "kk" {
				t.Errorf("%s %s: the key is not answered with the refusal", c.name, r.path)
			}
			p := decode[problemBody](t, rec)
			if !strings.HasPrefix(want.typ, "about/") && !strings.Contains(p.Type, want.typ) {
				t.Errorf("%s %s: type %q, want %s", c.name, r.path, p.Type, want.typ)
			}
			if i == 0 && c.check != nil && want.status == c.status {
				if bad := c.check(p); bad != "" {
					t.Errorf("%s: members %s", c.name, bad)
				}
			}
		}
	}
}

// A command refused at its Host Owner read answers without the client's
// Idempotency-Key, as the old handlers did, which read the Host Owner before
// requestKey: the candidates' refusals are about:blank 400 (legacy:
// candidates.go:79-82, :101-104, :123-131), the create's failed read is the
// raw error's about:blank 500 (legacy: repositories.go:93-96, :240-244).
func TestHostOwnerRefusalsAreUnkeyed(t *testing.T) {
	read := &ops.HostOwnerError{Err: errors.New("catalog read failed")}
	none := &ops.HostOwnerError{Err: ops.ErrNoHostOwner}
	for _, c := range []struct {
		name, path, body string
		err              error
		status           int
		typ              string
	}{
		{"open, no owner", "/api/v1/storage/candidates/open", `{"directory_name":"x"}`, none, 400, "about:blank"},
		{"open, read fault", "/api/v1/storage/candidates/open", `{"directory_name":"x"}`, read, 400, "about:blank"},
		{"resolve, no owner", "/api/v1/storage/candidates/resolve", `{"directory_name":"x","resolution":"update_location"}`, none, 400, "about:blank"},
		{"resolve, read fault", "/api/v1/storage/candidates/resolve", `{"directory_name":"x","resolution":"update_location"}`, read, 400, "about:blank"},
		{"create, read fault", "/api/v1/storage/repositories", `{"name":"X","directory_name":"x"}`, read, 500, "about:blank"},
	} {
		rec := do(newHandler(t, &fakeAPI{err: c.err}), "POST", c.path, "admin", c.body, "Idempotency-Key", "kk")
		if rec.Code != c.status {
			t.Errorf("%s: %d %s", c.name, rec.Code, rec.Body)
			continue
		}
		if _, ok := rec.Header()["Idempotency-Key"]; ok {
			t.Errorf("%s: the key %q is answered with the refusal", c.name, rec.Header().Get("Idempotency-Key"))
		}
		if p := decode[problemBody](t, rec); p.Type != c.typ || p.Status != c.status {
			t.Errorf("%s: %+v", c.name, p)
		}
	}
}

func TestCandidateRoutes(t *testing.T) {
	rid := id.Nth(7)
	api := &fakeAPI{registered: ops.Registered{Repository: store.Repo{Repository: storage.Repository{ID: rid, Name: "Archive", Path: "/x/archive", Role: storage.RoleRegular, Location: id.Nth(1), Reachability: storage.ReachActive}}}}
	h := newHandler(t, api)
	rec := do(h, "POST", "/api/v1/storage/candidates/open", "admin", `{"directory_name":"archive","assessment_token":"v1.t","acknowledged_risks":["mount_fingerprint_changed"]}`, "Idempotency-Key", "o1")
	if rec.Code != 200 || rec.Header().Get("Idempotency-Key") != "o1" {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if got := decode[dto.RepositoryDTO](t, rec); got.ID != rid.String() || got.Name != "Archive" {
		t.Fatalf("%+v", got)
	}
	if api.gotName != "archive" || api.consent.Token != "v1.t" || len(api.consent.Acknowledged) != 1 || api.req.RequestID != "o1" {
		t.Fatalf("asked %q %+v %+v", api.gotName, api.consent, api.req)
	}
	rec = do(h, "POST", "/api/v1/storage/candidates/resolve", "admin", `{"directory_name":"archive","resolution":"add_separate"}`)
	if rec.Code != 200 || api.resolution != "add_separate" || api.gotName != "archive" || rec.Header().Get("Idempotency-Key") == "" {
		t.Fatalf("%d %s %q", rec.Code, rec.Body, api.resolution)
	}
	if rec := do(h, "POST", "/api/v1/storage/candidates/open", "admin", `{"directory_name":"bad/name"}`); rec.Code != 400 {
		t.Errorf("a path as a directory name: %d", rec.Code)
	}
	if rec := do(h, "POST", "/api/v1/storage/candidates/resolve", "admin", `{"directory_name":"x","resolution":"merge"}`); rec.Code != 400 {
		t.Errorf("an unknown resolution: %d", rec.Code)
	}
	if rec := do(h, "POST", "/api/v1/storage/candidates/open", "alice", `{"directory_name":"x"}`); rec.Code != 403 {
		t.Errorf("a user: %d", rec.Code)
	}
}

func TestRecoveryRoutes(t *testing.T) {
	rid, item := id.Nth(7), id.Nth(8)
	at := now
	api := &fakeAPI{
		inventory: ops.Inventory{
			RepositoryID: rid, TrashHeld: 3, TrashHeldBytes: 4096,
			Receipts: []repofs.Receipt{{ReceiptID: id.Nth(9).String(), Event: repofs.EventOpen, RecordedAt: now, Actor: "web:user:1", SourceRepositoryID: rid.String(),
				Trash: repofs.Summary{Files: 2, Bytes: 10}, Logs: repofs.Summary{Files: 1}, Derived: repofs.Summary{Files: 5}, AssetSidecars: repofs.Summary{Files: 7}}},
			Items: []ops.RecoveryItem{{
				RecoveryItem: repofs.RecoveryItem{ItemID: item.String(), Class: repofs.ClassItemStaging, Path: ".lumilio/work/uploads/x/upload.part", Size: 7, Disposition: repofs.DispMoved, ResolvedAt: &at},
				ReceiptID:    id.Nth(9).String(), Present: true, Actions: []string{"export", "delete"},
			}},
			UnreadableReceipts: nil,
		},
		item:    ops.RecoveryItem{RecoveryItem: repofs.RecoveryItem{ItemID: item.String(), Class: repofs.ClassItemStaging, Path: ".lumilio/work/uploads/x/upload.part", Size: 7, Disposition: repofs.DispDeleted}, ReceiptID: "r"},
		content: "partial",
	}
	h := newHandler(t, api)
	base := "/api/v1/storage/repositories/" + rid.String() + "/recovery"
	rec := do(h, "GET", base, "admin", "")
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	got := decode[RepositoryRecoveryDTO](t, rec)
	if got.RepositoryID != rid.String() || got.Trash.HeldCount != 3 || got.Trash.HeldBytes != 4096 || len(got.Receipts) != 1 || got.Receipts[0].TrashFiles != 2 ||
		got.Receipts[0].AssetSidecarFiles != 7 || got.Receipts[0].Event != "open" || len(got.Items) != 1 || got.Items[0].ID != item.String() ||
		got.Items[0].Class != "staging" || len(got.Items[0].Actions) != 2 || got.Items[0].ResolvedAt == nil {
		t.Fatalf("%+v", got)
	}
	if !strings.Contains(rec.Body.String(), `"unreadable_receipts":[]`) {
		t.Errorf("an empty list is []: %s", rec.Body)
	}
	if rec := do(h, "GET", "/api/v1/storage/repositories/nope/recovery", "admin", ""); rec.Code != 400 {
		t.Errorf("bad repository id: %d", rec.Code)
	}
	if rec := do(h, "GET", base, "alice", ""); rec.Code != 403 {
		t.Errorf("a user: %d", rec.Code)
	}

	rec = do(h, "GET", base+"/items/"+item.String()+"/content", "admin", "")
	if rec.Code != 200 || rec.Body.String() != "partial" || rec.Header().Get("Content-Type") != "application/octet-stream" ||
		!strings.Contains(rec.Header().Get("Content-Disposition"), `attachment; filename=upload.part`) ||
		rec.Header().Get("Content-Length") != "7" || rec.Header().Get("X-Content-Type-Options") != "nosniff" || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%d %q %v", rec.Code, rec.Body, rec.Header())
	}
	if api.gotID != rid || api.gotName != item.String() {
		t.Fatalf("asked %v %q", api.gotID, api.gotName)
	}
	if rec := do(h, "GET", base+"/items/not-a-uuid/content", "admin", ""); rec.Code != 400 {
		t.Errorf("bad item id: %d", rec.Code)
	}

	rec = do(h, "DELETE", base+"/items/"+item.String(), "admin", "", "Idempotency-Key", " d1 ")
	if rec.Code != 200 || api.req.RequestID != "d1" || api.req.Actor != "web:user:1" {
		t.Fatalf("%d %s %+v", rec.Code, rec.Body, api.req)
	}
	if d := decode[RepositoryRecoveryItemDTO](t, rec); d.Disposition != "deleted" || d.Actions == nil || len(d.Actions) != 0 {
		t.Fatalf("%+v", d)
	}
	if !strings.Contains(rec.Body.String(), `"actions":[]`) {
		t.Errorf("%s", rec.Body)
	}
}

func TestRecoveryRefusals(t *testing.T) {
	rid, item := id.Nth(7), id.Nth(8)
	cases := []struct {
		err    error
		status int
		typ    string
	}{
		{fmt.Errorf("%w: reachability is offline", ops.ErrRecoveryOffline), 503, "repository/unavailable"},
		{fmt.Errorf("%w: %w", ops.ErrRecoveryOffline, storage.ErrRepositoryBusy), 503, "repository/busy"},
		{fmt.Errorf("read recovery receipts: %w", repofs.ErrBusy), 503, "repository/busy"},
		{fmt.Errorf("%w: x", ops.ErrItemNotFound), 404, "about/not-found"},
		{fmt.Errorf("%w: studio is reassociated", ops.ErrItemNotDeletable), 409, "about/conflict"},
		{errors.New("disk on fire"), 500, "about/internal-server-error"},
	}
	for _, c := range cases {
		h := newHandler(t, &fakeAPI{err: c.err})
		for _, rq := range []struct{ method, path string }{
			{"GET", "/api/v1/storage/repositories/" + rid.String() + "/recovery"},
			{"GET", "/api/v1/storage/repositories/" + rid.String() + "/recovery/items/" + item.String() + "/content"},
			{"DELETE", "/api/v1/storage/repositories/" + rid.String() + "/recovery/items/" + item.String()},
		} {
			rec := do(h, rq.method, rq.path, "admin", "")
			if rec.Code != c.status || (!strings.HasPrefix(c.typ, "about/") && !strings.Contains(decode[problemBody](t, rec).Type, c.typ)) {
				t.Errorf("%v %s %s: %d %s", c.err, rq.method, rq.path, rec.Code, rec.Body)
			}
			if c.typ == "repository/busy" && rec.Header().Get("Retry-After") != "5" {
				t.Errorf("%v %s %s: Retry-After %q", c.err, rq.method, rq.path, rec.Header().Get("Retry-After"))
			}
		}
	}
}

// An export whose file cannot be admitted or opened is a Problem, with no
// attachment header and no 200 written first (legacy: OpenItem before the
// stream).
func TestExportRefusedBeforeTheAnswerStartsIsAProblem(t *testing.T) {
	rid, item := id.Nth(7), id.Nth(8)
	api := &fakeAPI{err: fmt.Errorf("open: %w", ops.ErrItemNotFound)}
	rec := do(newHandler(t, api), "GET", "/api/v1/storage/repositories/"+rid.String()+"/recovery/items/"+item.String()+"/content", "admin", "")
	if rec.Code != 404 || rec.Header().Get("Content-Disposition") != "" || rec.Header().Get("Content-Length") == "7" {
		t.Fatalf("%d %v %s", rec.Code, rec.Header(), rec.Body)
	}
	api = &fakeAPI{item: ops.RecoveryItem{RecoveryItem: repofs.RecoveryItem{Size: 7, Path: "a.part"}}, content: "partial"}
	rec = do(newHandler(t, api), "GET", "/api/v1/storage/repositories/"+rid.String()+"/recovery/items/"+item.String()+"/content", "admin", "")
	if rec.Code != 200 || rec.Body.String() != "partial" || rec.Header().Get("Content-Disposition") == "" {
		t.Fatalf("an admitted export: %d %v %s", rec.Code, rec.Header(), rec.Body)
	}
}

func TestCreateRepositoryMalformedLocationCarriesTheKey(t *testing.T) {
	rec := do(newHandler(t, &fakeAPI{}), "POST", "/api/v1/storage/repositories", "admin",
		`{"name":"X","directory_name":"x","storage_location_id":"zzz"}`, "Idempotency-Key", "loc-1")
	if rec.Code != 400 || rec.Header().Get("Idempotency-Key") != "loc-1" {
		t.Fatalf("status %d key %q body %s", rec.Code, rec.Header().Get("Idempotency-Key"), rec.Body)
	}
	rec = do(newHandler(t, &fakeAPI{}), "POST", "/api/v1/storage/repositories", "admin",
		`{"name":"X","directory_name":"x","storage_location_id":"zzz"}`)
	if rec.Code != 400 || rec.Header().Get("Idempotency-Key") == "" {
		t.Fatalf("generated key missing: %d %v", rec.Code, rec.Header())
	}
}
