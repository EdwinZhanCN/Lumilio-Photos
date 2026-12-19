// Code generated from migration/design/machines/catalog-scheduler.md; do not edit by hand. The machine file is the design: a change
// to a cell is an amendment, then this file is written again.

package states

import "lumilio.dev/server/internal/kernel/table"

// SchedState is a state of catalog-scheduler; its text is the row label of the machine file.
type SchedState string

// SchedEvent is an event of catalog-scheduler; its text is the column of the machine file.
type SchedEvent string

const (
	SchedNotStarted SchedState = "not_started"
	SchedDeriving   SchedState = "deriving"
	SchedWaiting    SchedState = "waiting"
	SchedStopped    SchedState = "stopped"
)

const (
	SchedE1Start        SchedEvent = "E1 start"
	SchedE2Wake         SchedEvent = "E2 wake"
	SchedE3Timer        SchedEvent = "E3 timer"
	SchedE4PassError    SchedEvent = "E4 pass_error"
	SchedE5CtxDone      SchedEvent = "E5 ctx_done"
	SchedE6Continuation SchedEvent = "E6 continuation"
	SchedE7PassDone     SchedEvent = "E7 pass_done"
)

var allSchedStates = []SchedState{SchedNotStarted, SchedDeriving, SchedWaiting, SchedStopped}

var allSchedEvents = []SchedEvent{SchedE1Start, SchedE2Wake, SchedE3Timer, SchedE4PassError, SchedE5CtxDone, SchedE6Continuation, SchedE7PassDone}

// SchedTable is the machine file migration/design/machines/catalog-scheduler.md.
var SchedTable = table.New("catalog-scheduler", allSchedStates, allSchedEvents,
	table.Go(SchedNotStarted, SchedE1Start, SchedDeriving),
	table.Refuse[SchedState, SchedEvent](SchedNotStarted, SchedE2Wake, "signal channel keeps one pending signal; not consumed until Run"),
	table.Go(SchedNotStarted, SchedE3Timer, SchedNotStarted),
	table.Refuse[SchedState, SchedEvent](SchedNotStarted, SchedE4PassError, "not-applicable"),
	table.Go(SchedNotStarted, SchedE5CtxDone, SchedStopped),
	table.Refuse[SchedState, SchedEvent](SchedNotStarted, SchedE6Continuation, "not-applicable"),
	table.Refuse[SchedState, SchedEvent](SchedNotStarted, SchedE7PassDone, "not-applicable"),
	table.Refuse[SchedState, SchedEvent](SchedDeriving, SchedE1Start, "Run is single goroutine"),
	table.Go(SchedDeriving, SchedE2Wake, SchedDeriving),
	table.Go(SchedDeriving, SchedE3Timer, SchedDeriving),
	table.Go(SchedDeriving, SchedE4PassError, SchedWaiting),
	table.Go(SchedDeriving, SchedE5CtxDone, SchedStopped),
	table.Go(SchedDeriving, SchedE6Continuation, SchedDeriving),
	table.Go(SchedDeriving, SchedE7PassDone, SchedWaiting),
	table.Refuse[SchedState, SchedEvent](SchedWaiting, SchedE1Start, "already started"),
	table.Go(SchedWaiting, SchedE2Wake, SchedDeriving),
	table.Go(SchedWaiting, SchedE3Timer, SchedDeriving),
	table.Refuse[SchedState, SchedEvent](SchedWaiting, SchedE4PassError, "not-applicable"),
	table.Go(SchedWaiting, SchedE5CtxDone, SchedStopped),
	table.Go(SchedWaiting, SchedE6Continuation, SchedDeriving),
	table.Refuse[SchedState, SchedEvent](SchedWaiting, SchedE7PassDone, "not-applicable"),
	table.Refuse[SchedState, SchedEvent](SchedStopped, SchedE1Start, "not-applicable"),
	table.Refuse[SchedState, SchedEvent](SchedStopped, SchedE2Wake, "not-applicable"),
	table.Go(SchedStopped, SchedE3Timer, SchedStopped),
	table.Refuse[SchedState, SchedEvent](SchedStopped, SchedE4PassError, "not-applicable"),
	table.Refuse[SchedState, SchedEvent](SchedStopped, SchedE5CtxDone, "not-applicable"),
	table.Refuse[SchedState, SchedEvent](SchedStopped, SchedE6Continuation, "not-applicable"),
	table.Refuse[SchedState, SchedEvent](SchedStopped, SchedE7PassDone, "not-applicable"),
)
