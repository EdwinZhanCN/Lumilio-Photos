package cloud

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine cloud-import-run (DESIGN 5.3): the cells of migration/design/machines/cloud-import-run.md,
// checked cell by cell by tabletest.Conform.

// ImportRunState is a state of cloud-import-run; its text is the row label of the machine file.
type ImportRunState string

// ImportRunEvent is an event of cloud-import-run; its text is the column of the machine file.
type ImportRunEvent string

// States of cloud-import-run.
const (
	RunAbsent      ImportRunState = "Absent"
	RunQueued      ImportRunState = "queued"
	RunRunning     ImportRunState = "running"
	RunCancelling  ImportRunState = "cancelling"
	RunCancelled   ImportRunState = "cancelled"
	RunCompleted   ImportRunState = "completed"
	RunFailed      ImportRunState = "failed"
	RunInterrupted ImportRunState = "interrupted"
)

// Events of cloud-import-run.
const (
	RunOnStart            ImportRunEvent = "start"
	RunOnMarkStarted      ImportRunEvent = "mark-started"
	RunOnFinishOk         ImportRunEvent = "finish-ok"
	RunOnFinishError      ImportRunEvent = "finish-error"
	RunOnCtxCancel        ImportRunEvent = "ctx-cancel"
	RunOnCancel           ImportRunEvent = "cancel"
	RunOnResume           ImportRunEvent = "resume"
	RunOnStartupRecovery  ImportRunEvent = "startup-recovery"
	RunOnTimeout          ImportRunEvent = "timeout"
	RunOnProcessShutdown  ImportRunEvent = "process-shutdown"
	RunOnRepositoryDelete ImportRunEvent = "repository-delete"
)

var importRunTableStates = []ImportRunState{RunAbsent, RunQueued, RunRunning, RunCancelling, RunCancelled, RunCompleted, RunFailed, RunInterrupted}
var importRunTableEvents = []ImportRunEvent{RunOnStart, RunOnMarkStarted, RunOnFinishOk, RunOnFinishError, RunOnCtxCancel, RunOnCancel, RunOnResume, RunOnStartupRecovery, RunOnTimeout, RunOnProcessShutdown, RunOnRepositoryDelete}

// Reasons of cloud-import-run's refusals that more than one cell gives.
const (
	// runOwnerRefusal is the first outcome of every existing row's cancel and
	// resume (sync_service.go:684-693; api/cloud/cloud.go:531-535; amendment 526).
	runOwnerRefusal = "ErrCredentialAccessDenied -> 403: the caller is not an administrator and the run belongs to another user"
	// runSingleFlight is Absent x start's fence: the insert's miss when a run of
	// the Repository is queued, running or cancelling (sync_service.go:565-571;
	// questions.md E80; amendment 526).
	runSingleFlight = "single-flight: a run of the Repository is queued, running or cancelling, \"an import is already running for this repository\""
	// runNotCancellable and runNotResumable are E77's typed refusals, 409; the
	// old plain errors answered 500 (sync_service.go:708-710, 757-761; amendment 526).
	runNotCancellable = "ErrNotCancellable -> 409"
	runNotResumable   = "ErrNotResumable -> 409"
)

// ImportRunTable is migration/design/machines/cloud-import-run.md.
var ImportRunTable = table.New("cloud-import-run", importRunTableStates, importRunTableEvents,
	// Absent
	table.Go(RunAbsent, RunOnStart, RunQueued).OrRefuse(runSingleFlight),
	table.Refuse[ImportRunState, ImportRunEvent](RunAbsent, RunOnMarkStarted, "no row: WHERE run_id=? AND status='queued' matches none, cloud_credentials.sql:146; error logged, goroutine..."),
	table.Refuse[ImportRunState, ImportRunEvent](RunAbsent, RunOnFinishOk, "no row"),
	table.Refuse[ImportRunState, ImportRunEvent](RunAbsent, RunOnFinishError, "no row"),
	table.Go(RunAbsent, RunOnCtxCancel, RunAbsent),
	// queued
	table.Go(RunQueued, RunOnStart, RunQueued),
	table.Go(RunQueued, RunOnMarkStarted, RunRunning),
	table.Refuse[ImportRunState, ImportRunEvent](RunQueued, RunOnFinishOk, "not-applicable"),
	table.Refuse[ImportRunState, ImportRunEvent](RunQueued, RunOnFinishError, "not-applicable"),
	table.Go(RunQueued, RunOnCtxCancel, RunQueued),
	// running
	table.Go(RunRunning, RunOnStart, RunRunning),
	table.Refuse[ImportRunState, ImportRunEvent](RunRunning, RunOnMarkStarted, "status='queued' false -> sql.ErrNoRows -> goroutine logs and returns; run left running, sync_service.go:804..."),
	table.Go(RunRunning, RunOnFinishOk, RunCompleted),
	table.Go(RunRunning, RunOnFinishError, RunFailed),
	table.Go(RunRunning, RunOnCtxCancel, RunInterrupted),
	// cancelling
	table.Go(RunCancelling, RunOnStart, RunCancelling),
	table.Refuse[ImportRunState, ImportRunEvent](RunCancelling, RunOnMarkStarted, "status='queued' false; goroutine returns without finishing; handler finalizes"),
	table.Refuse[ImportRunState, ImportRunEvent](RunCancelling, RunOnFinishOk, "status NOT IN ('cancelling','cancelled') matches none, cloud_credentials.sql:167"),
	table.Refuse[ImportRunState, ImportRunEvent](RunCancelling, RunOnFinishError, "same"),
	table.Refuse[ImportRunState, ImportRunEvent](RunCancelling, RunOnCtxCancel, "same; finish no-op"),
	// cancelled
	table.Go(RunCancelled, RunOnStart, RunCancelled),
	table.Refuse[ImportRunState, ImportRunEvent](RunCancelled, RunOnMarkStarted, "refused"),
	table.Refuse[ImportRunState, ImportRunEvent](RunCancelled, RunOnFinishOk, "refused"),
	table.Refuse[ImportRunState, ImportRunEvent](RunCancelled, RunOnFinishError, "refused"),
	table.Refuse[ImportRunState, ImportRunEvent](RunCancelled, RunOnCtxCancel, "refused"),
	// completed
	table.Go(RunCompleted, RunOnStart, RunCompleted),
	table.Refuse[ImportRunState, ImportRunEvent](RunCompleted, RunOnMarkStarted, "refused"),
	table.Refuse[ImportRunState, ImportRunEvent](RunCompleted, RunOnFinishOk, "none: NOT IN passes, so UNKNOWN whether a second finish could overwrite; only one finish per goroutine"),
	table.Refuse[ImportRunState, ImportRunEvent](RunCompleted, RunOnFinishError, "not-applicable"),
	table.Go(RunCompleted, RunOnCtxCancel, RunCompleted),
	// failed
	table.Go(RunFailed, RunOnStart, RunFailed),
	table.Refuse[ImportRunState, ImportRunEvent](RunFailed, RunOnMarkStarted, "refused"),
	table.Refuse[ImportRunState, ImportRunEvent](RunFailed, RunOnFinishOk, "not-applicable"),
	table.Refuse[ImportRunState, ImportRunEvent](RunFailed, RunOnFinishError, "not-applicable"),
	table.Go(RunFailed, RunOnCtxCancel, RunFailed),
	// interrupted
	table.Go(RunInterrupted, RunOnStart, RunInterrupted),
	table.Refuse[ImportRunState, ImportRunEvent](RunInterrupted, RunOnMarkStarted, "refused"),
	table.Refuse[ImportRunState, ImportRunEvent](RunInterrupted, RunOnFinishOk, "not-applicable"),
	table.Refuse[ImportRunState, ImportRunEvent](RunInterrupted, RunOnFinishError, "not-applicable"),
	table.Go(RunInterrupted, RunOnCtxCancel, RunInterrupted),
	// Absent
	table.Refuse[ImportRunState, ImportRunEvent](RunAbsent, RunOnCancel, "sql.ErrNoRows returned unwrapped by getImportRun, sync_service.go:685-688; no mapper for it in api/cloud/cl..."),
	table.Refuse[ImportRunState, ImportRunEvent](RunAbsent, RunOnResume, "sql.ErrNoRows -> HTTP 500, sync_service.go:753-755"),
	table.Go(RunAbsent, RunOnStartupRecovery, RunAbsent),
	// queued
	table.Go(RunQueued, RunOnCancel, RunCancelling, RunCancelled).OrRefuse(runOwnerRefusal),
	table.Refuse[ImportRunState, ImportRunEvent](RunQueued, RunOnResume, runOwnerRefusal+" ; "+runNotResumable),
	table.Go(RunQueued, RunOnStartupRecovery, RunInterrupted),
	// running
	table.Go(RunRunning, RunOnCancel, RunCancelling, RunCancelled).OrRefuse(runOwnerRefusal),
	table.Refuse[ImportRunState, ImportRunEvent](RunRunning, RunOnResume, runOwnerRefusal+" ; "+runNotResumable),
	table.Go(RunRunning, RunOnStartupRecovery, RunInterrupted),
	// cancelling
	table.Go(RunCancelling, RunOnCancel, RunCancelled, RunCancelling).OrRefuse(runOwnerRefusal),
	table.Refuse[ImportRunState, ImportRunEvent](RunCancelling, RunOnResume, runOwnerRefusal+" ; "+runNotResumable),
	table.Go(RunCancelling, RunOnStartupRecovery, RunCancelled),
	// cancelled
	table.Go(RunCancelled, RunOnCancel, RunCancelled).OrRefuse(runOwnerRefusal),
	table.Go(RunCancelled, RunOnResume, RunCancelled).OrRefuse(runOwnerRefusal),
	table.Go(RunCancelled, RunOnStartupRecovery, RunCancelled),
	// completed
	table.Refuse[ImportRunState, ImportRunEvent](RunCompleted, RunOnCancel, runOwnerRefusal+" ; "+runNotCancellable),
	table.Refuse[ImportRunState, ImportRunEvent](RunCompleted, RunOnResume, runOwnerRefusal+" ; "+runNotResumable),
	table.Go(RunCompleted, RunOnStartupRecovery, RunCompleted),
	// failed
	table.Refuse[ImportRunState, ImportRunEvent](RunFailed, RunOnCancel, runOwnerRefusal+" ; "+runNotCancellable),
	table.Go(RunFailed, RunOnResume, RunFailed).OrRefuse(runOwnerRefusal),
	table.Go(RunFailed, RunOnStartupRecovery, RunFailed),
	// interrupted
	table.Refuse[ImportRunState, ImportRunEvent](RunInterrupted, RunOnCancel, runOwnerRefusal+" ; "+runNotCancellable),
	table.Go(RunInterrupted, RunOnResume, RunInterrupted).OrRefuse(runOwnerRefusal),
	table.Go(RunInterrupted, RunOnStartupRecovery, RunInterrupted),
	// Absent
	table.Go(RunAbsent, RunOnTimeout, RunAbsent),
	table.Go(RunAbsent, RunOnProcessShutdown, RunAbsent),
	// queued
	table.Go(RunQueued, RunOnTimeout, RunQueued),
	table.Go(RunQueued, RunOnProcessShutdown, RunQueued),
	// running
	table.Go(RunRunning, RunOnTimeout, RunRunning),
	table.Go(RunRunning, RunOnProcessShutdown, RunRunning),
	// cancelling
	table.Go(RunCancelling, RunOnTimeout, RunCancelling),
	table.Go(RunCancelling, RunOnProcessShutdown, RunCancelling),
	// cancelled
	table.Go(RunCancelled, RunOnTimeout, RunCancelled),
	table.Go(RunCancelled, RunOnProcessShutdown, RunCancelled),
	// completed
	table.Go(RunCompleted, RunOnTimeout, RunCompleted),
	table.Go(RunCompleted, RunOnProcessShutdown, RunCompleted),
	// failed
	table.Go(RunFailed, RunOnTimeout, RunFailed),
	table.Go(RunFailed, RunOnProcessShutdown, RunFailed),
	// interrupted
	table.Go(RunInterrupted, RunOnTimeout, RunInterrupted),
	table.Go(RunInterrupted, RunOnProcessShutdown, RunInterrupted),
	// Absent
	table.Go(RunAbsent, RunOnRepositoryDelete, RunAbsent),
	// queued
	table.Go(RunQueued, RunOnRepositoryDelete, RunAbsent),
	// running
	table.Go(RunRunning, RunOnRepositoryDelete, RunAbsent),
	// cancelling
	table.Go(RunCancelling, RunOnRepositoryDelete, RunAbsent),
	// cancelled
	table.Go(RunCancelled, RunOnRepositoryDelete, RunAbsent),
	// completed
	table.Go(RunCompleted, RunOnRepositoryDelete, RunAbsent),
	// failed
	table.Go(RunFailed, RunOnRepositoryDelete, RunAbsent),
	// interrupted
	table.Go(RunInterrupted, RunOnRepositoryDelete, RunAbsent),
)
