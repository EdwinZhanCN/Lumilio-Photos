package storage

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine repository-activity (DESIGN 5.3): the cells of
// migration/design/machines/repository-activity.md, checked cell by cell by tabletest.Conform.

// ActivityState is a state of repository-activity; its text is the row label of the machine file.
type ActivityState string

// ActivityEvent is an event of repository-activity; its text is the column of the machine file.
type ActivityEvent string

// States of repository-activity.
const (
	ActivityIdle              ActivityState = "idle"
	ActivityScanning          ActivityState = "scanning"
	ActivityImporting         ActivityState = "importing"
	ActivityProcessing        ActivityState = "processing"
	ActivityPausedLowSpace    ActivityState = "paused / low_space"
	ActivityPausedMaintenance ActivityState = "paused / maintenance"
	ActivityPausedManual      ActivityState = "paused / manual"
)

// Events of repository-activity.
const (
	ActivityOnBeginActivity     ActivityEvent = "begin-activity"
	ActivityOnFinishActivity    ActivityEvent = "finish-activity"
	ActivityOnStaleClear        ActivityEvent = "stale-clear"
	ActivityOnCrashRestart      ActivityEvent = "crash-restart"
	ActivityOnCapacityShort     ActivityEvent = "capacity-short"
	ActivityOnCapacityRecovered ActivityEvent = "capacity-recovered"
	ActivityOnMaintenanceBegin  ActivityEvent = "maintenance-begin"
	ActivityOnMaintenanceEnd    ActivityEvent = "maintenance-end"
	ActivityOnManualPause       ActivityEvent = "manual-pause"
	ActivityOnTimeout           ActivityEvent = "timeout"
	ActivityOnShutdown          ActivityEvent = "shutdown"
)

var activityTableStates = []ActivityState{ActivityIdle, ActivityScanning, ActivityImporting, ActivityProcessing, ActivityPausedLowSpace, ActivityPausedMaintenance, ActivityPausedManual}
var activityTableEvents = []ActivityEvent{ActivityOnBeginActivity, ActivityOnFinishActivity, ActivityOnStaleClear, ActivityOnCrashRestart, ActivityOnCapacityShort, ActivityOnCapacityRecovered, ActivityOnMaintenanceBegin, ActivityOnMaintenanceEnd, ActivityOnManualPause, ActivityOnTimeout, ActivityOnShutdown}

// ActivityTable is migration/design/machines/repository-activity.md.
var ActivityTable = table.New("repository-activity", activityTableStates, activityTableEvents,
	// idle
	table.Go(ActivityIdle, ActivityOnBeginActivity, ActivityProcessing, ActivityImporting),
	table.Refuse[ActivityState, ActivityEvent](ActivityIdle, ActivityOnFinishActivity, "no row matches `activity = X`; harmless no-op"),
	table.Refuse[ActivityState, ActivityEvent](ActivityIdle, ActivityOnStaleClear, "stale-clear only called when activity is not idle"),
	table.Go(ActivityIdle, ActivityOnCrashRestart, ActivityIdle),
	table.Go(ActivityIdle, ActivityOnCapacityShort, ActivityPausedLowSpace, ActivityIdle),
	table.Refuse[ActivityState, ActivityEvent](ActivityIdle, ActivityOnCapacityRecovered, "requires `activity = 'paused' AND pause_reason = 'low_space'"),
	table.Go(ActivityIdle, ActivityOnMaintenanceBegin, ActivityPausedMaintenance),
	table.Refuse[ActivityState, ActivityEvent](ActivityIdle, ActivityOnMaintenanceEnd, "`activity = 'paused'` no match"),
	table.Refuse[ActivityState, ActivityEvent](ActivityIdle, ActivityOnManualPause, "no manual pause"),
	table.Go(ActivityIdle, ActivityOnTimeout, ActivityIdle),
	table.Go(ActivityIdle, ActivityOnShutdown, ActivityIdle),
	// scanning
	table.Refuse[ActivityState, ActivityEvent](ActivityScanning, ActivityOnBeginActivity, "`activity = 'idle'` no match; ErrRepositoryBusy 'unavailable"),
	table.Go(ActivityScanning, ActivityOnFinishActivity, ActivityIdle),
	table.Go(ActivityScanning, ActivityOnStaleClear, ActivityIdle, ActivityScanning),
	table.Go(ActivityScanning, ActivityOnCrashRestart, ActivityIdle),
	table.Go(ActivityScanning, ActivityOnCapacityShort, ActivityScanning),
	table.Refuse[ActivityState, ActivityEvent](ActivityScanning, ActivityOnCapacityRecovered, "no row"),
	table.Refuse[ActivityState, ActivityEvent](ActivityScanning, ActivityOnMaintenanceBegin, "`activity = 'idle'`"),
	table.Refuse[ActivityState, ActivityEvent](ActivityScanning, ActivityOnMaintenanceEnd, "no match"),
	table.Refuse[ActivityState, ActivityEvent](ActivityScanning, ActivityOnManualPause, "no manual pause"),
	table.Go(ActivityScanning, ActivityOnTimeout, ActivityScanning),
	table.Go(ActivityScanning, ActivityOnShutdown, ActivityIdle),
	// importing
	table.Refuse[ActivityState, ActivityEvent](ActivityImporting, ActivityOnBeginActivity, "ErrRepositoryBusy / 'repository is unavailable or busy'"),
	table.Go(ActivityImporting, ActivityOnFinishActivity, ActivityIdle, ActivityImporting),
	table.Go(ActivityImporting, ActivityOnStaleClear, ActivityIdle, ActivityImporting),
	table.Go(ActivityImporting, ActivityOnCrashRestart, ActivityIdle),
	table.Go(ActivityImporting, ActivityOnCapacityShort, ActivityImporting),
	table.Refuse[ActivityState, ActivityEvent](ActivityImporting, ActivityOnCapacityRecovered, "no row"),
	table.Refuse[ActivityState, ActivityEvent](ActivityImporting, ActivityOnMaintenanceBegin, "`activity = 'idle'`; ErrRepositoryBusy 'has active work'"),
	table.Refuse[ActivityState, ActivityEvent](ActivityImporting, ActivityOnMaintenanceEnd, "no match"),
	table.Refuse[ActivityState, ActivityEvent](ActivityImporting, ActivityOnManualPause, "no manual pause"),
	table.Go(ActivityImporting, ActivityOnTimeout, ActivityImporting),
	table.Go(ActivityImporting, ActivityOnShutdown, ActivityIdle, ActivityImporting),
	// processing
	table.Refuse[ActivityState, ActivityEvent](ActivityProcessing, ActivityOnBeginActivity, "ErrRepositoryBusy; reprocess maps to ErrReprocessRefused"),
	table.Go(ActivityProcessing, ActivityOnFinishActivity, ActivityIdle, ActivityProcessing),
	table.Go(ActivityProcessing, ActivityOnStaleClear, ActivityIdle, ActivityProcessing),
	table.Go(ActivityProcessing, ActivityOnCrashRestart, ActivityIdle),
	table.Go(ActivityProcessing, ActivityOnCapacityShort, ActivityProcessing),
	table.Refuse[ActivityState, ActivityEvent](ActivityProcessing, ActivityOnCapacityRecovered, "no row"),
	table.Refuse[ActivityState, ActivityEvent](ActivityProcessing, ActivityOnMaintenanceBegin, "`activity = 'idle'`"),
	table.Refuse[ActivityState, ActivityEvent](ActivityProcessing, ActivityOnMaintenanceEnd, "no match"),
	table.Refuse[ActivityState, ActivityEvent](ActivityProcessing, ActivityOnManualPause, "no manual pause"),
	table.Go(ActivityProcessing, ActivityOnTimeout, ActivityProcessing),
	table.Go(ActivityProcessing, ActivityOnShutdown, ActivityIdle, ActivityProcessing),
	// paused / low_space
	table.Refuse[ActivityState, ActivityEvent](ActivityPausedLowSpace, ActivityOnBeginActivity, "`activity = 'idle'` no match"),
	table.Refuse[ActivityState, ActivityEvent](ActivityPausedLowSpace, ActivityOnFinishActivity, "no match: X differs from `paused`"),
	table.Go(ActivityPausedLowSpace, ActivityOnStaleClear, ActivityIdle, ActivityPausedLowSpace),
	table.Go(ActivityPausedLowSpace, ActivityOnCrashRestart, ActivityPausedLowSpace),
	table.Go(ActivityPausedLowSpace, ActivityOnCapacityShort, ActivityPausedLowSpace),
	table.Go(ActivityPausedLowSpace, ActivityOnCapacityRecovered, ActivityIdle),
	table.Refuse[ActivityState, ActivityEvent](ActivityPausedLowSpace, ActivityOnMaintenanceBegin, "`activity = 'idle'`; a low-space pause blocks reconnect/deta"),
	table.Refuse[ActivityState, ActivityEvent](ActivityPausedLowSpace, ActivityOnMaintenanceEnd, "not-applicable"),
	table.Refuse[ActivityState, ActivityEvent](ActivityPausedLowSpace, ActivityOnManualPause, "no manual pause"),
	table.Go(ActivityPausedLowSpace, ActivityOnTimeout, ActivityPausedLowSpace),
	table.Go(ActivityPausedLowSpace, ActivityOnShutdown, ActivityPausedLowSpace),
	// paused / maintenance
	table.Refuse[ActivityState, ActivityEvent](ActivityPausedMaintenance, ActivityOnBeginActivity, "same `activity = 'idle'` guard"),
	table.Refuse[ActivityState, ActivityEvent](ActivityPausedMaintenance, ActivityOnFinishActivity, "no match"),
	table.Go(ActivityPausedMaintenance, ActivityOnStaleClear, ActivityIdle, ActivityPausedMaintenance),
	table.Go(ActivityPausedMaintenance, ActivityOnCrashRestart, ActivityIdle, ActivityPausedMaintenance),
	table.Refuse[ActivityState, ActivityEvent](ActivityPausedMaintenance, ActivityOnCapacityShort, "`activity <> 'paused' OR pause_reason = 'low_space'` is fals"),
	table.Refuse[ActivityState, ActivityEvent](ActivityPausedMaintenance, ActivityOnCapacityRecovered, "reason is maintenance"),
	table.Refuse[ActivityState, ActivityEvent](ActivityPausedMaintenance, ActivityOnMaintenanceBegin, "`reachability <> 'maintenance'` false"),
	table.Go(ActivityPausedMaintenance, ActivityOnMaintenanceEnd, ActivityIdle),
	table.Refuse[ActivityState, ActivityEvent](ActivityPausedMaintenance, ActivityOnManualPause, "no manual pause"),
	table.Go(ActivityPausedMaintenance, ActivityOnTimeout, ActivityPausedMaintenance),
	table.Go(ActivityPausedMaintenance, ActivityOnShutdown, ActivityIdle, ActivityPausedMaintenance),
	// paused / manual
	table.Refuse[ActivityState, ActivityEvent](ActivityPausedManual, ActivityOnBeginActivity, "same guard"),
	table.Refuse[ActivityState, ActivityEvent](ActivityPausedManual, ActivityOnFinishActivity, "no match"),
	table.Go(ActivityPausedManual, ActivityOnStaleClear, ActivityIdle, ActivityPausedManual),
	table.Go(ActivityPausedManual, ActivityOnCrashRestart, ActivityPausedManual),
	table.Refuse[ActivityState, ActivityEvent](ActivityPausedManual, ActivityOnCapacityShort, "same guard as above"),
	table.Refuse[ActivityState, ActivityEvent](ActivityPausedManual, ActivityOnCapacityRecovered, "reason is manual"),
	table.Refuse[ActivityState, ActivityEvent](ActivityPausedManual, ActivityOnMaintenanceBegin, "`activity = 'idle'`"),
	table.Refuse[ActivityState, ActivityEvent](ActivityPausedManual, ActivityOnMaintenanceEnd, "`reachability = 'maintenance'` false when only paused/manual"),
	table.Go(ActivityPausedManual, ActivityOnManualPause, ActivityIdle),
	table.Go(ActivityPausedManual, ActivityOnTimeout, ActivityPausedManual),
	table.Go(ActivityPausedManual, ActivityOnShutdown, ActivityPausedManual),
)
