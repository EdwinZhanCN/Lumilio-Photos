package store

import (
	"fmt"

	"lumilio.dev/server/internal/cloud"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
)

// Cursors is the only writer of cloud_sync_cursors: machine cloud-sync-cursor.
type Cursors struct{}

// SyncFiles is the only writer of cloud_sync_files: machine cloud-sync-file.
type SyncFiles struct{}

func validSource(s cloud.Source) bool {
	return !s.Repository.IsZero() && !s.Credential.IsZero() && s.Provider != ""
}

// GetCursor reads the last saved page cursor of a source; found is false (and
// the cursor empty) when none is saved, which starts the next import at the
// first page (syncstore.go:43-56).
func GetCursor(q db.Query, s cloud.Source) (cursor string, found bool, err error) {
	r, err := cursorOf(q, cursorOfParams{RepositoryID: idParam(s.Repository), CredentialID: idParam(s.Credential), Provider: s.Provider})
	if noRows(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return r.CursorValue, true, nil
}

// SaveCursor is event save-page: the cursor of a page whose candidates are
// all materialized is saved over any earlier one.
func SaveCursor(tx db.Tx, s cloud.Source, cursor string) error {
	if !validSource(s) {
		return cloud.ErrInvalid
	}
	_, found, err := GetCursor(tx, s)
	if err != nil {
		return err
	}
	if _, err := cloud.DecideSavePage(cloud.CursorOf(found)); err != nil {
		return err
	}
	if err := saveCursor(tx, saveCursorParams{
		RepositoryID: idParam(s.Repository), CredentialID: idParam(s.Credential), Provider: s.Provider,
		CursorValue: cursor, UpdatedAt: db.TimeOf(tx.Now()),
	}); err != nil {
		return fmt.Errorf("save cloud sync cursor: %w", err)
	}
	return nil
}

// ResetCursor is event bind-reset: the cursor of a source is deleted so that
// paging restarts. It is refused with cloud.ErrImportRunning when a run of the
// Repository is active (questions.md E80); a source with no cursor stays so.
func ResetCursor(tx db.Tx, s cloud.Source) error {
	if !validSource(s) {
		return cloud.ErrInvalid
	}
	_, found, err := GetCursor(tx, s)
	if err != nil {
		return err
	}
	_, active, err := activeRun(tx, s.Repository)
	if err != nil {
		return err
	}
	if _, err := cloud.DecideBindReset(cloud.CursorOf(found), active); err != nil {
		return err
	}
	if err := deleteCursor(tx, deleteCursorParams{RepositoryID: idParam(s.Repository), CredentialID: idParam(s.Credential), Provider: s.Provider}); err != nil {
		return fmt.Errorf("delete cloud sync cursor: %w", err)
	}
	return nil
}

// Get is GetCursor as a read.
func (Cursors) Get(s cloud.Source) db.Read[string] {
	return func(q db.Query) (string, error) {
		c, _, err := GetCursor(q, s)
		return c, err
	}
}

// Save is SaveCursor as a write.
func (Cursors) Save(s cloud.Source, cursor string) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) { return struct{}{}, SaveCursor(tx, s, cursor) }
}

// SyncFile is one row of cloud_sync_files.
type SyncFile struct {
	Key       string
	Etag      string
	LocalHash string
	// Asset is the zero id for a deduped file (or one whose Asset was purged).
	Asset    id.ID
	SyncedAt db.Time
}

// State is the row's state in the machine cloud-sync-file.
func (f SyncFile) State() cloud.SyncFileState { return cloud.SyncFileOf(true, !f.Asset.IsZero()) }

// GetSyncFile reads the row of a remote key; found is false when there is none.
func GetSyncFile(q db.Query, s cloud.Source, remoteKey string) (f SyncFile, found bool, err error) {
	r, err := syncFileOf(q, syncFileOfParams{RepositoryID: idParam(s.Repository), CredentialID: idParam(s.Credential), Provider: s.Provider, RemoteKey: remoteKey})
	if noRows(err) {
		return SyncFile{}, false, nil
	}
	if err != nil {
		return SyncFile{}, false, err
	}
	f = SyncFile{Key: r.RemoteKey, Etag: r.Etag, LocalHash: r.LocalHash, SyncedAt: r.SyncedAt}
	if f.Asset, err = parseOptID(r.AssetID); err != nil {
		return SyncFile{}, false, err
	}
	return f, true, nil
}

// NeedsDownload is event list-check: whether a listed file (key and etag)
// must be downloaded (no row, or another etag) or is skipped.
func NeedsDownload(q db.Query, s cloud.Source, remoteKey, etag string) (bool, error) {
	f, found, err := GetSyncFile(q, s, remoteKey)
	if err != nil {
		return false, err
	}
	return cloud.NeedsDownload(cloud.SyncFileOf(found, !f.Asset.IsZero()), f.Etag, etag), nil
}

// MarkFileSynced is event materialized: the file was imported as a new Asset
// (asset set: Synced) or deduped against content already present (asset zero:
// Synced-deduped), and its etag is recorded so that later runs skip it. The
// upsert overwrites asset_id whatever the row held, so a Synced row
// re-materialized with no asset becomes Synced-deduped (cloud_sync.sql:19-23;
// amendment 494).
func MarkFileSynced(tx db.Tx, s cloud.Source, remoteKey, etag string, asset id.ID) error {
	if !validSource(s) || remoteKey == "" {
		return cloud.ErrInvalid
	}
	cur, found, err := GetSyncFile(tx, s, remoteKey)
	if err != nil {
		return err
	}
	// The step's outcome is the asset's: Synced with one, Synced-deduped
	// without (the write below stores exactly that).
	if _, err := cloud.DecideMaterialized(cloud.SyncFileOf(found, !cur.Asset.IsZero()), !asset.IsZero()); err != nil {
		return err
	}
	if err := markSyncFile(tx, markSyncFileParams{
		RepositoryID: idParam(s.Repository), CredentialID: idParam(s.Credential), Provider: s.Provider, RemoteKey: remoteKey,
		Etag: etag, AssetID: optID(asset), SyncedAt: db.TimeOf(tx.Now()),
	}); err != nil {
		return fmt.Errorf("mark cloud sync file: %w", err)
	}
	return nil
}

// NeedsDownload is NeedsDownload as a read.
func (SyncFiles) NeedsDownload(s cloud.Source, remoteKey, etag string) db.Read[bool] {
	return func(q db.Query) (bool, error) { return NeedsDownload(q, s, remoteKey, etag) }
}

// Mark is MarkFileSynced as a write.
func (SyncFiles) Mark(s cloud.Source, remoteKey, etag string, asset id.ID) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) { return struct{}{}, MarkFileSynced(tx, s, remoteKey, etag, asset) }
}

// Get is GetSyncFile as a read; nil when there is no row.
func (SyncFiles) Get(s cloud.Source, remoteKey string) db.Read[*SyncFile] {
	return func(q db.Query) (*SyncFile, error) {
		f, found, err := GetSyncFile(q, s, remoteKey)
		if err != nil || !found {
			return nil, err
		}
		return &f, nil
	}
}
