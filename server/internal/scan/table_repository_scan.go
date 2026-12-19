package scan

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine repository-scan (DESIGN 5.3): the cells of
// migration/design/machines/repository-scan.md, checked cell by cell by
// tabletest.Conform.
//
// One row of repository_scans is one scan. Its state is the status column; the
// cancellation flag is not a state (cancel-request leaves a running scan's
// status as it is).

// ScanState is a state of repository-scan; its text is the row label of the machine file.
type ScanState string

// ScanEvent is an event of repository-scan; its text is the column of the machine file.
type ScanEvent string

// States of repository-scan. ScanNone is the pseudo-state of a scan that does
// not exist yet: the source of `request` when the Repository has no queued row.
const (
	ScanNone      ScanState = "(none)"
	ScanQueued    ScanState = "queued"
	ScanWalking   ScanState = "walking"
	ScanSweeping  ScanState = "sweeping"
	ScanCompleted ScanState = "completed"
	ScanOffline   ScanState = "offline"
	ScanFailed    ScanState = "failed"
	ScanCancelled ScanState = "cancelled"
)

// Events of repository-scan.
const (
	ScanOnRequest           ScanEvent = "request"
	ScanOnStartDue          ScanEvent = "start-due"
	ScanOnStartNotDue       ScanEvent = "start-not-due"
	ScanOnProgress          ScanEvent = "progress"
	ScanOnSweep             ScanEvent = "sweep"
	ScanOnWalkDone          ScanEvent = "walk-done"
	ScanOnOfflineDetected   ScanEvent = "offline-detected"
	ScanOnCancelRequest     ScanEvent = "cancel-request"
	ScanOnCancelHonoured    ScanEvent = "cancel-honoured"
	ScanOnTurnError         ScanEvent = "turn-error"
	ScanOnRepositoryDeleted ScanEvent = "repository-deleted"
	ScanOnRelocate          ScanEvent = "relocate"
	ScanOnCrashRestart      ScanEvent = "crash-restart"
	ScanOnTimeout           ScanEvent = "timeout"
)

var scanStates = []ScanState{ScanNone, ScanQueued, ScanWalking, ScanSweeping, ScanCompleted, ScanOffline, ScanFailed, ScanCancelled}
var scanEvents = []ScanEvent{ScanOnRequest, ScanOnStartDue, ScanOnStartNotDue, ScanOnProgress, ScanOnSweep, ScanOnWalkDone, ScanOnOfflineDetected, ScanOnCancelRequest, ScanOnCancelHonoured, ScanOnTurnError, ScanOnRepositoryDeleted, ScanOnRelocate, ScanOnCrashRestart, ScanOnTimeout}

// ScanTable is migration/design/machines/repository-scan.md.
var ScanTable = table.New("repository-scan", scanStates, scanEvents,
	// (none)
	// The refusal is either the Repository being gone or an invalid request (a
	// scope that is not a media path, or an unknown trigger; amendment 503):
	// the decision names which (DecideRequest).
	table.Go(ScanNone, ScanOnRequest, ScanQueued).OrRefuse("repository-gone, or an invalid request"),
	table.Refuse[ScanState, ScanEvent](ScanNone, ScanOnStartDue, "no row: `status = 'queued'` matches nothing; the turn starts nothing"),
	table.Refuse[ScanState, ScanEvent](ScanNone, ScanOnStartNotDue, "no row"),
	table.Refuse[ScanState, ScanEvent](ScanNone, ScanOnProgress, "no row: `status IN ('walking','sweeping')` no match"),
	table.Refuse[ScanState, ScanEvent](ScanNone, ScanOnSweep, "no row"),
	table.Refuse[ScanState, ScanEvent](ScanNone, ScanOnWalkDone, "no row"),
	// queued
	table.Go(ScanQueued, ScanOnRequest, ScanQueued).OrRefuse("invalid request: a scope that is not a media path, or an unknown trigger"),
	table.Go(ScanQueued, ScanOnStartDue, ScanWalking),
	table.Go(ScanQueued, ScanOnStartNotDue, ScanQueued),
	table.Refuse[ScanState, ScanEvent](ScanQueued, ScanOnProgress, "status IN ('walking','sweeping') no match"),
	table.Refuse[ScanState, ScanEvent](ScanQueued, ScanOnSweep, "same guard"),
	table.Refuse[ScanState, ScanEvent](ScanQueued, ScanOnWalkDone, "not-applicable"),
	// walking
	table.Go(ScanWalking, ScanOnRequest, ScanWalking),
	table.Refuse[ScanState, ScanEvent](ScanWalking, ScanOnStartDue, "running scan found; no start"),
	table.Refuse[ScanState, ScanEvent](ScanWalking, ScanOnStartNotDue, "running scan found"),
	table.Go(ScanWalking, ScanOnProgress, ScanWalking),
	table.Go(ScanWalking, ScanOnSweep, ScanSweeping),
	table.Go(ScanWalking, ScanOnWalkDone, ScanCompleted),
	// sweeping
	table.Go(ScanSweeping, ScanOnRequest, ScanSweeping),
	table.Refuse[ScanState, ScanEvent](ScanSweeping, ScanOnStartDue, "running scan found"),
	table.Refuse[ScanState, ScanEvent](ScanSweeping, ScanOnStartNotDue, "running scan found"),
	table.Go(ScanSweeping, ScanOnProgress, ScanWalking),
	table.Go(ScanSweeping, ScanOnSweep, ScanSweeping),
	table.Go(ScanSweeping, ScanOnWalkDone, ScanCompleted),
	// completed
	table.Go(ScanCompleted, ScanOnRequest, ScanCompleted),
	table.Refuse[ScanState, ScanEvent](ScanCompleted, ScanOnStartDue, "status = 'queued'"),
	table.Refuse[ScanState, ScanEvent](ScanCompleted, ScanOnStartNotDue, "not selected: only queued/running rows are read"),
	table.Refuse[ScanState, ScanEvent](ScanCompleted, ScanOnProgress, "guard"),
	table.Refuse[ScanState, ScanEvent](ScanCompleted, ScanOnSweep, "guard"),
	table.Refuse[ScanState, ScanEvent](ScanCompleted, ScanOnWalkDone, "status IN ('queued','walking','sweeping')"),
	// offline
	table.Go(ScanOffline, ScanOnRequest, ScanOffline),
	table.Refuse[ScanState, ScanEvent](ScanOffline, ScanOnStartDue, "guard"),
	table.Refuse[ScanState, ScanEvent](ScanOffline, ScanOnStartNotDue, "not selected"),
	table.Refuse[ScanState, ScanEvent](ScanOffline, ScanOnProgress, "guard"),
	table.Refuse[ScanState, ScanEvent](ScanOffline, ScanOnSweep, "guard"),
	table.Refuse[ScanState, ScanEvent](ScanOffline, ScanOnWalkDone, "guard"),
	// failed
	table.Go(ScanFailed, ScanOnRequest, ScanFailed),
	table.Refuse[ScanState, ScanEvent](ScanFailed, ScanOnStartDue, "guard"),
	table.Refuse[ScanState, ScanEvent](ScanFailed, ScanOnStartNotDue, "not selected"),
	table.Refuse[ScanState, ScanEvent](ScanFailed, ScanOnProgress, "guard"),
	table.Refuse[ScanState, ScanEvent](ScanFailed, ScanOnSweep, "guard"),
	table.Refuse[ScanState, ScanEvent](ScanFailed, ScanOnWalkDone, "guard"),
	// cancelled
	table.Go(ScanCancelled, ScanOnRequest, ScanCancelled),
	table.Refuse[ScanState, ScanEvent](ScanCancelled, ScanOnStartDue, "guard"),
	table.Refuse[ScanState, ScanEvent](ScanCancelled, ScanOnStartNotDue, "not selected"),
	table.Refuse[ScanState, ScanEvent](ScanCancelled, ScanOnProgress, "guard"),
	table.Refuse[ScanState, ScanEvent](ScanCancelled, ScanOnSweep, "guard"),
	table.Refuse[ScanState, ScanEvent](ScanCancelled, ScanOnWalkDone, "guard"),
	// (none)
	table.Refuse[ScanState, ScanEvent](ScanNone, ScanOnOfflineDetected, "no row: no turn runs"),
	table.Refuse[ScanState, ScanEvent](ScanNone, ScanOnCancelRequest, "no row: the cancel answers not found"),
	table.Refuse[ScanState, ScanEvent](ScanNone, ScanOnCancelHonoured, "no row"),
	table.Refuse[ScanState, ScanEvent](ScanNone, ScanOnTurnError, "no row: no turn runs"),
	table.Go(ScanNone, ScanOnRepositoryDeleted, ScanNone),
	table.Go(ScanNone, ScanOnRelocate, ScanNone),
	table.Go(ScanNone, ScanOnCrashRestart, ScanNone),
	table.Go(ScanNone, ScanOnTimeout, ScanNone),
	// queued
	table.Refuse[ScanState, ScanEvent](ScanQueued, ScanOnOfflineDetected, "not-applicable"),
	table.Go(ScanQueued, ScanOnCancelRequest, ScanCancelled),
	table.Refuse[ScanState, ScanEvent](ScanQueued, ScanOnCancelHonoured, "not-applicable"),
	table.Go(ScanQueued, ScanOnTurnError, ScanQueued),
	table.Delete[ScanState, ScanEvent](ScanQueued, ScanOnRepositoryDeleted),
	table.Go(ScanQueued, ScanOnRelocate, ScanQueued),
	table.Go(ScanQueued, ScanOnCrashRestart, ScanQueued),
	table.Go(ScanQueued, ScanOnTimeout, ScanQueued),
	// walking
	table.Go(ScanWalking, ScanOnOfflineDetected, ScanOffline),
	table.Go(ScanWalking, ScanOnCancelRequest, ScanWalking),
	table.Go(ScanWalking, ScanOnCancelHonoured, ScanCancelled),
	table.Go(ScanWalking, ScanOnTurnError, ScanWalking, ScanFailed),
	table.Delete[ScanState, ScanEvent](ScanWalking, ScanOnRepositoryDeleted),
	table.Go(ScanWalking, ScanOnRelocate, ScanCancelled),
	table.Go(ScanWalking, ScanOnCrashRestart, ScanWalking),
	table.Go(ScanWalking, ScanOnTimeout, ScanWalking),
	// sweeping
	table.Go(ScanSweeping, ScanOnOfflineDetected, ScanOffline),
	table.Go(ScanSweeping, ScanOnCancelRequest, ScanSweeping),
	table.Go(ScanSweeping, ScanOnCancelHonoured, ScanCancelled),
	table.Go(ScanSweeping, ScanOnTurnError, ScanSweeping, ScanFailed),
	table.Delete[ScanState, ScanEvent](ScanSweeping, ScanOnRepositoryDeleted),
	table.Go(ScanSweeping, ScanOnRelocate, ScanCancelled),
	table.Go(ScanSweeping, ScanOnCrashRestart, ScanSweeping),
	table.Go(ScanSweeping, ScanOnTimeout, ScanSweeping),
	// completed
	table.Refuse[ScanState, ScanEvent](ScanCompleted, ScanOnOfflineDetected, "guard"),
	table.Go(ScanCompleted, ScanOnCancelRequest, ScanCompleted),
	table.Refuse[ScanState, ScanEvent](ScanCompleted, ScanOnCancelHonoured, "only running rows are read"),
	table.Refuse[ScanState, ScanEvent](ScanCompleted, ScanOnTurnError, "no running turn"),
	table.Delete[ScanState, ScanEvent](ScanCompleted, ScanOnRepositoryDeleted),
	table.Go(ScanCompleted, ScanOnRelocate, ScanCompleted),
	table.Go(ScanCompleted, ScanOnCrashRestart, ScanCompleted),
	table.Go(ScanCompleted, ScanOnTimeout, ScanCompleted),
	// offline
	table.Refuse[ScanState, ScanEvent](ScanOffline, ScanOnOfflineDetected, "guard"),
	table.Go(ScanOffline, ScanOnCancelRequest, ScanOffline),
	table.Refuse[ScanState, ScanEvent](ScanOffline, ScanOnCancelHonoured, "not read"),
	table.Refuse[ScanState, ScanEvent](ScanOffline, ScanOnTurnError, "no running turn"),
	table.Delete[ScanState, ScanEvent](ScanOffline, ScanOnRepositoryDeleted),
	table.Go(ScanOffline, ScanOnRelocate, ScanOffline),
	table.Go(ScanOffline, ScanOnCrashRestart, ScanOffline),
	table.Go(ScanOffline, ScanOnTimeout, ScanOffline),
	// failed
	table.Refuse[ScanState, ScanEvent](ScanFailed, ScanOnOfflineDetected, "guard"),
	table.Go(ScanFailed, ScanOnCancelRequest, ScanFailed),
	table.Refuse[ScanState, ScanEvent](ScanFailed, ScanOnCancelHonoured, "not read"),
	table.Refuse[ScanState, ScanEvent](ScanFailed, ScanOnTurnError, "no running turn"),
	table.Delete[ScanState, ScanEvent](ScanFailed, ScanOnRepositoryDeleted),
	table.Go(ScanFailed, ScanOnRelocate, ScanFailed),
	table.Go(ScanFailed, ScanOnCrashRestart, ScanFailed),
	table.Go(ScanFailed, ScanOnTimeout, ScanFailed),
	// cancelled
	table.Refuse[ScanState, ScanEvent](ScanCancelled, ScanOnOfflineDetected, "guard"),
	table.Go(ScanCancelled, ScanOnCancelRequest, ScanCancelled),
	table.Refuse[ScanState, ScanEvent](ScanCancelled, ScanOnCancelHonoured, "not read"),
	table.Refuse[ScanState, ScanEvent](ScanCancelled, ScanOnTurnError, "no running turn"),
	table.Delete[ScanState, ScanEvent](ScanCancelled, ScanOnRepositoryDeleted),
	table.Go(ScanCancelled, ScanOnRelocate, ScanCancelled),
	table.Go(ScanCancelled, ScanOnCrashRestart, ScanCancelled),
	table.Go(ScanCancelled, ScanOnTimeout, ScanCancelled),
)
