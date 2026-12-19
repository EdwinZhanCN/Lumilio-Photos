package agent

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine agent-thread-mode (DESIGN 5.3): the cells of
// migration/design/machines/agent-thread-mode.md, checked cell by cell by tabletest.Conform.

// ModeState is a state of agent-thread-mode; its text is the row label of the machine file.
type ModeState string

// ModeEvent is an event of agent-thread-mode; its text is the column of the machine file.
type ModeEvent string

// States of agent-thread-mode.
const (
	ModeNone     ModeState = "(none)"
	ModeFree     ModeState = "free"
	ModeReview   ModeState = "review"
	ModeOrganize ModeState = "organize"
	ModeAnalyze  ModeState = "analyze"
	ModeCurate   ModeState = "curate"
)

// Events of agent-thread-mode.
const (
	ModeOnSSetDifferent   ModeEvent = "S set-different"
	ModeOnMSetSame        ModeEvent = "M set-same"
	ModeOnBChatWhileBound ModeEvent = "B chat-while-bound"
	ModeOnIInvalidMode    ModeEvent = "I invalid-mode"
	ModeOnRResume         ModeEvent = "R resume"
	ModeOnHRestart        ModeEvent = "H restart"
	ModeOnNCreate         ModeEvent = "N create"
)

var modeTableStates = []ModeState{ModeNone, ModeFree, ModeReview, ModeOrganize, ModeAnalyze, ModeCurate}
var modeTableEvents = []ModeEvent{ModeOnSSetDifferent, ModeOnMSetSame, ModeOnBChatWhileBound, ModeOnIInvalidMode, ModeOnRResume, ModeOnHRestart, ModeOnNCreate}

// ModeTable is migration/design/machines/agent-thread-mode.md.
var ModeTable = table.New("agent-thread-mode", modeTableStates, modeTableEvents,
	// (none)
	table.Refuse[ModeState, ModeEvent](ModeNone, ModeOnSSetDifferent, "not-applicable"),
	table.Refuse[ModeState, ModeEvent](ModeNone, ModeOnMSetSame, "not-applicable"),
	table.Refuse[ModeState, ModeEvent](ModeNone, ModeOnBChatWhileBound, "not-applicable"),
	table.Refuse[ModeState, ModeEvent](ModeNone, ModeOnIInvalidMode, "invalid agent mode %q, HTTP 400"),
	table.Refuse[ModeState, ModeEvent](ModeNone, ModeOnRResume, "no thread row: sql.ErrNoRows, 404"),
	table.Go(ModeNone, ModeOnHRestart, ModeNone),
	table.Go(ModeNone, ModeOnNCreate, ModeFree, ModeReview, ModeOrganize, ModeAnalyze, ModeCurate),
	// free
	table.Go(ModeFree, ModeOnSSetDifferent, ModeReview, ModeOrganize, ModeAnalyze, ModeCurate),
	table.Go(ModeFree, ModeOnMSetSame, ModeFree),
	table.Refuse[ModeState, ModeEvent](ModeFree, ModeOnBChatWhileBound, "`WHERE agent_threads.active_run_id IS NULL`; `sql.ErrNoRows`, HTTP 400"),
	table.Refuse[ModeState, ModeEvent](ModeFree, ModeOnIInvalidMode, "`invalid agent mode %q`, HTTP 400"),
	table.Go(ModeFree, ModeOnRResume, ModeFree),
	table.Go(ModeFree, ModeOnHRestart, ModeFree),
	table.Go(ModeFree, ModeOnNCreate, ModeFree),
	// review
	table.Go(ModeReview, ModeOnSSetDifferent, ModeFree, ModeOrganize, ModeAnalyze, ModeCurate),
	table.Go(ModeReview, ModeOnMSetSame, ModeReview),
	table.Refuse[ModeState, ModeEvent](ModeReview, ModeOnBChatWhileBound, "refused"),
	table.Refuse[ModeState, ModeEvent](ModeReview, ModeOnIInvalidMode, "refused"),
	table.Go(ModeReview, ModeOnRResume, ModeReview),
	table.Go(ModeReview, ModeOnHRestart, ModeReview),
	table.Go(ModeReview, ModeOnNCreate, ModeReview),
	// organize
	table.Go(ModeOrganize, ModeOnSSetDifferent, ModeFree, ModeReview, ModeAnalyze, ModeCurate),
	table.Go(ModeOrganize, ModeOnMSetSame, ModeOrganize),
	table.Refuse[ModeState, ModeEvent](ModeOrganize, ModeOnBChatWhileBound, "refused"),
	table.Refuse[ModeState, ModeEvent](ModeOrganize, ModeOnIInvalidMode, "refused"),
	table.Go(ModeOrganize, ModeOnRResume, ModeOrganize),
	table.Go(ModeOrganize, ModeOnHRestart, ModeOrganize),
	table.Go(ModeOrganize, ModeOnNCreate, ModeOrganize),
	// analyze
	table.Go(ModeAnalyze, ModeOnSSetDifferent, ModeFree, ModeReview, ModeOrganize, ModeCurate),
	table.Go(ModeAnalyze, ModeOnMSetSame, ModeAnalyze),
	table.Refuse[ModeState, ModeEvent](ModeAnalyze, ModeOnBChatWhileBound, "refused"),
	table.Refuse[ModeState, ModeEvent](ModeAnalyze, ModeOnIInvalidMode, "refused"),
	table.Go(ModeAnalyze, ModeOnRResume, ModeAnalyze),
	table.Go(ModeAnalyze, ModeOnHRestart, ModeAnalyze),
	table.Go(ModeAnalyze, ModeOnNCreate, ModeAnalyze),
	// curate
	table.Go(ModeCurate, ModeOnSSetDifferent, ModeFree, ModeReview, ModeOrganize, ModeAnalyze),
	table.Go(ModeCurate, ModeOnMSetSame, ModeCurate),
	table.Refuse[ModeState, ModeEvent](ModeCurate, ModeOnBChatWhileBound, "refused"),
	table.Refuse[ModeState, ModeEvent](ModeCurate, ModeOnIInvalidMode, "refused"),
	table.Go(ModeCurate, ModeOnRResume, ModeCurate),
	table.Go(ModeCurate, ModeOnHRestart, ModeCurate),
	table.Go(ModeCurate, ModeOnNCreate, ModeCurate),
)
