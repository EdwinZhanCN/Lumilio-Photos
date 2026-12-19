package agent

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine agent-checkpoint (DESIGN 5.3): the cells of
// migration/design/machines/agent-checkpoint.md, checked cell by cell by tabletest.Conform.

// CheckpointState is a state of agent-checkpoint; its text is the row label of the machine file.
type CheckpointState string

// CheckpointEvent is an event of agent-checkpoint; its text is the column of the machine file.
type CheckpointEvent string

// States of agent-checkpoint.
const (
	CheckpointAbsent  CheckpointState = "absent"
	CheckpointPresent CheckpointState = "present"
)

// Events of agent-checkpoint.
const (
	CheckpointOnIInterruptSave   CheckpointEvent = "I interrupt-save"
	CheckpointOnAFinishAwaiting  CheckpointEvent = "A finish-awaiting"
	CheckpointOnRResumeRead      CheckpointEvent = "R resume-read"
	CheckpointOnDFinishDone      CheckpointEvent = "D finish-done"
	CheckpointOnXFinishCancelled CheckpointEvent = "X finish-cancelled"
	CheckpointOnUOwnerDelete     CheckpointEvent = "U owner-delete"
	CheckpointOnHRestart         CheckpointEvent = "H restart"
)

var checkpointTableStates = []CheckpointState{CheckpointAbsent, CheckpointPresent}
var checkpointTableEvents = []CheckpointEvent{CheckpointOnIInterruptSave, CheckpointOnAFinishAwaiting, CheckpointOnRResumeRead, CheckpointOnDFinishDone, CheckpointOnXFinishCancelled, CheckpointOnUOwnerDelete, CheckpointOnHRestart}

// CheckpointTable is migration/design/machines/agent-checkpoint.md.
var CheckpointTable = table.New("agent-checkpoint", checkpointTableStates, checkpointTableEvents,
	// absent
	table.Go(CheckpointAbsent, CheckpointOnIInterruptSave, CheckpointPresent),
	table.Go(CheckpointAbsent, CheckpointOnAFinishAwaiting, CheckpointAbsent),
	table.Refuse[CheckpointState, CheckpointEvent](CheckpointAbsent, CheckpointOnRResumeRead, "`ResumeWithParams` error, run record set `failed`, HTTP 500 \"failed to resume agent\""),
	table.Go(CheckpointAbsent, CheckpointOnDFinishDone, CheckpointAbsent),
	table.Go(CheckpointAbsent, CheckpointOnXFinishCancelled, CheckpointAbsent),
	table.Go(CheckpointAbsent, CheckpointOnUOwnerDelete, CheckpointAbsent),
	table.Go(CheckpointAbsent, CheckpointOnHRestart, CheckpointAbsent),
	// present
	table.Go(CheckpointPresent, CheckpointOnIInterruptSave, CheckpointPresent),
	table.Go(CheckpointPresent, CheckpointOnAFinishAwaiting, CheckpointPresent),
	table.Go(CheckpointPresent, CheckpointOnRResumeRead, CheckpointPresent),
	table.Go(CheckpointPresent, CheckpointOnDFinishDone, CheckpointAbsent),
	table.Go(CheckpointPresent, CheckpointOnXFinishCancelled, CheckpointAbsent),
	table.Go(CheckpointPresent, CheckpointOnUOwnerDelete, CheckpointPresent),
	table.Go(CheckpointPresent, CheckpointOnHRestart, CheckpointPresent),
)
