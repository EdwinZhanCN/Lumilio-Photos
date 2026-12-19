package trash

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine trash-maintenance-pass (DESIGN 5.3): the cells of
// migration/design/machines/trash-maintenance-pass.md, checked cell by cell by tabletest.Conform.
//
// It is the hourly maintenance pass; its loop is ops.Maintenance, the table is declared here (DESIGN 5.3).

// PassState is a state of trash-maintenance-pass; its text is the row label of the machine file.
type PassState string

// PassEvent is an event of trash-maintenance-pass; its text is the column of the machine file.
type PassEvent string

// States of trash-maintenance-pass.
const (
	PassNotStarted    PassState = "not_started"
	PassPassRecover   PassState = "pass_recover"
	PassPassReconcile PassState = "pass_reconcile"
	PassPassExpire    PassState = "pass_expire"
	PassIdle          PassState = "idle"
	PassStopped       PassState = "stopped"
)

// Events of trash-maintenance-pass.
const (
	PassOnM1Start        PassEvent = "M1 start"
	PassOnM2StepOk       PassEvent = "M2 step_ok"
	PassOnM3StepError    PassEvent = "M3 step_error"
	PassOnM4Tick         PassEvent = "M4 tick"
	PassOnM5CtxDone      PassEvent = "M5 ctx_done"
	PassOnM6ProcessCrash PassEvent = "M6 process_crash"
)

var passStates = []PassState{PassNotStarted, PassPassRecover, PassPassReconcile, PassPassExpire, PassIdle, PassStopped}
var passEvents = []PassEvent{PassOnM1Start, PassOnM2StepOk, PassOnM3StepError, PassOnM4Tick, PassOnM5CtxDone, PassOnM6ProcessCrash}

// PassTable is migration/design/machines/trash-maintenance-pass.md.
var PassTable = table.New("trash-maintenance-pass", passStates, passEvents,
	// not_started
	table.Go(PassNotStarted, PassOnM1Start, PassPassRecover),
	table.Refuse[PassState, PassEvent](PassNotStarted, PassOnM2StepOk, "no step running"),
	table.Refuse[PassState, PassEvent](PassNotStarted, PassOnM3StepError, "no step running"),
	table.Refuse[PassState, PassEvent](PassNotStarted, PassOnM4Tick, "ticker not created yet"),
	table.Go(PassNotStarted, PassOnM5CtxDone, PassStopped),
	table.Go(PassNotStarted, PassOnM6ProcessCrash, PassNotStarted),
	// pass_recover
	table.Refuse[PassState, PassEvent](PassPassRecover, PassOnM1Start, "started once"),
	table.Go(PassPassRecover, PassOnM2StepOk, PassPassReconcile),
	table.Go(PassPassRecover, PassOnM3StepError, PassPassReconcile),
	table.Go(PassPassRecover, PassOnM4Tick, PassPassRecover),
	table.Go(PassPassRecover, PassOnM5CtxDone, PassPassRecover),
	table.Go(PassPassRecover, PassOnM6ProcessCrash, PassNotStarted),
	// pass_reconcile
	table.Refuse[PassState, PassEvent](PassPassReconcile, PassOnM1Start, "started once"),
	table.Go(PassPassReconcile, PassOnM2StepOk, PassPassExpire),
	table.Go(PassPassReconcile, PassOnM3StepError, PassPassExpire),
	table.Go(PassPassReconcile, PassOnM4Tick, PassPassReconcile),
	table.Go(PassPassReconcile, PassOnM5CtxDone, PassPassReconcile),
	table.Go(PassPassReconcile, PassOnM6ProcessCrash, PassNotStarted),
	// pass_expire
	table.Refuse[PassState, PassEvent](PassPassExpire, PassOnM1Start, "started once"),
	table.Go(PassPassExpire, PassOnM2StepOk, PassIdle),
	table.Go(PassPassExpire, PassOnM3StepError, PassIdle),
	table.Go(PassPassExpire, PassOnM4Tick, PassPassExpire),
	table.Go(PassPassExpire, PassOnM5CtxDone, PassPassExpire),
	table.Go(PassPassExpire, PassOnM6ProcessCrash, PassNotStarted),
	// idle
	table.Refuse[PassState, PassEvent](PassIdle, PassOnM1Start, "started once"),
	table.Refuse[PassState, PassEvent](PassIdle, PassOnM2StepOk, "no step running"),
	table.Refuse[PassState, PassEvent](PassIdle, PassOnM3StepError, "no step running"),
	table.Go(PassIdle, PassOnM4Tick, PassPassRecover),
	table.Go(PassIdle, PassOnM5CtxDone, PassStopped),
	table.Go(PassIdle, PassOnM6ProcessCrash, PassNotStarted),
	// stopped
	table.Refuse[PassState, PassEvent](PassStopped, PassOnM1Start, "goroutine ended"),
	table.Refuse[PassState, PassEvent](PassStopped, PassOnM2StepOk, "ended"),
	table.Refuse[PassState, PassEvent](PassStopped, PassOnM3StepError, "ended"),
	table.Refuse[PassState, PassEvent](PassStopped, PassOnM4Tick, "ticker stopped"),
	table.Refuse[PassState, PassEvent](PassStopped, PassOnM5CtxDone, "already stopped"),
	table.Go(PassStopped, PassOnM6ProcessCrash, PassNotStarted),
)
