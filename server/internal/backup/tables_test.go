package backup

import (
	"errors"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/table"
	"lumilio.dev/server/internal/kernel/table/tabletest"
)

// The three tables are compared with their machine files cell by cell
// (DESIGN 5.3); restore-operation is the one amendment 537 changed.
func TestTablesConformToMachineFiles(t *testing.T) {
	t.Run("catalog-backup-request", func(t *testing.T) { tabletest.Conform(t, RequestTable) })
	t.Run("restore-journal", func(t *testing.T) { tabletest.Conform(t, JournalTable) })
	t.Run("restore-operation", func(t *testing.T) { tabletest.Conform(t, OperationTable) })
}

func named[S comparable](outs []table.Outcome[S], s S) bool {
	for _, o := range outs {
		if o.Kind == table.To && o.State == s {
			return true
		}
	}
	return false
}

// Invariant: decide and Take never produce a state a cell does not name, and a
// refusing cell answers its refusal.
func TestDecideNeverLeavesTheCell(t *testing.T) {
	checkDecide(t, RequestTable)
	checkDecide(t, JournalTable)
	checkDecide(t, OperationTable)
}

func checkDecide[S, E comparable](t *testing.T, tbl *table.Table[S, E]) {
	t.Helper()
	for _, from := range tbl.States() {
		for _, ev := range tbl.Events() {
			outs, refusal := tbl.Step(from, ev)
			for _, want := range tbl.States() {
				to, err := decide(tbl, from, ev, want)
				switch {
				case named(outs, want):
					if err != nil || to != want {
						t.Errorf("%s: %v x %v -> %v: got %v, %v", tbl.Name(), from, ev, want, to, err)
					}
				case err == nil:
					t.Errorf("%s: %v x %v -> %v accepted but the cell does not name it", tbl.Name(), from, ev, want)
				case refusal != nil && !Refused(err):
					t.Errorf("%s: %v x %v -> %v: a refusing cell gave %v", tbl.Name(), from, ev, want, err)
				case refusal == nil && !errors.Is(err, ErrTarget):
					t.Errorf("%s: %v x %v -> %v: want ErrTarget, got %v", tbl.Name(), from, ev, want, err)
				}
				if err := Take(tbl, from, ev, want); (err == nil) != named(outs, want) {
					t.Errorf("%s: Take %v x %v -> %v = %v", tbl.Name(), from, ev, want, err)
				}
			}
		}
	}
}

// ---- catalog-backup-request ----

func TestRequestOf(t *testing.T) {
	for _, c := range []struct {
		found bool
		state string
		want  RequestState
		bad   bool
	}{
		{false, "", RequestNone, false},
		{false, "pending", RequestNone, false},
		{true, "pending", RequestPending, false},
		{true, "completed", RequestCompleted, false},
		{true, "failed", RequestFailed, false},
		{true, "(none)", RequestNone, true},
		{true, "running", RequestNone, true},
	} {
		got, err := RequestOf(c.found, c.state)
		if got != c.want || (err != nil) != c.bad {
			t.Errorf("RequestOf(%v, %q) = %v, %v", c.found, c.state, got, err)
		}
	}
}

// E1, E2: a request is created from the (none) row; an existing one refuses
// (the key).
func TestDecideRequestCellByCell(t *testing.T) {
	for _, forced := range []bool{true, false} {
		for _, from := range RequestTable.States() {
			got, err := DecideRequest(from, forced)
			if from == RequestNone {
				if err != nil || got != RequestPending {
					t.Errorf("forced %v: (none) = %v, %v; want pending", forced, got, err)
				}
				continue
			}
			if !Refused(err) || got != from {
				t.Errorf("forced %v: %v = %v, %v; want the cell's refusal", forced, from, got, err)
			}
		}
	}
}

// E9: pending runs, settled is the duplicate refusal, (none) is stale.
func TestDecideDeliveryCellByCell(t *testing.T) {
	want := map[RequestState]Delivery{
		RequestNone: DeliverStale, RequestPending: DeliverRun,
		RequestCompleted: DeliverDuplicate, RequestFailed: DeliverDuplicate,
	}
	for _, from := range RequestTable.States() {
		got, err := DecideDelivery(from)
		if got != want[from] {
			t.Errorf("%v: %v, want %v", from, got, want[from])
		}
		if dup := got == DeliverDuplicate; dup != (errors.Is(err, ErrDuplicate) && Refused(err)) {
			t.Errorf("%v: error %v", from, err)
		}
		if got != DeliverDuplicate && err != nil {
			t.Errorf("%v: error %v", from, err)
		}
	}
}

// E3-E5: the state each run leads to (a snapshot or a skip completes the
// request through E6) and whether it settles.
func TestDecideRunCellByCell(t *testing.T) {
	type out struct {
		to      RequestState
		settle  bool
		refused bool
	}
	want := map[RequestState]map[Run]out{
		RequestNone: {RunSnapshot: {RequestNone, false, true}, RunSkipped: {RequestNone, false, true}, RunError: {RequestNone, false, true}},
		RequestPending: {RunSnapshot: {RequestCompleted, true, false}, RunSkipped: {RequestCompleted, true, false},
			RunError: {RequestPending, false, false}},
	}
	for _, from := range RequestTable.States() {
		for _, r := range []Run{RunSnapshot, RunSkipped, RunError} {
			to, settle, err := DecideRun(from, r)
			outs, refusal := RequestTable.Step(from, mustEvent(t, r))
			w, ok := want[from][r]
			if !ok {
				// The settled rows: their cell's one outcome, never a settle.
				if len(outs) != 1 || to != outs[0].State || settle || err != nil {
					t.Errorf("%v x %v = %v, %v, %v (cell %v %v)", from, r, to, settle, err, outs, refusal)
				}
				continue
			}
			if to != w.to || settle != w.settle || Refused(err) != w.refused || (!w.refused && err != nil) {
				t.Errorf("%v x %v = %v, %v, %v; want %+v", from, r, to, settle, err, w)
			}
		}
	}
	if _, _, err := DecideRun(RequestPending, Run(9)); !errors.Is(err, ErrTarget) {
		t.Errorf("unknown run: %v", err)
	}
}

func mustEvent(t *testing.T, r Run) RequestEvent {
	t.Helper()
	ev, err := r.event()
	if err != nil {
		t.Fatal(err)
	}
	return ev
}

// E6: pending is written completed; settled is the duplicate and (none) the
// stale refusal, neither written.
func TestDecideSettleCellByCell(t *testing.T) {
	for _, from := range RequestTable.States() {
		to, write, err := DecideSettle(from)
		switch from {
		case RequestPending:
			if to != RequestCompleted || !write || err != nil {
				t.Errorf("pending: %v, %v, %v", to, write, err)
			}
		case RequestNone:
			if write || !errors.Is(err, ErrStale) || !Refused(err) {
				t.Errorf("(none): %v, %v, %v", to, write, err)
			}
		case RequestCompleted, RequestFailed:
			if write || !errors.Is(err, ErrDuplicate) || !Refused(err) || to != from {
				t.Errorf("%v: %v, %v, %v", from, to, write, err)
			}
		}
	}
}

// ---- restore-journal ----

func TestJournalOf(t *testing.T) {
	if s, err := JournalOf(false, "staged"); s != JournalNone || err != nil {
		t.Errorf("no marker: %v, %v", s, err)
	}
	for _, s := range JournalTable.States() {
		got, err := JournalOf(true, string(s))
		if s == JournalNone {
			if err == nil {
				t.Errorf("a marker in state (none) was accepted")
			}
			continue
		}
		if got != s || err != nil {
			t.Errorf("%v: %v, %v", s, got, err)
		}
	}
	if _, err := JournalOf(true, "swapping"); err == nil {
		t.Error("an unknown state was accepted")
	}
}

// E1 with no marker, E8 with any: only (none) stages, everything else is the
// in-progress refusal.
func TestDecideStageCellByCell(t *testing.T) {
	for _, from := range JournalTable.States() {
		to, err := DecideStage(from)
		if from == JournalNone {
			if to != JournalStaged || err != nil {
				t.Errorf("(none): %v, %v", to, err)
			}
			continue
		}
		if !errors.Is(err, ErrRestoreInProgress) || !Refused(err) || to != from {
			t.Errorf("%v: %v, %v", from, to, err)
		}
	}
}

func TestStatusOfEveryMarkerState(t *testing.T) {
	want := map[JournalState]OperationState{
		JournalNone: OperationNone, JournalStaged: OperationInstalling, JournalPreviousPreserved: OperationInstalling,
		JournalActiveInstalled: OperationVerifying, JournalVerified: OperationVerifying, JournalCompleted: OperationCompleted,
		JournalRollbackStarted: OperationRollingBack, JournalFailedPreserved: OperationRollingBack,
		JournalPreviousRestored: OperationRollingBack,
	}
	for _, s := range JournalTable.States() {
		if got := StatusOf(s); got != want[s] {
			t.Errorf("StatusOf(%v) = %v, want %v", s, got, want[s])
		}
		if Rollback(s) != (want[s] == OperationRollingBack) || Applied(s) != (want[s] == OperationVerifying) {
			t.Errorf("%v: rollback %v applied %v", s, Rollback(s), Applied(s))
		}
		// The status E5 writes is one the operation table takes from a
		// staged record (amendment 025).
		if s != JournalNone && s != JournalCompleted {
			if err := Take(OperationTable, OperationStaged, OperationOnE5StartupApply, StatusOf(s)); err != nil {
				t.Errorf("E5 of a staged record for marker %v: %v", s, err)
			}
		}
	}
}

// ---- restore-operation ----

func TestOperationOf(t *testing.T) {
	for _, s := range OperationTable.States() {
		got, err := OperationOf(string(s))
		if s == OperationNone {
			if err == nil {
				t.Error("status (none) accepted")
			}
			continue
		}
		if got != s || err != nil {
			t.Errorf("%v: %v, %v", s, got, err)
		}
	}
	if _, err := OperationOf("done"); err == nil {
		t.Error("unknown status accepted")
	}
}

func TestTerminalAndAt(t *testing.T) {
	now := time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)
	for _, s := range OperationTable.States() {
		term := s == OperationCompleted || s == OperationRolledBack || s == OperationFailed
		if Terminal(s) != term {
			t.Errorf("Terminal(%v) = %v", s, Terminal(s))
		}
		before := now.Add(-time.Hour)
		o := Operation{ID: "x", Status: OperationStaged, CompletedAt: &before}.At(s, now, "rp")
		if o.Status != s || !o.UpdatedAt.Equal(now) || o.RestorePoint != "rp" || (o.CompletedAt != nil) != term ||
			(term && !o.CompletedAt.Equal(now)) {
			t.Errorf("At(%v) = %+v", s, o)
		}
	}
}

// E1 with no record, E12 with one: a terminal or pre-apply record is replaced
// by a staged one; a record of a restore being applied refuses.
func TestDecideCreateCellByCell(t *testing.T) {
	ok := map[OperationState]bool{
		OperationNone: true, OperationStaged: true, OperationRestartRequested: true,
		OperationCompleted: true, OperationRolledBack: true, OperationFailed: true,
	}
	for _, from := range OperationTable.States() {
		to, err := DecideCreate(from)
		if ok[from] {
			if to != OperationStaged || err != nil {
				t.Errorf("%v: %v, %v", from, to, err)
			}
			continue
		}
		if !errors.Is(err, ErrRestoreInProgress) || !Refused(err) || to != from {
			t.Errorf("%v: %v, %v; want the in-progress refusal", from, to, err)
		}
	}
}

// noWrite is every outcome of restore-operation.md that writes no record,
// read from the machine file: the `-> (none)` of the (none) row (no record
// and none made: no marker, an empty operation_id, E4 and E13 with no
// record; amendment 538) and E13 of a terminal record ("terminal; nothing to
// settle"). Every other outcome a cell names is a write of that status.
var noWrite = map[[3]string]bool{
	{"(none)", "E2 accept", "(none)"}:                    true,
	{"(none)", "E3 acceptance_failed", "(none)"}:         true,
	{"(none)", "E4 restart_rejected", "(none)"}:          true,
	{"(none)", "E5 startup_apply", "(none)"}:             true,
	{"(none)", "E6 installed", "(none)"}:                 true,
	{"(none)", "E7 health_ok", "(none)"}:                 true,
	{"(none)", "E8 health_failed", "(none)"}:             true,
	{"(none)", "E9 rollback_done", "(none)"}:             true,
	{"(none)", "E10 install_error", "(none)"}:            true,
	{"(none)", "E11 rollback_error", "(none)"}:           true,
	{"(none)", "E13 orphan_settled", "(none)"}:           true,
	{"completed", "E13 orphan_settled", "completed"}:     true,
	{"rolled_back", "E13 orphan_settled", "rolled_back"}: true,
	{"failed", "E13 orphan_settled", "failed"}:           true,
}

// DecideOperation writes every outcome a cell names except the no-write set
// above, and refuses or rejects every state a cell does not name.
func TestDecideOperationCellByCell(t *testing.T) {
	seen := 0
	for _, from := range OperationTable.States() {
		for _, ev := range OperationTable.Events() {
			outs, refusal := OperationTable.Step(from, ev)
			for _, want := range OperationTable.States() {
				to, write, err := DecideOperation(from, ev, want)
				key := [3]string{string(from), string(ev), string(want)}
				switch {
				case !named(outs, want):
					if err == nil || write || to != from {
						t.Errorf("%v x %v want %v: %v %v %v (cell %v, refusal %v)", from, ev, want, to, write, err, outs, refusal)
					}
					if refusal != nil && !Refused(err) {
						t.Errorf("%v x %v want %v: a refusing cell gave %v", from, ev, want, err)
					}
				case noWrite[key]:
					seen++
					if to != want || write || err != nil {
						t.Errorf("%v x %v want %v: %v %v %v; want no write", from, ev, want, to, write, err)
					}
				default:
					if to != want || !write || err != nil {
						t.Errorf("%v x %v want %v: %v %v %v; want a write", from, ev, want, to, write, err)
					}
				}
			}
		}
	}
	if seen != len(noWrite) {
		t.Errorf("%d of the %d no-write outcomes are cells of the table", seen, len(noWrite))
	}
}

// Amendment 538: the (none) row of a marker event takes the status the
// marker's event names (the record made from the marker) and refuses E2 and
// E3 with no marker; E1's failure write is failed from (none) and staged.
func TestAmendment538Cells(t *testing.T) {
	for _, c := range []struct {
		from OperationState
		ev   OperationEvent
		want OperationState
	}{
		{OperationNone, OperationOnE1Stage, OperationFailed},
		{OperationStaged, OperationOnE1Stage, OperationFailed},
		{OperationNone, OperationOnE2Accept, OperationRestartRequested},
		{OperationNone, OperationOnE3AcceptanceFailed, OperationFailed},
		{OperationNone, OperationOnE5StartupApply, OperationInstalling},
		{OperationNone, OperationOnE6Installed, OperationVerifying},
		{OperationNone, OperationOnE7HealthOk, OperationCompleted},
		{OperationNone, OperationOnE8HealthFailed, OperationRollingBack},
		{OperationNone, OperationOnE9RollbackDone, OperationRolledBack},
		{OperationNone, OperationOnE10InstallError, OperationFailed},
		{OperationNone, OperationOnE11RollbackError, OperationFailed},
	} {
		if to, write, err := DecideOperation(c.from, c.ev, c.want); to != c.want || !write || err != nil {
			t.Errorf("%v x %v: %v %v %v", c.from, c.ev, to, write, err)
		}
	}
	for _, ev := range []OperationEvent{OperationOnE2Accept, OperationOnE3AcceptanceFailed} {
		if err := RefuseOperation(OperationNone, ev); !Refused(err) {
			t.Errorf("(none) x %v with no marker: %v", ev, err)
		}
	}
	if err := RefuseOperation(OperationNone, OperationOnE7HealthOk); !errors.Is(err, ErrTarget) {
		t.Errorf("(none) x E7 does not refuse: %v", err)
	}
	if to, write, err := DecideOperation(OperationNone, OperationOnE4RestartRejected, OperationFailed); write || err == nil || to != OperationNone {
		t.Errorf("(none) x E4 makes no record: %v %v %v", to, write, err)
	}
}

// Amendment 537: E10 and E11 write failed beside any kept marker, E5 follows
// the marker from rolled_back and failed, and an accept whose sync failed is
// cancelled to failed.
func TestAmendment537Cells(t *testing.T) {
	for _, c := range []struct {
		from OperationState
		ev   OperationEvent
		want OperationState
	}{
		{OperationRolledBack, OperationOnE10InstallError, OperationFailed},
		{OperationRolledBack, OperationOnE11RollbackError, OperationFailed},
		{OperationCompleted, OperationOnE10InstallError, OperationFailed},
		{OperationFailed, OperationOnE10InstallError, OperationFailed},
		{OperationFailed, OperationOnE11RollbackError, OperationFailed},
		{OperationStaged, OperationOnE11RollbackError, OperationFailed},
		{OperationRestartRequested, OperationOnE11RollbackError, OperationFailed},
		{OperationInstalling, OperationOnE11RollbackError, OperationFailed},
		{OperationVerifying, OperationOnE11RollbackError, OperationFailed},
		{OperationRolledBack, OperationOnE5StartupApply, OperationRollingBack},
		{OperationRolledBack, OperationOnE8HealthFailed, OperationRollingBack},
		{OperationFailed, OperationOnE5StartupApply, OperationCompleted},
		{OperationRestartRequested, OperationOnE3AcceptanceFailed, OperationFailed},
	} {
		to, write, err := DecideOperation(c.from, c.ev, c.want)
		if to != c.want || !write || err != nil {
			t.Errorf("%v x %v: %v %v %v", c.from, c.ev, to, write, err)
		}
	}
	// completed x E11 stays refused.
	if _, write, err := DecideOperation(OperationCompleted, OperationOnE11RollbackError, OperationFailed); write || !Refused(err) {
		t.Errorf("completed x E11: %v %v", write, err)
	}
}

// E13: a record that is not terminal is settled failed; a terminal one and
// no record are left as they are.
func TestDecideOrphanCellByCell(t *testing.T) {
	for _, from := range OperationTable.States() {
		to, write, err := DecideOrphan(from)
		switch {
		case from == OperationNone:
			if to != OperationNone || write || err != nil {
				t.Errorf("(none): %v %v %v", to, write, err)
			}
		case Terminal(from):
			if to != from || write || err != nil {
				t.Errorf("%v: %v %v %v", from, to, write, err)
			}
		default:
			if to != OperationFailed || !write || err != nil {
				t.Errorf("%v: %v %v %v", from, to, write, err)
			}
		}
	}
}
