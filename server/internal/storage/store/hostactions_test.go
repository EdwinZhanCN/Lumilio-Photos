package store_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/table"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/store"
)

var nonce = strings.Repeat("ab", 16)

// desktop is the caller of the cells whose owner refusal is not under test.
var desktop = storage.DesktopCaller()

func createAction(t *testing.T, d *catalogtest.DB, request string, kind storage.HostActionKind) storage.HostAction {
	t.Helper()
	c := write(t, d, acts.Create(storage.HostActionCreate{RequestID: request, Kind: kind, Actor: "web:admin", SessionID: "s1",
		Summary: storage.HostActionSummary{Name: "n"}}, nonce))
	return c.Action
}

func claim(t *testing.T, d *catalogtest.DB, a storage.HostAction) storage.HostAction {
	t.Helper()
	c := write(t, d, acts.Claim(store.Claim{ActionID: a.ActionID, Nonce: nonce, HostInstanceID: "host-1", SelectedPath: "/mnt/x"}))
	return c.Action
}

func TestHostActionCreateReplayAndConflict(t *testing.T) {
	d := open(t)
	a := createAction(t, d, "req-1", storage.HostActionOpenRepository)
	if a.State != storage.HostActionPending || a.Status != "pending" || a.Actor != "web:admin" || a.ExpiresAt.Sub(a.CreatedAt) != storage.HostActionDefaultTTL {
		t.Fatalf("created = %+v", a)
	}
	// Event A: the same request is the same task, in any state.
	again := write(t, d, acts.Create(storage.HostActionCreate{RequestID: "req-1", Kind: storage.HostActionOpenRepository, SessionID: "s1", Summary: storage.HostActionSummary{Name: "n"}}, nonce))
	if !again.Replay || again.Action.ActionID != a.ActionID {
		t.Fatalf("replay = %+v", again)
	}
	// Event B: another request under the id.
	writeErr(t, d, acts.Create(storage.HostActionCreate{RequestID: "req-1", Kind: storage.HostActionAuthorizeStorageLocation, SessionID: "s1", Summary: storage.HostActionSummary{Name: "n"}}, nonce), storage.ErrHostActionConflict)
	writeErr(t, d, acts.Create(storage.HostActionCreate{RequestID: "req-1", Kind: storage.HostActionOpenRepository, SessionID: "other", Summary: storage.HostActionSummary{Name: "n"}}, nonce), storage.ErrHostActionConflict)
	if n := count(t, d, "SELECT COUNT(*) FROM host_actions"); n != 1 {
		t.Fatalf("%d rows", n)
	}
	// An unset TTL is ten minutes, a long one is clamped to thirty.
	long := write(t, d, acts.Create(storage.HostActionCreate{RequestID: "long", Kind: storage.HostActionOpenRepository, TTL: 5 * time.Hour}, nonce)).Action
	if long.ExpiresAt.Sub(long.CreatedAt) != storage.HostActionMaxTTL {
		t.Fatalf("ttl = %s", long.ExpiresAt.Sub(long.CreatedAt))
	}
	// A request id is made when none is given.
	if made := write(t, d, acts.Create(storage.HostActionCreate{Kind: storage.HostActionOpenRepository}, nonce)).Action; made.RequestID == "" {
		t.Fatal("no request id")
	}
}

func TestHostActionCreateValidation(t *testing.T) {
	d := open(t)
	loc := id.Nth(7).String()
	cases := []storage.HostActionCreate{
		{Kind: "format_disk"},
		{Kind: storage.HostActionLocateStorageLocation},
		{Kind: storage.HostActionLocateStorageLocation, Summary: storage.HostActionSummary{StorageLocationID: "nope"}},
		{Kind: storage.HostActionLocateRepository, Summary: storage.HostActionSummary{StorageLocationID: loc}},
	}
	for i, c := range cases {
		writeErr(t, d, acts.Create(c, nonce), storage.ErrHostActionInvalid)
		if n := count(t, d, "SELECT COUNT(*) FROM host_actions"); n != 0 {
			t.Fatalf("case %d wrote a row", i)
		}
	}
	write(t, d, acts.Create(storage.HostActionCreate{Kind: storage.HostActionLocateRepository, Summary: storage.HostActionSummary{RepositoryID: loc}}, nonce))
	writeErr(t, d, acts.Create(storage.HostActionCreate{Kind: storage.HostActionOpenRepository}, "short"), storage.ErrHostActionInvalid)
}

func TestHostActionRunSucceeds(t *testing.T) {
	d := open(t)
	a := createAction(t, d, "r", storage.HostActionOpenRepository)
	// Nonce first.
	writeErr(t, d, acts.Claim(store.Claim{ActionID: a.ActionID, Nonce: "wrong", SelectedPath: "/p"}), storage.ErrHostActionNonceInvalid)
	running := claim(t, d, a)
	if running.State != storage.HostActionRunning || running.HostInstanceID != "host-1" || running.SelectedPath != "/mnt/x" {
		t.Fatalf("claimed = %+v", running)
	}
	// D again is refused: the task is no longer pending.
	writeErr(t, d, acts.Claim(store.Claim{ActionID: a.ActionID, Nonce: nonce, SelectedPath: "/p"}), storage.ErrHostActionNotPending)
	writeErr(t, d, acts.Cancel(a.ActionID, desktop), storage.ErrHostActionNotPending)
	done := write(t, d, acts.Finish(a.ActionID, true, &storage.HostActionResult{RepositoryID: "repo-1", Name: "n"}, "", ""))
	if done.State != storage.HostActionSucceeded || done.CompletedAt == nil || done.Result.RepositoryID != "repo-1" {
		t.Fatalf("done = %+v", done)
	}
	rows := read(t, d, audit.List(store.Filter{}))
	if len(rows) != 1 || rows[0].Action != "open_repository" || rows[0].Result != "succeeded" || rows[0].Source != "desktop_host" ||
		rows[0].TargetType != "repository" || rows[0].TargetID != "repo-1" || rows[0].NewPath != "/mnt/x" || rows[0].ConfirmationType != "native_directory_selection" {
		t.Fatalf("audit = %+v", rows)
	}
	// A terminal task is left as it is, and writes no second audit row.
	again := write(t, d, acts.Finish(a.ActionID, false, nil, "x", "y"))
	if again.State != storage.HostActionSucceeded || count(t, d, "SELECT COUNT(*) FROM lifecycle_audit_events") != 1 {
		t.Fatalf("a finish of a terminal task changed it: %+v", again)
	}
}

func TestHostActionFinishCells(t *testing.T) {
	d := open(t)
	// I from pending is refused (the task was never claimed).
	a := createAction(t, d, "p", storage.HostActionOpenRepository)
	writeErr(t, d, acts.Finish(a.ActionID, true, nil, "", ""), storage.ErrHostActionNotPending)
	// J from pending fails it (an invalid path, before the claim).
	failed := write(t, d, acts.Finish(a.ActionID, false, nil, "invalid_path", "The selected directory is unavailable"))
	if failed.State != storage.HostActionFailed || failed.ErrorCode != "invalid_path" {
		t.Fatalf("failed = %+v", failed)
	}
	if rows := read(t, d, audit.List(store.Filter{})); len(rows) != 1 || rows[0].Result != "failed" || rows[0].FailureStage != "invalid_path" {
		t.Fatalf("audit = %+v", rows)
	}
	// J from a deciding task is refused: it is not running.
	b := createAction(t, d, "q", storage.HostActionOpenRepository)
	stopped := stopAt(t, d, b, storage.HostActionConflict{Type: "repository_identity", Actions: []string{"relocate", "copy"}, RepositoryID: "r9", RegisteredPath: "/old"})
	if stopped.State != storage.HostActionNeedsDecisionIdentity {
		t.Fatalf("stopped = %s", stopped.State)
	}
	writeErr(t, d, acts.Finish(b.ActionID, false, nil, "x", "y"), storage.ErrHostActionNotPending)
}

func stopAt(t *testing.T, d *catalogtest.DB, a storage.HostAction, c storage.HostActionConflict) storage.HostAction {
	t.Helper()
	claim(t, d, a)
	return write(t, d, acts.StopForDecision(a.ActionID, "/mnt/x", c))
}

func TestHostActionRiskPause(t *testing.T) {
	d := open(t)
	a := createAction(t, d, "r", storage.HostActionAuthorizeStorageLocation)
	stopped := stopAt(t, d, a, storage.HostActionConflict{Type: storage.ConflictStorageRisk, RiskWarnings: []string{"remote", "removable"}, Fingerprint: "fp"})
	if stopped.State != storage.HostActionNeedsDecisionRisk || stopped.ErrorCode != "risk_confirmation" || stopped.Result.Conflict.Fingerprint != "fp" {
		t.Fatalf("stopped = %+v", stopped)
	}
	// F: a risk not acknowledged, by the native call and by the resolve route.
	var risk *storage.RiskConfirmationError
	_, err := catalogtest.Write(t, d, acts.Claim(store.Claim{ActionID: a.ActionID, Nonce: nonce, AcknowledgedRisks: []string{"remote"}}))
	if !errors.As(err, &risk) || len(risk.Risks) != 2 {
		t.Fatalf("claim without every risk = %v", err)
	}
	_, err = catalogtest.Write(t, d, acts.Resolve(a.ActionID, desktop, storage.ResolutionConfirmRisk, []string{"removable"}))
	if !errors.As(err, &risk) {
		t.Fatalf("resolve without every risk = %v", err)
	}
	_, err = catalogtest.Write(t, d, acts.Resolve(a.ActionID, desktop, storage.ResolutionUpdateLocation, []string{"remote", "removable"}))
	if !errors.As(err, &risk) {
		t.Fatalf("an identity answer to a risk pause = %v", err)
	}
	if got := read(t, d, acts.ByID(a.ActionID, epoch)).Action; got.State != storage.HostActionNeedsDecisionRisk {
		t.Fatalf("a refusal changed the state: %s", got.State)
	}
	// E: every risk acknowledged resumes it on the stored path and host.
	resumed := write(t, d, acts.Resolve(a.ActionID, desktop, storage.ResolutionConfirmRisk, []string{"removable", "remote", "extra"}))
	if resumed.State != storage.HostActionRunning || resumed.SelectedPath != "/mnt/x" {
		t.Fatalf("resumed = %+v", resumed)
	}
	// Or by the native execute call (E) on a second task.
	b := createAction(t, d, "r2", storage.HostActionAuthorizeStorageLocation)
	stopAt(t, d, b, storage.HostActionConflict{Type: storage.ConflictStorageRisk, RiskWarnings: []string{"remote"}})
	got := write(t, d, acts.Claim(store.Claim{ActionID: b.ActionID, Nonce: nonce, SelectedPath: "/ignored", AcknowledgedRisks: []string{"remote"}})).Action
	if got.State != storage.HostActionRunning || got.SelectedPath != "/mnt/x" || got.HostInstanceID != "host-1" {
		t.Fatalf("native resume = %+v", got)
	}
}

func TestHostActionIdentityPause(t *testing.T) {
	d := open(t)
	conflict := storage.HostActionConflict{Type: "repository_identity", Actions: []string{"relocate"}, RepositoryID: "r9", RegisteredPath: "/old"}
	a := createAction(t, d, "i", storage.HostActionOpenRepository)
	stopAt(t, d, a, conflict)
	// A native execute is not a decision (D from needs_decision is refused).
	writeErr(t, d, acts.Claim(store.Claim{ActionID: a.ActionID, Nonce: nonce, SelectedPath: "/p"}), storage.ErrHostActionNotPending)
	// G2: confirm_risk, an unknown answer, and one the conflict does not allow.
	for _, r := range []storage.Resolution{storage.ResolutionConfirmRisk, "teleport", storage.ResolutionAddSeparate} {
		writeErr(t, d, acts.Resolve(a.ActionID, desktop, r, nil), storage.ErrHostActionResolution)
	}
	got := write(t, d, acts.Resolve(a.ActionID, desktop, storage.ResolutionUpdateLocation, nil))
	if got.State != storage.HostActionRunning {
		t.Fatalf("resolved = %s", got.State)
	}
	// Settling it records the identity confirmation and the old path.
	write(t, d, acts.Finish(a.ActionID, true, &storage.HostActionResult{RepositoryID: "r9"}, "", ""))
	rows := read(t, d, audit.List(store.Filter{}))
	if len(rows) != 1 || rows[0].ConfirmationType != "update_location" || rows[0].OldPath != "/old" {
		t.Fatalf("audit = %+v", rows)
	}
	// G, E and F from a task that is not at a decision: DecisionNeeded.
	p := createAction(t, d, "pp", storage.HostActionOpenRepository)
	writeErr(t, d, acts.Resolve(p.ActionID, desktop, storage.ResolutionConfirmRisk, nil), storage.ErrHostActionDecisionNeeded)
	writeErr(t, d, acts.Resolve(p.ActionID, desktop, storage.ResolutionUpdateLocation, nil), storage.ErrHostActionDecisionNeeded)
}

func TestHostActionStopForDecisionNeedsRunning(t *testing.T) {
	d := open(t)
	a := createAction(t, d, "s", storage.HostActionOpenRepository)
	writeErr(t, d, acts.StopForDecision(a.ActionID, "/p", storage.HostActionConflict{Type: storage.ConflictStorageRisk}), storage.ErrHostActionNotPending)
	writeErr(t, d, acts.StopForDecision(a.ActionID, "/p", storage.HostActionConflict{Type: "repository_identity"}), storage.ErrHostActionNotPending)
}

func TestHostActionBindVersion(t *testing.T) {
	d := open(t)
	a := createAction(t, d, "b", storage.HostActionOpenRepository)
	writeErr(t, d, acts.BindVersion(a.ActionID, nonce, 0), storage.ErrHostActionInvalid)
	writeErr(t, d, acts.BindVersion(a.ActionID, "nope", 3), storage.ErrHostActionNonceInvalid)
	got := write(t, d, acts.BindVersion(a.ActionID, nonce, 3))
	if got.ExpectedVersion != 3 {
		t.Fatalf("version = %d", got.ExpectedVersion)
	}
	d.SetNow(epoch.Add(time.Minute))
	same := write(t, d, acts.BindVersion(a.ActionID, nonce, 3))
	if !same.UpdatedAt.Equal(got.UpdatedAt) {
		t.Fatal("binding the same version wrote")
	}
	if rebound := write(t, d, acts.BindVersion(a.ActionID, nonce, 4)); rebound.ExpectedVersion != 4 {
		t.Fatalf("rebind = %d", rebound.ExpectedVersion)
	}
	// Running, finished and expired tasks refuse a binding.
	claim(t, d, a)
	writeErr(t, d, acts.BindVersion(a.ActionID, nonce, 5), storage.ErrHostActionNotPending)
	writeErr(t, d, acts.BindVersion("00000000-0000-4000-8000-00000000ffff", nonce, 5), storage.ErrHostActionNotFound)
}

func TestHostActionCancel(t *testing.T) {
	d := open(t)
	a := createAction(t, d, "c", storage.HostActionOpenRepository)
	got := write(t, d, acts.Cancel(a.ActionID, desktop))
	if got.State != storage.HostActionCancelled || got.ErrorCode != "cancelled" || got.CompletedAt == nil {
		t.Fatalf("cancelled = %+v", got)
	}
	writeErr(t, d, acts.Cancel(a.ActionID, desktop), storage.ErrHostActionNotPending)
	// A deciding task cancels too.
	b := createAction(t, d, "c2", storage.HostActionOpenRepository)
	stopAt(t, d, b, storage.HostActionConflict{Type: storage.ConflictStorageRisk, RiskWarnings: []string{"x"}})
	if got := write(t, d, acts.Cancel(b.ActionID, desktop)); got.State != storage.HostActionCancelled {
		t.Fatalf("deciding cancel = %s", got.State)
	}
}

func TestHostActionExpiryIsProjectedAndStored(t *testing.T) {
	d := open(t)
	a := createAction(t, d, "e", storage.HostActionOpenRepository)
	after := epoch.Add(storage.HostActionDefaultTTL)
	// Every read projects the expiry, stored or not.
	if got := read(t, d, acts.ByID(a.ActionID, after)).Action; got.State != storage.HostActionExpired || got.ErrorCode != "expired" {
		t.Fatalf("projected = %+v", got)
	}
	if got := read(t, d, acts.ByID(a.ActionID, after.Add(-time.Microsecond))).Action; got.State != storage.HostActionPending {
		t.Fatalf("one tick before expiry = %s", got.State)
	}
	if list := read(t, d, acts.ListPending(after)); len(list) != 0 {
		t.Fatalf("an expired task is listed: %v", list)
	}
	if list := read(t, d, acts.ListPending(epoch)); len(list) != 1 {
		t.Fatalf("pending = %v", list)
	}
	// The stored row is still pending until a write stores it (L).
	if got := count(t, d, "SELECT COUNT(*) FROM host_actions WHERE status = 'pending'"); got != 1 {
		t.Fatalf("stored pending = %d", got)
	}
	// A claim past the expiry stores `expired` and answers it.
	d.SetNow(after)
	c := write(t, d, acts.Claim(store.Claim{ActionID: a.ActionID, Nonce: nonce, SelectedPath: "/p"}))
	if !c.Expired || c.Action.Status != "expired" {
		t.Fatalf("claim past expiry = %+v", c)
	}
	if got := count(t, d, "SELECT COUNT(*) FROM host_actions WHERE status = 'expired'"); got != 1 {
		t.Fatalf("stored expired = %d", got)
	}
	// Cancel past the expiry is refused.
	b := createAction(t, d, "e2", storage.HostActionOpenRepository)
	d.SetNow(after.Add(storage.HostActionDefaultTTL))
	writeErr(t, d, acts.Cancel(b.ActionID, desktop), storage.ErrHostActionNotPending)
	// ExpirePending stores what is left, a running task is untouched.
	r := createAction(t, d, "e3", storage.HostActionOpenRepository)
	claim(t, d, r)
	if n := write(t, d, acts.ExpirePending()); n != 1 {
		t.Fatalf("ExpirePending = %d, want the one pending task", n)
	}
	if got := read(t, d, acts.ByID(r.ActionID, d0())).Action; got.State != storage.HostActionRunning {
		t.Fatalf("a running task expired: %s", got.State)
	}
}

func d0() time.Time { return epoch.Add(25 * time.Hour) }

func TestHostActionRestartRecovery(t *testing.T) {
	d := open(t)
	a := createAction(t, d, "m1", storage.HostActionOpenRepository)
	claim(t, d, a)
	stale := createAction(t, d, "m2", storage.HostActionOpenRepository)
	decided := createAction(t, d, "m3", storage.HostActionOpenRepository)
	stopAt(t, d, decided, storage.HostActionConflict{Type: storage.ConflictStorageRisk, RiskWarnings: []string{"x"}})
	_ = stale
	d.SetNow(epoch.Add(storage.HostActionDefaultTTL / 2))
	if n := write(t, d, acts.RecoverInterrupted()); n != 1 {
		t.Fatalf("returned to pending = %d", n)
	}
	got := read(t, d, acts.ByID(a.ActionID, epoch.Add(storage.HostActionDefaultTTL/2))).Action
	if got.State != storage.HostActionPending || got.HostInstanceID != "" || got.SelectedPath != "" || got.ErrorCode != "interrupted" {
		t.Fatalf("recovered = %+v", got)
	}
	if got := read(t, d, acts.ByID(decided.ActionID, epoch)).Action; got.State != storage.HostActionNeedsDecisionRisk {
		t.Fatalf("a deciding task changed: %s", got.State)
	}
	// A restart after the TTL also expires the stale ones.
	d.SetNow(epoch.Add(storage.HostActionDefaultTTL))
	write(t, d, acts.RecoverInterrupted())
	if n := count(t, d, "SELECT COUNT(*) FROM host_actions WHERE status = 'expired'"); n != 3 {
		t.Fatalf("expired after the TTL = %d", n)
	}
}

func TestHostActionListForActorIsActorScoped(t *testing.T) {
	d := open(t)
	alice, bob := int64(register(t, d, "alice")), int64(register(t, d, "bob"))
	mk := func(req string, uid int64, kind storage.HostActionKind) storage.HostAction {
		return write(t, d, acts.Create(storage.HostActionCreate{RequestID: req, Kind: kind, ActorUserID: &uid}, nonce)).Action
	}
	a1 := mk("a1", alice, storage.HostActionOpenRepository)
	mk("b1", bob, storage.HostActionOpenRepository)
	a2 := mk("a2", alice, storage.HostActionAuthorizeStorageLocation)
	claim(t, d, a1)
	got := read(t, d, acts.ListForActor(alice, epoch))
	if len(got) != 2 {
		t.Fatalf("alice's tasks = %d", len(got))
	}
	for _, g := range got {
		if g.ActorUserID == nil || *g.ActorUserID != alice {
			t.Fatalf("another actor's task: %+v", g)
		}
	}
	_ = a2
	// Finished tasks are not listed.
	write(t, d, acts.Cancel(a2.ActionID, desktop))
	if got := read(t, d, acts.ListForActor(alice, epoch)); len(got) != 1 {
		t.Fatalf("after a cancel = %d", len(got))
	}
}

func TestHostActionIdentityConflictWithNoActionsFails(t *testing.T) {
	d := open(t)
	a := createAction(t, d, "dup", storage.HostActionOpenRepository)
	claim(t, d, a)
	got := write(t, d, acts.StopForDecision(a.ActionID, "/mnt/x", storage.HostActionConflict{Type: "repository_identity", RepositoryID: "r9"}))
	if got.State != storage.HostActionFailed || got.ErrorCode != "duplicate_identity_online" {
		t.Fatalf("stopped = %s / %s", got.State, got.ErrorCode)
	}
	if rows := read(t, d, audit.List(store.Filter{})); len(rows) != 1 || rows[0].Result != "failed" || rows[0].FailureStage != "duplicate_identity_online" {
		t.Fatalf("audit = %+v", rows)
	}
}

func TestHostActionFinishOfAProjectedExpiredRowIsANoOp(t *testing.T) {
	d := open(t)
	a := createAction(t, d, "late", storage.HostActionOpenRepository)
	d.SetNow(epoch.Add(storage.HostActionDefaultTTL))
	got, err := catalogtest.Write(t, d, acts.Finish(a.ActionID, false, nil, "invalid_path", "x"))
	if err != nil || got.State != storage.HostActionExpired {
		t.Fatalf("finish = %+v, %v", got, err)
	}
	if n := count(t, d, "SELECT COUNT(*) FROM lifecycle_audit_events"); n != 0 {
		t.Fatalf("%d audit rows", n)
	}
}

// hostRefusal says err is cause joined with host-action's (from, ev) refusal.
func hostRefusal(t *testing.T, err, cause error, from storage.HostActionState, ev storage.HostActionEvent) {
	t.Helper()
	var r *table.Refusal
	if !errors.Is(err, cause) || !errors.As(err, &r) || r.Machine != "host-action" || r.State != string(from) || r.Event != string(ev) {
		t.Fatalf("err = %v, want %v from host-action %s x %s", err, cause, from, ev)
	}
}

// The create is `(none)` x N Create: the row is stored in the state the cell
// names; B's refusal is the cell's.
func TestHostActionCreateStepsTheNoneRow(t *testing.T) {
	d := open(t)
	a := createAction(t, d, "n", storage.HostActionOpenRepository)
	if n := count(t, d, "SELECT COUNT(*) FROM host_actions WHERE status = 'pending'"); n != 1 || a.State != storage.HostActionPending {
		t.Fatalf("created %s, %d pending rows", a.State, n)
	}
	_, err := catalogtest.Write(t, d, acts.Create(storage.HostActionCreate{RequestID: "n", Kind: storage.HostActionAuthorizeStorageLocation}, nonce))
	hostRefusal(t, err, storage.ErrHostActionConflict, storage.HostActionPending, storage.HostActionOnBCreateConflict)
}

// The stored status is the outcome of `(none)` x N Create, not a constant: a
// cell that leads elsewhere stores that state's status.
func TestHostActionCreateStoresTheCellsState(t *testing.T) {
	d := open(t)
	withHostActionCell(t, table.Go(storage.HostActionNone, storage.HostActionOnNCreate, storage.HostActionRunning))
	a := createAction(t, d, "n", storage.HostActionOpenRepository)
	if n := count(t, d, "SELECT COUNT(*) FROM host_actions WHERE status = 'running'"); n != 1 || a.State != storage.HostActionRunning {
		t.Fatalf("created %s, %d running rows", a.State, n)
	}
}

// withHostActionCell replaces one cell of storage.HostActionTable until the
// test ends, to show that a store function takes its outcome from the cell.
// No test of this package runs in parallel.
func withHostActionCell(t *testing.T, c table.Cell[storage.HostActionState, storage.HostActionEvent]) {
	t.Helper()
	orig := storage.HostActionTable
	var cells []table.Cell[storage.HostActionState, storage.HostActionEvent]
	for _, s := range orig.States() {
		for _, e := range orig.Events() {
			if s == c.From && e == c.Event {
				cells = append(cells, c)
				continue
			}
			outs, refusal := orig.Step(s, e)
			cell := table.Cell[storage.HostActionState, storage.HostActionEvent]{From: s, Event: e, Next: outs}
			var r *table.Refusal
			if errors.As(refusal, &r) {
				cell.Refuses, cell.Reason = true, r.Reason
			}
			cells = append(cells, cell)
		}
	}
	storage.HostActionTable = table.New("host-action", orig.States(), orig.Events(), cells...)
	t.Cleanup(func() { storage.HostActionTable = orig })
}

// Every write on an action id that names no row is the (none) row's cell:
// not found, but the Desktop's cancel, which is not pending.
func TestHostActionWritesOnNoRowStepTheNoneRow(t *testing.T) {
	d := open(t)
	missing := id.Nth(4041).String()
	admin := storage.AdminCaller(1)
	try := func(w func() error, cause error, ev storage.HostActionEvent) {
		t.Helper()
		hostRefusal(t, w(), cause, storage.HostActionNone, ev)
	}
	try(func() error { _, err := catalogtest.Write(t, d, acts.BindVersion(missing, nonce, 2)); return err },
		storage.ErrHostActionNotFound, storage.HostActionOnCBindVersion)
	try(func() error {
		_, err := catalogtest.Write(t, d, acts.Claim(store.Claim{ActionID: missing, Nonce: nonce, SelectedPath: "/p"}))
		return err
	}, storage.ErrHostActionNotFound, storage.HostActionOnDNativeExecute)
	try(func() error {
		_, err := catalogtest.Write(t, d, acts.Resolve(missing, admin, storage.ResolutionConfirmRisk, nil))
		return err
	}, storage.ErrHostActionNotFound, storage.HostActionOnEResumeRiskAcked)
	try(func() error { _, err := catalogtest.Write(t, d, acts.Cancel(missing, admin)); return err },
		storage.ErrHostActionNotFound, storage.HostActionOnHCancel)
	try(func() error { _, err := catalogtest.Write(t, d, acts.Cancel(missing, desktop)); return err },
		storage.ErrHostActionNotPending, storage.HostActionOnHCancel)
	try(func() error { _, err := catalogtest.Write(t, d, acts.Finish(missing, true, nil, "", "")); return err },
		storage.ErrHostActionNotFound, storage.HostActionOnIRunSucceeds)
	try(func() error {
		_, err := catalogtest.Write(t, d, acts.Finish(missing, false, nil, "x", "y"))
		return err
	},
		storage.ErrHostActionNotFound, storage.HostActionOnJRunFails)
	try(func() error {
		_, err := catalogtest.Write(t, d, acts.StopForDecision(missing, "/p", storage.HostActionConflict{Type: storage.ConflictStorageRisk}))
		return err
	}, storage.ErrHostActionNotFound, storage.HostActionOnK1RunStopsForRisk)
	if n := count(t, d, "SELECT COUNT(*) FROM host_actions"); n != 0 {
		t.Fatalf("%d rows", n)
	}
}

// The resolve and cancel routes refuse a caller who did not create the task,
// or a task whose actor is gone, first: before the status, the risk gate and
// the decision (api/storage/hostactions.go:150-152, :168-170, :184-207). The
// Desktop's cancel checks no owner (E119).
func TestHostActionOwnerRefusalComesFirst(t *testing.T) {
	d := open(t)
	alice, bob := int64(register(t, d, "alice")), int64(register(t, d, "bob"))
	mk := func(req string, uid *int64) storage.HostAction {
		return write(t, d, acts.Create(storage.HostActionCreate{RequestID: req, Kind: storage.HostActionOpenRepository, ActorUserID: uid}, nonce)).Action
	}
	other := storage.AdminCaller(bob)
	// A pending task: resolve would be DecisionNeeded, cancel would succeed.
	p := mk("p", &alice)
	_, err := catalogtest.Write(t, d, acts.Resolve(p.ActionID, other, storage.ResolutionConfirmRisk, nil))
	hostRefusal(t, err, storage.ErrHostActionNotOwned, storage.HostActionPending, storage.HostActionOnEResumeRiskAcked)
	_, err = catalogtest.Write(t, d, acts.Resolve(p.ActionID, other, storage.ResolutionUpdateLocation, nil))
	hostRefusal(t, err, storage.ErrHostActionNotOwned, storage.HostActionPending, storage.HostActionOnEResumeRiskAcked)
	_, err = catalogtest.Write(t, d, acts.Cancel(p.ActionID, other))
	hostRefusal(t, err, storage.ErrHostActionNotOwned, storage.HostActionPending, storage.HostActionOnHCancel)
	if got := read(t, d, acts.ByID(p.ActionID, epoch)).Action; got.State != storage.HostActionPending {
		t.Fatalf("a refused cancel changed the task: %s", got.State)
	}
	// A risk pause: the owner refusal before the risk gate (F) and G2.
	r := mk("r", &alice)
	stopAt(t, d, r, storage.HostActionConflict{Type: storage.ConflictStorageRisk, RiskWarnings: []string{"remote"}})
	_, err = catalogtest.Write(t, d, acts.Resolve(r.ActionID, other, storage.ResolutionConfirmRisk, nil))
	hostRefusal(t, err, storage.ErrHostActionNotOwned, storage.HostActionNeedsDecisionRisk, storage.HostActionOnFResumeRiskNotAcked)
	// An identity pause: before G2.
	i := mk("i", &alice)
	stopAt(t, d, i, storage.HostActionConflict{Type: "repository_identity", Actions: []string{"relocate"}})
	_, err = catalogtest.Write(t, d, acts.Resolve(i.ActionID, other, "teleport", nil))
	hostRefusal(t, err, storage.ErrHostActionNotOwned, storage.HostActionNeedsDecisionIdentity, storage.HostActionOnG2ResolveIdentityNotAllowed)
	_, err = catalogtest.Write(t, d, acts.Resolve(i.ActionID, other, storage.ResolutionUpdateLocation, nil))
	hostRefusal(t, err, storage.ErrHostActionNotOwned, storage.HostActionNeedsDecisionIdentity, storage.HostActionOnGResolveIdentity)
	// The creator gets on.
	if got := write(t, d, acts.Resolve(i.ActionID, storage.AdminCaller(alice), storage.ResolutionUpdateLocation, nil)); got.State != storage.HostActionRunning {
		t.Fatalf("the creator's resolve = %s", got.State)
	}
	// A cancelled task: the owner refusal before NotPending.
	c := mk("c", &alice)
	write(t, d, acts.Cancel(c.ActionID, storage.AdminCaller(alice)))
	_, err = catalogtest.Write(t, d, acts.Cancel(c.ActionID, other))
	hostRefusal(t, err, storage.ErrHostActionNotOwned, storage.HostActionCancelled, storage.HostActionOnHCancel)
	// A task with no actor refuses every administrator; the Desktop cancels it.
	o := mk("o", nil)
	_, err = catalogtest.Write(t, d, acts.Cancel(o.ActionID, storage.AdminCaller(alice)))
	hostRefusal(t, err, storage.ErrHostActionNotOwned, storage.HostActionPending, storage.HostActionOnHCancel)
	if got := write(t, d, acts.Cancel(o.ActionID, desktop)); got.State != storage.HostActionCancelled {
		t.Fatalf("the Desktop's cancel = %s", got.State)
	}
}

// The Desktop's bind and execute refuse a wrong nonce first: before the
// status, and before the risk gate of a risk pause (host_action.go:299-301,
// :514-516).
func TestHostActionNonceRefusalComesFirst(t *testing.T) {
	d := open(t)
	a := createAction(t, d, "n1", storage.HostActionOpenRepository)
	claim(t, d, a)
	_, err := catalogtest.Write(t, d, acts.BindVersion(a.ActionID, "wrong", 3))
	hostRefusal(t, err, storage.ErrHostActionNonceInvalid, storage.HostActionRunning, storage.HostActionOnCBindVersion)
	_, err = catalogtest.Write(t, d, acts.Claim(store.Claim{ActionID: a.ActionID, Nonce: "wrong", SelectedPath: "/p"}))
	hostRefusal(t, err, storage.ErrHostActionNonceInvalid, storage.HostActionRunning, storage.HostActionOnDNativeExecute)
	write(t, d, acts.Finish(a.ActionID, true, nil, "", ""))
	_, err = catalogtest.Write(t, d, acts.Claim(store.Claim{ActionID: a.ActionID, Nonce: "wrong", SelectedPath: "/p"}))
	hostRefusal(t, err, storage.ErrHostActionNonceInvalid, storage.HostActionSucceeded, storage.HostActionOnDNativeExecute)
	// A risk pause: the nonce before the acknowledgement (F), and F's
	// refusal is the cell's.
	r := createAction(t, d, "n2", storage.HostActionAuthorizeStorageLocation)
	stopAt(t, d, r, storage.HostActionConflict{Type: storage.ConflictStorageRisk, RiskWarnings: []string{"remote"}})
	_, err = catalogtest.Write(t, d, acts.Claim(store.Claim{ActionID: r.ActionID, Nonce: "wrong"}))
	hostRefusal(t, err, storage.ErrHostActionNonceInvalid, storage.HostActionNeedsDecisionRisk, storage.HostActionOnFResumeRiskNotAcked)
	_, err = catalogtest.Write(t, d, acts.Claim(store.Claim{ActionID: r.ActionID, Nonce: "wrong", AcknowledgedRisks: []string{"remote"}}))
	hostRefusal(t, err, storage.ErrHostActionNonceInvalid, storage.HostActionNeedsDecisionRisk, storage.HostActionOnEResumeRiskAcked)
	_, err = catalogtest.Write(t, d, acts.Claim(store.Claim{ActionID: r.ActionID, Nonce: nonce}))
	var risk *storage.RiskConfirmationError
	var ref *table.Refusal
	if !errors.As(err, &risk) || !errors.As(err, &ref) || ref.Event != string(storage.HostActionOnFResumeRiskNotAcked) {
		t.Fatalf("F by the Desktop = %v", err)
	}
	if got := read(t, d, acts.ByID(r.ActionID, epoch)).Action; got.State != storage.HostActionNeedsDecisionRisk || got.ExpectedVersion != 0 {
		t.Fatalf("a refused call changed the task: %+v", got)
	}
}
