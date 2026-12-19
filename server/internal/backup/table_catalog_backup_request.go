package backup

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine catalog-backup-request (DESIGN 5.3): the cells
// of migration/design/machines/catalog-backup-request.md, checked cell by cell by
// tabletest.Conform. Its only writer is backup/store.Requests; the state is the
// stored state of the request's receipt.

// RequestState is a state of catalog-backup-request; its text is the row label of the machine file.
type RequestState string

// RequestEvent is an event of catalog-backup-request; its text is the column of the machine file.
type RequestEvent string

// States of catalog-backup-request.
const (
	RequestNone      RequestState = "(none)"
	RequestPending   RequestState = "pending"
	RequestCompleted RequestState = "completed"
	RequestFailed    RequestState = "failed"
)

// Events of catalog-backup-request.
const (
	RequestOnE1RequestForced        RequestEvent = "E1 request_forced"
	RequestOnE2RequestPeriodic      RequestEvent = "E2 request_periodic"
	RequestOnE3JobRunSnapshot       RequestEvent = "E3 job_run_snapshot"
	RequestOnE4JobRunSkipped        RequestEvent = "E4 job_run_skipped"
	RequestOnE5JobRunError          RequestEvent = "E5 job_run_error"
	RequestOnE6ReceiptApplied       RequestEvent = "E6 receipt_applied"
	RequestOnE7JobAttemptsExhausted RequestEvent = "E7 job_attempts_exhausted"
	RequestOnE8Restart              RequestEvent = "E8 restart"
	RequestOnE9DuplicateDelivery    RequestEvent = "E9 duplicate_delivery"
)

var requestStates = []RequestState{RequestNone, RequestPending, RequestCompleted, RequestFailed}
var requestEvents = []RequestEvent{RequestOnE1RequestForced, RequestOnE2RequestPeriodic, RequestOnE3JobRunSnapshot, RequestOnE4JobRunSkipped, RequestOnE5JobRunError, RequestOnE6ReceiptApplied, RequestOnE7JobAttemptsExhausted, RequestOnE8Restart, RequestOnE9DuplicateDelivery}

// RequestTable is migration/design/machines/catalog-backup-request.md.
var RequestTable = table.New("catalog-backup-request", requestStates, requestEvents,
	// (none)
	table.Go(RequestNone, RequestOnE1RequestForced, RequestPending),
	table.Go(RequestNone, RequestOnE2RequestPeriodic, RequestPending),
	table.Refuse[RequestState, RequestEvent](RequestNone, RequestOnE3JobRunSnapshot, "no receipt: no job exists"),
	table.Refuse[RequestState, RequestEvent](RequestNone, RequestOnE4JobRunSkipped, "no receipt"),
	table.Refuse[RequestState, RequestEvent](RequestNone, RequestOnE5JobRunError, "no receipt"),
	table.Refuse[RequestState, RequestEvent](RequestNone, RequestOnE6ReceiptApplied, "OutcomeStale"),
	table.Go(RequestNone, RequestOnE7JobAttemptsExhausted, RequestNone),
	table.Go(RequestNone, RequestOnE8Restart, RequestNone),
	table.Go(RequestNone, RequestOnE9DuplicateDelivery, RequestNone),
	// pending
	table.Refuse[RequestState, RequestEvent](RequestPending, RequestOnE1RequestForced, "each request is a new receipt; PK"),
	table.Refuse[RequestState, RequestEvent](RequestPending, RequestOnE2RequestPeriodic, "new receipt each hour; independent"),
	table.Go(RequestPending, RequestOnE3JobRunSnapshot, RequestCompleted),
	table.Go(RequestPending, RequestOnE4JobRunSkipped, RequestCompleted),
	table.Go(RequestPending, RequestOnE5JobRunError, RequestPending),
	table.Go(RequestPending, RequestOnE6ReceiptApplied, RequestCompleted),
	table.Go(RequestPending, RequestOnE7JobAttemptsExhausted, RequestPending),
	table.Go(RequestPending, RequestOnE8Restart, RequestPending),
	table.Go(RequestPending, RequestOnE9DuplicateDelivery, RequestPending),
	// completed
	table.Refuse[RequestState, RequestEvent](RequestCompleted, RequestOnE1RequestForced, "PK"),
	table.Refuse[RequestState, RequestEvent](RequestCompleted, RequestOnE2RequestPeriodic, "PK"),
	table.Go(RequestCompleted, RequestOnE3JobRunSnapshot, RequestCompleted),
	table.Go(RequestCompleted, RequestOnE4JobRunSkipped, RequestCompleted),
	table.Go(RequestCompleted, RequestOnE5JobRunError, RequestCompleted),
	table.Refuse[RequestState, RequestEvent](RequestCompleted, RequestOnE6ReceiptApplied, "OutcomeDuplicate"),
	table.Go(RequestCompleted, RequestOnE7JobAttemptsExhausted, RequestCompleted),
	table.Go(RequestCompleted, RequestOnE8Restart, RequestCompleted),
	table.Refuse[RequestState, RequestEvent](RequestCompleted, RequestOnE9DuplicateDelivery, "OutcomeDuplicate"),
	// failed
	table.Refuse[RequestState, RequestEvent](RequestFailed, RequestOnE1RequestForced, "PK"),
	table.Refuse[RequestState, RequestEvent](RequestFailed, RequestOnE2RequestPeriodic, "PK"),
	table.Go(RequestFailed, RequestOnE3JobRunSnapshot, RequestFailed),
	table.Go(RequestFailed, RequestOnE4JobRunSkipped, RequestFailed),
	table.Go(RequestFailed, RequestOnE5JobRunError, RequestFailed),
	table.Refuse[RequestState, RequestEvent](RequestFailed, RequestOnE6ReceiptApplied, "OutcomeDuplicate"),
	table.Go(RequestFailed, RequestOnE7JobAttemptsExhausted, RequestFailed),
	table.Go(RequestFailed, RequestOnE8Restart, RequestFailed),
	table.Refuse[RequestState, RequestEvent](RequestFailed, RequestOnE9DuplicateDelivery, "OutcomeDuplicate"),
)
