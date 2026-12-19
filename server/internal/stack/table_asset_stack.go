package stack

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine asset-stack (DESIGN 5.3): the cells of
// migration/design/machines/asset-stack.md, checked cell by cell by tabletest.Conform.

var states = []State{Absent, Manual, Burst}

var events = []Event{
	EvCreateManual, EvDetectBurstNew, EvDetectBurstExtend, EvRemoveMember, EvNormalize,
	EvStructuralMerge, EvDeleteStack, EvRepositoryDelete, EvMemberPurged, EvRestart,
}

// Table is migration/design/machines/asset-stack.md.
var Table = table.New("asset-stack", states, events,
	// Absent
	table.Go(Absent, EvCreateManual, Manual).OrRefuse("fewer than two assets, or assets that resolve to fewer than two media items"),
	table.Go(Absent, EvDetectBurstNew, Burst),
	table.Refuse[State, Event](Absent, EvDetectBurstExtend, "no burst stack for the key; falls to new"),
	table.Refuse[State, Event](Absent, EvRemoveMember, "no membership"),
	table.Refuse[State, Event](Absent, EvNormalize, "no stack"),
	table.Go(Absent, EvStructuralMerge, Absent),
	table.Refuse[State, Event](Absent, EvDeleteStack, "no stack"),
	table.Go(Absent, EvRepositoryDelete, Absent),
	table.Go(Absent, EvMemberPurged, Absent),
	table.Go(Absent, EvRestart, Absent),
	// manual
	table.Refuse[State, Event](Manual, EvCreateManual, "a member is already stacked"),
	table.Go(Manual, EvDetectBurstNew, Manual),
	table.Refuse[State, Event](Manual, EvDetectBurstExtend, "only burst stacks match the key"),
	table.Go(Manual, EvRemoveMember, Manual),
	table.Go(Manual, EvNormalize, Manual, Absent),
	table.Go(Manual, EvStructuralMerge, Manual, Absent),
	table.Go(Manual, EvDeleteStack, Absent),
	table.Go(Manual, EvRepositoryDelete, Manual, Absent),
	table.Go(Manual, EvMemberPurged, Manual, Absent),
	table.Go(Manual, EvRestart, Manual),
	// burst
	table.Refuse[State, Event](Burst, EvCreateManual, "a member is already stacked"),
	table.Refuse[State, Event](Burst, EvDetectBurstNew, "the group key is unique; the stack is extended instead"),
	table.Go(Burst, EvDetectBurstExtend, Burst),
	table.Go(Burst, EvRemoveMember, Burst),
	table.Go(Burst, EvNormalize, Burst, Absent),
	table.Go(Burst, EvStructuralMerge, Burst, Absent),
	table.Go(Burst, EvDeleteStack, Absent),
	table.Go(Burst, EvRepositoryDelete, Burst, Absent),
	table.Go(Burst, EvMemberPurged, Burst, Absent),
	table.Go(Burst, EvRestart, Burst),
)
