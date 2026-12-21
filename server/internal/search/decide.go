package search

import (
	"errors"
	"fmt"
	"strings"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/table"
)

// Decisions of the machines asset-reindex-request, ocr-index-outbox,
// ocr-projection-pass and semantic-vector-index. Each reads one cell of its
// table; a store loads the facts, calls the decision, and applies the state it
// returns or writes nothing. The followers of the schema (the lifecycle and
// delete triggers of the outbox, the counting triggers of the vector index)
// take the events no Go caller raises, so they have no decision here.

// CommitOutcome is what a commit of a prepared page or batch did, as the old
// coordinator reported it (catalog_handlers.go:508-575).
type CommitOutcome int

const (
	// CommitApplied: the row matched and the prepared work was applied.
	CommitApplied CommitOutcome = iota + 1
	// CommitDuplicate: the row had already been applied at this revision;
	// nothing is written.
	CommitDuplicate
	// CommitStale: no row, or the row's revision moved on; nothing is written.
	CommitStale
)

func (o CommitOutcome) String() string {
	switch o {
	case CommitApplied:
		return "applied"
	case CommitDuplicate:
		return "duplicate"
	case CommitStale:
		return "stale"
	}
	return fmt.Sprintf("commit(%d)", int(o))
}

// ignoreRefusal turns a cell's refusal into the commit's own outcome: the
// refusals of the commit events name what the coordinator answered
// (OutcomeStale, OutcomeDuplicate), which the caller reads from the outcome.
func ignoreRefusal(err error) error {
	var r *table.Refusal
	if errors.As(err, &r) {
		return nil
	}
	return err
}

// ---------------------------------------------------------------------------
// asset-reindex-request

// ReindexRow is one row of asset_reindex_requests.
type ReindexRow struct {
	Receipt id.ID
	// Repository is the Repository the rebuild is scoped to, the zero id for
	// every one.
	Repository    id.ID
	Tasks         []Task
	Limit         int
	Cursor        string // empty for the first page
	MissingOnly   bool
	ResetSemantic bool
	// Priority is the service class of the stage requests, 1..3.
	Priority  int
	Requested uint64
	Applied   uint64
}

// ReindexOf is the state of a row; nil is Absent.
func ReindexOf(r *ReindexRow) ReindexState {
	switch {
	case r == nil:
		return ReindexAbsent
	case r.Applied >= r.Requested:
		return ReindexFinished
	}
	return ReindexPaging
}

// ReindexDue is the deriver's query: the delivery of a row that has a page to
// do (legacy: scheduler.go:395, `requested_revision>applied_revision`). The
// handler compares the key with this row's requested revision and applied
// revision only, and the predicate reads both.
func ReindexDue(r *ReindexRow) (ReindexKey, bool) {
	if ReindexOf(r) != ReindexPaging {
		return ReindexKey{}, false
	}
	return ReindexKey{Receipt: r.Receipt, Revision: r.Requested}, true
}

// ReindexRequest is the facts a new request row is made of.
type ReindexRequest struct {
	Receipt       id.ID
	Repository    id.ID
	Tasks         []Task
	Limit         int
	MissingOnly   bool
	ResetSemantic bool
	Priority      int
}

// Validate is the old request's own check (legacy: RequestReindexTx): a
// receipt, at least one named task, a page of 1..500 and a priority of 1..3.
func (r ReindexRequest) Validate() error {
	if r.Receipt.IsZero() || len(r.Tasks) == 0 || r.Limit < 1 || r.Limit > ReindexMaxLimit || r.Priority < 1 || r.Priority > 3 {
		return fmt.Errorf("%w: invalid reindex request", ErrIncomplete)
	}
	for _, t := range r.Tasks {
		if strings.TrimSpace(string(t)) == "" {
			return fmt.Errorf("%w: reindex task name is empty", ErrIncomplete)
		}
	}
	return nil
}

// DecideReindexRequest is event E1: a new request row. The receipt id is fresh
// for every request, so a row that exists refuses it.
func DecideReindexRequest(from ReindexState) (ReindexState, error) {
	return take(ReindexTable, from, ReindexE1Request, ReindexPaging)
}

// PageClaim is what a prepared page claims of the row it was planned from.
type PageClaim struct {
	// Revision is the requested revision the page was planned at.
	Revision uint64
	// More says the page has a next one (HasMore).
	More bool
	// Disabled says every requested task was off at page time: the page has no
	// candidates and no next (event E5).
	Disabled bool
}

// PageDecision is the decision of one page commit.
type PageDecision struct {
	Outcome CommitOutcome
	Event   ReindexEvent
	To      ReindexState
	// Advance says the cursor and the requested revision move on (the page
	// has a next one); Finish that the applied revision becomes the requested
	// one.
	Advance bool
	Finish  bool
}

// DecideReindexPage is the events E2, E3, E4 and E5: the page's claim against
// the row. A missing row is stale; a row whose requested revision is not the
// claim's is stale (the old coordinator checked the revision first, so a
// finished row is a duplicate only for the revision it finished); a finished
// row is a duplicate; a paging row at the claimed revision applies the page
// and either moves on (more) or finishes.
func DecideReindexPage(row *ReindexRow, c PageClaim) (PageDecision, error) {
	from := ReindexOf(row)
	ev := ReindexE3PageCommittedLast
	switch {
	case c.More:
		ev = ReindexE2PageCommittedMore
	case c.Disabled:
		ev = ReindexE5SettingsDisableAllTasks
	}
	if row == nil {
		// E2 and E3 refuse (OutcomeStale); E5 leaves nothing to do.
		to, err := take(ReindexTable, from, ev, from)
		return PageDecision{Outcome: CommitStale, Event: ev, To: to}, ignoreRefusal(err)
	}
	if row.Requested != c.Revision {
		to, err := take(ReindexTable, from, ReindexE4PageRedeliveredOrStale, from)
		return PageDecision{Outcome: CommitStale, Event: ReindexE4PageRedeliveredOrStale, To: to}, err
	}
	if from == ReindexFinished {
		_, err := take(ReindexTable, from, ev, from)
		return PageDecision{Outcome: CommitDuplicate, Event: ev, To: from}, ignoreRefusal(err)
	}
	want := ReindexFinished
	if c.More {
		want = ReindexPaging
	}
	to, err := take(ReindexTable, from, ev, want)
	if err != nil {
		return PageDecision{}, err
	}
	return PageDecision{Outcome: CommitApplied, Event: ev, To: to, Advance: c.More, Finish: !c.More}, nil
}

// ---------------------------------------------------------------------------
// ocr-index-outbox

// OutboxEntry is one outbox row: the Asset and the revision of its OCR
// document the index has to publish (or withdraw).
type OutboxEntry struct {
	Asset    id.ID
	Revision int64
}

// OutboxOf is the state of an Asset's OCR document: pending while an outbox row
// exists, clean while only its metadata row does, (no row) when neither.
func OutboxOf(hasMetadata, hasOutbox bool) OutboxState {
	switch {
	case hasOutbox:
		return OutboxPending
	case hasMetadata:
		return OutboxClean
	}
	return OutboxNoRow
}

// DecideOCRSaved is event E1: the OCR result was replaced; the revision moves
// on and the outbox row is written, from every state.
func DecideOCRSaved(from OutboxState) (OutboxState, error) {
	return take(OutboxTable, from, OutboxE1OcrSaved, OutboxPending)
}

// Acknowledge is the decision of one acknowledgement.
type Acknowledge struct {
	To OutboxState
	// Delete says the outbox row is deleted.
	Delete bool
}

// DecideAcknowledge is event E3: the projection published revision entry of
// the Asset; the row is deleted only while it still holds that revision, so a
// newer save keeps its row. An Asset with no outbox row refuses (the
// DELETE matched nothing: a duplicate acknowledgement is a no-op).
func DecideAcknowledge(from OutboxState, row, entry int64) (Acknowledge, error) {
	want := OutboxPending
	if from == OutboxPending && row == entry {
		want = OutboxClean
	}
	to, err := take(OutboxTable, from, OutboxE3BatchAcknowledged, want)
	if err != nil {
		return Acknowledge{To: from}, err
	}
	return Acknowledge{To: to, Delete: to == OutboxClean && from == OutboxPending}, nil
}

// DecideIndexRebuilt is event E4: the rebuild read the Asset's document at
// revision read; a pending row at or below it is cleared, a row newer than it
// stays pending (QUESTIONS E155). An Asset with no outbox row and no metadata
// refuses.
func DecideIndexRebuilt(from OutboxState, row, read int64) (OutboxState, error) {
	want := from
	if from == OutboxPending && row <= read {
		want = OutboxClean
	}
	return take(OutboxTable, from, OutboxE4IndexRebuilt, want)
}

// ---------------------------------------------------------------------------
// ocr-projection-pass

// PassRow is the one row of ocr_projection_pipeline_state (scope 'all').
type PassRow struct {
	// Source is the source revision, Version the projection version, Applied
	// the applied revision; every pass bumps the first two together.
	Source        uint64
	Version       uint64
	Applied       uint64
	TerminalError string
}

// PassOf is the state of the row; nil is Absent. A pass that has work left and
// a terminal error is failed.
func PassOf(r *PassRow) PassState {
	switch {
	case r == nil:
		return PassAbsent
	case r.Applied >= r.Version:
		return PassIdle
	case r.TerminalError != "":
		return PassFailed
	}
	return PassRunning
}

// PassDue is the deriver's query (legacy: scheduler.go:373): the delivery of a
// row that is running. The handler compares the key with the row's source
// revision, version and applied revision, and the predicate reads all three,
// and the terminal error that keeps a failed pass from being derived.
func PassDue(r *PassRow) (OCRKey, bool) {
	if PassOf(r) != PassRunning {
		return OCRKey{}, false
	}
	return OCRKey{Source: r.Source, Version: r.Version}, true
}

// PassOpen is the decision of the repair that opens a pass.
type PassOpen struct {
	To PassState
	// Write says a row is inserted or its versions move on.
	Write bool
}

// DecideOpen is event E1 (I-6): a pass opens when the outbox has rows and
// there is no row or the previous pass is idle; a running or failed pass is
// left alone, and no rows opens nothing.
func DecideOpen(from PassState, outboxRows bool) (PassOpen, error) {
	want := from
	if outboxRows && (from == PassAbsent || from == PassIdle) {
		want = PassRunning
	}
	to, err := take(PassTable, from, PassE1SchedulerPass, want)
	if err != nil {
		return PassOpen{To: from}, err
	}
	return PassOpen{To: to, Write: to == PassRunning && from != PassRunning}, nil
}

// PassClaim is what a prepared OCR batch claims of the row.
type PassClaim struct {
	Source  uint64
	Version uint64
	// Complete says the batch left no row in the outbox.
	Complete bool
}

// PassCommit is the decision of one OCR batch commit.
type PassCommit struct {
	Outcome CommitOutcome
	Event   PassEvent
	To      PassState
	// Acknowledge says the batch's entries are acknowledged; Advance that the
	// applied revision becomes the version and a terminal error is cleared.
	Acknowledge bool
	Advance     bool
}

// DecidePassCommit is the events E2, E3, E4 and E5: no row, or a row whose
// source revision or version is not the claim's, is stale; a row whose pass
// completed is a duplicate; else the entries are acknowledged and a complete
// batch finishes the pass (legacy: catalog_handlers.go:523-549).
func DecidePassCommit(row *PassRow, c PassClaim) (PassCommit, error) {
	from := PassOf(row)
	apply := PassE2BatchAppliedMore
	if c.Complete {
		apply = PassE3BatchAppliedComplete
	}
	if row == nil {
		_, err := take(PassTable, from, apply, from)
		return PassCommit{Outcome: CommitStale, Event: apply, To: from}, ignoreRefusal(err)
	}
	if row.Source != c.Source || row.Version != c.Version {
		_, err := take(PassTable, from, PassE4StaleBatch, from)
		return PassCommit{Outcome: CommitStale, Event: PassE4StaleBatch, To: from}, ignoreRefusal(err)
	}
	if from == PassIdle {
		_, err := take(PassTable, from, PassE5DuplicateBatch, from)
		return PassCommit{Outcome: CommitDuplicate, Event: PassE5DuplicateBatch, To: from}, ignoreRefusal(err)
	}
	want := from
	if c.Complete {
		want = PassIdle
	}
	to, err := take(PassTable, from, apply, want)
	if err != nil {
		return PassCommit{}, err
	}
	return PassCommit{Outcome: CommitApplied, Event: apply, To: to, Acknowledge: true, Advance: c.Complete}, nil
}

// DecidePassFail is event E6 on the pass row for a delivery derived at
// (source, version): a running or failed pass at that revision and version
// records the error (write). A pass whose revision or version moved since the
// delivery (the row went idle and E1 opened the next pass) takes the cell's
// -> s and writes nothing (OutcomeDuplicate, catalog_handlers.go:420, 435-438;
// amendment 495). An idle pass refuses, moved or not; no row takes -> (none)
// and writes nothing.
func DecidePassFail(row *PassRow, source, version uint64, msg string) (to PassState, write bool, err error) {
	from := PassOf(row)
	if strings.TrimSpace(msg) == "" || source == 0 || version == 0 {
		return from, false, fmt.Errorf("%w: invalid projection terminal failure result", ErrIncomplete)
	}
	moved := row != nil && (row.Source != source || row.Version != version)
	want := from
	if !moved && (from == PassRunning || from == PassFailed) {
		want = PassFailed
	}
	to, err = take(PassTable, from, PassE6TerminalFailure, want)
	if err != nil {
		return from, false, err
	}
	return to, row != nil && !moved, nil
}

// DecidePassRetry is event E7: the administrator's retry clears a terminal
// error, which makes a failed pass running again; every other row has none and
// accepts nothing.
func DecidePassRetry(from PassState) (PassState, error) {
	want := from
	if from == PassFailed {
		want = PassRunning
	}
	return take(PassTable, from, PassE7AdminRetry, want)
}

// ---------------------------------------------------------------------------
// semantic-vector-index

// The size policy of search_embeddings_vec.
const (
	// ModeFlat and ModeANN are the two modes of the row: a flat Vec1 index
	// compares every vector, an ANN one the vectors of the buckets a query
	// probes.
	ModeFlat = "flat"
	ModeANN  = "ann"
	// VectorThreshold is the row count at which a flat index is due to be
	// trained and below which an ANN one falls back to flat.
	VectorThreshold = int64(5000)
	// FlatConfig is the config text of a flat row.
	FlatConfig = `{"index":"flat","distance":"l2"}`
)

// VectorRow is the row of semantic_vector_index_state.
type VectorRow struct {
	Mode     string
	RowCount int64
	// Trained is the row count the model was trained on.
	Trained int64
	Pending bool
}

// VectorOf is the state of the row.
func VectorOf(r VectorRow) VectorState {
	switch {
	case r.Mode == ModeANN && r.Pending:
		return VectorAnnPending
	case r.Mode == ModeANN:
		return VectorAnnClean
	case r.Pending:
		return VectorFlatPending
	}
	return VectorFlatClean
}

// Train is the outcome of one training attempt a maintenance step was given.
type Train int

const (
	// TrainOK: a model was trained on the population and installed.
	TrainOK Train = iota + 1
	// TrainFailed: training errored; the index is rebuilt flat (E8).
	TrainFailed
	// TrainChanged: inserts or deletes raced the training snapshot; nothing
	// is installed and the row stays pending (E9).
	TrainChanged
	// TrainDeferred: no training was attempted. A step that would train
	// takes no event and writes nothing, and the row stays pending for the
	// caller that trains (the vector-index loop); every other step is taken.
	TrainDeferred
)

// Training is a training attempt: its outcome and, for TrainOK, the Vec1
// model, the training configuration it was made with, and the row count of
// the population it was trained on.
type Training struct {
	Outcome Train
	Model   []byte
	Config  string
	Rows    int64
}

// NeedsTraining says whether the policy step due for the row trains a model:
// a pending row at or above the threshold that is flat, or ANN with its
// population outside the training band.
func NeedsTraining(r VectorRow) bool {
	if !r.Pending || r.RowCount < VectorThreshold {
		return false
	}
	return r.Mode == ModeFlat || r.Trained <= 0 || r.RowCount >= r.Trained*2 || r.RowCount*2 < r.Trained
}

// Maintenance is the decision of one policy step.
type Maintenance struct {
	Event VectorEvent
	To    VectorState
	// Mode and Pending and Trained are what the row holds after the step.
	Mode    string
	Pending bool
	Trained int64
	// Write says the row changes.
	Write bool
}

// DecideMaintain is the policy step of the old Maintain: a row that is not
// pending has nothing due (E4 to E7 refuse); a pending row under the
// threshold clears (flat, E7) or rebuilds flat (ann, E6); at or above it a
// flat row trains (E4), an ann one retrains when its population left the
// training band (E5) and otherwise clears (E7). A training that failed falls
// back to flat (E8); one that raced a write stays pending (E9).
func DecideMaintain(r VectorRow, train Train) (Maintenance, error) {
	from := VectorOf(r)
	step := func(ev VectorEvent, want VectorState, mode string, pending bool, trained int64) (Maintenance, error) {
		to, err := take(VectorTable, from, ev, want)
		if err != nil {
			return Maintenance{To: from, Mode: r.Mode, Pending: r.Pending, Trained: r.Trained}, err
		}
		return Maintenance{Event: ev, To: to, Mode: mode, Pending: pending, Trained: trained, Write: true}, nil
	}
	if !r.Pending {
		_, err := take(VectorTable, from, VectorE7MaintainClearPending, from)
		return Maintenance{Event: VectorE7MaintainClearPending, To: from, Mode: r.Mode, Trained: r.Trained}, err
	}
	switch {
	case r.RowCount < VectorThreshold && r.Mode == ModeFlat:
		return step(VectorE7MaintainClearPending, VectorFlatClean, ModeFlat, false, 0)
	case r.RowCount < VectorThreshold:
		return step(VectorE6MaintainToFlat, VectorFlatClean, ModeFlat, false, 0)
	case r.Mode == ModeFlat:
		return trainStep(r, from, train, VectorE4MaintainFlatToAnn, step)
	case r.Trained <= 0, r.RowCount >= r.Trained*2, r.RowCount*2 < r.Trained:
		return trainStep(r, from, train, VectorE5MaintainAnnRetrain, step)
	}
	// A transient delete and insert may have set pending while the population
	// stayed inside the training band.
	return step(VectorE7MaintainClearPending, VectorAnnClean, ModeANN, false, r.Trained)
}

func trainStep(r VectorRow, from VectorState, train Train, ev VectorEvent,
	step func(VectorEvent, VectorState, string, bool, int64) (Maintenance, error)) (Maintenance, error) {
	switch train {
	case TrainOK:
		return step(ev, VectorAnnClean, ModeANN, false, r.RowCount)
	case TrainChanged:
		return step(VectorE9TrainingSnapshotChanged, from, r.Mode, true, r.Trained)
	case TrainFailed:
		return step(VectorE8TrainingFailed, VectorFlatClean, ModeFlat, false, 0)
	case TrainDeferred:
		return Maintenance{To: from, Mode: r.Mode, Pending: r.Pending, Trained: r.Trained}, nil
	}
	return Maintenance{To: from}, fmt.Errorf("%w: unknown training outcome %d", ErrTarget, int(train))
}

// Reconcile is the decision of the startup reconcile.
type Reconcile struct {
	// Repair says the row count is set to the counted rows and the row is
	// marked pending before the policy runs.
	Repair bool
	// To is the state E3 itself leaves: the repair only.
	To VectorState
	// After is the policy step that follows as its own event (a refusal of an
	// event that has nothing due leaves Write false).
	After Maintenance
}

// DecideReconcile is event E3 and the policy step after it (amendment 441):
// the count of vectors the table holds is compared with the row's row_count;
// a mismatch is repaired and marks the row pending (E3, the repair only), then
// the policy runs once from the state E3 left, as its own event.
func DecideReconcile(r VectorRow, counted int64, train Train) (Reconcile, error) {
	from := VectorOf(r)
	repaired := r
	repair := r.RowCount != counted
	if repair {
		repaired.RowCount, repaired.Pending = counted, true
	}
	to, err := take(VectorTable, from, VectorE3StartupReconcile, VectorOf(repaired))
	if err != nil {
		return Reconcile{}, err
	}
	m, err := DecideMaintain(repaired, train)
	if err != nil {
		var ref *table.Refusal
		if !errors.As(err, &ref) {
			return Reconcile{}, err
		}
		// Nothing due: the row stays as it is after the repair.
		m = Maintenance{To: to, Mode: repaired.Mode, Pending: repaired.Pending, Trained: repaired.Trained}
	}
	return Reconcile{Repair: repair, To: to, After: m}, nil
}
