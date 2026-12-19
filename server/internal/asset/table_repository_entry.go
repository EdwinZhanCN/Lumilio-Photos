package asset

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine repository-entry (DESIGN 5.3): the cells of
// migration/design/machines/repository-entry.md, checked cell by cell by tabletest.Conform.

// EntryState is a state of repository-entry; its text is the row label of the machine file.
type EntryState string

// EntryEvent is an event of repository-entry; its text is the column of the machine file.
type EntryEvent string

// States of repository-entry.
const (
	EntryNone        EntryState = "(none)"
	EntryPendingHash EntryState = "pending_hash"
	EntryPresent     EntryState = "present"
	EntryMissing     EntryState = "missing"
	EntryUnsupported EntryState = "unsupported"
	EntryTrashed     EntryState = "trashed"
	EntryGone        EntryState = "(gone)"
)

// Events of repository-entry.
const (
	EntryOnA1FileAppeared               EntryEvent = "A1 file_appeared"
	EntryOnA2TupleChanged               EntryEvent = "A2 tuple_changed"
	EntryOnA3Unchanged                  EntryEvent = "A3 unchanged"
	EntryOnA4aFileReturnedUnchanged     EntryEvent = "A4a file_returned_unchanged"
	EntryOnA4bFileReturnedChanged       EntryEvent = "A4b file_returned_changed"
	EntryOnA5Settling                   EntryEvent = "A5 settling"
	EntryOnA6VanishedSoleCopy           EntryEvent = "A6 vanished_sole_copy"
	EntryOnA7VanishedDropped            EntryEvent = "A7 vanished_dropped"
	EntryOnA8KindChanged                EntryEvent = "A8 kind_changed"
	EntryOnB1HashBound                  EntryEvent = "B1 hash_bound"
	EntryOnB2HashUnsupported            EntryEvent = "B2 hash_unsupported"
	EntryOnB3HashDeferredOrStale        EntryEvent = "B3 hash_deferred_or_stale"
	EntryOnB4KnownContentBind           EntryEvent = "B4 known_content_bind"
	EntryOnB5AssetGainsPresentEntry     EntryEvent = "B5 asset_gains_present_entry"
	EntryOnB6ContentReplacedKeepMissing EntryEvent = "B6 content_replaced_keep_missing"
	EntryOnB7AncestorDirectoryEnsured   EntryEvent = "B7 ancestor_directory_ensured"
	EntryOnC1TrashCommit                EntryEvent = "C1 trash_commit"
	EntryOnC2RestoreCommit              EntryEvent = "C2 restore_commit"
	EntryOnC3RestorePathTaken           EntryEvent = "C3 restore_path_taken"
	EntryOnC4AdoptInsert                EntryEvent = "C4 adopt_insert"
	EntryOnC5AdoptSupersedesMissing     EntryEvent = "C5 adopt_supersedes_missing"
	EntryOnC6HoldRelease                EntryEvent = "C6 hold_release"
	EntryOnC7RestoreSupersedesUnbound   EntryEvent = "C7 restore_supersedes_unbound"
	EntryOnD1PurgeEntry                 EntryEvent = "D1 purge_entry"
	EntryOnD2PurgeRepository            EntryEvent = "D2 purge_repository"
	EntryOnD3RekeyOrRelocate            EntryEvent = "D3 rekey_or_relocate"
	EntryOnD4Interruption               EntryEvent = "D4 interruption"
)

// RefuseLivePathTaken is the reason of the refusal the unique live path
// (repository_entries_one_live_path) makes in the cells of a write that makes
// a row pending_hash or present: (none) x A1, unsupported x A2, missing x A4a
// and missing x A4b (amendment 527).
const RefuseLivePathTaken = "live path taken: a pending_hash or present row holds the path key"

var entryTableStates = []EntryState{EntryNone, EntryPendingHash, EntryPresent, EntryMissing, EntryUnsupported, EntryTrashed, EntryGone}
var entryTableEvents = []EntryEvent{EntryOnA1FileAppeared, EntryOnA2TupleChanged, EntryOnA3Unchanged, EntryOnA4aFileReturnedUnchanged, EntryOnA4bFileReturnedChanged, EntryOnA5Settling, EntryOnA6VanishedSoleCopy, EntryOnA7VanishedDropped, EntryOnA8KindChanged, EntryOnB1HashBound, EntryOnB2HashUnsupported, EntryOnB3HashDeferredOrStale, EntryOnB4KnownContentBind, EntryOnB5AssetGainsPresentEntry, EntryOnB6ContentReplacedKeepMissing, EntryOnB7AncestorDirectoryEnsured, EntryOnC1TrashCommit, EntryOnC2RestoreCommit, EntryOnC3RestorePathTaken, EntryOnC4AdoptInsert, EntryOnC5AdoptSupersedesMissing, EntryOnC6HoldRelease, EntryOnC7RestoreSupersedesUnbound, EntryOnD1PurgeEntry, EntryOnD2PurgeRepository, EntryOnD3RekeyOrRelocate, EntryOnD4Interruption}

// EntryTable is migration/design/machines/repository-entry.md.
var EntryTable = table.New("repository-entry", entryTableStates, entryTableEvents,
	// (none)
	table.Go(EntryNone, EntryOnA1FileAppeared, EntryPendingHash, EntryPresent).OrRefuse(RefuseLivePathTaken+", repository_entries_one_live_path"),
	table.Refuse[EntryState, EntryEvent](EntryNone, EntryOnA2TupleChanged, "needs a live row; branch `live[key]`"),
	table.Refuse[EntryState, EntryEvent](EntryNone, EntryOnA3Unchanged, "same"),
	table.Refuse[EntryState, EntryEvent](EntryNone, EntryOnA4aFileReturnedUnchanged, "needs a missing row"),
	table.Refuse[EntryState, EntryEvent](EntryNone, EntryOnA4bFileReturnedChanged, "same"),
	// pending_hash
	table.Go(EntryPendingHash, EntryOnA1FileAppeared, EntryPendingHash),
	table.Go(EntryPendingHash, EntryOnA2TupleChanged, EntryPendingHash),
	table.Go(EntryPendingHash, EntryOnA3Unchanged, EntryPendingHash),
	table.Refuse[EntryState, EntryEvent](EntryPendingHash, EntryOnA4aFileReturnedUnchanged, "row is live, not in `missing` map"),
	table.Refuse[EntryState, EntryEvent](EntryPendingHash, EntryOnA4bFileReturnedChanged, "same"),
	// present
	table.Go(EntryPresent, EntryOnA1FileAppeared, EntryPresent),
	table.Go(EntryPresent, EntryOnA2TupleChanged, EntryPendingHash, EntryPresent),
	table.Go(EntryPresent, EntryOnA3Unchanged, EntryPresent),
	table.Refuse[EntryState, EntryEvent](EntryPresent, EntryOnA4aFileReturnedUnchanged, "same"),
	table.Refuse[EntryState, EntryEvent](EntryPresent, EntryOnA4bFileReturnedChanged, "same"),
	// missing
	table.Go(EntryMissing, EntryOnA1FileAppeared, EntryMissing),
	table.Refuse[EntryState, EntryEvent](EntryMissing, EntryOnA2TupleChanged, "missing rows are not in `live`"),
	table.Refuse[EntryState, EntryEvent](EntryMissing, EntryOnA3Unchanged, "same"),
	table.Go(EntryMissing, EntryOnA4aFileReturnedUnchanged, EntryPresent).OrRefuse(RefuseLivePathTaken),
	table.Go(EntryMissing, EntryOnA4bFileReturnedChanged, EntryPendingHash).OrRefuse(RefuseLivePathTaken),
	// unsupported
	table.Go(EntryUnsupported, EntryOnA1FileAppeared, EntryUnsupported),
	table.Go(EntryUnsupported, EntryOnA2TupleChanged, EntryPendingHash).OrRefuse(RefuseLivePathTaken),
	table.Go(EntryUnsupported, EntryOnA3Unchanged, EntryUnsupported),
	table.Refuse[EntryState, EntryEvent](EntryUnsupported, EntryOnA4aFileReturnedUnchanged, "row is live"),
	table.Refuse[EntryState, EntryEvent](EntryUnsupported, EntryOnA4bFileReturnedChanged, "same"),
	// trashed
	table.Go(EntryTrashed, EntryOnA1FileAppeared, EntryTrashed),
	table.Refuse[EntryState, EntryEvent](EntryTrashed, EntryOnA2TupleChanged, "not listed"),
	table.Refuse[EntryState, EntryEvent](EntryTrashed, EntryOnA3Unchanged, "not listed"),
	table.Refuse[EntryState, EntryEvent](EntryTrashed, EntryOnA4aFileReturnedUnchanged, "not listed"),
	table.Refuse[EntryState, EntryEvent](EntryTrashed, EntryOnA4bFileReturnedChanged, "not listed"),
	// (gone)
	table.Refuse[EntryState, EntryEvent](EntryGone, EntryOnA1FileAppeared, "no row; a new row is a (none) transition"),
	table.Refuse[EntryState, EntryEvent](EntryGone, EntryOnA2TupleChanged, "no row"),
	table.Refuse[EntryState, EntryEvent](EntryGone, EntryOnA3Unchanged, "no row"),
	table.Refuse[EntryState, EntryEvent](EntryGone, EntryOnA4aFileReturnedUnchanged, "no row"),
	table.Refuse[EntryState, EntryEvent](EntryGone, EntryOnA4bFileReturnedChanged, "no row"),
	// (none)
	table.Go(EntryNone, EntryOnA5Settling, EntryNone),
	table.Refuse[EntryState, EntryEvent](EntryNone, EntryOnA6VanishedSoleCopy, "no row"),
	table.Refuse[EntryState, EntryEvent](EntryNone, EntryOnA7VanishedDropped, "no row"),
	table.Refuse[EntryState, EntryEvent](EntryNone, EntryOnA8KindChanged, "no row"),
	// pending_hash
	table.Go(EntryPendingHash, EntryOnA5Settling, EntryPendingHash),
	table.Go(EntryPendingHash, EntryOnA6VanishedSoleCopy, EntryMissing, EntryPendingHash),
	table.Go(EntryPendingHash, EntryOnA7VanishedDropped, EntryGone, EntryPendingHash),
	table.Go(EntryPendingHash, EntryOnA8KindChanged, EntryGone, EntryMissing, EntryPendingHash),
	// present
	table.Go(EntryPresent, EntryOnA5Settling, EntryPresent),
	table.Go(EntryPresent, EntryOnA6VanishedSoleCopy, EntryMissing, EntryPresent),
	table.Go(EntryPresent, EntryOnA7VanishedDropped, EntryGone, EntryPresent),
	table.Go(EntryPresent, EntryOnA8KindChanged, EntryGone, EntryMissing, EntryPresent),
	// missing
	table.Go(EntryMissing, EntryOnA5Settling, EntryMissing),
	table.Refuse[EntryState, EntryEvent](EntryMissing, EntryOnA6VanishedSoleCopy, "missing rows are not scanned for absence"),
	table.Refuse[EntryState, EntryEvent](EntryMissing, EntryOnA7VanishedDropped, "same"),
	table.Go(EntryMissing, EntryOnA8KindChanged, EntryMissing),
	// unsupported
	table.Go(EntryUnsupported, EntryOnA5Settling, EntryUnsupported),
	table.Go(EntryUnsupported, EntryOnA6VanishedSoleCopy, EntryMissing),
	table.Go(EntryUnsupported, EntryOnA7VanishedDropped, EntryGone),
	table.Go(EntryUnsupported, EntryOnA8KindChanged, EntryGone, EntryMissing),
	// trashed
	table.Refuse[EntryState, EntryEvent](EntryTrashed, EntryOnA5Settling, "not listed"),
	table.Refuse[EntryState, EntryEvent](EntryTrashed, EntryOnA6VanishedSoleCopy, "not listed; sweeps list only pending_hash/present/unsupported"),
	table.Refuse[EntryState, EntryEvent](EntryTrashed, EntryOnA7VanishedDropped, "same"),
	table.Refuse[EntryState, EntryEvent](EntryTrashed, EntryOnA8KindChanged, "not listed"),
	// (gone)
	table.Refuse[EntryState, EntryEvent](EntryGone, EntryOnA5Settling, "no row"),
	table.Refuse[EntryState, EntryEvent](EntryGone, EntryOnA6VanishedSoleCopy, "no row"),
	table.Refuse[EntryState, EntryEvent](EntryGone, EntryOnA7VanishedDropped, "no row"),
	table.Refuse[EntryState, EntryEvent](EntryGone, EntryOnA8KindChanged, "no row"),
	// (none)
	table.Refuse[EntryState, EntryEvent](EntryNone, EntryOnB1HashBound, "no row; WHERE entry_id"),
	table.Refuse[EntryState, EntryEvent](EntryNone, EntryOnB2HashUnsupported, "no row"),
	table.Refuse[EntryState, EntryEvent](EntryNone, EntryOnB3HashDeferredOrStale, "no row"),
	table.Go(EntryNone, EntryOnB4KnownContentBind, EntryPresent),
	table.Refuse[EntryState, EntryEvent](EntryNone, EntryOnB5AssetGainsPresentEntry, "no row"),
	table.Go(EntryNone, EntryOnB6ContentReplacedKeepMissing, EntryMissing),
	table.Go(EntryNone, EntryOnB7AncestorDirectoryEnsured, EntryPresent),
	// pending_hash
	table.Go(EntryPendingHash, EntryOnB1HashBound, EntryPresent),
	table.Go(EntryPendingHash, EntryOnB2HashUnsupported, EntryUnsupported),
	table.Go(EntryPendingHash, EntryOnB3HashDeferredOrStale, EntryPendingHash),
	table.Go(EntryPendingHash, EntryOnB4KnownContentBind, EntryPresent),
	table.Refuse[EntryState, EntryEvent](EntryPendingHash, EntryOnB5AssetGainsPresentEntry, "WHERE state='missing'"),
	table.Refuse[EntryState, EntryEvent](EntryPendingHash, EntryOnB6ContentReplacedKeepMissing, "insert-only; creates a new row, never changes an existing one"),
	table.Go(EntryPendingHash, EntryOnB7AncestorDirectoryEnsured, EntryPendingHash),
	// present
	table.Refuse[EntryState, EntryEvent](EntryPresent, EntryOnB1HashBound, "WHERE state='pending_hash'; errStale"),
	table.Refuse[EntryState, EntryEvent](EntryPresent, EntryOnB2HashUnsupported, "the pass lists only pending rows; revision CAS"),
	table.Refuse[EntryState, EntryEvent](EntryPresent, EntryOnB3HashDeferredOrStale, "not a pending row"),
	table.Go(EntryPresent, EntryOnB4KnownContentBind, EntryPresent),
	table.Refuse[EntryState, EntryEvent](EntryPresent, EntryOnB5AssetGainsPresentEntry, "WHERE state='missing'"),
	table.Refuse[EntryState, EntryEvent](EntryPresent, EntryOnB6ContentReplacedKeepMissing, "insert-only"),
	table.Go(EntryPresent, EntryOnB7AncestorDirectoryEnsured, EntryPresent),
	// missing
	table.Refuse[EntryState, EntryEvent](EntryMissing, EntryOnB1HashBound, "state not pending_hash"),
	table.Refuse[EntryState, EntryEvent](EntryMissing, EntryOnB2HashUnsupported, "not listed"),
	table.Refuse[EntryState, EntryEvent](EntryMissing, EntryOnB3HashDeferredOrStale, "not listed"),
	table.Go(EntryMissing, EntryOnB4KnownContentBind, EntryMissing),
	table.Go(EntryMissing, EntryOnB5AssetGainsPresentEntry, EntryGone),
	table.Refuse[EntryState, EntryEvent](EntryMissing, EntryOnB6ContentReplacedKeepMissing, "insert-only"),
	table.Go(EntryMissing, EntryOnB7AncestorDirectoryEnsured, EntryMissing),
	// unsupported
	table.Refuse[EntryState, EntryEvent](EntryUnsupported, EntryOnB1HashBound, "state not pending_hash"),
	table.Refuse[EntryState, EntryEvent](EntryUnsupported, EntryOnB2HashUnsupported, "not listed"),
	table.Refuse[EntryState, EntryEvent](EntryUnsupported, EntryOnB3HashDeferredOrStale, "not listed"),
	table.Go(EntryUnsupported, EntryOnB4KnownContentBind, EntryUnsupported),
	table.Refuse[EntryState, EntryEvent](EntryUnsupported, EntryOnB5AssetGainsPresentEntry, "WHERE state='missing'"),
	table.Refuse[EntryState, EntryEvent](EntryUnsupported, EntryOnB6ContentReplacedKeepMissing, "insert-only"),
	table.Go(EntryUnsupported, EntryOnB7AncestorDirectoryEnsured, EntryUnsupported),
	// trashed
	table.Refuse[EntryState, EntryEvent](EntryTrashed, EntryOnB1HashBound, "state not pending_hash"),
	table.Refuse[EntryState, EntryEvent](EntryTrashed, EntryOnB2HashUnsupported, "not listed"),
	table.Refuse[EntryState, EntryEvent](EntryTrashed, EntryOnB3HashDeferredOrStale, "not listed"),
	table.Go(EntryTrashed, EntryOnB4KnownContentBind, EntryTrashed),
	table.Refuse[EntryState, EntryEvent](EntryTrashed, EntryOnB5AssetGainsPresentEntry, "WHERE state='missing'"),
	table.Refuse[EntryState, EntryEvent](EntryTrashed, EntryOnB6ContentReplacedKeepMissing, "insert-only"),
	table.Go(EntryTrashed, EntryOnB7AncestorDirectoryEnsured, EntryTrashed),
	// (gone)
	table.Refuse[EntryState, EntryEvent](EntryGone, EntryOnB1HashBound, "no row"),
	table.Refuse[EntryState, EntryEvent](EntryGone, EntryOnB2HashUnsupported, "no row"),
	table.Refuse[EntryState, EntryEvent](EntryGone, EntryOnB3HashDeferredOrStale, "no row"),
	table.Refuse[EntryState, EntryEvent](EntryGone, EntryOnB4KnownContentBind, "no row; a new row is a (none) transition"),
	table.Refuse[EntryState, EntryEvent](EntryGone, EntryOnB5AssetGainsPresentEntry, "no row"),
	table.Refuse[EntryState, EntryEvent](EntryGone, EntryOnB6ContentReplacedKeepMissing, "insert-only"),
	table.Refuse[EntryState, EntryEvent](EntryGone, EntryOnB7AncestorDirectoryEnsured, "no row; a new row is a (none) transition"),
	// (none)
	table.Go(EntryNone, EntryOnC1TrashCommit, EntryTrashed, EntryNone),
	table.Refuse[EntryState, EntryEvent](EntryNone, EntryOnC2RestoreCommit, "WHERE state='trashed' matches nothing"),
	table.Refuse[EntryState, EntryEvent](EntryNone, EntryOnC3RestorePathTaken, "no row"),
	table.Go(EntryNone, EntryOnC4AdoptInsert, EntryTrashed).OrRefuse("journal-running"),
	table.Refuse[EntryState, EntryEvent](EntryNone, EntryOnC5AdoptSupersedesMissing, "no row"),
	table.Refuse[EntryState, EntryEvent](EntryNone, EntryOnC6HoldRelease, "no row"),
	table.Refuse[EntryState, EntryEvent](EntryNone, EntryOnC7RestoreSupersedesUnbound, "no row"),
	// pending_hash
	table.Refuse[EntryState, EntryEvent](EntryPendingHash, EntryOnC1TrashCommit, "UPDATE guard `state IN ('present','missing')`; the fallback then INSERTs a second, trashed row, only"),
	table.Refuse[EntryState, EntryEvent](EntryPendingHash, EntryOnC2RestoreCommit, "state not trashed"),
	table.Refuse[EntryState, EntryEvent](EntryPendingHash, EntryOnC3RestorePathTaken, "state not trashed"),
	table.Refuse[EntryState, EntryEvent](EntryPendingHash, EntryOnC4AdoptInsert, "insert-only; creates a new row"),
	table.Refuse[EntryState, EntryEvent](EntryPendingHash, EntryOnC5AdoptSupersedesMissing, "WHERE state='missing'"),
	table.Refuse[EntryState, EntryEvent](EntryPendingHash, EntryOnC6HoldRelease, "WHERE state='trashed'"),
	table.Go(EntryPendingHash, EntryOnC7RestoreSupersedesUnbound, EntryGone),
	// present
	table.Go(EntryPresent, EntryOnC1TrashCommit, EntryTrashed, EntryPresent),
	table.Refuse[EntryState, EntryEvent](EntryPresent, EntryOnC2RestoreCommit, "state not trashed"),
	table.Refuse[EntryState, EntryEvent](EntryPresent, EntryOnC3RestorePathTaken, "state not trashed"),
	table.Refuse[EntryState, EntryEvent](EntryPresent, EntryOnC4AdoptInsert, "insert-only"),
	table.Refuse[EntryState, EntryEvent](EntryPresent, EntryOnC5AdoptSupersedesMissing, "WHERE state='missing'"),
	table.Refuse[EntryState, EntryEvent](EntryPresent, EntryOnC6HoldRelease, "WHERE state='trashed'"),
	table.Refuse[EntryState, EntryEvent](EntryPresent, EntryOnC7RestoreSupersedesUnbound, "a present file row is bound: C3; a directory at the path fails the move before any commit"),
	// missing
	table.Go(EntryMissing, EntryOnC1TrashCommit, EntryTrashed, EntryMissing),
	table.Refuse[EntryState, EntryEvent](EntryMissing, EntryOnC2RestoreCommit, "state not trashed"),
	table.Refuse[EntryState, EntryEvent](EntryMissing, EntryOnC3RestorePathTaken, "state not trashed"),
	table.Refuse[EntryState, EntryEvent](EntryMissing, EntryOnC4AdoptInsert, "insert-only"),
	table.Go(EntryMissing, EntryOnC5AdoptSupersedesMissing, EntryGone),
	table.Refuse[EntryState, EntryEvent](EntryMissing, EntryOnC6HoldRelease, "WHERE state='trashed'"),
	table.Refuse[EntryState, EntryEvent](EntryMissing, EntryOnC7RestoreSupersedesUnbound, "not live"),
	// unsupported
	table.Refuse[EntryState, EntryEvent](EntryUnsupported, EntryOnC1TrashCommit, "UPDATE guard excludes it; fallback inserts a second trashed row, only when no row has the move's tra"),
	table.Refuse[EntryState, EntryEvent](EntryUnsupported, EntryOnC2RestoreCommit, "state not trashed"),
	table.Refuse[EntryState, EntryEvent](EntryUnsupported, EntryOnC3RestorePathTaken, "state not trashed"),
	table.Refuse[EntryState, EntryEvent](EntryUnsupported, EntryOnC4AdoptInsert, "insert-only"),
	table.Refuse[EntryState, EntryEvent](EntryUnsupported, EntryOnC5AdoptSupersedesMissing, "WHERE state='missing'"),
	table.Refuse[EntryState, EntryEvent](EntryUnsupported, EntryOnC6HoldRelease, "WHERE state='trashed'"),
	table.Go(EntryUnsupported, EntryOnC7RestoreSupersedesUnbound, EntryGone),
	// trashed
	table.Go(EntryTrashed, EntryOnC1TrashCommit, EntryTrashed),
	table.Go(EntryTrashed, EntryOnC2RestoreCommit, EntryPresent, EntryPendingHash),
	table.Go(EntryTrashed, EntryOnC3RestorePathTaken, EntryGone, EntryTrashed),
	table.Refuse[EntryState, EntryEvent](EntryTrashed, EntryOnC4AdoptInsert, "insert-only; a known `trash_id` is skipped"),
	table.Refuse[EntryState, EntryEvent](EntryTrashed, EntryOnC5AdoptSupersedesMissing, "WHERE state='missing'"),
	table.Go(EntryTrashed, EntryOnC6HoldRelease, EntryTrashed),
	table.Refuse[EntryState, EntryEvent](EntryTrashed, EntryOnC7RestoreSupersedesUnbound, "not live; the restore commit's own row takes C2"),
	// (gone)
	table.Refuse[EntryState, EntryEvent](EntryGone, EntryOnC1TrashCommit, "no row; a new row is a (none) transition"),
	table.Refuse[EntryState, EntryEvent](EntryGone, EntryOnC2RestoreCommit, "no row"),
	table.Refuse[EntryState, EntryEvent](EntryGone, EntryOnC3RestorePathTaken, "no row"),
	table.Refuse[EntryState, EntryEvent](EntryGone, EntryOnC4AdoptInsert, "no row"),
	table.Refuse[EntryState, EntryEvent](EntryGone, EntryOnC5AdoptSupersedesMissing, "no row"),
	table.Refuse[EntryState, EntryEvent](EntryGone, EntryOnC6HoldRelease, "no row"),
	table.Refuse[EntryState, EntryEvent](EntryGone, EntryOnC7RestoreSupersedesUnbound, "no row"),
	// (none)
	table.Refuse[EntryState, EntryEvent](EntryNone, EntryOnD1PurgeEntry, "no row; `DELETE ... WHERE entry_id IN (...)` matches nothing"),
	table.Refuse[EntryState, EntryEvent](EntryNone, EntryOnD2PurgeRepository, "no row"),
	table.Refuse[EntryState, EntryEvent](EntryNone, EntryOnD3RekeyOrRelocate, "no row"),
	table.Go(EntryNone, EntryOnD4Interruption, EntryNone),
	// pending_hash
	table.Refuse[EntryState, EntryEvent](EntryPendingHash, EntryOnD1PurgeEntry, "no purge action selects pending_hash rows: expiry and empty list `state='trashed'`, remove-missing l"),
	table.Go(EntryPendingHash, EntryOnD2PurgeRepository, EntryGone),
	table.Go(EntryPendingHash, EntryOnD3RekeyOrRelocate, EntryPendingHash),
	table.Go(EntryPendingHash, EntryOnD4Interruption, EntryPendingHash),
	// present
	table.Refuse[EntryState, EntryEvent](EntryPresent, EntryOnD1PurgeEntry, "same: no purge action selects present rows"),
	table.Go(EntryPresent, EntryOnD2PurgeRepository, EntryGone),
	table.Go(EntryPresent, EntryOnD3RekeyOrRelocate, EntryPresent),
	table.Go(EntryPresent, EntryOnD4Interruption, EntryPresent),
	// missing
	table.Go(EntryMissing, EntryOnD1PurgeEntry, EntryGone),
	table.Go(EntryMissing, EntryOnD2PurgeRepository, EntryGone),
	table.Go(EntryMissing, EntryOnD3RekeyOrRelocate, EntryMissing),
	table.Go(EntryMissing, EntryOnD4Interruption, EntryMissing),
	// unsupported
	table.Refuse[EntryState, EntryEvent](EntryUnsupported, EntryOnD1PurgeEntry, "no purge action selects unsupported rows"),
	table.Go(EntryUnsupported, EntryOnD2PurgeRepository, EntryGone),
	table.Go(EntryUnsupported, EntryOnD3RekeyOrRelocate, EntryUnsupported),
	table.Go(EntryUnsupported, EntryOnD4Interruption, EntryUnsupported),
	// trashed
	table.Go(EntryTrashed, EntryOnD1PurgeEntry, EntryGone),
	table.Go(EntryTrashed, EntryOnD2PurgeRepository, EntryGone),
	table.Go(EntryTrashed, EntryOnD3RekeyOrRelocate, EntryTrashed),
	table.Go(EntryTrashed, EntryOnD4Interruption, EntryTrashed),
	// (gone)
	table.Refuse[EntryState, EntryEvent](EntryGone, EntryOnD1PurgeEntry, "no row"),
	table.Refuse[EntryState, EntryEvent](EntryGone, EntryOnD2PurgeRepository, "no row"),
	table.Refuse[EntryState, EntryEvent](EntryGone, EntryOnD3RekeyOrRelocate, "no row"),
	table.Refuse[EntryState, EntryEvent](EntryGone, EntryOnD4Interruption, "no row"),
)
