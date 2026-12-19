package cloud

// Decisions of the machines cloud-sync-cursor and cloud-sync-file.

// CursorOf is the state of a cursor row: Saved when there is one.
func CursorOf(found bool) CursorState {
	if found {
		return CursorSaved
	}
	return CursorAbsent
}

// DecideSavePage is event save-page: the cursor of a page whose candidates
// are all materialized is saved (an upsert; the caller raises it only when the
// page has a cursor, ingest_source.go:227-231).
func DecideSavePage(from CursorState) (CursorState, error) {
	to, _, err := take(CursorTable, from, CursorOnSavePage, CursorSaved)
	return to, err
}

// DecideBindReset is event bind-reset: a bind restarts provider paging by
// deleting the cursor, unless a run of the Repository is active (questions.md
// E80), which refuses it with ErrImportRunning.
func DecideBindReset(from CursorState, activeRun bool) (CursorState, error) {
	if activeRun {
		return from, ErrImportRunning
	}
	to, _, err := take(CursorTable, from, CursorOnBindReset, CursorAbsent)
	return to, err
}

// SyncFileOf is the state of a synced-file row: Absent without one, Synced
// with an asset, Synced-deduped without (cloud_sync.sql:19-23).
func SyncFileOf(found, hasAsset bool) SyncFileState {
	switch {
	case !found:
		return FileAbsent
	case hasAsset:
		return FileSynced
	}
	return FileSyncedDeduped
}

// NeedsDownload is event list-check (and remote-etag-changed): a listed file
// is skipped when its row holds the same etag, and downloaded otherwise
// (syncstore.go:80). A file with no row is downloaded.
func NeedsDownload(from SyncFileState, storedEtag, listedEtag string) bool {
	if from == FileAbsent {
		return true
	}
	return storedEtag != listedEtag
}

// DecideMaterialized is event materialized: the row after a candidate was
// materialized is Synced when the asset is new and Synced-deduped when the
// materializer deduped (no asset id).
func DecideMaterialized(from SyncFileState, hasAsset bool) (SyncFileState, error) {
	want := FileSyncedDeduped
	if hasAsset {
		want = FileSynced
	}
	to, _, err := take(SyncFileTable, from, FileOnMaterialized, want)
	return to, err
}
