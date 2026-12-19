package agent

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine agent-run-activation (DESIGN 5.3): the cells of
// migration/design/machines/agent-run-activation.md, checked cell by cell by tabletest.Conform.

// ActivationState is a state of agent-run-activation; its text is the row label of the machine file.
type ActivationState string

// ActivationEvent is an event of agent-run-activation; its text is the column of the machine file.
type ActivationEvent string

// States of agent-run-activation.
const (
	ActivationNone           ActivationState = "(none)"
	ActivationPreparedResume ActivationState = "prepared_resume"
	ActivationActive         ActivationState = "active"
	ActivationTerminal       ActivationState = "terminal"
)

// Events of agent-run-activation.
const (
	ActivationOnActivate       ActivationEvent = "activate"
	ActivationOnFinishTerminal ActivationEvent = "finish-terminal"
	ActivationOnFinishAwaiting ActivationEvent = "finish-awaiting"
	ActivationOnRestart        ActivationEvent = "restart"
	ActivationOnCreate         ActivationEvent = "create"
	ActivationOnCreatePrepared ActivationEvent = "create-prepared"
)

var activationTableStates = []ActivationState{ActivationNone, ActivationPreparedResume, ActivationActive, ActivationTerminal}
var activationTableEvents = []ActivationEvent{ActivationOnActivate, ActivationOnFinishTerminal, ActivationOnFinishAwaiting, ActivationOnRestart, ActivationOnCreate, ActivationOnCreatePrepared}

// ActivationTable is migration/design/machines/agent-run-activation.md.
var ActivationTable = table.New("agent-run-activation", activationTableStates, activationTableEvents,
	// (none)
	table.Refuse[ActivationState, ActivationEvent](ActivationNone, ActivationOnActivate, "no row: the activation UPDATE matches none, \"prepared agent run changed concurrently\""),
	table.Refuse[ActivationState, ActivationEvent](ActivationNone, ActivationOnFinishTerminal, "no row: FinishAgentRun matches none"),
	table.Refuse[ActivationState, ActivationEvent](ActivationNone, ActivationOnFinishAwaiting, "no row: FinishAgentRun matches none"),
	table.Go(ActivationNone, ActivationOnRestart, ActivationNone),
	table.Go(ActivationNone, ActivationOnCreate, ActivationActive).OrRefuse("ErrActiveRun: UNIQUE idx_agent_runs_one_active_thread; nothing written"),
	table.Go(ActivationNone, ActivationOnCreatePrepared, ActivationPreparedResume),
	// prepared_resume
	table.Go(ActivationPreparedResume, ActivationOnActivate, ActivationActive).OrRefuse("`status = 'running'` required: a cancel (agent-run D) left the prepared run `cancel_requested` before E finished it; error \"prepared agent run changed concurrently\", not sql.ErrNoRows, 500"),
	table.Go(ActivationPreparedResume, ActivationOnFinishTerminal, ActivationTerminal),
	table.Refuse[ActivationState, ActivationEvent](ActivationPreparedResume, ActivationOnFinishAwaiting, "not-applicable"),
	table.Go(ActivationPreparedResume, ActivationOnRestart, ActivationTerminal),
	table.Go(ActivationPreparedResume, ActivationOnCreate, ActivationPreparedResume),
	table.Go(ActivationPreparedResume, ActivationOnCreatePrepared, ActivationPreparedResume),
	// active
	table.Refuse[ActivationState, ActivationEvent](ActivationActive, ActivationOnActivate, "`activation_state = 'prepared_resume'` required; error \"prepared agent run changed concurrently\""),
	table.Go(ActivationActive, ActivationOnFinishTerminal, ActivationTerminal),
	table.Go(ActivationActive, ActivationOnFinishAwaiting, ActivationActive),
	table.Go(ActivationActive, ActivationOnRestart, ActivationTerminal),
	table.Go(ActivationActive, ActivationOnCreate, ActivationActive),
	table.Go(ActivationActive, ActivationOnCreatePrepared, ActivationActive),
	// terminal
	table.Refuse[ActivationState, ActivationEvent](ActivationTerminal, ActivationOnActivate, "same WHERE; `status = 'running'` also required"),
	table.Refuse[ActivationState, ActivationEvent](ActivationTerminal, ActivationOnFinishTerminal, "`status NOT IN (cancelled, completed, failed)`"),
	table.Refuse[ActivationState, ActivationEvent](ActivationTerminal, ActivationOnFinishAwaiting, "refused"),
	table.Go(ActivationTerminal, ActivationOnRestart, ActivationTerminal),
	table.Go(ActivationTerminal, ActivationOnCreate, ActivationTerminal),
	table.Go(ActivationTerminal, ActivationOnCreatePrepared, ActivationTerminal),
)
