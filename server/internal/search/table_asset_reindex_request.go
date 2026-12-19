package search

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine asset-reindex-request (DESIGN 5.3): the cells of
// migration/design/machines/asset-reindex-request.md, checked cell by cell by tabletest.Conform.

// ReindexState is a state of asset-reindex-request; its text is the row label of the machine file.
type ReindexState string

// ReindexEvent is an event of asset-reindex-request; its text is the column of the machine file.
type ReindexEvent string

// States of asset-reindex-request.
const (
	ReindexAbsent   ReindexState = "(none)"
	ReindexPaging   ReindexState = "paging"
	ReindexFinished ReindexState = "finished"
)

// Events of asset-reindex-request.
const (
	ReindexE1Request                 ReindexEvent = "E1 request"
	ReindexE2PageCommittedMore       ReindexEvent = "E2 page_committed_more"
	ReindexE3PageCommittedLast       ReindexEvent = "E3 page_committed_last"
	ReindexE4PageRedeliveredOrStale  ReindexEvent = "E4 page_redelivered_or_stale"
	ReindexE5SettingsDisableAllTasks ReindexEvent = "E5 settings_disable_all_tasks"
	ReindexE6TerminalFailure         ReindexEvent = "E6 terminal_failure"
	ReindexE7RepositoryDeleted       ReindexEvent = "E7 repository_deleted"
	ReindexE8Restart                 ReindexEvent = "E8 restart"
	ReindexE9ReceiptRowGone          ReindexEvent = "E9 receipt_row_gone"
)

var reindexTableStates = []ReindexState{ReindexAbsent, ReindexPaging, ReindexFinished}
var reindexTableEvents = []ReindexEvent{ReindexE1Request, ReindexE2PageCommittedMore, ReindexE3PageCommittedLast, ReindexE4PageRedeliveredOrStale, ReindexE5SettingsDisableAllTasks, ReindexE6TerminalFailure, ReindexE7RepositoryDeleted, ReindexE8Restart, ReindexE9ReceiptRowGone}

// ReindexTable is migration/design/machines/asset-reindex-request.md.
var ReindexTable = table.New("asset-reindex-request", reindexTableStates, reindexTableEvents,
	// (none)
	table.Go(ReindexAbsent, ReindexE1Request, ReindexPaging),
	table.Refuse[ReindexState, ReindexEvent](ReindexAbsent, ReindexE2PageCommittedMore, "stale: no row, OutcomeStale"),
	table.Refuse[ReindexState, ReindexEvent](ReindexAbsent, ReindexE3PageCommittedLast, "stale: no row"),
	table.Refuse[ReindexState, ReindexEvent](ReindexAbsent, ReindexE4PageRedeliveredOrStale, "stale: no row"),
	table.Go(ReindexAbsent, ReindexE5SettingsDisableAllTasks, ReindexAbsent),
	table.Go(ReindexAbsent, ReindexE6TerminalFailure, ReindexAbsent),
	table.Go(ReindexAbsent, ReindexE7RepositoryDeleted, ReindexAbsent),
	table.Go(ReindexAbsent, ReindexE8Restart, ReindexAbsent),
	table.Go(ReindexAbsent, ReindexE9ReceiptRowGone, ReindexAbsent),
	// paging
	table.Refuse[ReindexState, ReindexEvent](ReindexPaging, ReindexE1Request, "each request has a new receipt id; PK, MIG:233"),
	table.Go(ReindexPaging, ReindexE2PageCommittedMore, ReindexPaging),
	table.Go(ReindexPaging, ReindexE3PageCommittedLast, ReindexFinished),
	table.Go(ReindexPaging, ReindexE4PageRedeliveredOrStale, ReindexPaging),
	table.Go(ReindexPaging, ReindexE5SettingsDisableAllTasks, ReindexFinished),
	table.Go(ReindexPaging, ReindexE6TerminalFailure, ReindexPaging),
	table.Go(ReindexPaging, ReindexE7RepositoryDeleted, ReindexAbsent),
	table.Go(ReindexPaging, ReindexE8Restart, ReindexPaging),
	table.Go(ReindexPaging, ReindexE9ReceiptRowGone, ReindexAbsent),
	// finished
	table.Refuse[ReindexState, ReindexEvent](ReindexFinished, ReindexE1Request, "PK, MIG:233"),
	table.Refuse[ReindexState, ReindexEvent](ReindexFinished, ReindexE2PageCommittedMore, "duplicate: `applied >= requested` -> OutcomeDuplicate"),
	table.Refuse[ReindexState, ReindexEvent](ReindexFinished, ReindexE3PageCommittedLast, "duplicate"),
	table.Go(ReindexFinished, ReindexE4PageRedeliveredOrStale, ReindexFinished),
	table.Refuse[ReindexState, ReindexEvent](ReindexFinished, ReindexE5SettingsDisableAllTasks, "prepare returns empty: `appliedRevision >= requestedRevision`"),
	table.Go(ReindexFinished, ReindexE6TerminalFailure, ReindexFinished),
	table.Go(ReindexFinished, ReindexE7RepositoryDeleted, ReindexAbsent),
	table.Go(ReindexFinished, ReindexE8Restart, ReindexFinished),
	table.Go(ReindexFinished, ReindexE9ReceiptRowGone, ReindexAbsent),
)
