package search

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine ocr-projection-pass (DESIGN 5.3): the cells of
// migration/design/machines/ocr-projection-pass.md, checked cell by cell by tabletest.Conform.

// PassState is a state of ocr-projection-pass; its text is the row label of the machine file.
type PassState string

// PassEvent is an event of ocr-projection-pass; its text is the column of the machine file.
type PassEvent string

// States of ocr-projection-pass.
const (
	PassAbsent  PassState = "(none)"
	PassIdle    PassState = "idle"
	PassRunning PassState = "running"
	PassFailed  PassState = "failed"
)

// Events of ocr-projection-pass.
const (
	PassE1SchedulerPass         PassEvent = "E1 scheduler_pass"
	PassE2BatchAppliedMore      PassEvent = "E2 batch_applied_more"
	PassE3BatchAppliedComplete  PassEvent = "E3 batch_applied_complete"
	PassE4StaleBatch            PassEvent = "E4 stale_batch"
	PassE5DuplicateBatch        PassEvent = "E5 duplicate_batch"
	PassE6TerminalFailure       PassEvent = "E6 terminal_failure"
	PassE7AdminRetry            PassEvent = "E7 admin_retry"
	PassE8Restart               PassEvent = "E8 restart"
	PassE9IndexRebuiltAtStartup PassEvent = "E9 index_rebuilt_at_startup"
)

var passTableStates = []PassState{PassAbsent, PassIdle, PassRunning, PassFailed}
var passTableEvents = []PassEvent{PassE1SchedulerPass, PassE2BatchAppliedMore, PassE3BatchAppliedComplete, PassE4StaleBatch, PassE5DuplicateBatch, PassE6TerminalFailure, PassE7AdminRetry, PassE8Restart, PassE9IndexRebuiltAtStartup}

// PassTable is migration/design/machines/ocr-projection-pass.md.
var PassTable = table.New("ocr-projection-pass", passTableStates, passTableEvents,
	// (none)
	table.Go(PassAbsent, PassE1SchedulerPass, PassRunning, PassAbsent),
	table.Refuse[PassState, PassEvent](PassAbsent, PassE2BatchAppliedMore, "stale: no row, OutcomeStale"),
	table.Refuse[PassState, PassEvent](PassAbsent, PassE3BatchAppliedComplete, "stale: no row"),
	table.Refuse[PassState, PassEvent](PassAbsent, PassE4StaleBatch, "stale"),
	table.Refuse[PassState, PassEvent](PassAbsent, PassE5DuplicateBatch, "stale"),
	table.Go(PassAbsent, PassE6TerminalFailure, PassAbsent),
	table.Go(PassAbsent, PassE7AdminRetry, PassAbsent),
	table.Go(PassAbsent, PassE8Restart, PassAbsent),
	table.Go(PassAbsent, PassE9IndexRebuiltAtStartup, PassAbsent),
	// idle
	table.Go(PassIdle, PassE1SchedulerPass, PassRunning, PassIdle),
	table.Refuse[PassState, PassEvent](PassIdle, PassE2BatchAppliedMore, "duplicate: `applied >= version`"),
	table.Refuse[PassState, PassEvent](PassIdle, PassE3BatchAppliedComplete, "duplicate"),
	table.Refuse[PassState, PassEvent](PassIdle, PassE4StaleBatch, "stale: versions differ"),
	table.Refuse[PassState, PassEvent](PassIdle, PassE5DuplicateBatch, "duplicate"),
	table.Refuse[PassState, PassEvent](PassIdle, PassE6TerminalFailure, "UPDATE needs `applied_revision<projection_version`"),
	table.Refuse[PassState, PassEvent](PassIdle, PassE7AdminRetry, "no row has `terminal_error`: 0 rows accepted"),
	table.Go(PassIdle, PassE8Restart, PassIdle),
	table.Go(PassIdle, PassE9IndexRebuiltAtStartup, PassIdle),
	// running
	table.Go(PassRunning, PassE1SchedulerPass, PassRunning),
	table.Go(PassRunning, PassE2BatchAppliedMore, PassRunning),
	table.Go(PassRunning, PassE3BatchAppliedComplete, PassIdle),
	table.Refuse[PassState, PassEvent](PassRunning, PassE4StaleBatch, "stale, OutcomeStale: no acknowledgements"),
	table.Refuse[PassState, PassEvent](PassRunning, PassE5DuplicateBatch, "duplicate when applied>=version else processed"),
	table.Go(PassRunning, PassE6TerminalFailure, PassFailed, PassRunning),
	table.Refuse[PassState, PassEvent](PassRunning, PassE7AdminRetry, "no row has `terminal_error`: 0 rows accepted"),
	table.Go(PassRunning, PassE8Restart, PassRunning),
	table.Go(PassRunning, PassE9IndexRebuiltAtStartup, PassRunning),
	// failed
	table.Go(PassFailed, PassE1SchedulerPass, PassFailed),
	table.Go(PassFailed, PassE2BatchAppliedMore, PassFailed),
	table.Go(PassFailed, PassE3BatchAppliedComplete, PassIdle),
	table.Refuse[PassState, PassEvent](PassFailed, PassE4StaleBatch, "stale"),
	table.Refuse[PassState, PassEvent](PassFailed, PassE5DuplicateBatch, "duplicate when applied>=version"),
	table.Go(PassFailed, PassE6TerminalFailure, PassFailed),
	table.Go(PassFailed, PassE7AdminRetry, PassRunning),
	table.Go(PassFailed, PassE8Restart, PassFailed),
	table.Go(PassFailed, PassE9IndexRebuiltAtStartup, PassFailed),
)
