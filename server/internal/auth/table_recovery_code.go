package auth

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine recovery-code (DESIGN 5.3): the cells of
// migration/design/machines/recovery-code.md, checked cell by cell by tabletest.Conform.

// RecState is a state of recovery-code; its text is the row label of the machine file.
type RecState string

// RecEvent is an event of recovery-code; its text is the column of the machine file.
type RecEvent string

// States of recovery-code.
const (
	RecNone    RecState = "(none)"
	RecUnused  RecState = "unused"
	RecUsed    RecState = "used"
	RecDeleted RecState = "deleted"
)

// Events of recovery-code.
const (
	RecConsume       RecEvent = "Consume"
	RecConsumeAgain  RecEvent = "ConsumeAgain"
	RecReplaceSet    RecEvent = "ReplaceSet"
	RecDropSet       RecEvent = "DropSet"
	RecServerRestart RecEvent = "ServerRestart"
)

var recStates = []RecState{RecNone, RecUnused, RecUsed, RecDeleted}
var recEvents = []RecEvent{RecConsume, RecConsumeAgain, RecReplaceSet, RecDropSet, RecServerRestart}

// RecTable is migration/design/machines/recovery-code.md.
var RecTable = table.New("recovery-code", recStates, recEvents,
	// (none)
	table.Refuse[RecState, RecEvent](RecNone, RecConsume, "ErrInvalidMFACode: no row"),
	table.Refuse[RecState, RecEvent](RecNone, RecConsumeAgain, "ErrInvalidMFACode: no row"),
	table.Go(RecNone, RecReplaceSet, RecUnused),
	table.Go(RecNone, RecDropSet, RecNone),
	table.Go(RecNone, RecServerRestart, RecNone),
	// unused
	table.Go(RecUnused, RecConsume, RecUsed),
	table.Go(RecUnused, RecConsumeAgain, RecUsed),
	table.Go(RecUnused, RecReplaceSet, RecDeleted),
	table.Go(RecUnused, RecDropSet, RecDeleted),
	table.Go(RecUnused, RecServerRestart, RecUnused),
	// used
	table.Refuse[RecState, RecEvent](RecUsed, RecConsume, "ErrInvalidMFACode: used_at IS NULL fails"),
	table.Refuse[RecState, RecEvent](RecUsed, RecConsumeAgain, "ErrInvalidMFACode"),
	table.Go(RecUsed, RecReplaceSet, RecDeleted),
	table.Go(RecUsed, RecDropSet, RecDeleted),
	table.Go(RecUsed, RecServerRestart, RecUsed),
	// deleted
	table.Refuse[RecState, RecEvent](RecDeleted, RecConsume, "ErrInvalidMFACode: no row"),
	table.Refuse[RecState, RecEvent](RecDeleted, RecConsumeAgain, "ErrInvalidMFACode"),
	table.Go(RecDeleted, RecReplaceSet, RecDeleted),
	table.Go(RecDeleted, RecDropSet, RecDeleted),
	table.Go(RecDeleted, RecServerRestart, RecDeleted),
)
