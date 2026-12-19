// Code generated from migration/design/machines/repository-access-barrier.md; do not edit by hand. The machine file is the design: a change
// to a cell is an amendment, then this file is written again.

package states

import "lumilio.dev/server/internal/kernel/table"

// BarrierState is a state of repository-access-barrier; its text is the row label of the machine file.
type BarrierState string

// BarrierEvent is an event of repository-access-barrier; its text is the column of the machine file.
type BarrierEvent string

const (
	BarrierOpenIdle        BarrierState = "open-idle"
	BarrierOpenBusy        BarrierState = "open-busy"
	BarrierBarrierDraining BarrierState = "barrier-draining"
	BarrierBarrierDrained  BarrierState = "barrier-drained"
)

const (
	BarrierEAdmitHandle       BarrierEvent = "admit-handle"
	BarrierEReleaseHandle     BarrierEvent = "release-handle"
	BarrierEEnterBarrier      BarrierEvent = "enter-barrier"
	BarrierEDrain             BarrierEvent = "drain"
	BarrierEDrainTimeout      BarrierEvent = "drain-timeout"
	BarrierELeaveBarrier      BarrierEvent = "leave-barrier"
	BarrierELocationCheck     BarrierEvent = "location-check"
	BarrierECrashRestart      BarrierEvent = "crash-restart"
	BarrierERepositoryDeleted BarrierEvent = "repository-deleted"
)

var allBarrierStates = []BarrierState{BarrierOpenIdle, BarrierOpenBusy, BarrierBarrierDraining, BarrierBarrierDrained}

var allBarrierEvents = []BarrierEvent{BarrierEAdmitHandle, BarrierEReleaseHandle, BarrierEEnterBarrier, BarrierEDrain, BarrierEDrainTimeout, BarrierELeaveBarrier, BarrierELocationCheck, BarrierECrashRestart, BarrierERepositoryDeleted}

// BarrierTable is the machine file migration/design/machines/repository-access-barrier.md.
var BarrierTable = table.New("repository-access-barrier", allBarrierStates, allBarrierEvents,
	table.Go(BarrierOpenIdle, BarrierEAdmitHandle, BarrierOpenBusy).OrRefuse("ErrRepositoryBusy: stale cutover, the handle's sequence is below the Repository's committed one"),
	table.Refuse[BarrierState, BarrierEvent](BarrierOpenIdle, BarrierEReleaseHandle, "not-applicable"),
	table.Go(BarrierOpenIdle, BarrierEEnterBarrier, BarrierBarrierDrained),
	table.Refuse[BarrierState, BarrierEvent](BarrierOpenIdle, BarrierEDrain, "not applicable: returns nil, no barrier yet"),
	table.Go(BarrierOpenIdle, BarrierEDrainTimeout, BarrierOpenIdle),
	table.Refuse[BarrierState, BarrierEvent](BarrierOpenIdle, BarrierELeaveBarrier, "not-applicable"),
	table.Go(BarrierOpenIdle, BarrierELocationCheck, BarrierOpenIdle),
	table.Go(BarrierOpenIdle, BarrierECrashRestart, BarrierOpenIdle),
	table.Go(BarrierOpenBusy, BarrierEAdmitHandle, BarrierOpenBusy).OrRefuse("ErrRepositoryBusy: stale cutover, the handle's sequence is below the Repository's committed one"),
	table.Go(BarrierOpenBusy, BarrierEReleaseHandle, BarrierOpenBusy, BarrierOpenIdle),
	table.Go(BarrierOpenBusy, BarrierEEnterBarrier, BarrierBarrierDraining),
	table.Refuse[BarrierState, BarrierEvent](BarrierOpenBusy, BarrierEDrain, "not-applicable"),
	table.Go(BarrierOpenBusy, BarrierEDrainTimeout, BarrierOpenBusy),
	table.Refuse[BarrierState, BarrierEvent](BarrierOpenBusy, BarrierELeaveBarrier, "not-applicable"),
	table.Go(BarrierOpenBusy, BarrierELocationCheck, BarrierOpenBusy),
	table.Go(BarrierOpenBusy, BarrierECrashRestart, BarrierOpenIdle),
	table.Refuse[BarrierState, BarrierEvent](BarrierBarrierDraining, BarrierEAdmitHandle, "ErrRepositoryBusy: a stale cutover first, then \"repository is under maintenance\""),
	table.Go(BarrierBarrierDraining, BarrierEReleaseHandle, BarrierBarrierDraining, BarrierBarrierDrained),
	table.Go(BarrierBarrierDraining, BarrierEEnterBarrier, BarrierBarrierDraining),
	table.Go(BarrierBarrierDraining, BarrierEDrain, BarrierBarrierDrained),
	table.Go(BarrierBarrierDraining, BarrierEDrainTimeout, BarrierBarrierDraining),
	table.Go(BarrierBarrierDraining, BarrierELeaveBarrier, BarrierOpenBusy, BarrierBarrierDraining),
	table.Refuse[BarrierState, BarrierEvent](BarrierBarrierDraining, BarrierELocationCheck, "ErrRepositoryBusy"),
	table.Go(BarrierBarrierDraining, BarrierECrashRestart, BarrierOpenIdle),
	table.Refuse[BarrierState, BarrierEvent](BarrierBarrierDrained, BarrierEAdmitHandle, "ErrRepositoryBusy: a stale cutover first, then the barrier"),
	table.Refuse[BarrierState, BarrierEvent](BarrierBarrierDrained, BarrierEReleaseHandle, "not-applicable"),
	table.Go(BarrierBarrierDrained, BarrierEEnterBarrier, BarrierBarrierDrained),
	table.Go(BarrierBarrierDrained, BarrierEDrain, BarrierBarrierDrained),
	table.Go(BarrierBarrierDrained, BarrierEDrainTimeout, BarrierBarrierDrained),
	table.Go(BarrierBarrierDrained, BarrierELeaveBarrier, BarrierOpenIdle, BarrierBarrierDrained),
	table.Refuse[BarrierState, BarrierEvent](BarrierBarrierDrained, BarrierELocationCheck, "ErrRepositoryBusy"),
	table.Go(BarrierBarrierDrained, BarrierECrashRestart, BarrierOpenIdle),
	table.Go(BarrierOpenIdle, BarrierERepositoryDeleted, BarrierOpenIdle),
	table.Go(BarrierOpenBusy, BarrierERepositoryDeleted, BarrierOpenBusy),
	table.Go(BarrierBarrierDraining, BarrierERepositoryDeleted, BarrierBarrierDraining),
	table.Go(BarrierBarrierDrained, BarrierERepositoryDeleted, BarrierBarrierDrained),
)
