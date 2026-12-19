// Code generated from migration/design/machines/repository-lifecycle-lease.md; do not edit by hand. The machine file is the design: a change
// to a cell is an amendment, then this file is written again.

package states

import "lumilio.dev/server/internal/kernel/table"

// LeaseState is a state of repository-lifecycle-lease; its text is the row label of the machine file.
type LeaseState string

// LeaseEvent is an event of repository-lifecycle-lease; its text is the column of the machine file.
type LeaseEvent string

const (
	LeaseFree          LeaseState = "free"
	LeaseSharedHeld    LeaseState = "shared-held"
	LeaseExclusiveHeld LeaseState = "exclusive-held"
)

const (
	LeaseEAcquireExclusive LeaseEvent = "acquire-exclusive"
	LeaseEAcquireShared    LeaseEvent = "acquire-shared"
	LeaseEReleaseExclusive LeaseEvent = "release-exclusive"
	LeaseEReleaseShared    LeaseEvent = "release-shared"
	LeaseEWaitTimeout      LeaseEvent = "wait-timeout"
	LeaseECrashRestart     LeaseEvent = "crash-restart"
)

var allLeaseStates = []LeaseState{LeaseFree, LeaseSharedHeld, LeaseExclusiveHeld}

var allLeaseEvents = []LeaseEvent{LeaseEAcquireExclusive, LeaseEAcquireShared, LeaseEReleaseExclusive, LeaseEReleaseShared, LeaseEWaitTimeout, LeaseECrashRestart}

// LeaseTable is the machine file migration/design/machines/repository-lifecycle-lease.md.
var LeaseTable = table.New("repository-lifecycle-lease", allLeaseStates, allLeaseEvents,
	table.Go(LeaseFree, LeaseEAcquireExclusive, LeaseExclusiveHeld),
	table.Go(LeaseFree, LeaseEAcquireShared, LeaseSharedHeld),
	table.Refuse[LeaseState, LeaseEvent](LeaseFree, LeaseEReleaseExclusive, "not-applicable"),
	table.Refuse[LeaseState, LeaseEvent](LeaseFree, LeaseEReleaseShared, "not-applicable"),
	table.Go(LeaseFree, LeaseEWaitTimeout, LeaseFree),
	table.Go(LeaseFree, LeaseECrashRestart, LeaseFree),
	table.Go(LeaseSharedHeld, LeaseEAcquireExclusive, LeaseSharedHeld, LeaseExclusiveHeld),
	table.Go(LeaseSharedHeld, LeaseEAcquireShared, LeaseSharedHeld),
	table.Refuse[LeaseState, LeaseEvent](LeaseSharedHeld, LeaseEReleaseExclusive, "not-applicable"),
	table.Go(LeaseSharedHeld, LeaseEReleaseShared, LeaseSharedHeld, LeaseFree, LeaseExclusiveHeld),
	table.Go(LeaseSharedHeld, LeaseEWaitTimeout, LeaseSharedHeld, LeaseFree, LeaseExclusiveHeld),
	table.Go(LeaseSharedHeld, LeaseECrashRestart, LeaseFree),
	table.Go(LeaseExclusiveHeld, LeaseEAcquireExclusive, LeaseExclusiveHeld),
	table.Go(LeaseExclusiveHeld, LeaseEAcquireShared, LeaseExclusiveHeld, LeaseSharedHeld),
	table.Go(LeaseExclusiveHeld, LeaseEReleaseExclusive, LeaseFree, LeaseExclusiveHeld, LeaseSharedHeld),
	table.Refuse[LeaseState, LeaseEvent](LeaseExclusiveHeld, LeaseEReleaseShared, "not-applicable"),
	table.Go(LeaseExclusiveHeld, LeaseEWaitTimeout, LeaseExclusiveHeld, LeaseFree, LeaseSharedHeld),
	table.Go(LeaseExclusiveHeld, LeaseECrashRestart, LeaseFree),
)
