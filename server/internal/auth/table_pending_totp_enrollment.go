package auth

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine pending-totp-enrollment (DESIGN 5.3): the cells of
// migration/design/machines/pending-totp-enrollment.md, checked cell by cell by tabletest.Conform.

// EnrollState is a state of pending-totp-enrollment; its text is the row label of the machine file.
type EnrollState string

// EnrollEvent is an event of pending-totp-enrollment; its text is the column of the machine file.
type EnrollEvent string

// States of pending-totp-enrollment.
const (
	EnrollNone     EnrollState = "(none)"
	EnrollPending  EnrollState = "pending"
	EnrollConsumed EnrollState = "consumed"
	EnrollExpired  EnrollState = "expired"
	EnrollDeleted  EnrollState = "deleted"
)

// Events of pending-totp-enrollment.
const (
	EnrollBeginSetupAgain EnrollEvent = "BeginSetupAgain"
	EnrollEnableOk        EnrollEvent = "EnableOk"
	EnrollEnableBadCode   EnrollEvent = "EnableBadCode"
	EnrollTTLElapses      EnrollEvent = "TTLElapses"
	EnrollAuthVersionBump EnrollEvent = "AuthVersionBump"
	EnrollServerRestart   EnrollEvent = "ServerRestart"
)

var enrollStates = []EnrollState{EnrollNone, EnrollPending, EnrollConsumed, EnrollExpired, EnrollDeleted}
var enrollEvents = []EnrollEvent{EnrollBeginSetupAgain, EnrollEnableOk, EnrollEnableBadCode, EnrollTTLElapses, EnrollAuthVersionBump, EnrollServerRestart}

// EnrollTable is migration/design/machines/pending-totp-enrollment.md.
var EnrollTable = table.New("pending-totp-enrollment", enrollStates, enrollEvents,
	// (none)
	table.Go(EnrollNone, EnrollBeginSetupAgain, EnrollPending).OrRefuse("ErrUserNotFound: the user is not active"),
	table.Refuse[EnrollState, EnrollEvent](EnrollNone, EnrollEnableOk, "ErrExpiredMFAToken: no row"),
	table.Refuse[EnrollState, EnrollEvent](EnrollNone, EnrollEnableBadCode, "ErrExpiredMFAToken: no row"),
	table.Go(EnrollNone, EnrollTTLElapses, EnrollNone),
	table.Go(EnrollNone, EnrollAuthVersionBump, EnrollNone),
	table.Go(EnrollNone, EnrollServerRestart, EnrollNone),
	// pending
	table.Go(EnrollPending, EnrollBeginSetupAgain, EnrollDeleted),
	table.Go(EnrollPending, EnrollEnableOk, EnrollConsumed),
	table.Go(EnrollPending, EnrollEnableBadCode, EnrollPending),
	table.Go(EnrollPending, EnrollTTLElapses, EnrollExpired),
	table.Go(EnrollPending, EnrollAuthVersionBump, EnrollExpired),
	table.Go(EnrollPending, EnrollServerRestart, EnrollPending),
	// consumed
	table.Go(EnrollConsumed, EnrollBeginSetupAgain, EnrollDeleted),
	table.Refuse[EnrollState, EnrollEvent](EnrollConsumed, EnrollEnableOk, "ErrExpiredMFAToken: consumed_at IS NULL fails"),
	table.Refuse[EnrollState, EnrollEvent](EnrollConsumed, EnrollEnableBadCode, "ErrExpiredMFAToken"),
	table.Go(EnrollConsumed, EnrollTTLElapses, EnrollConsumed),
	table.Go(EnrollConsumed, EnrollAuthVersionBump, EnrollConsumed),
	table.Go(EnrollConsumed, EnrollServerRestart, EnrollConsumed),
	// expired
	table.Go(EnrollExpired, EnrollBeginSetupAgain, EnrollDeleted),
	table.Refuse[EnrollState, EnrollEvent](EnrollExpired, EnrollEnableOk, "ErrExpiredMFAToken"),
	table.Refuse[EnrollState, EnrollEvent](EnrollExpired, EnrollEnableBadCode, "ErrExpiredMFAToken"),
	table.Go(EnrollExpired, EnrollTTLElapses, EnrollExpired),
	table.Go(EnrollExpired, EnrollAuthVersionBump, EnrollExpired),
	table.Go(EnrollExpired, EnrollServerRestart, EnrollExpired),
	// deleted
	table.Go(EnrollDeleted, EnrollBeginSetupAgain, EnrollDeleted),
	table.Refuse[EnrollState, EnrollEvent](EnrollDeleted, EnrollEnableOk, "ErrExpiredMFAToken: no row"),
	table.Refuse[EnrollState, EnrollEvent](EnrollDeleted, EnrollEnableBadCode, "ErrExpiredMFAToken"),
	table.Go(EnrollDeleted, EnrollTTLElapses, EnrollDeleted),
	table.Go(EnrollDeleted, EnrollAuthVersionBump, EnrollDeleted),
	table.Go(EnrollDeleted, EnrollServerRestart, EnrollDeleted),
)
