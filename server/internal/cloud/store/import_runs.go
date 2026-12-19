package store

import (
	"errors"
	"fmt"
	"math"

	"lumilio.dev/server/internal/cloud"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

// ImportRuns is the only writer of cloud_import_runs: machine
// cloud-import-run. A status is written only along a cell of the table: each
// function reads the row, asks the model's decision, and writes the state it
// returns (an ignored event writes nothing). A missing run is
// cloud.ErrNotFound. The cancel and the resume read the run unscoped and give
// the decision whether the scope sees its owner: a scope that does not is the
// cell's owner refusal, cloud.ErrAccessDenied, stepped first (legacy:
// getImportRun, sync_service.go:676-693; amendment 526). Reads and the
// goroutine's own events read the run for the scope that sees its owner.
type ImportRuns struct{}

func runOf(r runByIDRow) (cloud.ImportRun, error) {
	x := cloud.ImportRun{
		Provider: r.Provider, TotalSeen: r.TotalSeen, DownloadedCount: r.DownloadedCount, ImportedCount: r.ImportedCount,
		SkippedCount: r.SkippedCount, FailedCount: r.FailedCount,
	}
	var err error
	if x.ID, err = parseID(r.RunID); err != nil {
		return cloud.ImportRun{}, err
	}
	if x.Repository, err = parseID(r.RepositoryID); err != nil {
		return cloud.ImportRun{}, err
	}
	if x.Credential, err = parseID(r.CredentialID); err != nil {
		return cloud.ImportRun{}, err
	}
	if x.ResumeOf, err = parseOptID(r.ResumeOfRunID); err != nil {
		return cloud.ImportRun{}, err
	}
	st, ok := cloud.StatusOfRun(r.Status)
	if !ok {
		return cloud.ImportRun{}, fmt.Errorf("cloud store: run %s has status %q", r.RunID, r.Status)
	}
	x.Status, x.Owner = st, owner.UserID(r.OwnerID)
	if r.Error != nil {
		x.Error = *r.Error
	}
	x.StartedAt, x.FinishedAt, x.CreatedAt, x.UpdatedAt = timeOf(r.StartedAt), timeOf(r.FinishedAt), timeOf(r.CreatedAt), timeOf(r.UpdatedAt)
	return x, nil
}

func loadRun(q db.Query, rid id.ID) (cloud.ImportRun, error) {
	r, err := runByID(q, runByIDParams{RunID: idParam(rid)})
	if noRows(err) {
		return cloud.ImportRun{}, cloud.ErrNotFound
	}
	if err != nil {
		return cloud.ImportRun{}, err
	}
	return runOf(r)
}

// runForEvent reads a run for a cancel or a resume: the row and whether the
// scope sees its owner, which the decision steps as the cell's owner refusal.
func runForEvent(q db.Query, scope owner.Scope, rid id.ID) (x cloud.ImportRun, owns bool, err error) {
	x, err = loadRun(q, rid)
	if err != nil {
		return cloud.ImportRun{}, false, err
	}
	return x, scope.Sees(x.Owner), nil
}

func authorizedRun(q db.Query, scope owner.Scope, rid id.ID) (cloud.ImportRun, error) {
	x, err := loadRun(q, rid)
	if err != nil {
		return cloud.ImportRun{}, err
	}
	if err := seenBy(scope, x.Owner); err != nil {
		return cloud.ImportRun{}, err
	}
	return x, nil
}

// GetRun reads a run the scope sees.
func GetRun(q db.Query, scope owner.Scope, rid id.ID) (cloud.ImportRun, error) {
	return authorizedRun(q, scope, rid)
}

// ActiveRun reads the state of the run of a Repository that holds it (queued,
// running or cancelling) and that the scope sees; active is false when there
// is none. At most one exists: the single-flight of StartRun.
func ActiveRun(q db.Query, scope owner.Scope, repository id.ID) (state cloud.ImportRunState, active bool, err error) {
	r, err := activeRunWithOwner(q, activeRunWithOwnerParams{RepositoryID: idParam(repository)})
	if noRows(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if !scope.Sees(owner.UserID(r.OwnerID)) {
		return "", false, nil
	}
	st, ok := cloud.StatusOfRun(r.Status)
	return st, ok, nil
}

func activeRun(q db.Query, repository id.ID) (cloud.ImportRunState, bool, error) {
	r, err := activeRunStatus(q, activeRunStatusParams{RepositoryID: idParam(repository)})
	if noRows(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	st, ok := cloud.StatusOfRun(r.Status)
	return st, ok, nil
}

// StartRequest starts an import of a Repository through the enabled binding
// of Credential (the zero id: the newest enabled binding of the Repository).
// Run is the new run's id (a fresh one when zero); ResumeOf is the run being
// resumed, the zero id for none.
//
// Admit is the caller's check of the Repository itself (its admission,
// sync_service.go:556-562). It runs in the transaction after the credential
// is found connected and before the single-flight check, so its refusal wins
// over a running import, as in the old order. A nil Admit admits.
type StartRequest struct {
	Repository id.ID
	Credential id.ID
	Run        id.ID
	ResumeOf   id.ID
	Admit      func(q db.Query) error
}

// StartRun is event start: it reads the binding, its credential and the
// Repository's active run, asks cloud.DecideStart, inserts the run queued and
// points the binding's last run at it, in one transaction. The refusals come in
// the old order (sync_service.go:535-576): binding, enabled, owner, credential,
// connected, then r.Admit, then single-flight. The activity check that follows
// in the old start is the caller's, after this call in the same transaction.
func StartRun(tx db.Tx, scope owner.Scope, r StartRequest) (cloud.ImportRun, error) {
	if r.Repository.IsZero() {
		return cloud.ImportRun{}, cloud.ErrInvalid
	}
	b, found, err := loadEnabledBinding(tx, r.Repository, r.Credential)
	if err != nil {
		return cloud.ImportRun{}, err
	}
	facts := cloud.StartFacts{BindingFound: found, BindingEnabled: found && b.Enabled, Seen: found && scope.Sees(b.Owner), Credential: cloud.CredAbsent}
	var cred cloud.Credential
	if found {
		switch c, err := loadCredential(tx, b.Credential); {
		case err == nil:
			cred, facts.Credential = c, c.Status
		case !errors.Is(err, cloud.ErrNotFound):
			return cloud.ImportRun{}, err
		}
	}
	// The first decision, without the active run, settles every refusal that
	// precedes admission; only then is admission asked.
	if _, err := cloud.DecideStart(facts); err != nil {
		return cloud.ImportRun{}, err
	}
	if r.Admit != nil {
		if err := r.Admit(tx); err != nil {
			return cloud.ImportRun{}, err
		}
	}
	facts.Active, _, err = activeRun(tx, r.Repository)
	if err != nil {
		return cloud.ImportRun{}, err
	}
	to, err := cloud.DecideStart(facts)
	if err != nil {
		return cloud.ImportRun{}, err
	}
	if r.Run.IsZero() {
		r.Run = tx.NewID()
	}
	at := db.TimeOf(tx.Now())
	if err := insertRun(tx, insertRunParams{
		RunID: idParam(r.Run), RepositoryID: idParam(r.Repository), CredentialID: idParam(b.Credential), Provider: cred.Provider,
		Status: string(to), OwnerID: int64(b.Owner), ResumeOfRunID: optID(r.ResumeOf), CreatedAt: at,
	}); err != nil {
		return cloud.ImportRun{}, fmt.Errorf("insert cloud import run: %w", err)
	}
	if err := setLastRun(tx, r.Repository, b.Credential, r.Run); err != nil {
		return cloud.ImportRun{}, err
	}
	return loadRun(tx, r.Run)
}

// ResumeRun is event resume: a failed, interrupted or cancelled run of the
// scope is resumed by a new queued run of the same Repository and credential,
// stepped from Absent by StartRun (the old row does not change); a run whose
// owner the scope does not see is cloud.ErrAccessDenied, first; every other
// state is cloud.ErrNotResumable. The wait for the old run's goroutine
// (ImportDrain) is the caller's, before this write. newRun is the new run's id
// (a fresh one when zero); admit is StartRequest.Admit.
func ResumeRun(tx db.Tx, scope owner.Scope, previous, newRun id.ID, admit func(q db.Query) error) (cloud.ImportRun, error) {
	prev, owns, err := runForEvent(tx, scope, previous)
	if err != nil {
		return cloud.ImportRun{}, err
	}
	if err := cloud.DecideResume(prev.Status, owns); err != nil {
		return cloud.ImportRun{}, err
	}
	return StartRun(tx, scope, StartRequest{Repository: prev.Repository, Credential: prev.Credential, Run: newRun, ResumeOf: prev.ID, Admit: admit})
}

// MarkStarted is event mark-started: queued to running, started_at set.
func MarkStarted(tx db.Tx, scope owner.Scope, rid id.ID) (cloud.ImportRun, error) {
	cur, err := authorizedRun(tx, scope, rid)
	if err != nil {
		return cloud.ImportRun{}, err
	}
	to, err := cloud.DecideMarkStarted(cur.Status)
	if err != nil {
		return cloud.ImportRun{}, err
	}
	at := db.TimeOf(tx.Now())
	if err := markRunStarted(tx, markRunStartedParams{RunID: idParam(rid), Status: string(to), StartedAt: at}); err != nil {
		return cloud.ImportRun{}, fmt.Errorf("mark cloud import run started: %w", err)
	}
	return loadRun(tx, rid)
}

// Counts are the deltas of a progress flush (about every 2 seconds, questions.md
// E78); a negative delta is refused.
type Counts struct {
	TotalSeen, Downloaded, Imported, Skipped, Failed int64
}

// IsZero reports an empty flush, which writes nothing.
func (c Counts) IsZero() bool { return c == Counts{} }

// AddCounts adds the deltas to the run's counters, whatever its state (the
// final flush of a goroutine lands after a cancel too, sync_service.go:872).
// A run that does not exist is cloud.ErrNotFound.
func AddCounts(tx db.Tx, scope owner.Scope, rid id.ID, c Counts) error {
	if c.TotalSeen < 0 || c.Downloaded < 0 || c.Imported < 0 || c.Skipped < 0 || c.Failed < 0 {
		return cloud.ErrInvalid
	}
	if c.IsZero() {
		return nil
	}
	if _, err := authorizedRun(tx, scope, rid); err != nil {
		return err
	}
	n, err := addRunCounts(tx, addRunCountsParams{
		RunID: idParam(rid), TotalSeen: c.TotalSeen, DownloadedCount: c.Downloaded, ImportedCount: c.Imported,
		SkippedCount: c.Skipped, FailedCount: c.Failed, UpdatedAt: db.TimeOf(tx.Now()),
	})
	if err != nil {
		return fmt.Errorf("add cloud import run counts: %w", err)
	}
	if n == 0 {
		return cloud.ErrNotFound
	}
	return nil
}

// Finished is the result of FinishRun.
type Finished struct {
	Run cloud.ImportRun
	// Changed is false when the cell left the run as it was (a ctx-cancel
	// that found the run queued or already ended): nothing was written.
	Changed bool
}

// FinishRun is how a run's goroutine ends: finish-ok (completed), finish-error
// (failed, errText the error) or ctx-cancel (interrupted), by f. A cancelling
// or cancelled run refuses it, so a handler's cancel is never overwritten
// (the old `status NOT IN ('cancelling','cancelled')`); the refusal is a
// *table.Refusal the goroutine may ignore. A ctx-cancel on a queued run
// leaves it queued and writes nothing (Changed false; amendment 494): the
// goroutine marks a run started before it finishes it, so a cancelled run is
// finished from running, in two steps.
func FinishRun(tx db.Tx, scope owner.Scope, rid id.ID, f cloud.Finish, errText string) (Finished, error) {
	cur, err := authorizedRun(tx, scope, rid)
	if err != nil {
		return Finished{}, err
	}
	to, changed, err := cloud.DecideFinish(cur.Status, f)
	if err != nil {
		return Finished{}, err
	}
	if !changed {
		return Finished{Run: cur}, nil
	}
	at := db.TimeOf(tx.Now())
	if err := finishRun(tx, finishRunParams{
		Status: string(to), Error: optString(errText), FinishedAt: at, RunID: idParam(rid), FromStatus: string(cur.Status),
	}); err != nil {
		return Finished{}, fmt.Errorf("finish cloud import run: %w", err)
	}
	x, err := loadRun(tx, rid)
	return Finished{Run: x, Changed: true}, err
}

// BeginCancel is event cancel up to cancelling: a queued or running run of
// the scope becomes cancelling (error cleared). A cancelling run stays so and
// a cancelled run is returned as it is. A run whose owner the scope does not
// see is cloud.ErrAccessDenied, first; anything else is
// cloud.ErrNotCancellable.
func BeginCancel(tx db.Tx, scope owner.Scope, rid id.ID) (cloud.ImportRun, error) {
	cur, owns, err := runForEvent(tx, scope, rid)
	if err != nil {
		return cloud.ImportRun{}, err
	}
	to, changed, err := cloud.DecideBeginCancel(cur.Status, owns)
	if err != nil {
		return cloud.ImportRun{}, err
	}
	if !changed {
		return cur, nil
	}
	if err := beginRunCancel(tx, beginRunCancelParams{
		Status: string(to), UpdatedAt: db.TimeOf(tx.Now()), RunID: idParam(rid), FromStatus: string(cur.Status),
	}); err != nil {
		return cloud.ImportRun{}, fmt.Errorf("begin cloud import cancellation: %w", err)
	}
	return loadRun(tx, rid)
}

// FinalizeCancel is event cancel up to cancelled, once the goroutine has
// drained: a cancelling run becomes cancelled (finished now, error cleared). A
// queued or running run that no goroutine holds is finalized too (questions.md
// E75); a cancelled run is returned as it is. A run whose owner the scope
// does not see is cloud.ErrAccessDenied, first.
func FinalizeCancel(tx db.Tx, scope owner.Scope, rid id.ID) (cloud.ImportRun, error) {
	cur, owns, err := runForEvent(tx, scope, rid)
	if err != nil {
		return cloud.ImportRun{}, err
	}
	to, changed, err := cloud.DecideFinalizeCancel(cur.Status, owns)
	if err != nil {
		return cloud.ImportRun{}, err
	}
	if !changed {
		return cur, nil
	}
	at := db.TimeOf(tx.Now())
	if err := finalizeRunCancel(tx, finalizeRunCancelParams{
		Status: string(to), FinishedAt: at, RunID: idParam(rid), FromStatus: string(cur.Status),
	}); err != nil {
		return cloud.ImportRun{}, fmt.Errorf("finalize cloud import cancellation: %w", err)
	}
	return loadRun(tx, rid)
}

// Recovered counts what RecoverRuns settled.
type Recovered struct {
	Cancelled   int64 // cancelling runs finalized
	Interrupted int64 // queued and running runs interrupted
}

// RecoverRuns is event startup-recovery (DESIGN 8.2 step 6): every cancelling
// run becomes cancelled and every queued or running run becomes interrupted,
// finished now; no run is left active. Other runs are not read. It is the
// system's (owner.System()); a user's scope settles only that user's runs and
// the invalid scope none.
func RecoverRuns(tx db.Tx, scope owner.Scope) (Recovered, error) {
	var out Recovered
	if !scope.Valid() {
		return out, nil
	}
	lo, hi := int64(math.MinInt64), int64(math.MaxInt64)
	if user, one := scope.User(); one {
		lo, hi = int64(user), int64(user)
	}
	at := db.TimeOf(tx.Now())
	for _, from := range []cloud.ImportRunState{cloud.RunCancelling, cloud.RunQueued, cloud.RunRunning} {
		to, err := cloud.DecideRecovery(from)
		if err != nil {
			return Recovered{}, err
		}
		n, err := recoverRuns(tx, recoverRunsParams{Status: string(to), FromStatus: string(from), FinishedAt: at, OwnerLo: lo, OwnerHi: hi})
		if err != nil {
			return Recovered{}, fmt.Errorf("recover cloud import runs: %w", err)
		}
		if from == cloud.RunCancelling {
			out.Cancelled += n
		} else {
			out.Interrupted += n
		}
	}
	return out, nil
}

// Start is StartRun as a write.
func (ImportRuns) Start(scope owner.Scope, r StartRequest) db.Write[cloud.ImportRun] {
	return func(tx db.Tx) (cloud.ImportRun, error) { return StartRun(tx, scope, r) }
}

// Resume is ResumeRun as a write.
func (ImportRuns) Resume(scope owner.Scope, previous, newRun id.ID, admit func(q db.Query) error) db.Write[cloud.ImportRun] {
	return func(tx db.Tx) (cloud.ImportRun, error) { return ResumeRun(tx, scope, previous, newRun, admit) }
}

// MarkStarted is MarkStarted as a write.
func (ImportRuns) MarkStarted(scope owner.Scope, rid id.ID) db.Write[cloud.ImportRun] {
	return func(tx db.Tx) (cloud.ImportRun, error) { return MarkStarted(tx, scope, rid) }
}

// AddCounts is AddCounts as a write.
func (ImportRuns) AddCounts(scope owner.Scope, rid id.ID, c Counts) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) { return struct{}{}, AddCounts(tx, scope, rid, c) }
}

// Finish is FinishRun as a write.
func (ImportRuns) Finish(scope owner.Scope, rid id.ID, f cloud.Finish, errText string) db.Write[Finished] {
	return func(tx db.Tx) (Finished, error) { return FinishRun(tx, scope, rid, f, errText) }
}

// BeginCancel is BeginCancel as a write.
func (ImportRuns) BeginCancel(scope owner.Scope, rid id.ID) db.Write[cloud.ImportRun] {
	return func(tx db.Tx) (cloud.ImportRun, error) { return BeginCancel(tx, scope, rid) }
}

// FinalizeCancel is FinalizeCancel as a write.
func (ImportRuns) FinalizeCancel(scope owner.Scope, rid id.ID) db.Write[cloud.ImportRun] {
	return func(tx db.Tx) (cloud.ImportRun, error) { return FinalizeCancel(tx, scope, rid) }
}

// Recover is RecoverRuns as a write.
func (ImportRuns) Recover(scope owner.Scope) db.Write[Recovered] {
	return func(tx db.Tx) (Recovered, error) { return RecoverRuns(tx, scope) }
}

// Get is GetRun as a read.
func (ImportRuns) Get(scope owner.Scope, rid id.ID) db.Read[cloud.ImportRun] {
	return func(q db.Query) (cloud.ImportRun, error) { return GetRun(q, scope, rid) }
}

// Active is ActiveRun as a read; nil when no run holds the Repository.
func (ImportRuns) Active(scope owner.Scope, repository id.ID) db.Read[*cloud.ImportRunState] {
	return func(q db.Query) (*cloud.ImportRunState, error) {
		st, active, err := ActiveRun(q, scope, repository)
		if err != nil || !active {
			return nil, err
		}
		return &st, nil
	}
}
