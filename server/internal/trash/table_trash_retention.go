package trash

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine trash-retention (DESIGN 5.3): the cells of
// migration/design/machines/trash-retention.md, checked cell by cell by tabletest.Conform.
//
// It is the retention row of a trashed entry (trash_retention).

// RetentionState is a state of trash-retention; its text is the row label of the machine file.
type RetentionState string

// RetentionEvent is an event of trash-retention; its text is the column of the machine file.
type RetentionEvent string

// States of trash-retention.
const (
	RetentionNone     RetentionState = "(none)"
	RetentionHeld     RetentionState = "held"
	RetentionRetained RetentionState = "retained"
	RetentionExpired  RetentionState = "expired"
	RetentionPurged   RetentionState = "(purged)"
)

// Events of trash-retention.
const (
	RetentionOnH1TrashCommit       RetentionEvent = "H1 trash_commit"
	RetentionOnH2AdoptInherited    RetentionEvent = "H2 adopt_inherited"
	RetentionOnH3AcceptRetention   RetentionEvent = "H3 accept_retention"
	RetentionOnH4CutoffPasses      RetentionEvent = "H4 cutoff_passes"
	RetentionOnH5ExpirePass        RetentionEvent = "H5 expire_pass"
	RetentionOnH6Restore           RetentionEvent = "H6 restore"
	RetentionOnH7PurgeExplicit     RetentionEvent = "H7 purge_explicit"
	RetentionOnH8Restart           RetentionEvent = "H8 restart"
	RetentionOnH9RepositoryRemoved RetentionEvent = "H9 repository_removed"
)

var retentionStates = []RetentionState{RetentionNone, RetentionHeld, RetentionRetained, RetentionExpired, RetentionPurged}
var retentionEvents = []RetentionEvent{RetentionOnH1TrashCommit, RetentionOnH2AdoptInherited, RetentionOnH3AcceptRetention, RetentionOnH4CutoffPasses, RetentionOnH5ExpirePass, RetentionOnH6Restore, RetentionOnH7PurgeExplicit, RetentionOnH8Restart, RetentionOnH9RepositoryRemoved}

// RetentionTable is migration/design/machines/trash-retention.md.
var RetentionTable = table.New("trash-retention", retentionStates, retentionEvents,
	// (none)
	table.Go(RetentionNone, RetentionOnH1TrashCommit, RetentionRetained, RetentionExpired),
	table.Go(RetentionNone, RetentionOnH2AdoptInherited, RetentionHeld).OrRefuse("journal-running"),
	table.Refuse[RetentionState, RetentionEvent](RetentionNone, RetentionOnH3AcceptRetention, "no trashed entry; WHERE state = 'trashed' AND trash_hold IS NOT NUL..."),
	table.Refuse[RetentionState, RetentionEvent](RetentionNone, RetentionOnH4CutoffPasses, "no entry"),
	// held
	table.Refuse[RetentionState, RetentionEvent](RetentionHeld, RetentionOnH1TrashCommit, "not-applicable"),
	table.Refuse[RetentionState, RetentionEvent](RetentionHeld, RetentionOnH2AdoptInherited, "a known trash_id is skipped"),
	table.Go(RetentionHeld, RetentionOnH3AcceptRetention, RetentionRetained),
	table.Go(RetentionHeld, RetentionOnH4CutoffPasses, RetentionHeld),
	// retained
	table.Refuse[RetentionState, RetentionEvent](RetentionRetained, RetentionOnH1TrashCommit, "not-applicable"),
	table.Refuse[RetentionState, RetentionEvent](RetentionRetained, RetentionOnH2AdoptInherited, "a known trash_id is skipped"),
	table.Refuse[RetentionState, RetentionEvent](RetentionRetained, RetentionOnH3AcceptRetention, "trash_hold IS NOT NULL fails; 0 rows, no audit"),
	table.Go(RetentionRetained, RetentionOnH4CutoffPasses, RetentionExpired),
	// expired
	table.Refuse[RetentionState, RetentionEvent](RetentionExpired, RetentionOnH1TrashCommit, "not-applicable"),
	table.Refuse[RetentionState, RetentionEvent](RetentionExpired, RetentionOnH2AdoptInherited, "a known trash_id is skipped"),
	table.Refuse[RetentionState, RetentionEvent](RetentionExpired, RetentionOnH3AcceptRetention, "trash_hold IS NOT NULL fails"),
	table.Go(RetentionExpired, RetentionOnH4CutoffPasses, RetentionExpired),
	// (purged)
	table.Refuse[RetentionState, RetentionEvent](RetentionPurged, RetentionOnH1TrashCommit, "a new commit creates a new entry; this is (none) -> retained"),
	table.Refuse[RetentionState, RetentionEvent](RetentionPurged, RetentionOnH2AdoptInherited, "no row"),
	table.Refuse[RetentionState, RetentionEvent](RetentionPurged, RetentionOnH3AcceptRetention, "no row"),
	table.Refuse[RetentionState, RetentionEvent](RetentionPurged, RetentionOnH4CutoffPasses, "no row"),
	// (none)
	table.Refuse[RetentionState, RetentionEvent](RetentionNone, RetentionOnH5ExpirePass, "nothing listed"),
	table.Refuse[RetentionState, RetentionEvent](RetentionNone, RetentionOnH6Restore, "ReasonNotTrashed"),
	table.Refuse[RetentionState, RetentionEvent](RetentionNone, RetentionOnH7PurgeExplicit, "ReasonNotTrashed for delete-permanently; empty trash finds nothing"),
	table.Go(RetentionNone, RetentionOnH8Restart, RetentionNone),
	table.Go(RetentionNone, RetentionOnH9RepositoryRemoved, RetentionNone),
	// held
	table.Go(RetentionHeld, RetentionOnH5ExpirePass, RetentionHeld),
	table.Go(RetentionHeld, RetentionOnH6Restore, RetentionNone),
	table.Go(RetentionHeld, RetentionOnH7PurgeExplicit, RetentionPurged),
	table.Go(RetentionHeld, RetentionOnH8Restart, RetentionHeld),
	table.Go(RetentionHeld, RetentionOnH9RepositoryRemoved, RetentionPurged),
	// retained
	table.Go(RetentionRetained, RetentionOnH5ExpirePass, RetentionRetained),
	table.Go(RetentionRetained, RetentionOnH6Restore, RetentionNone),
	table.Go(RetentionRetained, RetentionOnH7PurgeExplicit, RetentionPurged),
	table.Go(RetentionRetained, RetentionOnH8Restart, RetentionRetained),
	table.Go(RetentionRetained, RetentionOnH9RepositoryRemoved, RetentionPurged),
	// expired
	table.Go(RetentionExpired, RetentionOnH5ExpirePass, RetentionPurged, RetentionExpired),
	table.Go(RetentionExpired, RetentionOnH6Restore, RetentionNone),
	table.Go(RetentionExpired, RetentionOnH7PurgeExplicit, RetentionPurged),
	table.Go(RetentionExpired, RetentionOnH8Restart, RetentionPurged, RetentionExpired),
	table.Go(RetentionExpired, RetentionOnH9RepositoryRemoved, RetentionPurged),
	// (purged)
	table.Refuse[RetentionState, RetentionEvent](RetentionPurged, RetentionOnH5ExpirePass, "no row"),
	table.Refuse[RetentionState, RetentionEvent](RetentionPurged, RetentionOnH6Restore, "no row; ReasonNotTrashed"),
	table.Refuse[RetentionState, RetentionEvent](RetentionPurged, RetentionOnH7PurgeExplicit, "no row"),
	table.Go(RetentionPurged, RetentionOnH8Restart, RetentionPurged),
	table.Go(RetentionPurged, RetentionOnH9RepositoryRemoved, RetentionPurged),
)
