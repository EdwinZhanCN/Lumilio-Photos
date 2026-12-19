package search

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine ocr-index-outbox (DESIGN 5.3): the cells of
// migration/design/machines/ocr-index-outbox.md, checked cell by cell by tabletest.Conform.

// OutboxState is a state of ocr-index-outbox; its text is the row label of the machine file.
type OutboxState string

// OutboxEvent is an event of ocr-index-outbox; its text is the column of the machine file.
type OutboxEvent string

// States of ocr-index-outbox.
const (
	OutboxNoRow   OutboxState = "(no row)"
	OutboxPending OutboxState = "pending"
	OutboxClean   OutboxState = "clean"
)

// Events of ocr-index-outbox.
const (
	OutboxE1OcrSaved          OutboxEvent = "E1 ocr_saved"
	OutboxE2LifecycleChanged  OutboxEvent = "E2 lifecycle_changed"
	OutboxE3BatchAcknowledged OutboxEvent = "E3 batch_acknowledged"
	OutboxE4IndexRebuilt      OutboxEvent = "E4 index_rebuilt"
	OutboxE5Restart           OutboxEvent = "E5 restart"
	OutboxE6OcrRemoved        OutboxEvent = "E6 ocr_removed"
	OutboxE7AssetPurged       OutboxEvent = "E7 asset_purged"
)

var outboxTableStates = []OutboxState{OutboxNoRow, OutboxPending, OutboxClean}
var outboxTableEvents = []OutboxEvent{OutboxE1OcrSaved, OutboxE2LifecycleChanged, OutboxE3BatchAcknowledged, OutboxE4IndexRebuilt, OutboxE5Restart, OutboxE6OcrRemoved, OutboxE7AssetPurged}

// OutboxTable is migration/design/machines/ocr-index-outbox.md.
var OutboxTable = table.New("ocr-index-outbox", outboxTableStates, outboxTableEvents,
	// (no row)
	table.Go(OutboxNoRow, OutboxE1OcrSaved, OutboxPending),
	table.Go(OutboxNoRow, OutboxE2LifecycleChanged, OutboxPending, OutboxNoRow),
	table.Refuse[OutboxState, OutboxEvent](OutboxNoRow, OutboxE3BatchAcknowledged, "DELETE matches 0 rows: row already gone or revision differs"),
	table.Refuse[OutboxState, OutboxEvent](OutboxNoRow, OutboxE4IndexRebuilt, "not-applicable"),
	table.Go(OutboxNoRow, OutboxE5Restart, OutboxNoRow),
	table.Go(OutboxNoRow, OutboxE6OcrRemoved, OutboxNoRow),
	table.Go(OutboxNoRow, OutboxE7AssetPurged, OutboxPending, OutboxNoRow),
	// pending
	table.Go(OutboxPending, OutboxE1OcrSaved, OutboxPending),
	table.Go(OutboxPending, OutboxE2LifecycleChanged, OutboxPending),
	table.Go(OutboxPending, OutboxE3BatchAcknowledged, OutboxClean, OutboxPending),
	table.Go(OutboxPending, OutboxE4IndexRebuilt, OutboxClean, OutboxPending),
	table.Go(OutboxPending, OutboxE5Restart, OutboxPending),
	table.Go(OutboxPending, OutboxE6OcrRemoved, OutboxPending),
	table.Go(OutboxPending, OutboxE7AssetPurged, OutboxPending),
	// clean
	table.Go(OutboxClean, OutboxE1OcrSaved, OutboxPending),
	table.Go(OutboxClean, OutboxE2LifecycleChanged, OutboxPending, OutboxClean),
	table.Refuse[OutboxState, OutboxEvent](OutboxClean, OutboxE3BatchAcknowledged, "no row; duplicate acknowledgement is a no-op"),
	table.Go(OutboxClean, OutboxE4IndexRebuilt, OutboxClean),
	table.Go(OutboxClean, OutboxE5Restart, OutboxClean),
	table.Go(OutboxClean, OutboxE6OcrRemoved, OutboxClean),
	table.Go(OutboxClean, OutboxE7AssetPurged, OutboxPending),
)
