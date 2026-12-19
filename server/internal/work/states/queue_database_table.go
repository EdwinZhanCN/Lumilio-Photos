// Code generated from migration/design/machines/queue-database.md; do not edit by hand. The machine file is the design: a change
// to a cell is an amendment, then this file is written again.

package states

import "lumilio.dev/server/internal/kernel/table"

// GenState is a state of queue-database; its text is the row label of the machine file.
type GenState string

// GenEvent is an event of queue-database; its text is the column of the machine file.
type GenEvent string

const (
	GenUnowned      GenState = "unowned"
	GenOwned        GenState = "owned"
	GenOpenUnproven GenState = "open_unproven"
	GenRunning      GenState = "running"
	GenDraining     GenState = "draining"
	GenClosed       GenState = "closed"
)

const (
	GenE3ClaimLock              GenEvent = "E3 claim_lock"
	GenE4LockHeldElsewhere      GenEvent = "E4 lock_held_elsewhere"
	GenE5FilesystemWithoutLocks GenEvent = "E5 filesystem_without_locks"
	GenE8StartDispatch          GenEvent = "E8 start_dispatch"
	GenE9Shutdown               GenEvent = "E9 shutdown"
	GenE10DrainFailed           GenEvent = "E10 drain_failed"
	GenE14DrainDone             GenEvent = "E14 drain_done"
	GenE12NextGeneration        GenEvent = "E12 next_generation"
	GenE13Crash                 GenEvent = "E13 crash"
)

var allGenStates = []GenState{GenUnowned, GenOwned, GenOpenUnproven, GenRunning, GenDraining, GenClosed}

var allGenEvents = []GenEvent{GenE3ClaimLock, GenE4LockHeldElsewhere, GenE5FilesystemWithoutLocks, GenE8StartDispatch, GenE9Shutdown, GenE10DrainFailed, GenE14DrainDone, GenE12NextGeneration, GenE13Crash}

// GenTable is the machine file migration/design/machines/queue-database.md.
var GenTable = table.New("queue-database", allGenStates, allGenEvents,
	table.Go(GenUnowned, GenE3ClaimLock, GenOwned),
	table.Refuse[GenState, GenEvent](GenUnowned, GenE4LockHeldElsewhere, "startup fails: another server may be running on this catalog"),
	table.Go(GenUnowned, GenE5FilesystemWithoutLocks, GenOpenUnproven),
	table.Refuse[GenState, GenEvent](GenUnowned, GenE8StartDispatch, "not-applicable"),
	table.Go(GenUnowned, GenE9Shutdown, GenUnowned),
	table.Refuse[GenState, GenEvent](GenUnowned, GenE10DrainFailed, "not-applicable"),
	table.Refuse[GenState, GenEvent](GenUnowned, GenE14DrainDone, "not-applicable"),
	table.Refuse[GenState, GenEvent](GenUnowned, GenE12NextGeneration, "not-applicable"),
	table.Go(GenUnowned, GenE13Crash, GenUnowned),
	table.Refuse[GenState, GenEvent](GenOwned, GenE3ClaimLock, "already owned"),
	table.Refuse[GenState, GenEvent](GenOwned, GenE4LockHeldElsewhere, "not-applicable"),
	table.Refuse[GenState, GenEvent](GenOwned, GenE5FilesystemWithoutLocks, "not-applicable"),
	table.Go(GenOwned, GenE8StartDispatch, GenRunning),
	table.Go(GenOwned, GenE9Shutdown, GenClosed),
	table.Refuse[GenState, GenEvent](GenOwned, GenE10DrainFailed, "not-applicable"),
	table.Refuse[GenState, GenEvent](GenOwned, GenE14DrainDone, "not-applicable"),
	table.Refuse[GenState, GenEvent](GenOwned, GenE12NextGeneration, "not-applicable"),
	table.Go(GenOwned, GenE13Crash, GenUnowned),
	table.Refuse[GenState, GenEvent](GenOpenUnproven, GenE3ClaimLock, "not-applicable"),
	table.Refuse[GenState, GenEvent](GenOpenUnproven, GenE4LockHeldElsewhere, "not-applicable"),
	table.Go(GenOpenUnproven, GenE5FilesystemWithoutLocks, GenOpenUnproven),
	table.Go(GenOpenUnproven, GenE8StartDispatch, GenRunning),
	table.Go(GenOpenUnproven, GenE9Shutdown, GenClosed),
	table.Refuse[GenState, GenEvent](GenOpenUnproven, GenE10DrainFailed, "not-applicable"),
	table.Refuse[GenState, GenEvent](GenOpenUnproven, GenE14DrainDone, "not-applicable"),
	table.Refuse[GenState, GenEvent](GenOpenUnproven, GenE12NextGeneration, "not-applicable"),
	table.Go(GenOpenUnproven, GenE13Crash, GenUnowned),
	table.Refuse[GenState, GenEvent](GenRunning, GenE3ClaimLock, "already owned"),
	table.Refuse[GenState, GenEvent](GenRunning, GenE4LockHeldElsewhere, "not-applicable"),
	table.Refuse[GenState, GenEvent](GenRunning, GenE5FilesystemWithoutLocks, "not-applicable"),
	table.Refuse[GenState, GenEvent](GenRunning, GenE8StartDispatch, "already started"),
	table.Go(GenRunning, GenE9Shutdown, GenDraining),
	table.Refuse[GenState, GenEvent](GenRunning, GenE10DrainFailed, "not-applicable"),
	table.Refuse[GenState, GenEvent](GenRunning, GenE14DrainDone, "not-applicable"),
	table.Refuse[GenState, GenEvent](GenRunning, GenE12NextGeneration, "generation is running"),
	table.Go(GenRunning, GenE13Crash, GenUnowned),
	table.Refuse[GenState, GenEvent](GenDraining, GenE3ClaimLock, "already owned"),
	table.Refuse[GenState, GenEvent](GenDraining, GenE4LockHeldElsewhere, "not-applicable"),
	table.Refuse[GenState, GenEvent](GenDraining, GenE5FilesystemWithoutLocks, "not-applicable"),
	table.Refuse[GenState, GenEvent](GenDraining, GenE8StartDispatch, "generation is ending"),
	table.Go(GenDraining, GenE9Shutdown, GenDraining),
	table.Go(GenDraining, GenE10DrainFailed, GenClosed),
	table.Go(GenDraining, GenE14DrainDone, GenClosed),
	table.Refuse[GenState, GenEvent](GenDraining, GenE12NextGeneration, "generation is draining"),
	table.Go(GenDraining, GenE13Crash, GenUnowned),
	table.Refuse[GenState, GenEvent](GenClosed, GenE3ClaimLock, "already owned"),
	table.Refuse[GenState, GenEvent](GenClosed, GenE4LockHeldElsewhere, "not-applicable"),
	table.Refuse[GenState, GenEvent](GenClosed, GenE5FilesystemWithoutLocks, "not-applicable"),
	table.Refuse[GenState, GenEvent](GenClosed, GenE8StartDispatch, "generation has ended"),
	table.Go(GenClosed, GenE9Shutdown, GenClosed),
	table.Refuse[GenState, GenEvent](GenClosed, GenE10DrainFailed, "not-applicable"),
	table.Refuse[GenState, GenEvent](GenClosed, GenE14DrainDone, "not-applicable"),
	table.Go(GenClosed, GenE12NextGeneration, GenOwned, GenOpenUnproven),
	table.Go(GenClosed, GenE13Crash, GenUnowned),
)
