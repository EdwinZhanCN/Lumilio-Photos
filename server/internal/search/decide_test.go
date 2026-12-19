package search

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/table"
)

func rrow(requested, applied uint64) *ReindexRow {
	return &ReindexRow{Receipt: id.Nth(1), Tasks: []Task{TaskOCR}, Limit: 200, Priority: 1, Requested: requested, Applied: applied}
}

func TestReindexOf(t *testing.T) {
	for _, c := range []struct {
		r    *ReindexRow
		want ReindexState
	}{
		{nil, ReindexAbsent}, {rrow(1, 0), ReindexPaging}, {rrow(3, 2), ReindexPaging}, {rrow(3, 3), ReindexFinished},
	} {
		if got := ReindexOf(c.r); got != c.want {
			t.Errorf("%+v: %v, want %v", c.r, got, c.want)
		}
	}
}

func TestReindexDue(t *testing.T) {
	if k, ok := ReindexDue(rrow(4, 3)); !ok || k.Revision != 4 || k.Receipt != id.Nth(1) {
		t.Errorf("paging row: %+v %v", k, ok)
	}
	if _, ok := ReindexDue(rrow(4, 4)); ok {
		t.Error("a finished row is due")
	}
	if _, ok := ReindexDue(nil); ok {
		t.Error("no row is due")
	}
}

// E1: a new request row from every state.
func TestDecideReindexRequestEveryCell(t *testing.T) {
	to, err := DecideReindexRequest(ReindexAbsent)
	if err != nil || to != ReindexPaging {
		t.Errorf("(none): %v, %v", to, err)
	}
	for _, from := range []ReindexState{ReindexPaging, ReindexFinished} {
		if to, err := DecideReindexRequest(from); !refused(err) || to != from {
			t.Errorf("%v: %v, %v: a receipt id is new, so an existing row refuses", from, to, err)
		}
	}
}

func TestReindexRequestValidate(t *testing.T) {
	ok := ReindexRequest{Receipt: id.Nth(1), Tasks: []Task{TaskOCR}, Limit: 200, Priority: 1}
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
	for name, mut := range map[string]func(*ReindexRequest){
		"no receipt": func(r *ReindexRequest) { r.Receipt = id.ID{} },
		"no tasks":   func(r *ReindexRequest) { r.Tasks = nil },
		"blank task": func(r *ReindexRequest) { r.Tasks = []Task{" "} },
		"limit 0":    func(r *ReindexRequest) { r.Limit = 0 },
		"limit 501":  func(r *ReindexRequest) { r.Limit = 501 },
		"priority 0": func(r *ReindexRequest) { r.Priority = 0 },
		"priority 4": func(r *ReindexRequest) { r.Priority = 4 },
	} {
		r := ok
		mut(&r)
		if err := r.Validate(); !errors.Is(err, ErrIncomplete) || errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// E2 to E5: every cell a page commit reaches.
func TestDecideReindexPageEveryCell(t *testing.T) {
	more := PageClaim{Revision: 2, More: true}
	last := PageClaim{Revision: 2}
	off := PageClaim{Revision: 2, Disabled: true}
	cases := []struct {
		name  string
		row   *ReindexRow
		claim PageClaim
		want  PageDecision
	}{
		{"(none) x E2", nil, more, PageDecision{Outcome: CommitStale, Event: ReindexE2PageCommittedMore, To: ReindexAbsent}},
		{"(none) x E3", nil, last, PageDecision{Outcome: CommitStale, Event: ReindexE3PageCommittedLast, To: ReindexAbsent}},
		{"(none) x E5", nil, off, PageDecision{Outcome: CommitStale, Event: ReindexE5SettingsDisableAllTasks, To: ReindexAbsent}},
		{"paging x E2", rrow(2, 1), more, PageDecision{Outcome: CommitApplied, Event: ReindexE2PageCommittedMore, To: ReindexPaging, Advance: true}},
		{"paging x E3", rrow(2, 1), last, PageDecision{Outcome: CommitApplied, Event: ReindexE3PageCommittedLast, To: ReindexFinished, Finish: true}},
		{"paging x E5", rrow(2, 1), off, PageDecision{Outcome: CommitApplied, Event: ReindexE5SettingsDisableAllTasks, To: ReindexFinished, Finish: true}},
		{"paging x E4 (older revision)", rrow(3, 2), more, PageDecision{Outcome: CommitStale, Event: ReindexE4PageRedeliveredOrStale, To: ReindexPaging}},
		{"paging x E4 (newer revision)", rrow(1, 0), last, PageDecision{Outcome: CommitStale, Event: ReindexE4PageRedeliveredOrStale, To: ReindexPaging}},
		{"finished x E2", rrow(2, 2), more, PageDecision{Outcome: CommitDuplicate, Event: ReindexE2PageCommittedMore, To: ReindexFinished}},
		{"finished x E3", rrow(2, 2), last, PageDecision{Outcome: CommitDuplicate, Event: ReindexE3PageCommittedLast, To: ReindexFinished}},
		{"finished x E5", rrow(2, 2), off, PageDecision{Outcome: CommitDuplicate, Event: ReindexE5SettingsDisableAllTasks, To: ReindexFinished}},
		{"finished x E4", rrow(5, 5), last, PageDecision{Outcome: CommitStale, Event: ReindexE4PageRedeliveredOrStale, To: ReindexFinished}},
	}
	for _, c := range cases {
		got, err := DecideReindexPage(c.row, c.claim)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

// Invariant: a page decision is an outcome of its cell, whatever the row and
// the claim, and a refusal-only cell never applies anything.
func TestDecideReindexPageNeverLeavesTheCell(t *testing.T) {
	for req := uint64(1); req <= 3; req++ {
		for app := uint64(0); app <= req; app++ {
			for _, row := range []*ReindexRow{nil, rrow(req, app)} {
				for rev := uint64(1); rev <= 4; rev++ {
					for _, c := range []PageClaim{{Revision: rev}, {Revision: rev, More: true}, {Revision: rev, Disabled: true}} {
						d, err := DecideReindexPage(row, c)
						if err != nil {
							t.Errorf("%+v %+v: %v", row, c, err)
							continue
						}
						from := ReindexOf(row)
						outs, refusal := ReindexTable.Step(from, d.Event)
						in := false
						for _, o := range outs {
							in = in || (o.Kind == table.To && o.State == d.To)
						}
						if !in && (refusal == nil || d.To != from || d.Outcome == CommitApplied) {
							t.Errorf("%+v %+v: %v x %v -> %v is not an outcome", row, c, from, d.Event, d.To)
						}
						if d.Outcome == CommitApplied && (d.Advance == d.Finish || (d.Advance && d.To != ReindexPaging) || (d.Finish && d.To != ReindexFinished)) {
							t.Errorf("%+v %+v: applied page %+v", row, c, d)
						}
					}
				}
			}
		}
	}
}

// ---------------------------------------------------------------------------

func TestOutboxOf(t *testing.T) {
	for _, c := range []struct {
		meta, box bool
		want      OutboxState
	}{
		{false, false, OutboxNoRow}, {true, false, OutboxClean}, {true, true, OutboxPending}, {false, true, OutboxPending},
	} {
		if got := OutboxOf(c.meta, c.box); got != c.want {
			t.Errorf("OutboxOf(%v,%v) = %v, want %v", c.meta, c.box, got, c.want)
		}
	}
}

// E1: pending from every state.
func TestDecideOCRSavedEveryCell(t *testing.T) {
	for _, from := range []OutboxState{OutboxNoRow, OutboxPending, OutboxClean} {
		if to, err := DecideOCRSaved(from); err != nil || to != OutboxPending {
			t.Errorf("%v: %v, %v", from, to, err)
		}
	}
}

// E3: the row is deleted only while it holds the acknowledged revision.
func TestDecideAcknowledgeEveryCell(t *testing.T) {
	cases := []struct {
		name       string
		from       OutboxState
		row, entry int64
		want       Acknowledge
		refuse     bool
	}{
		{"pending, same revision", OutboxPending, 4, 4, Acknowledge{To: OutboxClean, Delete: true}, false},
		{"pending, newer row", OutboxPending, 5, 4, Acknowledge{To: OutboxPending}, false},
		{"clean", OutboxClean, 0, 4, Acknowledge{To: OutboxClean}, true},
		{"(no row)", OutboxNoRow, 0, 4, Acknowledge{To: OutboxNoRow}, true},
	}
	for _, c := range cases {
		got, err := DecideAcknowledge(c.from, c.row, c.entry)
		if refused(err) != c.refuse || (err != nil && !c.refuse) {
			t.Errorf("%s: %v", c.name, err)
		}
		if got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

// E4: the rebuild clears what it read; a newer row stays pending.
func TestDecideIndexRebuiltEveryCell(t *testing.T) {
	cases := []struct {
		from      OutboxState
		row, read int64
		want      OutboxState
	}{
		{OutboxPending, 3, 3, OutboxClean},
		{OutboxPending, 2, 3, OutboxClean},
		{OutboxPending, 4, 3, OutboxPending},
		{OutboxClean, 0, 3, OutboxClean},
	}
	for _, c := range cases {
		if to, err := DecideIndexRebuilt(c.from, c.row, c.read); err != nil || to != c.want {
			t.Errorf("%v row %d read %d: %v, %v", c.from, c.row, c.read, to, err)
		}
	}
	if to, err := DecideIndexRebuilt(OutboxNoRow, 0, 3); !refused(err) || to != OutboxNoRow {
		t.Errorf("(no row): %v, %v", to, err)
	}
}

// ---------------------------------------------------------------------------

func prow(source, version, applied uint64, terminal string) *PassRow {
	return &PassRow{Source: source, Version: version, Applied: applied, TerminalError: terminal}
}

func TestPassOfAndDue(t *testing.T) {
	for _, c := range []struct {
		r    *PassRow
		want PassState
		due  bool
	}{
		{nil, PassAbsent, false},
		{prow(1, 1, 0, ""), PassRunning, true},
		{prow(3, 3, 3, ""), PassIdle, false},
		{prow(3, 3, 3, "late"), PassIdle, false},
		{prow(3, 3, 1, "boom"), PassFailed, false},
	} {
		if got := PassOf(c.r); got != c.want {
			t.Errorf("%+v: %v, want %v", c.r, got, c.want)
		}
		k, due := PassDue(c.r)
		if due != c.due || (due && (k.Source != c.r.Source || k.Version != c.r.Version)) {
			t.Errorf("%+v: due %v %+v", c.r, due, k)
		}
	}
}

// E1 (I-6): a pass opens when the outbox has rows and there is no row or the
// previous pass is idle; the pass counter is the row's own.
func TestDecideOpenEveryCell(t *testing.T) {
	cases := []struct {
		from PassState
		rows bool
		want PassOpen
	}{
		{PassAbsent, true, PassOpen{To: PassRunning, Write: true}},
		{PassAbsent, false, PassOpen{To: PassAbsent}},
		{PassIdle, true, PassOpen{To: PassRunning, Write: true}},
		{PassIdle, false, PassOpen{To: PassIdle}},
		{PassRunning, true, PassOpen{To: PassRunning}},
		{PassRunning, false, PassOpen{To: PassRunning}},
		{PassFailed, true, PassOpen{To: PassFailed}},
		{PassFailed, false, PassOpen{To: PassFailed}},
	}
	for _, c := range cases {
		got, err := DecideOpen(c.from, c.rows)
		if err != nil || got != c.want {
			t.Errorf("%v rows=%v: got %+v, %v, want %+v", c.from, c.rows, got, err, c.want)
		}
	}
}

// E2 to E5: every cell an OCR batch commit reaches.
func TestDecidePassCommitEveryCell(t *testing.T) {
	more := PassClaim{Source: 2, Version: 2}
	done := PassClaim{Source: 2, Version: 2, Complete: true}
	old := PassClaim{Source: 1, Version: 1, Complete: true}
	cases := []struct {
		name  string
		row   *PassRow
		claim PassClaim
		want  PassCommit
	}{
		{"(none) x E2", nil, more, PassCommit{Outcome: CommitStale, Event: PassE2BatchAppliedMore, To: PassAbsent}},
		{"(none) x E3", nil, done, PassCommit{Outcome: CommitStale, Event: PassE3BatchAppliedComplete, To: PassAbsent}},
		{"(none) x E4", nil, old, PassCommit{Outcome: CommitStale, Event: PassE3BatchAppliedComplete, To: PassAbsent}},
		{"idle x E5", prow(2, 2, 2, ""), done, PassCommit{Outcome: CommitDuplicate, Event: PassE5DuplicateBatch, To: PassIdle}},
		{"idle x E4", prow(2, 2, 2, ""), old, PassCommit{Outcome: CommitStale, Event: PassE4StaleBatch, To: PassIdle}},
		{"running x E2", prow(2, 2, 1, ""), more, PassCommit{Outcome: CommitApplied, Event: PassE2BatchAppliedMore, To: PassRunning, Acknowledge: true}},
		{"running x E3", prow(2, 2, 1, ""), done, PassCommit{Outcome: CommitApplied, Event: PassE3BatchAppliedComplete, To: PassIdle, Acknowledge: true, Advance: true}},
		{"running x E4 (source)", prow(3, 3, 2, ""), done, PassCommit{Outcome: CommitStale, Event: PassE4StaleBatch, To: PassRunning}},
		{"running x E4 (version)", prow(2, 3, 1, ""), done, PassCommit{Outcome: CommitStale, Event: PassE4StaleBatch, To: PassRunning}},
		{"failed x E2", prow(2, 2, 1, "boom"), more, PassCommit{Outcome: CommitApplied, Event: PassE2BatchAppliedMore, To: PassFailed, Acknowledge: true}},
		{"failed x E3", prow(2, 2, 1, "boom"), done, PassCommit{Outcome: CommitApplied, Event: PassE3BatchAppliedComplete, To: PassIdle, Acknowledge: true, Advance: true}},
		{"failed x E4", prow(3, 3, 1, "boom"), done, PassCommit{Outcome: CommitStale, Event: PassE4StaleBatch, To: PassFailed}},
	}
	for _, c := range cases {
		got, err := DecidePassCommit(c.row, c.claim)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

// E6: a pass with work left records the failure of its own delivery; a
// delivery of another pass finds the row moved on and writes nothing
// (amendment 495).
func TestDecidePassFailEveryCell(t *testing.T) {
	cases := []struct {
		name     string
		row      *PassRow
		src, ver uint64
		want     PassState
		write    bool
		refuse   bool
	}{
		{"(none)", nil, 2, 2, PassAbsent, false, false},
		{"idle", prow(2, 2, 2, ""), 2, 2, PassIdle, false, true},
		{"idle, moved", prow(3, 3, 3, ""), 2, 2, PassIdle, false, true},
		{"running", prow(2, 2, 1, ""), 2, 2, PassFailed, true, false},
		{"running, another source", prow(3, 2, 1, ""), 2, 2, PassRunning, false, false},
		{"running, another version", prow(2, 3, 1, ""), 2, 2, PassRunning, false, false},
		{"running, the next pass", prow(3, 3, 2, ""), 2, 2, PassRunning, false, false},
		{"failed overwrites", prow(2, 2, 1, "old"), 2, 2, PassFailed, true, false},
		{"failed, moved", prow(3, 3, 2, "old"), 2, 2, PassFailed, false, false},
	}
	for _, c := range cases {
		to, write, err := DecidePassFail(c.row, c.src, c.ver, "boom")
		if refused(err) != c.refuse || (err != nil && !c.refuse) {
			t.Errorf("%s: %v", c.name, err)
		}
		if to != c.want || write != c.write {
			t.Errorf("%s: got %v %v, want %v %v", c.name, to, write, c.want, c.write)
		}
		if err != nil {
			continue
		}
		outs, _ := PassTable.Step(PassOf(c.row), PassE6TerminalFailure)
		named := false
		for _, o := range outs {
			named = named || (o.Kind == table.To && o.State == to)
		}
		if !named {
			t.Errorf("%s: %v is not an outcome of the cell %v", c.name, to, outs)
		}
	}
	if _, _, err := DecidePassFail(prow(2, 2, 1, ""), 2, 2, " "); !errors.Is(err, ErrIncomplete) {
		t.Errorf("blank message: %v", err)
	}
	if _, _, err := DecidePassFail(prow(2, 2, 1, ""), 0, 2, "x"); !errors.Is(err, ErrIncomplete) {
		t.Errorf("no source: %v", err)
	}
	if _, _, err := DecidePassFail(prow(2, 2, 1, ""), 2, 0, "x"); !errors.Is(err, ErrIncomplete) {
		t.Errorf("no version: %v", err)
	}
}

// E7: the administrator's retry reopens a failed pass and accepts nothing else.
func TestDecidePassRetryEveryCell(t *testing.T) {
	for from, want := range map[PassState]PassState{PassAbsent: PassAbsent, PassFailed: PassRunning} {
		if to, err := DecidePassRetry(from); err != nil || to != want {
			t.Errorf("%v: %v, %v", from, to, err)
		}
	}
	for _, from := range []PassState{PassIdle, PassRunning} {
		if to, err := DecidePassRetry(from); !refused(err) || to != from {
			t.Errorf("%v: %v, %v", from, to, err)
		}
	}
}

// ---------------------------------------------------------------------------

func vrow(mode string, count, trained int64, pending bool) VectorRow {
	return VectorRow{Mode: mode, RowCount: count, Trained: trained, Pending: pending}
}

func TestVectorOf(t *testing.T) {
	for _, c := range []struct {
		r    VectorRow
		want VectorState
	}{
		{vrow("flat", 0, 0, false), VectorFlatClean}, {vrow("flat", 0, 0, true), VectorFlatPending},
		{vrow("ann", 9000, 9000, false), VectorAnnClean}, {vrow("ann", 9000, 9000, true), VectorAnnPending},
	} {
		if got := VectorOf(c.r); got != c.want {
			t.Errorf("%+v: %v, want %v", c.r, got, c.want)
		}
	}
}

// E4 to E9: every cell the policy step reaches, each outcome of it.
func TestDecideMaintainEveryCell(t *testing.T) {
	type want struct {
		ev      VectorEvent
		to      VectorState
		mode    string
		pending bool
		trained int64
	}
	cases := []struct {
		name   string
		row    VectorRow
		train  Train
		want   want
		refuse bool
	}{
		{"flat_clean: nothing due", vrow("flat", 10, 0, false), TrainOK, want{ev: VectorE7MaintainClearPending, to: VectorFlatClean, mode: "flat"}, true},
		{"ann_clean: nothing due", vrow("ann", 9000, 9000, false), TrainOK, want{ev: VectorE7MaintainClearPending, to: VectorAnnClean, mode: "ann", trained: 9000}, true},
		{"flat_pending under the threshold", vrow("flat", 4999, 0, true), TrainOK, want{ev: VectorE7MaintainClearPending, to: VectorFlatClean, mode: "flat"}, false},
		{"ann_pending under the threshold", vrow("ann", 4999, 9000, true), TrainOK, want{ev: VectorE6MaintainToFlat, to: VectorFlatClean, mode: "flat"}, false},
		{"flat_pending trains", vrow("flat", 5000, 0, true), TrainOK, want{ev: VectorE4MaintainFlatToAnn, to: VectorAnnClean, mode: "ann", trained: 5000}, false},
		{"flat_pending training fails", vrow("flat", 5000, 0, true), TrainFailed, want{ev: VectorE8TrainingFailed, to: VectorFlatClean, mode: "flat"}, false},
		{"flat_pending training raced", vrow("flat", 5000, 0, true), TrainChanged, want{ev: VectorE9TrainingSnapshotChanged, to: VectorFlatPending, mode: "flat", pending: true}, false},
		{"ann_pending untrained retrains", vrow("ann", 6000, 0, true), TrainOK, want{ev: VectorE5MaintainAnnRetrain, to: VectorAnnClean, mode: "ann", trained: 6000}, false},
		{"ann_pending doubled retrains", vrow("ann", 10000, 5000, true), TrainOK, want{ev: VectorE5MaintainAnnRetrain, to: VectorAnnClean, mode: "ann", trained: 10000}, false},
		{"ann_pending halved retrains", vrow("ann", 5200, 10500, true), TrainOK, want{ev: VectorE5MaintainAnnRetrain, to: VectorAnnClean, mode: "ann", trained: 5200}, false},
		{"ann_pending retraining fails", vrow("ann", 10000, 5000, true), TrainFailed, want{ev: VectorE8TrainingFailed, to: VectorFlatClean, mode: "flat"}, false},
		{"ann_pending retraining raced", vrow("ann", 10000, 5000, true), TrainChanged, want{ev: VectorE9TrainingSnapshotChanged, to: VectorAnnPending, mode: "ann", pending: true, trained: 5000}, false},
		{"ann_pending inside the band clears", vrow("ann", 7000, 6000, true), TrainOK, want{ev: VectorE7MaintainClearPending, to: VectorAnnClean, mode: "ann", trained: 6000}, false},
	}
	for _, c := range cases {
		got, err := DecideMaintain(c.row, c.train)
		if refused(err) != c.refuse || (err != nil && !c.refuse) {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if got.Event != c.want.ev || got.To != c.want.to || got.Mode != c.want.mode || got.Pending != c.want.pending || got.Trained != c.want.trained || got.Write == c.refuse {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
	if _, err := DecideMaintain(vrow("flat", 5000, 0, true), Train(99)); !errors.Is(err, ErrTarget) {
		t.Errorf("unknown training outcome: %v", err)
	}
}

// Invariant: whatever the row and the training, a maintenance step is an
// outcome of its cell.
func TestDecideMaintainNeverLeavesTheCell(t *testing.T) {
	for _, mode := range []string{"flat", "ann"} {
		for _, count := range []int64{0, 4999, 5000, 7000, 10000, 20000} {
			for _, trained := range []int64{0, 5000, 8000, 12000} {
				for _, pending := range []bool{false, true} {
					for _, train := range []Train{TrainOK, TrainFailed, TrainChanged} {
						r := vrow(mode, count, trained, pending)
						m, err := DecideMaintain(r, train)
						if err != nil && !refused(err) {
							t.Errorf("%+v %v: %v", r, train, err)
							continue
						}
						if m.To != VectorOf(VectorRow{Mode: m.Mode, Pending: m.Pending}) {
							t.Errorf("%+v %v: state %v does not match mode %q pending %v", r, train, m.To, m.Mode, m.Pending)
						}
						outs, _ := VectorTable.Step(VectorOf(r), m.Event)
						in := false
						for _, o := range outs {
							in = in || (o.Kind == table.To && o.State == m.To)
						}
						if err == nil && !in {
							t.Errorf("%+v %v: %v x %v -> %v is not an outcome", r, train, VectorOf(r), m.Event, m.To)
						}
					}
				}
			}
		}
	}
}

// E3's own outcome, one case per cell: the repair only, before the policy.
func TestDecideReconcileE3Cells(t *testing.T) {
	cases := []struct {
		name    string
		row     VectorRow
		counted int64
		to      VectorState
	}{
		{"flat_clean in step", vrow("flat", 10, 0, false), 10, VectorFlatClean},
		{"flat_clean repaired", vrow("flat", 10, 0, false), 12, VectorFlatPending},
		{"flat_pending", vrow("flat", 10, 0, true), 12, VectorFlatPending},
		{"ann_clean in step", vrow("ann", 9000, 9000, false), 9000, VectorAnnClean},
		{"ann_clean repaired", vrow("ann", 9000, 9000, false), 9100, VectorAnnPending},
		{"ann_pending", vrow("ann", 9000, 9000, true), 9100, VectorAnnPending},
	}
	for _, c := range cases {
		got, err := DecideReconcile(c.row, c.counted, TrainFailed)
		if err != nil || got.To != c.to {
			t.Errorf("%s: %+v, %v; want E3 -> %v", c.name, got, err, c.to)
		}
	}
}

// E3: the reconcile repairs a mismatch and runs the policy once.
func TestDecideReconcileEveryCell(t *testing.T) {
	cases := []struct {
		name    string
		row     VectorRow
		counted int64
		train   Train
		repair  bool
		to      VectorState
		err     bool
	}{
		{"flat_clean, in step", vrow("flat", 10, 0, false), 10, TrainFailed, false, VectorFlatClean, false},
		{"flat_clean, count off, small", vrow("flat", 10, 0, false), 12, TrainFailed, true, VectorFlatClean, false},
		{"flat_clean, count off, large, training fails", vrow("flat", 10, 0, false), 6000, TrainFailed, true, VectorFlatClean, false},
		{"flat_clean, count off, large, training raced", vrow("flat", 10, 0, false), 6000, TrainChanged, true, VectorFlatPending, false},
		{"flat_pending, small", vrow("flat", 4000, 0, true), 4000, TrainFailed, false, VectorFlatClean, false},
		{"flat_pending, large, trains", vrow("flat", 6000, 0, true), 6000, TrainOK, false, VectorAnnClean, false},
		{"flat_pending, large, training fails", vrow("flat", 6000, 0, true), 6000, TrainFailed, false, VectorFlatClean, false},
		{"ann_clean, in step", vrow("ann", 9000, 9000, false), 9000, TrainFailed, false, VectorAnnClean, false},
		{"ann_pending, small", vrow("ann", 100, 9000, true), 100, TrainFailed, false, VectorFlatClean, false},
		{"ann_pending, in band", vrow("ann", 9500, 9000, true), 9500, TrainFailed, false, VectorAnnClean, false},
		{"ann_pending, retrains", vrow("ann", 19000, 9000, true), 19000, TrainOK, false, VectorAnnClean, false},
		// E3 is the repair; the policy that follows is its own event.
		{"flat_clean, count off, large, trains", vrow("flat", 10, 0, false), 6000, TrainOK, true, VectorAnnClean, false},
		{"ann_clean, count off, small", vrow("ann", 9000, 9000, false), 100, TrainFailed, true, VectorFlatClean, false},
	}
	for _, c := range cases {
		got, err := DecideReconcile(c.row, c.counted, c.train)
		if c.err {
			if !errors.Is(err, ErrTarget) && !refused(err) {
				t.Errorf("%s: want the cell's refusal or ErrTarget, got %v", c.name, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if got.Repair != c.repair || got.After.To != c.to {
			t.Errorf("%s: got %+v, want repair %v to %v", c.name, got, c.repair, c.to)
		}
	}
}
