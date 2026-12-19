package storage

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine lifecycle-audit-event (DESIGN 5.3): the cells of
// migration/design/machines/lifecycle-audit-event.md, checked cell by cell by tabletest.Conform.

// AuditState is a state of lifecycle-audit-event; its text is the row label of the machine file.
type AuditState string

// AuditEvent is an event of lifecycle-audit-event; its text is the column of the machine file.
type AuditEvent string

// States of lifecycle-audit-event.
const (
	AuditNone      AuditState = "(none)"
	AuditSucceeded AuditState = "succeeded"
	AuditFailed    AuditState = "failed"
	AuditRejected  AuditState = "rejected"
	AuditRecovered AuditState = "recovered"
)

// Events of lifecycle-audit-event.
const (
	AuditOnU1InsertSucceeded AuditEvent = "U1 insert_succeeded"
	AuditOnU2InsertFailed    AuditEvent = "U2 insert_failed"
	AuditOnU3InsertRejected  AuditEvent = "U3 insert_rejected"
	AuditOnU4InsertRecovered AuditEvent = "U4 insert_recovered"
	AuditOnU5InsertInvalid   AuditEvent = "U5 insert_invalid"
	AuditOnU6UserDeleted     AuditEvent = "U6 user_deleted"
	AuditOnU7ModifyAttempt   AuditEvent = "U7 modify_attempt"
)

var auditTableStates = []AuditState{AuditNone, AuditSucceeded, AuditFailed, AuditRejected, AuditRecovered}
var auditTableEvents = []AuditEvent{AuditOnU1InsertSucceeded, AuditOnU2InsertFailed, AuditOnU3InsertRejected, AuditOnU4InsertRecovered, AuditOnU5InsertInvalid, AuditOnU6UserDeleted, AuditOnU7ModifyAttempt}

// AuditTable is migration/design/machines/lifecycle-audit-event.md.
var AuditTable = table.New("lifecycle-audit-event", auditTableStates, auditTableEvents,
	// (none)
	table.Go(AuditNone, AuditOnU1InsertSucceeded, AuditSucceeded),
	table.Go(AuditNone, AuditOnU2InsertFailed, AuditFailed),
	table.Go(AuditNone, AuditOnU3InsertRejected, AuditRejected),
	table.Go(AuditNone, AuditOnU4InsertRecovered, AuditRecovered),
	table.Refuse[AuditState, AuditEvent](AuditNone, AuditOnU5InsertInvalid, "CHECK constraint error 'persist lifecycle audit event'; no r"),
	table.Refuse[AuditState, AuditEvent](AuditNone, AuditOnU6UserDeleted, "no row"),
	table.Refuse[AuditState, AuditEvent](AuditNone, AuditOnU7ModifyAttempt, "no row"),
	// succeeded
	table.Refuse[AuditState, AuditEvent](AuditSucceeded, AuditOnU1InsertSucceeded, "not-applicable"),
	table.Refuse[AuditState, AuditEvent](AuditSucceeded, AuditOnU2InsertFailed, "not-applicable"),
	table.Refuse[AuditState, AuditEvent](AuditSucceeded, AuditOnU3InsertRejected, "not-applicable"),
	table.Refuse[AuditState, AuditEvent](AuditSucceeded, AuditOnU4InsertRecovered, "not-applicable"),
	table.Refuse[AuditState, AuditEvent](AuditSucceeded, AuditOnU5InsertInvalid, "not-applicable"),
	table.Go(AuditSucceeded, AuditOnU6UserDeleted, AuditSucceeded),
	table.Refuse[AuditState, AuditEvent](AuditSucceeded, AuditOnU7ModifyAttempt, "no code path"),
	// failed
	table.Refuse[AuditState, AuditEvent](AuditFailed, AuditOnU1InsertSucceeded, "not-applicable"),
	table.Refuse[AuditState, AuditEvent](AuditFailed, AuditOnU2InsertFailed, "not-applicable"),
	table.Refuse[AuditState, AuditEvent](AuditFailed, AuditOnU3InsertRejected, "not-applicable"),
	table.Refuse[AuditState, AuditEvent](AuditFailed, AuditOnU4InsertRecovered, "not-applicable"),
	table.Refuse[AuditState, AuditEvent](AuditFailed, AuditOnU5InsertInvalid, "not-applicable"),
	table.Go(AuditFailed, AuditOnU6UserDeleted, AuditFailed),
	table.Refuse[AuditState, AuditEvent](AuditFailed, AuditOnU7ModifyAttempt, "no code path"),
	// rejected
	table.Refuse[AuditState, AuditEvent](AuditRejected, AuditOnU1InsertSucceeded, "not-applicable"),
	table.Refuse[AuditState, AuditEvent](AuditRejected, AuditOnU2InsertFailed, "not-applicable"),
	table.Refuse[AuditState, AuditEvent](AuditRejected, AuditOnU3InsertRejected, "not-applicable"),
	table.Refuse[AuditState, AuditEvent](AuditRejected, AuditOnU4InsertRecovered, "not-applicable"),
	table.Refuse[AuditState, AuditEvent](AuditRejected, AuditOnU5InsertInvalid, "not-applicable"),
	table.Go(AuditRejected, AuditOnU6UserDeleted, AuditRejected),
	table.Refuse[AuditState, AuditEvent](AuditRejected, AuditOnU7ModifyAttempt, "no code path"),
	// recovered
	table.Refuse[AuditState, AuditEvent](AuditRecovered, AuditOnU1InsertSucceeded, "not-applicable"),
	table.Refuse[AuditState, AuditEvent](AuditRecovered, AuditOnU2InsertFailed, "not-applicable"),
	table.Refuse[AuditState, AuditEvent](AuditRecovered, AuditOnU3InsertRejected, "not-applicable"),
	table.Refuse[AuditState, AuditEvent](AuditRecovered, AuditOnU4InsertRecovered, "not-applicable"),
	table.Refuse[AuditState, AuditEvent](AuditRecovered, AuditOnU5InsertInvalid, "not-applicable"),
	table.Go(AuditRecovered, AuditOnU6UserDeleted, AuditRecovered),
	table.Refuse[AuditState, AuditEvent](AuditRecovered, AuditOnU7ModifyAttempt, "no code path"),
)
