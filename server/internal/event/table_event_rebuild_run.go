package event

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine event-rebuild-run (DESIGN 5.3): the cells of
// migration/design/machines/event-rebuild-run.md, checked cell by cell by tabletest.Conform.

// RebuildRunState is a state of event-rebuild-run; its text is the row label of the machine file.
type RebuildRunState string

// RebuildRunEvent is an event of event-rebuild-run; its text is the column of the machine file.
type RebuildRunEvent string

// States of event-rebuild-run.
const (
	RunAbsent    RebuildRunState = "Absent"
	RunQueued    RebuildRunState = "queued"
	RunRunning   RebuildRunState = "running"
	RunSucceeded RebuildRunState = "succeeded"
	RunFailed    RebuildRunState = "failed"
	RunStale     RebuildRunState = "stale"
)

// Events of event-rebuild-run.
const (
	RunOnRequestRebuild  RebuildRunEvent = "request-rebuild"
	RunOnResumeUnpaused  RebuildRunEvent = "resume-unpaused"
	RunOnPublishSuccess  RebuildRunEvent = "publish-success"
	RunOnPublishRejected RebuildRunEvent = "publish-rejected"
	RunOnRestart         RebuildRunEvent = "restart"
	RunOnTimeout         RebuildRunEvent = "timeout"
)

var rebuildRunTableStates = []RebuildRunState{RunAbsent, RunQueued, RunRunning, RunSucceeded, RunFailed, RunStale}
var rebuildRunTableEvents = []RebuildRunEvent{RunOnRequestRebuild, RunOnResumeUnpaused, RunOnPublishSuccess, RunOnPublishRejected, RunOnRestart, RunOnTimeout}

// RebuildRunTable is migration/design/machines/event-rebuild-run.md.
var RebuildRunTable = table.New("event-rebuild-run", rebuildRunTableStates, rebuildRunTableEvents,
	// Absent
	table.Go(RunAbsent, RunOnRequestRebuild, RunQueued),
	table.Go(RunAbsent, RunOnResumeUnpaused, RunQueued),
	table.Refuse[RebuildRunState, RebuildRunEvent](RunAbsent, RunOnPublishSuccess, "no row"),
	table.Refuse[RebuildRunState, RebuildRunEvent](RunAbsent, RunOnPublishRejected, "no row"),
	table.Go(RunAbsent, RunOnRestart, RunAbsent),
	// queued
	table.Go(RunQueued, RunOnRequestRebuild, RunQueued),
	table.Go(RunQueued, RunOnResumeUnpaused, RunQueued),
	table.Go(RunQueued, RunOnPublishSuccess, RunSucceeded),
	table.Go(RunQueued, RunOnPublishRejected, RunQueued),
	table.Go(RunQueued, RunOnRestart, RunQueued),
	// running
	table.Go(RunRunning, RunOnRequestRebuild, RunRunning),
	table.Go(RunRunning, RunOnResumeUnpaused, RunRunning),
	table.Go(RunRunning, RunOnPublishSuccess, RunSucceeded),
	table.Go(RunRunning, RunOnPublishRejected, RunRunning),
	table.Go(RunRunning, RunOnRestart, RunQueued),
	// succeeded
	table.Go(RunSucceeded, RunOnRequestRebuild, RunSucceeded),
	table.Go(RunSucceeded, RunOnResumeUnpaused, RunSucceeded),
	table.Refuse[RebuildRunState, RebuildRunEvent](RunSucceeded, RunOnPublishSuccess, "not queued or running"),
	table.Refuse[RebuildRunState, RebuildRunEvent](RunSucceeded, RunOnPublishRejected, "no write"),
	table.Go(RunSucceeded, RunOnRestart, RunSucceeded),
	// failed
	table.Go(RunFailed, RunOnRequestRebuild, RunFailed),
	table.Go(RunFailed, RunOnResumeUnpaused, RunFailed),
	table.Refuse[RebuildRunState, RebuildRunEvent](RunFailed, RunOnPublishSuccess, "not queued or running"),
	table.Go(RunFailed, RunOnPublishRejected, RunFailed),
	table.Go(RunFailed, RunOnRestart, RunFailed),
	// stale
	table.Go(RunStale, RunOnRequestRebuild, RunStale),
	table.Go(RunStale, RunOnResumeUnpaused, RunStale),
	table.Refuse[RebuildRunState, RebuildRunEvent](RunStale, RunOnPublishSuccess, "not queued or running"),
	table.Go(RunStale, RunOnPublishRejected, RunStale),
	table.Go(RunStale, RunOnRestart, RunStale),
	// Absent
	table.Go(RunAbsent, RunOnTimeout, RunAbsent),
	// queued
	table.Go(RunQueued, RunOnTimeout, RunQueued),
	// running
	table.Go(RunRunning, RunOnTimeout, RunRunning),
	// succeeded
	table.Go(RunSucceeded, RunOnTimeout, RunSucceeded),
	// failed
	table.Go(RunFailed, RunOnTimeout, RunFailed),
	// stale
	table.Go(RunStale, RunOnTimeout, RunStale),
)
