// Code generated from migration/design/machines/execution-claim.md; do not edit by hand. The machine file is the design: a change
// to a cell is an amendment, then this file is written again.

package states

import "lumilio.dev/server/internal/kernel/table"

// ClaimState is a state of execution-claim; its text is the row label of the machine file.
type ClaimState string

// ClaimEvent is an event of execution-claim; its text is the column of the machine file.
type ClaimEvent string

const (
	ClaimNone     ClaimState = "(none)"
	ClaimWaiting  ClaimState = "waiting"
	ClaimAdmitted ClaimState = "admitted"
	ClaimReleased ClaimState = "released"
	ClaimCanceled ClaimState = "canceled"
	ClaimRejected ClaimState = "rejected"
	ClaimInvalid  ClaimState = "invalid"
)

const (
	ClaimE1AcquireFitsNoWaiters ClaimEvent = "E1 acquire_fits_no_waiters"
	ClaimE2AcquireMustWait      ClaimEvent = "E2 acquire_must_wait"
	ClaimE3AcquireQueueFull     ClaimEvent = "E3 acquire_queue_full"
	ClaimE4AcquireOversize      ClaimEvent = "E4 acquire_oversize"
	ClaimE5AcquireCtxDoneEarly  ClaimEvent = "E5 acquire_ctx_done_early"
	ClaimE6AdmitScan            ClaimEvent = "E6 admit_scan"
	ClaimE7Release              ClaimEvent = "E7 release"
	ClaimE8CtxDoneWhileWaiting  ClaimEvent = "E8 ctx_done_while_waiting"
	ClaimE9WorkPanic            ClaimEvent = "E9 work_panic"
	ClaimE10Restart             ClaimEvent = "E10 restart"
)

var allClaimStates = []ClaimState{ClaimNone, ClaimWaiting, ClaimAdmitted, ClaimReleased, ClaimCanceled, ClaimRejected, ClaimInvalid}

var allClaimEvents = []ClaimEvent{ClaimE1AcquireFitsNoWaiters, ClaimE2AcquireMustWait, ClaimE3AcquireQueueFull, ClaimE4AcquireOversize, ClaimE5AcquireCtxDoneEarly, ClaimE6AdmitScan, ClaimE7Release, ClaimE8CtxDoneWhileWaiting, ClaimE9WorkPanic, ClaimE10Restart}

// ClaimTable is the machine file migration/design/machines/execution-claim.md.
var ClaimTable = table.New("execution-claim", allClaimStates, allClaimEvents,
	table.Go(ClaimNone, ClaimE1AcquireFitsNoWaiters, ClaimAdmitted),
	table.Go(ClaimNone, ClaimE2AcquireMustWait, ClaimWaiting),
	table.Go(ClaimNone, ClaimE3AcquireQueueFull, ClaimRejected),
	table.Go(ClaimNone, ClaimE4AcquireOversize, ClaimInvalid),
	table.Go(ClaimNone, ClaimE5AcquireCtxDoneEarly, ClaimCanceled),
	table.Refuse[ClaimState, ClaimEvent](ClaimNone, ClaimE6AdmitScan, "not-applicable"),
	table.Refuse[ClaimState, ClaimEvent](ClaimNone, ClaimE7Release, "not-applicable"),
	table.Refuse[ClaimState, ClaimEvent](ClaimNone, ClaimE8CtxDoneWhileWaiting, "not-applicable"),
	table.Go(ClaimNone, ClaimE9WorkPanic, ClaimNone),
	table.Go(ClaimNone, ClaimE10Restart, ClaimNone),
	table.Refuse[ClaimState, ClaimEvent](ClaimWaiting, ClaimE1AcquireFitsNoWaiters, "not-applicable"),
	table.Refuse[ClaimState, ClaimEvent](ClaimWaiting, ClaimE2AcquireMustWait, "not-applicable"),
	table.Refuse[ClaimState, ClaimEvent](ClaimWaiting, ClaimE3AcquireQueueFull, "not-applicable"),
	table.Refuse[ClaimState, ClaimEvent](ClaimWaiting, ClaimE4AcquireOversize, "not-applicable"),
	table.Refuse[ClaimState, ClaimEvent](ClaimWaiting, ClaimE5AcquireCtxDoneEarly, "not-applicable"),
	table.Go(ClaimWaiting, ClaimE6AdmitScan, ClaimAdmitted, ClaimWaiting),
	table.Refuse[ClaimState, ClaimEvent](ClaimWaiting, ClaimE7Release, "holds no resources"),
	table.Go(ClaimWaiting, ClaimE8CtxDoneWhileWaiting, ClaimCanceled),
	table.Go(ClaimWaiting, ClaimE9WorkPanic, ClaimWaiting),
	table.Go(ClaimWaiting, ClaimE10Restart, ClaimNone),
	table.Refuse[ClaimState, ClaimEvent](ClaimAdmitted, ClaimE1AcquireFitsNoWaiters, "not-applicable"),
	table.Refuse[ClaimState, ClaimEvent](ClaimAdmitted, ClaimE2AcquireMustWait, "not-applicable"),
	table.Refuse[ClaimState, ClaimEvent](ClaimAdmitted, ClaimE3AcquireQueueFull, "not-applicable"),
	table.Refuse[ClaimState, ClaimEvent](ClaimAdmitted, ClaimE4AcquireOversize, "not-applicable"),
	table.Refuse[ClaimState, ClaimEvent](ClaimAdmitted, ClaimE5AcquireCtxDoneEarly, "not-applicable"),
	table.Refuse[ClaimState, ClaimEvent](ClaimAdmitted, ClaimE6AdmitScan, "not-applicable"),
	table.Go(ClaimAdmitted, ClaimE7Release, ClaimReleased),
	table.Go(ClaimAdmitted, ClaimE8CtxDoneWhileWaiting, ClaimReleased),
	table.Go(ClaimAdmitted, ClaimE9WorkPanic, ClaimReleased),
	table.Go(ClaimAdmitted, ClaimE10Restart, ClaimNone),
	table.Refuse[ClaimState, ClaimEvent](ClaimReleased, ClaimE1AcquireFitsNoWaiters, "not-applicable"),
	table.Refuse[ClaimState, ClaimEvent](ClaimReleased, ClaimE2AcquireMustWait, "not-applicable"),
	table.Refuse[ClaimState, ClaimEvent](ClaimReleased, ClaimE3AcquireQueueFull, "not-applicable"),
	table.Refuse[ClaimState, ClaimEvent](ClaimReleased, ClaimE4AcquireOversize, "not-applicable"),
	table.Refuse[ClaimState, ClaimEvent](ClaimReleased, ClaimE5AcquireCtxDoneEarly, "not-applicable"),
	table.Refuse[ClaimState, ClaimEvent](ClaimReleased, ClaimE6AdmitScan, "not-applicable"),
	table.Refuse[ClaimState, ClaimEvent](ClaimReleased, ClaimE7Release, "release is idempotent: second call is a no-op"),
	table.Refuse[ClaimState, ClaimEvent](ClaimReleased, ClaimE8CtxDoneWhileWaiting, "not-applicable"),
	table.Go(ClaimReleased, ClaimE9WorkPanic, ClaimReleased),
	table.Go(ClaimReleased, ClaimE10Restart, ClaimReleased),
	table.Refuse[ClaimState, ClaimEvent](ClaimCanceled, ClaimE1AcquireFitsNoWaiters, "not-applicable"),
	table.Refuse[ClaimState, ClaimEvent](ClaimCanceled, ClaimE2AcquireMustWait, "not-applicable"),
	table.Refuse[ClaimState, ClaimEvent](ClaimCanceled, ClaimE3AcquireQueueFull, "not-applicable"),
	table.Refuse[ClaimState, ClaimEvent](ClaimCanceled, ClaimE4AcquireOversize, "not-applicable"),
	table.Refuse[ClaimState, ClaimEvent](ClaimCanceled, ClaimE5AcquireCtxDoneEarly, "not-applicable"),
	table.Refuse[ClaimState, ClaimEvent](ClaimCanceled, ClaimE6AdmitScan, "not-applicable"),
	table.Refuse[ClaimState, ClaimEvent](ClaimCanceled, ClaimE7Release, "not-applicable"),
	table.Refuse[ClaimState, ClaimEvent](ClaimCanceled, ClaimE8CtxDoneWhileWaiting, "already canceled"),
	table.Go(ClaimCanceled, ClaimE9WorkPanic, ClaimCanceled),
	table.Go(ClaimCanceled, ClaimE10Restart, ClaimCanceled),
	table.Refuse[ClaimState, ClaimEvent](ClaimRejected, ClaimE1AcquireFitsNoWaiters, "not-applicable"),
	table.Refuse[ClaimState, ClaimEvent](ClaimRejected, ClaimE2AcquireMustWait, "not-applicable"),
	table.Refuse[ClaimState, ClaimEvent](ClaimRejected, ClaimE3AcquireQueueFull, "not-applicable"),
	table.Refuse[ClaimState, ClaimEvent](ClaimRejected, ClaimE4AcquireOversize, "not-applicable"),
	table.Refuse[ClaimState, ClaimEvent](ClaimRejected, ClaimE5AcquireCtxDoneEarly, "not-applicable"),
	table.Refuse[ClaimState, ClaimEvent](ClaimRejected, ClaimE6AdmitScan, "not-applicable"),
	table.Refuse[ClaimState, ClaimEvent](ClaimRejected, ClaimE7Release, "not-applicable"),
	table.Refuse[ClaimState, ClaimEvent](ClaimRejected, ClaimE8CtxDoneWhileWaiting, "not-applicable"),
	table.Go(ClaimRejected, ClaimE9WorkPanic, ClaimRejected),
	table.Go(ClaimRejected, ClaimE10Restart, ClaimRejected),
	table.Refuse[ClaimState, ClaimEvent](ClaimInvalid, ClaimE1AcquireFitsNoWaiters, "not-applicable"),
	table.Refuse[ClaimState, ClaimEvent](ClaimInvalid, ClaimE2AcquireMustWait, "not-applicable"),
	table.Refuse[ClaimState, ClaimEvent](ClaimInvalid, ClaimE3AcquireQueueFull, "not-applicable"),
	table.Refuse[ClaimState, ClaimEvent](ClaimInvalid, ClaimE4AcquireOversize, "not-applicable"),
	table.Refuse[ClaimState, ClaimEvent](ClaimInvalid, ClaimE5AcquireCtxDoneEarly, "not-applicable"),
	table.Refuse[ClaimState, ClaimEvent](ClaimInvalid, ClaimE6AdmitScan, "not-applicable"),
	table.Refuse[ClaimState, ClaimEvent](ClaimInvalid, ClaimE7Release, "not-applicable"),
	table.Refuse[ClaimState, ClaimEvent](ClaimInvalid, ClaimE8CtxDoneWhileWaiting, "not-applicable"),
	table.Go(ClaimInvalid, ClaimE9WorkPanic, ClaimInvalid),
	table.Go(ClaimInvalid, ClaimE10Restart, ClaimInvalid),
)
