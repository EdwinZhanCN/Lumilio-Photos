package storage

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestOperationStateOfEveryPair(t *testing.T) {
	good := map[[2]string]OperationState{
		{StatusRunning, PhasePrepared}:          OperationRunningPrepared,
		{StatusRunning, PhaseFilesystemApplied}: OperationRunningFilesystemApplied,
		{StatusRunning, PhaseCatalogCommitted}:  OperationRunningCatalogCommitted,
		{StatusCompleted, PhaseCompleted}:       OperationCompletedCompleted,
		{StatusRolledBack, PhaseFailed}:         OperationRolledBackFailed,
		{StatusFailed, PhaseRollbackRequired}:   OperationFailedRollbackRequired,
	}
	statuses := []string{StatusRunning, StatusCompleted, StatusFailed, StatusRolledBack}
	phases := []string{PhasePrepared, PhaseFilesystemApplied, PhaseCatalogCommitted, PhaseRollbackRequired, PhaseCompleted, PhaseFailed}
	for _, st := range statuses {
		for _, ph := range phases {
			got, err := OperationStateOf(st, ph)
			want, ok := good[[2]string{st, ph}]
			if ok && (err != nil || got != want) {
				t.Errorf("(%s, %s) = %v, %v", st, ph, got, err)
			}
			if !ok && err == nil {
				t.Errorf("(%s, %s) is not a state but was read as %s", st, ph, got)
			}
		}
	}
	for _, s := range operationTableStates {
		if s == OperationNoRow {
			continue
		}
		found := false
		for k, v := range good {
			if v == s {
				found = true
				_ = k
			}
		}
		if !found {
			t.Errorf("no (status, phase) is %s", s)
		}
	}
}

func TestDecideBeginLooksTheRequestIDUpFirst(t *testing.T) {
	cases := []struct {
		exists                    bool
		rowKind, rowHash, k, hash string
		want                      Begin
	}{
		{false, "", "", "a", "h", BeginInsert},
		{true, "a", "h", "a", "h", BeginReplay},
		{true, "a", "h", "b", "h", BeginConflict},
		{true, "a", "h", "a", "g", BeginConflict},
	}
	for _, c := range cases {
		if got := DecideBegin(c.exists, c.rowKind, c.rowHash, c.k, c.hash); got != c.want {
			t.Errorf("%+v = %d", c, got)
		}
	}
	// The precondition of the command never decides before the request id: the
	// function takes no fact about the target at all, so a completed row of the
	// same key answers its replay whatever the target has become.
}

func TestStorageKinds(t *testing.T) {
	if len(StorageKinds) != 10 {
		t.Fatalf("%d kinds", len(StorageKinds))
	}
	for _, k := range StorageKinds {
		if !IsStorageKind(k) {
			t.Errorf("%s", k)
		}
	}
	for _, k := range []string{"trash_assets", "restore_assets", ""} {
		if IsStorageKind(k) {
			t.Errorf("%q is not a storage command", k)
		}
	}
	h := PayloadHash([]byte("{}"))
	if h != PayloadHash([]byte("{}")) || h == PayloadHash([]byte("[]")) || len(PayloadHash(nil)) != 64 {
		t.Fatal("payload hash")
	}
}

func TestJournalAuditReadsKindAndPayload(t *testing.T) {
	row := func(kind, payload string) OperationRow {
		return OperationRow{OperationID: "op", RequestID: "rq", Kind: kind, Payload: json.RawMessage(payload), Actor: "web:admin", TargetType: "repository", TargetID: "t", Phase: "prepared"}
	}
	cases := []struct {
		kind, payload, result, confirmation, source string
	}{
		{KindRegisterRepositoryCopy, `{}`, AuditResultSucceeded, "independent_identity", "web"},
		{KindSwitchDefaultStorage, `{"confirmation_type":"update_location"}`, AuditResultSucceeded, "update_location", "web"},
		{KindReconnectRepository, `{"confirmation_type":" "}`, AuditResultFailed, "none", "web"},
		{KindCreateRepository, `{"risk_confirmation":true}`, AuditResultSucceeded, "storage_risk", "web"},
		{KindOpenRepository, `{"acknowledged_risks":["a"]}`, AuditResultRecovered, "storage_risk", "recovery"},
		{KindDetachRepository, `{"path":"/p"}`, AuditResultSucceeded, "none", "web"},
	}
	for _, c := range cases {
		in := JournalAudit(row(c.kind, c.payload), c.result, "stage", map[string]any{"x": 1})
		if in.ConfirmationType != c.confirmation || in.Source != c.source || in.Action != c.kind || in.OperationID != "op" || in.Details["journal_phase"] != "prepared" {
			t.Errorf("%s: %+v", c.kind, in)
		}
		if _, ev, err := NormalizeAudit(in); err != nil || ev == AuditOnU5InsertInvalid {
			t.Errorf("%s: the audit of a journal row is invalid: %v", c.kind, err)
		}
	}
	// The old detach and reconnect never advanced their journal phase, so their
	// audit names the begin's; every other kind names the phase it settled in.
	for kind, want := range map[string]string{KindDetachRepository: PhasePrepared, KindReconnectRepository: PhasePrepared, KindReconnectStorage: PhasePrepared, KindSwitchDefaultStorage: PhaseCatalogCommitted, KindCreateRepository: PhaseCatalogCommitted} {
		r := row(kind, `{}`)
		r.Phase = PhaseCatalogCommitted
		if got := JournalAudit(r, "succeeded", "", nil).Details["journal_phase"]; got != want {
			t.Errorf("%s: journal_phase = %v, want %s", kind, got, want)
		}
	}
	in := JournalAudit(row(KindReconnectRepository, `{"old_path":"/o","new_path":"/n","path":"/p"}`), "succeeded", "", nil)
	if in.OldPath != "/o" || in.NewPath != "/n" {
		t.Errorf("paths = %q %q", in.OldPath, in.NewPath)
	}
	if in := JournalAudit(row(KindCreateRepository, `{"path":"/p"}`), "succeeded", "", nil); in.NewPath != "/p" {
		t.Errorf("a path is the new path: %q", in.NewPath)
	}
}

func TestNormalizeAuditIsIdempotent(t *testing.T) {
	once, _, err := NormalizeAudit(AuditInput{Action: "a"})
	if err != nil {
		t.Fatal(err)
	}
	twice, ev, err := NormalizeAudit(once)
	if err != nil || ev != AuditOnU1InsertSucceeded {
		t.Fatalf("%v %v", ev, err)
	}
	if twice.Actor != once.Actor || twice.Source != once.Source || twice.Result != once.Result || twice.TargetType != once.TargetType {
		t.Fatalf("not idempotent: %+v vs %+v", once, twice)
	}
	if _, ev, err := NormalizeAudit(AuditInput{Action: "a", Result: "nope"}); !errors.Is(err, ErrAuditInvalid) || ev != AuditOnU5InsertInvalid {
		t.Fatalf("invalid = %v %v", ev, err)
	}
}

func TestHostActionStateMapping(t *testing.T) {
	risk := &HostActionResult{Conflict: &HostActionConflict{Type: ConflictStorageRisk}}
	identity := &HostActionResult{Conflict: &HostActionConflict{Type: "repository_identity"}}
	cases := []struct {
		status string
		result *HostActionResult
		want   HostActionState
	}{
		{StatusPending, nil, HostActionPending},
		{StatusHostRunning, nil, HostActionRunning},
		{StatusNeedsDecision, risk, HostActionNeedsDecisionRisk},
		{StatusNeedsDecision, identity, HostActionNeedsDecisionIdentity},
		{StatusNeedsDecision, nil, HostActionNeedsDecisionIdentity},
		{StatusSucceeded, nil, HostActionSucceeded},
		{StatusHostFailed, nil, HostActionFailed},
		{StatusCancelled, nil, HostActionCancelled},
		{StatusExpired, nil, HostActionExpired},
	}
	for _, c := range cases {
		got, err := HostActionStateOf(c.status, c.result)
		if err != nil || got != c.want {
			t.Errorf("%s: %v %v", c.status, got, err)
		}
		if got.Status() != c.status {
			t.Errorf("%s: written back as %s", c.status, got.Status())
		}
	}
	if _, err := HostActionStateOf("lost", nil); err == nil {
		t.Error("unknown status")
	}
}

// Property: the projection is idempotent, only ever moves to expired, and
// never touches a state that is not waiting.
func TestProjectHostAction(t *testing.T) {
	exp := time.Unix(1000, 0)
	for _, s := range hostActionTableStates {
		for _, at := range []time.Time{exp.Add(-time.Second), exp, exp.Add(time.Second)} {
			p := ProjectHostAction(s, exp, at)
			if ProjectHostAction(p, exp, at) != p {
				t.Errorf("%s not idempotent", s)
			}
			waiting := s == HostActionPending || s == HostActionNeedsDecisionRisk || s == HostActionNeedsDecisionIdentity
			switch {
			case waiting && !at.Before(exp):
				if p != HostActionExpired {
					t.Errorf("%s at %v = %s", s, at, p)
				}
			case p != s:
				t.Errorf("%s at %v = %s, want it untouched", s, at, p)
			}
		}
	}
}

func TestResolveEvent(t *testing.T) {
	conflict := &HostActionConflict{Actions: []string{"relocate"}}
	cases := []struct {
		s     HostActionState
		r     Resolution
		acked bool
		want  HostActionEvent
	}{
		{HostActionNeedsDecisionRisk, ResolutionConfirmRisk, true, HostActionOnEResumeRiskAcked},
		{HostActionNeedsDecisionRisk, ResolutionConfirmRisk, false, HostActionOnFResumeRiskNotAcked},
		{HostActionNeedsDecisionRisk, ResolutionUpdateLocation, true, HostActionOnFResumeRiskNotAcked},
		{HostActionNeedsDecisionIdentity, ResolutionUpdateLocation, false, HostActionOnGResolveIdentity},
		{HostActionNeedsDecisionIdentity, ResolutionAddSeparate, false, HostActionOnG2ResolveIdentityNotAllowed},
		{HostActionNeedsDecisionIdentity, "other", false, HostActionOnG2ResolveIdentityNotAllowed},
		{HostActionNeedsDecisionIdentity, ResolutionConfirmRisk, true, HostActionOnG2ResolveIdentityNotAllowed},
	}
	for _, c := range cases {
		if got := ResolveEvent(c.s, conflict, c.r, c.acked); got != c.want {
			t.Errorf("%s %s acked=%v = %s, want %s", c.s, c.r, c.acked, got, c.want)
		}
	}
	// Every other state is refused by the table whichever event it maps to.
	for _, s := range []HostActionState{HostActionPending, HostActionRunning, HostActionSucceeded, HostActionFailed, HostActionCancelled, HostActionExpired} {
		ev := ResolveEvent(s, conflict, ResolutionConfirmRisk, true)
		if _, refusal := HostActionTable.Step(s, ev); refusal == nil {
			t.Errorf("%s accepts a resolution", s)
		}
	}
}

func TestHostActionCreateRules(t *testing.T) {
	id := "00000000-0000-4000-8000-000000000001"
	ok := []HostActionCreate{
		{Kind: HostActionOpenRepository},
		{Kind: HostActionAuthorizeStorageLocation},
		{Kind: HostActionLocateRepository, Summary: HostActionSummary{RepositoryID: id}},
		{Kind: HostActionLocateStorageLocation, Summary: HostActionSummary{StorageLocationID: strings.ToUpper(id)}},
	}
	for _, c := range ok {
		if err := ValidateHostActionCreate(c); err != nil {
			t.Errorf("%+v: %v", c, err)
		}
	}
	bad := []HostActionCreate{
		{Kind: "x"}, {Kind: HostActionLocateRepository}, {Kind: HostActionLocateRepository, Summary: HostActionSummary{RepositoryID: id + "0"}},
		{Kind: HostActionLocateStorageLocation, Summary: HostActionSummary{StorageLocationID: strings.Replace(id, "-", "_", 1)}},
		{Kind: HostActionLocateStorageLocation, Summary: HostActionSummary{StorageLocationID: strings.Replace(id, "0", "z", 1)}},
	}
	for _, c := range bad {
		if err := ValidateHostActionCreate(c); !errors.Is(err, ErrHostActionInvalid) {
			t.Errorf("%+v accepted", c)
		}
	}
	for in, want := range map[time.Duration]time.Duration{0: 10 * time.Minute, -1: 10 * time.Minute, time.Minute: time.Minute, 30 * time.Minute: 30 * time.Minute, time.Hour: 30 * time.Minute} {
		if got := HostActionTTL(in); got != want {
			t.Errorf("ttl %s = %s", in, got)
		}
	}
	a, _ := HostActionRequestHash(HostActionCreate{Kind: HostActionOpenRepository, SessionID: "s"})
	b, _ := HostActionRequestHash(HostActionCreate{Kind: HostActionOpenRepository, SessionID: "s", Actor: "someone else", RequestID: "r", TTL: time.Hour})
	c, _ := HostActionRequestHash(HostActionCreate{Kind: HostActionOpenRepository, SessionID: "t"})
	if a != b || a == c || len(a) != 64 {
		t.Fatalf("the hash covers kind, summary, version and session only: %s %s %s", a, b, c)
	}
}

func TestAcknowledgesRisks(t *testing.T) {
	if !AcknowledgesRisks([]string{" a ", "b", "c"}, []string{"a", "b"}) || AcknowledgesRisks([]string{"a"}, []string{"a", "b"}) || !AcknowledgesRisks(nil, nil) {
		t.Fatal("AcknowledgesRisks")
	}
}

func TestHostActionAuditTargets(t *testing.T) {
	a := HostAction{ActionID: "act", RequestID: "rq", Kind: HostActionLocateRepository, Actor: "web:admin", SelectedPath: "/new",
		Summary: HostActionSummary{RepositoryID: "r1"}, Result: &HostActionResult{Conflict: &HostActionConflict{Type: ConflictStorageRisk, RegisteredPath: "/old"}}}
	in := HostActionAudit(a, StatusSucceeded, &HostActionResult{StorageLocationID: "l1"}, "", "")
	if in.TargetType != "storage_location" || in.TargetID != "l1" || in.ConfirmationType != "storage_risk_confirmed" || in.OldPath != "/old" || in.Result != AuditResultSucceeded || in.Source != "desktop_host" {
		t.Fatalf("audit = %+v", in)
	}
	in = HostActionAudit(HostAction{Kind: HostActionAuthorizeStorageLocation}, StatusHostFailed, nil, "invalid_path", "m")
	if in.TargetType != "storage_location" || in.Result != AuditResultFailed || in.FailureStage != "invalid_path" || in.ConfirmationType != "native_directory_selection" {
		t.Fatalf("audit = %+v", in)
	}
	if in := HostActionAudit(HostAction{Kind: HostActionOpenRepository}, StatusExpired, nil, "", ""); in.Result != AuditResultRejected {
		t.Fatalf("an expired task is rejected: %+v", in)
	}
	if _, _, err := NormalizeAudit(in2(a)); err != nil {
		t.Fatalf("the audit of a host action is invalid: %v", err)
	}
}

func in2(a HostAction) AuditInput { return HostActionAudit(a, StatusSucceeded, nil, "", "") }

func TestTakeAndRefused(t *testing.T) {
	if err := Take(ReachabilityTable, ReachActive, ReachOnMaintenanceBegin, ReachMaintenance); err != nil {
		t.Fatal(err)
	}
	err := Take(ReachabilityTable, ReachActive, ReachOnMaintenanceBegin, ReachOffline)
	if !Refused(err) {
		t.Fatalf("a target the cell does not allow is a refusal: %v", err)
	}
	if !Refused(Take(ReachabilityTable, ReachActive, ReachOnPathCutover, ReachMaintenance)) {
		t.Fatal("a refusing cell")
	}
	if err := TakeDelete(ReachabilityTable, ReachMaintenance, ReachOnDetach); err != nil {
		t.Fatal(err)
	}
	if !Refused(TakeDelete(ReachabilityTable, ReachActive, ReachOnDetach)) || !Refused(TakeDelete(RoleTable, RolePrimary, RoleOnDetach)) {
		t.Fatal("detach is taken only in maintenance and never by the primary")
	}
	if Refused(errors.New("x")) {
		t.Fatal("a plain error is not a refusal")
	}
}
