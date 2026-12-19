package people

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine people-rebuild (DESIGN 5.3): the cells of
// migration/design/machines/people-rebuild.md, checked cell by cell by tabletest.Conform.

// RebuildState is a state of people-rebuild; its text is the row label of the machine file.
type RebuildState string

// RebuildEvent is an event of people-rebuild; its text is the column of the machine file.
type RebuildEvent string

// States of people-rebuild.
const (
	RebuildIdle        RebuildState = "idle"
	RebuildLoading     RebuildState = "loading"
	RebuildResetting   RebuildState = "resetting"
	RebuildRecognizing RebuildState = "recognizing"
	RebuildRefreshing  RebuildState = "refreshing"
	RebuildDone        RebuildState = "done"
	RebuildFailed      RebuildState = "failed"
)

// Events of people-rebuild.
const (
	RebStart           RebuildEvent = "start"
	RebLoadOk          RebuildEvent = "load-ok"
	RebResetOk         RebuildEvent = "reset-ok"
	RebScopeRecognized RebuildEvent = "scope-recognized"
	RebRefreshOk       RebuildEvent = "refresh-ok"
	RebError           RebuildEvent = "error"
	RebConcurrentApply RebuildEvent = "concurrent-apply"
	RebRestart         RebuildEvent = "restart"
	RebTimeout         RebuildEvent = "timeout"
)

var rebuildTableStates = []RebuildState{RebuildIdle, RebuildLoading, RebuildResetting, RebuildRecognizing, RebuildRefreshing, RebuildDone, RebuildFailed}
var rebuildTableEvents = []RebuildEvent{RebStart, RebLoadOk, RebResetOk, RebScopeRecognized, RebRefreshOk, RebError, RebConcurrentApply, RebRestart, RebTimeout}

// RebuildTable is migration/design/machines/people-rebuild.md.
var RebuildTable = table.New("people-rebuild", rebuildTableStates, rebuildTableEvents,
	// idle
	table.Go(RebuildIdle, RebStart, RebuildLoading),
	table.Refuse[RebuildState, RebuildEvent](RebuildIdle, RebLoadOk, "no call"),
	table.Refuse[RebuildState, RebuildEvent](RebuildIdle, RebResetOk, ""),
	table.Refuse[RebuildState, RebuildEvent](RebuildIdle, RebScopeRecognized, ""),
	table.Refuse[RebuildState, RebuildEvent](RebuildIdle, RebRefreshOk, ""),
	table.Refuse[RebuildState, RebuildEvent](RebuildIdle, RebError, "no call"),
	table.Go(RebuildIdle, RebConcurrentApply, RebuildIdle),
	table.Go(RebuildIdle, RebRestart, RebuildIdle),
	table.Go(RebuildIdle, RebTimeout, RebuildIdle),
	// loading
	table.Refuse[RebuildState, RebuildEvent](RebuildLoading, RebStart, "not-applicable"),
	table.Go(RebuildLoading, RebLoadOk, RebuildResetting),
	table.Refuse[RebuildState, RebuildEvent](RebuildLoading, RebResetOk, ""),
	table.Refuse[RebuildState, RebuildEvent](RebuildLoading, RebScopeRecognized, ""),
	table.Refuse[RebuildState, RebuildEvent](RebuildLoading, RebRefreshOk, ""),
	table.Go(RebuildLoading, RebError, RebuildFailed),
	table.Go(RebuildLoading, RebConcurrentApply, RebuildLoading),
	table.Go(RebuildLoading, RebRestart, RebuildIdle),
	table.Go(RebuildLoading, RebTimeout, RebuildLoading),
	// resetting
	table.Refuse[RebuildState, RebuildEvent](RebuildResetting, RebStart, "not-applicable"),
	table.Refuse[RebuildState, RebuildEvent](RebuildResetting, RebLoadOk, ""),
	table.Go(RebuildResetting, RebResetOk, RebuildRecognizing),
	table.Refuse[RebuildState, RebuildEvent](RebuildResetting, RebScopeRecognized, ""),
	table.Refuse[RebuildState, RebuildEvent](RebuildResetting, RebRefreshOk, ""),
	table.Go(RebuildResetting, RebError, RebuildFailed),
	table.Go(RebuildResetting, RebConcurrentApply, RebuildResetting),
	table.Go(RebuildResetting, RebRestart, RebuildIdle),
	table.Go(RebuildResetting, RebTimeout, RebuildResetting),
	// recognizing
	table.Refuse[RebuildState, RebuildEvent](RebuildRecognizing, RebStart, "not-applicable"),
	table.Refuse[RebuildState, RebuildEvent](RebuildRecognizing, RebLoadOk, ""),
	table.Refuse[RebuildState, RebuildEvent](RebuildRecognizing, RebResetOk, ""),
	table.Go(RebuildRecognizing, RebScopeRecognized, RebuildRecognizing, RebuildRefreshing),
	table.Go(RebuildRecognizing, RebRefreshOk, RebuildDone),
	table.Go(RebuildRecognizing, RebError, RebuildFailed),
	table.Go(RebuildRecognizing, RebConcurrentApply, RebuildRecognizing),
	table.Go(RebuildRecognizing, RebRestart, RebuildIdle),
	table.Go(RebuildRecognizing, RebTimeout, RebuildRecognizing),
	// refreshing
	table.Refuse[RebuildState, RebuildEvent](RebuildRefreshing, RebStart, "not-applicable"),
	table.Refuse[RebuildState, RebuildEvent](RebuildRefreshing, RebLoadOk, ""),
	table.Refuse[RebuildState, RebuildEvent](RebuildRefreshing, RebResetOk, ""),
	table.Refuse[RebuildState, RebuildEvent](RebuildRefreshing, RebScopeRecognized, ""),
	table.Go(RebuildRefreshing, RebRefreshOk, RebuildDone),
	table.Go(RebuildRefreshing, RebError, RebuildFailed),
	table.Go(RebuildRefreshing, RebConcurrentApply, RebuildRefreshing),
	table.Go(RebuildRefreshing, RebRestart, RebuildIdle),
	table.Go(RebuildRefreshing, RebTimeout, RebuildRefreshing),
	// done
	table.Go(RebuildDone, RebStart, RebuildLoading),
	table.Refuse[RebuildState, RebuildEvent](RebuildDone, RebLoadOk, ""),
	table.Refuse[RebuildState, RebuildEvent](RebuildDone, RebResetOk, ""),
	table.Refuse[RebuildState, RebuildEvent](RebuildDone, RebScopeRecognized, ""),
	table.Refuse[RebuildState, RebuildEvent](RebuildDone, RebRefreshOk, ""),
	table.Go(RebuildDone, RebError, RebuildFailed),
	table.Go(RebuildDone, RebConcurrentApply, RebuildDone),
	table.Go(RebuildDone, RebRestart, RebuildDone),
	table.Go(RebuildDone, RebTimeout, RebuildDone),
	// failed
	table.Go(RebuildFailed, RebStart, RebuildLoading),
	table.Refuse[RebuildState, RebuildEvent](RebuildFailed, RebLoadOk, ""),
	table.Refuse[RebuildState, RebuildEvent](RebuildFailed, RebResetOk, ""),
	table.Refuse[RebuildState, RebuildEvent](RebuildFailed, RebScopeRecognized, ""),
	table.Refuse[RebuildState, RebuildEvent](RebuildFailed, RebRefreshOk, ""),
	table.Refuse[RebuildState, RebuildEvent](RebuildFailed, RebError, ""),
	table.Go(RebuildFailed, RebConcurrentApply, RebuildFailed),
	table.Go(RebuildFailed, RebRestart, RebuildFailed),
	table.Go(RebuildFailed, RebTimeout, RebuildFailed),
)
