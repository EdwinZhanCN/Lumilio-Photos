// Code generated from migration/design/machines/runtime-storage-ownership.md; do not edit by hand. The machine file is the design: a change
// to a cell is an amendment, then this file is written again.

package states

import "lumilio.dev/server/internal/kernel/table"

// OwnState is a state of runtime-storage-ownership; its text is the row label of the machine file.
type OwnState string

// OwnEvent is an event of runtime-storage-ownership; its text is the column of the machine file.
type OwnEvent string

const (
	OwnOwnershipOff OwnState = "ownership-off"
	OwnUnclaimed    OwnState = "unclaimed"
	OwnHeld         OwnState = "held"
)

const (
	OwnEAcquireAll      OwnEvent = "acquire-all"
	OwnEClaim           OwnEvent = "claim"
	OwnEClaimContended  OwnEvent = "claim-contended"
	OwnEFollowMovedTree OwnEvent = "follow-moved-tree"
	OwnEReleaseAll      OwnEvent = "release-all"
	OwnEProcessExit     OwnEvent = "process-exit"
	OwnEDetach          OwnEvent = "detach"
	OwnEUndoRelease     OwnEvent = "undo-release"
)

var allOwnStates = []OwnState{OwnOwnershipOff, OwnUnclaimed, OwnHeld}

var allOwnEvents = []OwnEvent{OwnEAcquireAll, OwnEClaim, OwnEClaimContended, OwnEFollowMovedTree, OwnEReleaseAll, OwnEProcessExit, OwnEDetach, OwnEUndoRelease}

// OwnTable is the machine file migration/design/machines/runtime-storage-ownership.md.
var OwnTable = table.New("runtime-storage-ownership", allOwnStates, allOwnEvents,
	table.Go(OwnOwnershipOff, OwnEAcquireAll, OwnUnclaimed),
	table.Go(OwnOwnershipOff, OwnEClaim, OwnOwnershipOff),
	table.Refuse[OwnState, OwnEvent](OwnOwnershipOff, OwnEClaimContended, "not-applicable"),
	table.Refuse[OwnState, OwnEvent](OwnOwnershipOff, OwnEFollowMovedTree, "not-applicable"),
	table.Go(OwnOwnershipOff, OwnEReleaseAll, OwnOwnershipOff),
	table.Go(OwnOwnershipOff, OwnEProcessExit, OwnOwnershipOff),
	table.Refuse[OwnState, OwnEvent](OwnUnclaimed, OwnEAcquireAll, "error \"runtime storage ownership is already active\"; a generation's step 2 starts from `ownership-off` because the previous generation's end released all, amendment 158"),
	table.Go(OwnUnclaimed, OwnEClaim, OwnHeld),
	table.Go(OwnUnclaimed, OwnEClaimContended, OwnUnclaimed),
	table.Refuse[OwnState, OwnEvent](OwnUnclaimed, OwnEFollowMovedTree, "not-applicable"),
	table.Go(OwnUnclaimed, OwnEReleaseAll, OwnOwnershipOff),
	table.Go(OwnUnclaimed, OwnEProcessExit, OwnOwnershipOff),
	table.Refuse[OwnState, OwnEvent](OwnHeld, OwnEAcquireAll, "already active"),
	table.Go(OwnHeld, OwnEClaim, OwnHeld),
	table.Refuse[OwnState, OwnEvent](OwnHeld, OwnEClaimContended, "not-applicable"),
	table.Go(OwnHeld, OwnEFollowMovedTree, OwnHeld),
	table.Go(OwnHeld, OwnEReleaseAll, OwnOwnershipOff),
	table.Go(OwnHeld, OwnEProcessExit, OwnOwnershipOff),
	table.Go(OwnOwnershipOff, OwnEDetach, OwnOwnershipOff),
	table.Go(OwnOwnershipOff, OwnEUndoRelease, OwnOwnershipOff),
	table.Go(OwnUnclaimed, OwnEDetach, OwnUnclaimed),
	table.Go(OwnUnclaimed, OwnEUndoRelease, OwnUnclaimed),
	table.Go(OwnHeld, OwnEDetach, OwnUnclaimed),
	table.Go(OwnHeld, OwnEUndoRelease, OwnUnclaimed, OwnHeld),
)
