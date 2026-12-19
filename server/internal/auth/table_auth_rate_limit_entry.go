package auth

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine auth-rate-limit-entry (DESIGN 5.3): the cells of
// migration/design/machines/auth-rate-limit-entry.md, checked cell by cell by tabletest.Conform.

// RateState is a state of auth-rate-limit-entry; its text is the row label of the machine file.
type RateState string

// RateEvent is an event of auth-rate-limit-entry; its text is the column of the machine file.
type RateEvent string

// States of auth-rate-limit-entry.
const (
	RateAbsent    RateState = "absent"
	RateCounting  RateState = "counting"
	RateLockedOut RateState = "locked_out"
)

// Events of auth-rate-limit-entry.
const (
	RateAllowWithinBudget    RateEvent = "AllowWithinBudget"
	RateAllowBudgetExhausted RateEvent = "AllowBudgetExhausted"
	RateAllowWhileLocked     RateEvent = "AllowWhileLocked"
	RateAllowAfterLockout    RateEvent = "AllowAfterLockout"
	RateAllowAfterWindow     RateEvent = "AllowAfterWindow"
	RateAllowWhenFull        RateEvent = "AllowWhenFull"
	RateReset                RateEvent = "Reset"
	RatePruneOrEvict         RateEvent = "PruneOrEvict"
	RateServerRestart        RateEvent = "ServerRestart"
)

var rateStates = []RateState{RateAbsent, RateCounting, RateLockedOut}
var rateEvents = []RateEvent{RateAllowWithinBudget, RateAllowBudgetExhausted, RateAllowWhileLocked, RateAllowAfterLockout, RateAllowAfterWindow, RateAllowWhenFull, RateReset, RatePruneOrEvict, RateServerRestart}

// RateTable is migration/design/machines/auth-rate-limit-entry.md.
var RateTable = table.New("auth-rate-limit-entry", rateStates, rateEvents,
	// absent
	table.Go(RateAbsent, RateAllowWithinBudget, RateCounting),
	table.Refuse[RateState, RateEvent](RateAbsent, RateAllowBudgetExhausted, "cannot occur: a new entry starts at attempts = 0"),
	table.Refuse[RateState, RateEvent](RateAbsent, RateAllowWhileLocked, "cannot occur: no blockedUntil"),
	table.Refuse[RateState, RateEvent](RateAbsent, RateAllowAfterLockout, "cannot occur: blockedUntil zero"),
	table.Go(RateAbsent, RateAllowAfterWindow, RateCounting),
	table.Go(RateAbsent, RateAllowWhenFull, RateAbsent),
	table.Go(RateAbsent, RateReset, RateAbsent),
	table.Go(RateAbsent, RatePruneOrEvict, RateAbsent),
	table.Go(RateAbsent, RateServerRestart, RateAbsent),
	// counting
	table.Go(RateCounting, RateAllowWithinBudget, RateCounting),
	table.Go(RateCounting, RateAllowBudgetExhausted, RateLockedOut),
	table.Refuse[RateState, RateEvent](RateCounting, RateAllowWhileLocked, "cannot occur: blockedUntil zero"),
	table.Refuse[RateState, RateEvent](RateCounting, RateAllowAfterLockout, "cannot occur: blockedUntil zero"),
	table.Go(RateCounting, RateAllowAfterWindow, RateCounting),
	table.Go(RateCounting, RateAllowWhenFull, RateCounting),
	table.Go(RateCounting, RateReset, RateAbsent),
	table.Go(RateCounting, RatePruneOrEvict, RateCounting, RateAbsent),
	table.Go(RateCounting, RateServerRestart, RateAbsent),
	// locked_out
	table.Refuse[RateState, RateEvent](RateLockedOut, RateAllowWithinBudget, "cannot occur while blocked: any call hits the lock branch"),
	table.Refuse[RateState, RateEvent](RateLockedOut, RateAllowBudgetExhausted, "cannot occur: lock branch first"),
	table.Go(RateLockedOut, RateAllowWhileLocked, RateLockedOut),
	table.Go(RateLockedOut, RateAllowAfterLockout, RateCounting),
	table.Go(RateLockedOut, RateAllowAfterWindow, RateCounting),
	table.Go(RateLockedOut, RateAllowWhenFull, RateLockedOut),
	table.Go(RateLockedOut, RateReset, RateAbsent),
	table.Go(RateLockedOut, RatePruneOrEvict, RateLockedOut, RateAbsent),
	table.Go(RateLockedOut, RateServerRestart, RateAbsent),
)
