package sidecar

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine asset-sidecar-entry (DESIGN 5.3): the cells of
// migration/design/machines/asset-sidecar-entry.md, checked cell by cell by tabletest.Conform.

// EntryState is a state of asset-sidecar-entry; its text is the row label of the machine file.
type EntryState string

// EntryEvent is an event of asset-sidecar-entry; its text is the column of the machine file.
type EntryEvent string

// States of asset-sidecar-entry.
const (
	EntryAbsent             EntryState = "(none)"
	EntryCurrent            EntryState = "current"
	EntryStale              EntryState = "stale"
	EntrySkippedNameTooLong EntryState = "skipped_name_too_long"
	EntrySkippedObstructed  EntryState = "skipped_obstructed"
)

// Events of asset-sidecar-entry.
const (
	EntryE1RecordedOk                  EntryEvent = "E1 recorded_ok"
	EntryE2RecordedSkip                EntryEvent = "E2 recorded_skip"
	EntryE3OutboxRevisionBumped        EntryEvent = "E3 outbox_revision_bumped"
	EntryE4EntryPathChanged            EntryEvent = "E4 entry_path_changed"
	EntryE5EntryReboundToUnqueuedAsset EntryEvent = "E5 entry_rebound_to_unqueued_asset"
	EntryE6EntryOrAssetDeleted         EntryEvent = "E6 entry_or_asset_deleted"
	EntryE7OlderRevisionRecord         EntryEvent = "E7 older_revision_record"
)

var entryStates = []EntryState{EntryAbsent, EntryCurrent, EntryStale, EntrySkippedNameTooLong, EntrySkippedObstructed}
var entryEvents = []EntryEvent{EntryE1RecordedOk, EntryE2RecordedSkip, EntryE3OutboxRevisionBumped, EntryE4EntryPathChanged, EntryE5EntryReboundToUnqueuedAsset, EntryE6EntryOrAssetDeleted, EntryE7OlderRevisionRecord}

// EntryTable is migration/design/machines/asset-sidecar-entry.md.
var EntryTable = table.New("asset-sidecar-entry", entryStates, entryEvents,
	// (none)
	table.Go(EntryAbsent, EntryE1RecordedOk, EntryCurrent, EntryStale, EntryAbsent),
	table.Go(EntryAbsent, EntryE2RecordedSkip, EntrySkippedNameTooLong, EntrySkippedObstructed, EntryStale, EntryAbsent),
	table.Go(EntryAbsent, EntryE3OutboxRevisionBumped, EntryAbsent),
	table.Go(EntryAbsent, EntryE4EntryPathChanged, EntryAbsent),
	table.Go(EntryAbsent, EntryE5EntryReboundToUnqueuedAsset, EntryAbsent),
	table.Go(EntryAbsent, EntryE6EntryOrAssetDeleted, EntryAbsent),
	table.Go(EntryAbsent, EntryE7OlderRevisionRecord, EntryCurrent, EntryStale, EntryAbsent),
	// current
	table.Go(EntryCurrent, EntryE1RecordedOk, EntryCurrent, EntryStale),
	table.Go(EntryCurrent, EntryE2RecordedSkip, EntrySkippedNameTooLong, EntrySkippedObstructed, EntryStale, EntryCurrent),
	table.Go(EntryCurrent, EntryE3OutboxRevisionBumped, EntryStale),
	table.Go(EntryCurrent, EntryE4EntryPathChanged, EntryStale),
	table.Go(EntryCurrent, EntryE5EntryReboundToUnqueuedAsset, EntryAbsent),
	table.Go(EntryCurrent, EntryE6EntryOrAssetDeleted, EntryAbsent),
	table.Refuse[EntryState, EntryEvent](EntryCurrent, EntryE7OlderRevisionRecord, "update skipped: stored revision is higher"),
	// stale
	table.Go(EntryStale, EntryE1RecordedOk, EntryCurrent, EntryStale),
	table.Go(EntryStale, EntryE2RecordedSkip, EntrySkippedNameTooLong, EntrySkippedObstructed, EntryStale),
	table.Go(EntryStale, EntryE3OutboxRevisionBumped, EntryStale),
	table.Go(EntryStale, EntryE4EntryPathChanged, EntryStale),
	table.Go(EntryStale, EntryE5EntryReboundToUnqueuedAsset, EntryAbsent),
	table.Go(EntryStale, EntryE6EntryOrAssetDeleted, EntryAbsent),
	table.Refuse[EntryState, EntryEvent](EntryStale, EntryE7OlderRevisionRecord, "stored revision higher"),
	// skipped_name_too_long
	table.Go(EntrySkippedNameTooLong, EntryE1RecordedOk, EntryCurrent, EntryStale, EntrySkippedNameTooLong),
	table.Go(EntrySkippedNameTooLong, EntryE2RecordedSkip, EntrySkippedNameTooLong, EntrySkippedObstructed, EntryStale),
	table.Go(EntrySkippedNameTooLong, EntryE3OutboxRevisionBumped, EntrySkippedNameTooLong),
	table.Go(EntrySkippedNameTooLong, EntryE4EntryPathChanged, EntryStale),
	table.Go(EntrySkippedNameTooLong, EntryE5EntryReboundToUnqueuedAsset, EntryAbsent),
	table.Go(EntrySkippedNameTooLong, EntryE6EntryOrAssetDeleted, EntryAbsent),
	table.Refuse[EntryState, EntryEvent](EntrySkippedNameTooLong, EntryE7OlderRevisionRecord, "stored revision higher"),
	// skipped_obstructed
	table.Go(EntrySkippedObstructed, EntryE1RecordedOk, EntryCurrent, EntryStale, EntrySkippedObstructed),
	table.Go(EntrySkippedObstructed, EntryE2RecordedSkip, EntrySkippedNameTooLong, EntrySkippedObstructed, EntryStale),
	table.Go(EntrySkippedObstructed, EntryE3OutboxRevisionBumped, EntrySkippedObstructed),
	table.Go(EntrySkippedObstructed, EntryE4EntryPathChanged, EntryStale),
	table.Go(EntrySkippedObstructed, EntryE5EntryReboundToUnqueuedAsset, EntryAbsent),
	table.Go(EntrySkippedObstructed, EntryE6EntryOrAssetDeleted, EntryAbsent),
	table.Refuse[EntryState, EntryEvent](EntrySkippedObstructed, EntryE7OlderRevisionRecord, "stored revision higher"),
)
