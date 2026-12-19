package trash

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine trash-purge (DESIGN 5.3): the cells of
// migration/design/machines/trash-purge.md, checked cell by cell by tabletest.Conform.
//
// It is one purge call; its loop is trash/ops.Purge, the table is declared here (DESIGN 5.3).

// PurgeState is a state of trash-purge; its text is the row label of the machine file.
type PurgeState string

// PurgeEvent is an event of trash-purge; its text is the column of the machine file.
type PurgeEvent string

// States of trash-purge.
const (
	PurgeTrashedIntact        PurgeState = "trashed_intact"
	PurgeUnlinkedPendingPurge PurgeState = "unlinked_pending_purge"
	PurgeMissingEntry         PurgeState = "missing_entry"
	PurgePurged               PurgeState = "purged"
)

// Events of trash-purge.
const (
	PurgeOnP1ExpireSelects            PurgeEvent = "P1 expire_selects"
	PurgeOnP2DeletePermanentlySelects PurgeEvent = "P2 delete_permanently_selects"
	PurgeOnP3EmptyTrashSelects        PurgeEvent = "P3 empty_trash_selects"
	PurgeOnP4RemoveMissingSelects     PurgeEvent = "P4 remove_missing_selects"
	PurgeOnP5UnlinkOk                 PurgeEvent = "P5 unlink_ok"
	PurgeOnP6UnlinkError              PurgeEvent = "P6 unlink_error"
	PurgeOnP7PurgeCommit              PurgeEvent = "P7 purge_commit"
	PurgeOnP8PurgeCommitError         PurgeEvent = "P8 purge_commit_error"
	PurgeOnP9CrashOrRestart           PurgeEvent = "P9 crash_or_restart"
	PurgeOnP10ClaimConflict           PurgeEvent = "P10 claim_conflict"
	PurgeOnP11RepositoryUnavailable   PurgeEvent = "P11 repository_unavailable"
	PurgeOnP12EntryChangedBeforeClaim PurgeEvent = "P12 entry_changed_before_claim"
)

var purgeStates = []PurgeState{PurgeTrashedIntact, PurgeUnlinkedPendingPurge, PurgeMissingEntry, PurgePurged}
var purgeEvents = []PurgeEvent{PurgeOnP1ExpireSelects, PurgeOnP2DeletePermanentlySelects, PurgeOnP3EmptyTrashSelects, PurgeOnP4RemoveMissingSelects, PurgeOnP5UnlinkOk, PurgeOnP6UnlinkError, PurgeOnP7PurgeCommit, PurgeOnP8PurgeCommitError, PurgeOnP9CrashOrRestart, PurgeOnP10ClaimConflict, PurgeOnP11RepositoryUnavailable, PurgeOnP12EntryChangedBeforeClaim}

// PurgeTable is migration/design/machines/trash-purge.md.
var PurgeTable = table.New("trash-purge", purgeStates, purgeEvents,
	// trashed_intact
	table.Go(PurgeTrashedIntact, PurgeOnP1ExpireSelects, PurgeTrashedIntact),
	table.Go(PurgeTrashedIntact, PurgeOnP2DeletePermanentlySelects, PurgeTrashedIntact),
	table.Go(PurgeTrashedIntact, PurgeOnP3EmptyTrashSelects, PurgeTrashedIntact),
	table.Refuse[PurgeState, PurgeEvent](PurgeTrashedIntact, PurgeOnP4RemoveMissingSelects, "lists state = 'missing' only"),
	table.Go(PurgeTrashedIntact, PurgeOnP5UnlinkOk, PurgeUnlinkedPendingPurge),
	table.Go(PurgeTrashedIntact, PurgeOnP6UnlinkError, PurgeTrashedIntact, PurgeUnlinkedPendingPurge),
	// unlinked_pending_purge
	table.Go(PurgeUnlinkedPendingPurge, PurgeOnP1ExpireSelects, PurgeUnlinkedPendingPurge),
	table.Go(PurgeUnlinkedPendingPurge, PurgeOnP2DeletePermanentlySelects, PurgeUnlinkedPendingPurge),
	table.Go(PurgeUnlinkedPendingPurge, PurgeOnP3EmptyTrashSelects, PurgeUnlinkedPendingPurge),
	table.Refuse[PurgeState, PurgeEvent](PurgeUnlinkedPendingPurge, PurgeOnP4RemoveMissingSelects, "lists state = 'missing' only"),
	table.Go(PurgeUnlinkedPendingPurge, PurgeOnP5UnlinkOk, PurgeUnlinkedPendingPurge),
	table.Go(PurgeUnlinkedPendingPurge, PurgeOnP6UnlinkError, PurgeUnlinkedPendingPurge),
	// missing_entry
	table.Refuse[PurgeState, PurgeEvent](PurgeMissingEntry, PurgeOnP1ExpireSelects, "lists state = 'trashed' only"),
	table.Refuse[PurgeState, PurgeEvent](PurgeMissingEntry, PurgeOnP2DeletePermanentlySelects, "lists trashed only"),
	table.Refuse[PurgeState, PurgeEvent](PurgeMissingEntry, PurgeOnP3EmptyTrashSelects, "lists trashed only"),
	table.Go(PurgeMissingEntry, PurgeOnP4RemoveMissingSelects, PurgeMissingEntry),
	table.Refuse[PurgeState, PurgeEvent](PurgeMissingEntry, PurgeOnP5UnlinkOk, "no disk step: 'The files are already gone, so no file is touched'"),
	table.Refuse[PurgeState, PurgeEvent](PurgeMissingEntry, PurgeOnP6UnlinkError, "no disk step"),
	// purged
	table.Refuse[PurgeState, PurgeEvent](PurgePurged, PurgeOnP1ExpireSelects, "no row"),
	table.Refuse[PurgeState, PurgeEvent](PurgePurged, PurgeOnP2DeletePermanentlySelects, "no trashed entries: not_trashed"),
	table.Go(PurgePurged, PurgeOnP3EmptyTrashSelects, PurgePurged),
	table.Go(PurgePurged, PurgeOnP4RemoveMissingSelects, PurgePurged),
	table.Refuse[PurgeState, PurgeEvent](PurgePurged, PurgeOnP5UnlinkOk, "no row"),
	table.Refuse[PurgeState, PurgeEvent](PurgePurged, PurgeOnP6UnlinkError, "no row"),
	// trashed_intact
	table.Refuse[PurgeState, PurgeEvent](PurgeTrashedIntact, PurgeOnP7PurgeCommit, "this entry's unlink did not complete: the purge transaction of the ..."),
	table.Refuse[PurgeState, PurgeEvent](PurgeTrashedIntact, PurgeOnP8PurgeCommitError, "not reached"),
	table.Go(PurgeTrashedIntact, PurgeOnP9CrashOrRestart, PurgeTrashedIntact),
	table.Go(PurgeTrashedIntact, PurgeOnP10ClaimConflict, PurgeTrashedIntact),
	table.Go(PurgeTrashedIntact, PurgeOnP11RepositoryUnavailable, PurgeTrashedIntact),
	table.Refuse[PurgeState, PurgeEvent](PurgeTrashedIntact, PurgeOnP12EntryChangedBeforeClaim, "current.State != scan.StateTrashed or current.Revision != entry.Rev..."),
	// unlinked_pending_purge
	table.Go(PurgeUnlinkedPendingPurge, PurgeOnP7PurgeCommit, PurgePurged).OrRefuse("journal-running"),
	table.Go(PurgeUnlinkedPendingPurge, PurgeOnP8PurgeCommitError, PurgeUnlinkedPendingPurge),
	table.Go(PurgeUnlinkedPendingPurge, PurgeOnP9CrashOrRestart, PurgeUnlinkedPendingPurge),
	table.Go(PurgeUnlinkedPendingPurge, PurgeOnP10ClaimConflict, PurgeUnlinkedPendingPurge),
	table.Go(PurgeUnlinkedPendingPurge, PurgeOnP11RepositoryUnavailable, PurgeUnlinkedPendingPurge),
	table.Refuse[PurgeState, PurgeEvent](PurgeUnlinkedPendingPurge, PurgeOnP12EntryChangedBeforeClaim, "same guard"),
	// missing_entry
	table.Go(PurgeMissingEntry, PurgeOnP7PurgeCommit, PurgePurged).OrRefuse("journal-running"),
	table.Go(PurgeMissingEntry, PurgeOnP8PurgeCommitError, PurgeMissingEntry),
	table.Go(PurgeMissingEntry, PurgeOnP9CrashOrRestart, PurgeMissingEntry),
	table.Refuse[PurgeState, PurgeEvent](PurgeMissingEntry, PurgeOnP10ClaimConflict, "remove-missing claims nothing"),
	table.Refuse[PurgeState, PurgeEvent](PurgeMissingEntry, PurgeOnP11RepositoryUnavailable, "no disk step; works against an offline repository"),
	table.Refuse[PurgeState, PurgeEvent](PurgeMissingEntry, PurgeOnP12EntryChangedBeforeClaim, "entry-changed"),
	// purged
	table.Refuse[PurgeState, PurgeEvent](PurgePurged, PurgeOnP7PurgeCommit, "no row; DELETE ... WHERE entry_id IN (...) matches nothing"),
	table.Refuse[PurgeState, PurgeEvent](PurgePurged, PurgeOnP8PurgeCommitError, "no row"),
	table.Go(PurgePurged, PurgeOnP9CrashOrRestart, PurgePurged),
	table.Refuse[PurgeState, PurgeEvent](PurgePurged, PurgeOnP10ClaimConflict, "no row"),
	table.Refuse[PurgeState, PurgeEvent](PurgePurged, PurgeOnP11RepositoryUnavailable, "no row"),
	table.Refuse[PurgeState, PurgeEvent](PurgePurged, PurgeOnP12EntryChangedBeforeClaim, "no row"),
)
