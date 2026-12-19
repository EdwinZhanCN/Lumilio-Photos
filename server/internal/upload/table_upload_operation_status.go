package upload

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine upload-operation-status (DESIGN 5.3): the cells of
// migration/design/machines/upload-operation-status.md, checked cell by cell by tabletest.Conform.
// Generated from the machine file once; the file is the authority.
//
// It is derived, never stored: OperationStatus is its only producer (DESIGN 6.9, I-7).

// Status is a state of upload-operation-status; its text is the row label of the machine file.
type Status string

// StatusEvent is an event of upload-operation-status; its text is the column of the machine file.
type StatusEvent string

// States of upload-operation-status.
const (
	StatusNone      Status = "(none)"
	StatusPending   Status = "pending"
	StatusCompleted Status = "completed"
	StatusFailed    Status = "failed"
)

// Events of upload-operation-status.
const (
	StatusOnE1ReceiptCreated       StatusEvent = "E1 receipt_created"
	StatusOnE2ReceiptCompleted     StatusEvent = "E2 receipt_completed"
	StatusOnE3ReceiptFailed        StatusEvent = "E3 receipt_failed"
	StatusOnE4AnalyzeApplied       StatusEvent = "E4 analyze_applied"
	StatusOnE5AssetLeavesActive    StatusEvent = "E5 asset_leaves_active"
	StatusOnE6Poll                 StatusEvent = "E6 poll"
	StatusOnE7AssetReturnsActive   StatusEvent = "E7 asset_returns_active"
	StatusOnE8PrimaryChanged       StatusEvent = "E8 primary_changed"
	StatusOnE9StagingCommitRemoved StatusEvent = "E9 staging_commit_removed"
)

var statusStates = []Status{StatusNone, StatusPending, StatusCompleted, StatusFailed}
var statusEvents = []StatusEvent{StatusOnE1ReceiptCreated, StatusOnE2ReceiptCompleted, StatusOnE3ReceiptFailed, StatusOnE4AnalyzeApplied, StatusOnE5AssetLeavesActive, StatusOnE6Poll, StatusOnE7AssetReturnsActive, StatusOnE8PrimaryChanged, StatusOnE9StagingCommitRemoved}

// StatusTable is migration/design/machines/upload-operation-status.md.
var StatusTable = table.New("upload-operation-status", statusStates, statusEvents,
	// (none)
	table.Go(StatusNone, StatusOnE1ReceiptCreated, StatusPending),
	table.Refuse[Status, StatusEvent](StatusNone, StatusOnE2ReceiptCompleted, "no receipt to settle"),
	table.Refuse[Status, StatusEvent](StatusNone, StatusOnE3ReceiptFailed, "no receipt to settle"),
	table.Go(StatusNone, StatusOnE4AnalyzeApplied, StatusNone),
	table.Go(StatusNone, StatusOnE5AssetLeavesActive, StatusNone),
	table.Go(StatusNone, StatusOnE6Poll, StatusNone),
	table.Go(StatusNone, StatusOnE7AssetReturnsActive, StatusNone),
	table.Go(StatusNone, StatusOnE8PrimaryChanged, StatusNone),
	table.Go(StatusNone, StatusOnE9StagingCommitRemoved, StatusNone),
	// pending
	table.Refuse[Status, StatusEvent](StatusPending, StatusOnE1ReceiptCreated, "one receipt per upload commit"),
	table.Go(StatusPending, StatusOnE2ReceiptCompleted, StatusPending, StatusCompleted),
	table.Go(StatusPending, StatusOnE3ReceiptFailed, StatusFailed),
	table.Go(StatusPending, StatusOnE4AnalyzeApplied, StatusCompleted, StatusPending),
	table.Go(StatusPending, StatusOnE5AssetLeavesActive, StatusCompleted, StatusPending),
	table.Go(StatusPending, StatusOnE6Poll, StatusPending),
	table.Go(StatusPending, StatusOnE7AssetReturnsActive, StatusPending),
	table.Go(StatusPending, StatusOnE8PrimaryChanged, StatusPending, StatusCompleted),
	table.Go(StatusPending, StatusOnE9StagingCommitRemoved, StatusNone),
	// completed
	table.Refuse[Status, StatusEvent](StatusCompleted, StatusOnE1ReceiptCreated, "one receipt"),
	table.Refuse[Status, StatusEvent](StatusCompleted, StatusOnE2ReceiptCompleted, "already settled; duplicate acknowledgement ignored"),
	table.Refuse[Status, StatusEvent](StatusCompleted, StatusOnE3ReceiptFailed, "already settled"),
	table.Go(StatusCompleted, StatusOnE4AnalyzeApplied, StatusCompleted),
	table.Go(StatusCompleted, StatusOnE5AssetLeavesActive, StatusCompleted),
	table.Go(StatusCompleted, StatusOnE6Poll, StatusCompleted),
	table.Go(StatusCompleted, StatusOnE7AssetReturnsActive, StatusPending, StatusCompleted),
	table.Go(StatusCompleted, StatusOnE8PrimaryChanged, StatusPending, StatusCompleted),
	table.Go(StatusCompleted, StatusOnE9StagingCommitRemoved, StatusNone),
	// failed
	table.Refuse[Status, StatusEvent](StatusFailed, StatusOnE1ReceiptCreated, "one receipt"),
	table.Refuse[Status, StatusEvent](StatusFailed, StatusOnE2ReceiptCompleted, "already settled"),
	table.Refuse[Status, StatusEvent](StatusFailed, StatusOnE3ReceiptFailed, "already settled"),
	table.Go(StatusFailed, StatusOnE4AnalyzeApplied, StatusFailed),
	table.Go(StatusFailed, StatusOnE5AssetLeavesActive, StatusFailed),
	table.Go(StatusFailed, StatusOnE6Poll, StatusFailed),
	table.Go(StatusFailed, StatusOnE7AssetReturnsActive, StatusFailed),
	table.Go(StatusFailed, StatusOnE8PrimaryChanged, StatusFailed),
	table.Go(StatusFailed, StatusOnE9StagingCommitRemoved, StatusNone),
)
