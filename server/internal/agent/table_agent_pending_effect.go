package agent

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine agent-pending-effect (DESIGN 5.3): the cells of
// migration/design/machines/agent-pending-effect.md, checked cell by cell by tabletest.Conform.

// EffectState is a state of agent-pending-effect; its text is the row label of the machine file.
type EffectState string

// EffectEvent is an event of agent-pending-effect; its text is the column of the machine file.
type EffectEvent string

// States of agent-pending-effect.
const (
	EffectNone      EffectState = "(none)"
	EffectPending   EffectState = "pending"
	EffectCommitted EffectState = "committed"
	EffectRejected  EffectState = "rejected"
	EffectCancelled EffectState = "cancelled"
	EffectFailed    EffectState = "failed"
)

// Events of agent-pending-effect.
const (
	EffectOnPPrepareDup  EffectEvent = "P prepare-dup"
	EffectOnKCommit      EffectEvent = "K commit"
	EffectOnJReject      EffectEvent = "J reject"
	EffectOnLCancelRun   EffectEvent = "L cancel-run"
	EffectOnECommitError EffectEvent = "E commit-error"
	EffectOnNRunEnds     EffectEvent = "N run-ends"
	EffectOnRRetention   EffectEvent = "R retention"
	EffectOnHRestart     EffectEvent = "H restart"
	EffectOnCPrepare     EffectEvent = "C prepare"
)

var effectTableStates = []EffectState{EffectNone, EffectPending, EffectCommitted, EffectRejected, EffectCancelled, EffectFailed}
var effectTableEvents = []EffectEvent{EffectOnPPrepareDup, EffectOnKCommit, EffectOnJReject, EffectOnLCancelRun, EffectOnECommitError, EffectOnNRunEnds, EffectOnRRetention, EffectOnHRestart, EffectOnCPrepare}

// EffectTable is migration/design/machines/agent-pending-effect.md.
var EffectTable = table.New("agent-pending-effect", effectTableStates, effectTableEvents,
	// (none)
	table.Refuse[EffectState, EffectEvent](EffectNone, EffectOnPPrepareDup, "not-applicable"),
	table.Refuse[EffectState, EffectEvent](EffectNone, EffectOnKCommit, "no row: sql.ErrNoRows; the tool returns an error output"),
	table.Refuse[EffectState, EffectEvent](EffectNone, EffectOnJReject, "no row"),
	table.Go(EffectNone, EffectOnLCancelRun, EffectNone),
	table.Refuse[EffectState, EffectEvent](EffectNone, EffectOnECommitError, "no row: as K, before any work"),
	table.Go(EffectNone, EffectOnNRunEnds, EffectNone),
	table.Go(EffectNone, EffectOnRRetention, EffectNone),
	table.Go(EffectNone, EffectOnHRestart, EffectNone),
	table.Go(EffectNone, EffectOnCPrepare, EffectPending),
	// pending
	table.Go(EffectPending, EffectOnPPrepareDup, EffectPending),
	table.Go(EffectPending, EffectOnKCommit, EffectCommitted),
	table.Go(EffectPending, EffectOnJReject, EffectRejected),
	table.Go(EffectPending, EffectOnLCancelRun, EffectCancelled),
	table.Go(EffectPending, EffectOnECommitError, EffectPending),
	table.Go(EffectPending, EffectOnNRunEnds, EffectPending),
	table.Go(EffectPending, EffectOnRRetention, EffectPending),
	table.Go(EffectPending, EffectOnHRestart, EffectPending),
	table.Go(EffectPending, EffectOnCPrepare, EffectPending),
	// committed
	table.Go(EffectCommitted, EffectOnPPrepareDup, EffectCommitted),
	table.Go(EffectCommitted, EffectOnKCommit, EffectCommitted),
	table.Refuse[EffectState, EffectEvent](EffectCommitted, EffectOnJReject, "not pending"),
	table.Refuse[EffectState, EffectEvent](EffectCommitted, EffectOnLCancelRun, "`AND status = 'pending'`"),
	table.Refuse[EffectState, EffectEvent](EffectCommitted, EffectOnECommitError, "returns the stored receipt before any work"),
	table.Go(EffectCommitted, EffectOnNRunEnds, EffectCommitted),
	table.Go(EffectCommitted, EffectOnRRetention, EffectCommitted),
	table.Go(EffectCommitted, EffectOnHRestart, EffectCommitted),
	table.Go(EffectCommitted, EffectOnCPrepare, EffectCommitted),
	// rejected
	table.Go(EffectRejected, EffectOnPPrepareDup, EffectRejected),
	table.Refuse[EffectState, EffectEvent](EffectRejected, EffectOnKCommit, "`effect is rejected`"),
	table.Refuse[EffectState, EffectEvent](EffectRejected, EffectOnJReject, "not pending"),
	table.Refuse[EffectState, EffectEvent](EffectRejected, EffectOnLCancelRun, "refused"),
	table.Refuse[EffectState, EffectEvent](EffectRejected, EffectOnECommitError, "`effect is rejected`"),
	table.Go(EffectRejected, EffectOnNRunEnds, EffectRejected),
	table.Go(EffectRejected, EffectOnRRetention, EffectRejected),
	table.Go(EffectRejected, EffectOnHRestart, EffectRejected),
	table.Go(EffectRejected, EffectOnCPrepare, EffectRejected),
	// cancelled
	table.Go(EffectCancelled, EffectOnPPrepareDup, EffectCancelled),
	table.Refuse[EffectState, EffectEvent](EffectCancelled, EffectOnKCommit, "`effect is cancelled`"),
	table.Refuse[EffectState, EffectEvent](EffectCancelled, EffectOnJReject, "not pending"),
	table.Refuse[EffectState, EffectEvent](EffectCancelled, EffectOnLCancelRun, "refused"),
	table.Refuse[EffectState, EffectEvent](EffectCancelled, EffectOnECommitError, "refused"),
	table.Go(EffectCancelled, EffectOnNRunEnds, EffectCancelled),
	table.Go(EffectCancelled, EffectOnRRetention, EffectCancelled),
	table.Go(EffectCancelled, EffectOnHRestart, EffectCancelled),
	table.Go(EffectCancelled, EffectOnCPrepare, EffectCancelled),
	// failed
	table.Go(EffectFailed, EffectOnPPrepareDup, EffectFailed),
	table.Refuse[EffectState, EffectEvent](EffectFailed, EffectOnKCommit, "`effect is failed`"),
	table.Refuse[EffectState, EffectEvent](EffectFailed, EffectOnJReject, "not pending"),
	table.Refuse[EffectState, EffectEvent](EffectFailed, EffectOnLCancelRun, "refused"),
	table.Refuse[EffectState, EffectEvent](EffectFailed, EffectOnECommitError, "refused"),
	table.Go(EffectFailed, EffectOnNRunEnds, EffectFailed),
	table.Go(EffectFailed, EffectOnRRetention, EffectFailed),
	table.Go(EffectFailed, EffectOnHRestart, EffectFailed),
	table.Go(EffectFailed, EffectOnCPrepare, EffectFailed),
)
