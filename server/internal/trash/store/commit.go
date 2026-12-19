package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	eventstore "lumilio.dev/server/internal/event/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	pipelinestore "lumilio.dev/server/internal/pipeline/store"
	"lumilio.dev/server/internal/trash"
)

// TrashedMove is a move into the trash as its commit reads it: the move of the
// journal and, for the fallback row of a commit whose entry vanished, the
// comparison keys of its original path under the Repository's volume rules
// (the caller's, who holds the rules; a store cannot).
type TrashedMove struct {
	trash.TrashMove
	PathKey   string
	ParentKey string
}

// Committed says what a trash commit did per move.
type Committed struct {
	// Trashed moves took C1 on their entry.
	Trashed int
	// Recorded moves were committed by an earlier transaction (one move
	// committed twice, amendment 042); nothing was written for them.
	Recorded int
	// Inserted moves had no row to match and got a trashed row bound by
	// content (C1, amendment 019).
	Inserted int
	// Skipped moves could not be committed: their Asset no longer exists or
	// their content identity is not a hash of this catalog. Their files stay
	// in the trash; the rebuild adopts them as inherited.
	Skipped []id.ID
	Files   int
	Bytes   int64
}

// commitMoves records moved files as trashed, writes the retention row of each
// (trash-retention H1) and invalidates the events of every owner the Assets
// belong to (`asset_trashed`), in the caller's transaction (legacy:
// Scanner.CommitTrash with markEventsChangedTx). A scan may have seen a file
// vanish before this commit and marked its entry missing, or dropped the entry
// as a move of an Asset with another copy; the file is in the trash either
// way, so the entry becomes trashed, or a trashed entry is written for it.
// days is the retention the written rows derive their state with (H1).
func commitMoves(tx db.Tx, moves []TrashedMove, trashedAt time.Time, days int) (Committed, error) {
	var out Committed
	assets := make([]id.ID, 0, len(moves))
	for _, m := range moves {
		entry := m.EntryID
		outcome, err := (assetstore.Entries{}).Trash(tx, assetstore.TrashCommit{
			Entry: m.EntryID, Asset: m.AssetID, Content: m.ContentID, TrashID: m.TrashID,
		})
		if err != nil {
			return out, fmt.Errorf("record trashed file %s: %w", m.Path, err)
		}
		switch outcome {
		case assetstore.Trashed:
			out.Trashed++
		case assetstore.Recorded:
			out.Recorded++
			out.Files++
			out.Bytes += m.Size
			assets = append(assets, m.AssetID)
			continue
		case assetstore.NeedsRow:
			inserted, ok, err := insertTrashedRow(tx, m)
			if err != nil {
				return out, err
			}
			if !ok {
				out.Skipped = append(out.Skipped, m.EntryID)
				continue
			}
			entry = inserted
			out.Inserted++
		}
		if err := (Retention{}).record(tx, entry, trashedAt, days); err != nil {
			return out, err
		}
		out.Files++
		out.Bytes += m.Size
		assets = append(assets, m.AssetID)
	}
	if err := invalidateEvents(tx, assets, "asset_trashed"); err != nil {
		return out, err
	}
	return out, nil
}

// insertTrashedRow is the fallback of a trash commit that matched no row: a
// trashed row bound to the file's content by `pipelinestore.Bind` (event C1;
// the entry is not present, so nothing is activated).
func insertTrashedRow(tx db.Tx, m TrashedMove) (id.ID, bool, error) {
	a, err := (assetstore.Assets{}).ByID(tx, m.AssetID)
	if err != nil {
		if errors.Is(err, assetstore.ErrNotFound) {
			return id.ID{}, false, nil
		}
		return id.ID{}, false, err
	}
	if len(m.ContentHash) != 64 || m.PathKey == "" {
		return id.ID{}, false, nil
	}
	bound, err := pipelinestore.Bind(tx, assetstore.Binding{
		Owner: a.Owner, Content: assetstore.Content{FullHash: m.ContentHash, Size: m.Size}, Type: a.Type,
		MimeType: a.MimeType, OriginalFilename: a.OriginalFilename,
		New: &assetstore.NewEntry{
			Event: asset.EntryOnC1TrashCommit, Repository: m.RepositoryID, Path: m.Path, PathKey: m.PathKey, ParentKey: m.ParentKey,
			Kind: asset.File, Stat: asset.Stat{Size: m.Size, MtimeNS: m.MtimeNS}, State: asset.EntryTrashed, TrashID: m.TrashID,
		},
	})
	if err != nil {
		return id.ID{}, false, fmt.Errorf("record trashed file %s: %w", m.Path, err)
	}
	return bound.Entry, true, nil
}

// invalidateEvents is the fact-changed invalidation of the Event projection of
// every owner of the Assets (legacy: markEventsChangedTx).
func invalidateEvents(tx db.Tx, assets []id.ID, reason string) error {
	if len(assets) == 0 {
		return nil
	}
	// sqlc:unsupported json_each the one parameter is the array json_each reads, which sqlc v1.30.0 drops
	rows := tx.Rows(`SELECT DISTINCT owner_id FROM assets WHERE asset_id IN (SELECT value FROM json_each(?1)) ORDER BY owner_id`, db.IDsParam(assets))
	var owners []owner.UserID
	for rows.Next() {
		var u int64
		if err := rows.Scan(&u); err != nil {
			_ = rows.Close()
			return err
		}
		owners = append(owners, owner.UserID(u))
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, u := range owners {
		if _, err := eventstore.MarkFactsChanged(owner.Of(u), u, reason)(tx); err != nil {
			return err
		}
	}
	return nil
}

// CommitTrashIn is the catalog commit of a Delete.
type CommitTrashIn struct {
	OperationID string
	By          trash.By
	Moves       []TrashedMove
	// DeletedAt is the request's time: the trashed_at of every entry, the
	// journal payload's.
	DeletedAt time.Time
	// NotMoved is how many moves of the journal this commit leaves out (a
	// recovery's count; a request leaves none).
	NotMoved int
	// RetentionDays is `repository_trash.retention_days`, which the written
	// retention rows derive their state with (trash-retention H1, amendment
	// 500); 0 when the caller does not know it (the rows derive retained).
	RetentionDays int
}

// CommitTrash is E7 of the request or E10 of the recovery pass: the moved
// files are committed trashed, their retention rows and the events'
// invalidation are written, and the journal is completed with its audit row
// (`succeeded`, or `recovered` with the files and the moves left out), all in
// one transaction.
func (Operations) CommitTrash(in CommitTrashIn) db.Write[Committed] {
	return func(tx db.Tx) (Committed, error) {
		r, err := loadOperation(tx, in.OperationID)
		if err != nil {
			return Committed{}, err
		}
		if r.Kind != trash.KindTrashAssets {
			return Committed{}, fmt.Errorf("%w: %s is not a Delete journal", ErrKind, in.OperationID)
		}
		from, err := r.TrashState()
		if err != nil {
			return Committed{}, err
		}
		if _, _, err := trash.DecideCommitTrash(from, in.By); err != nil {
			return Committed{}, err
		}
		c, err := commitMoves(tx, in.Moves, in.DeletedAt, in.RetentionDays)
		if err != nil {
			return Committed{}, err
		}
		details := map[string]any{"files": c.Files, "bytes": c.Bytes}
		if in.By == trash.ByRecover {
			details = map[string]any{"files": c.Files, "not_moved": in.NotMoved}
		}
		return c, settle(tx, r, in.By, details)
	}
}

// RestoredFile is a file moved back out of the trash: the move and what the
// disk says of the file now.
type RestoredFile struct {
	Move trash.RestoreMove
	// PathKey and ParentKey are the keys of the restored path under the
	// Repository's volume rules.
	PathKey   string
	ParentKey string
	// Stat is the file at the restored path after the move.
	Stat asset.Stat
}

// Restored says what a restore commit did per file.
type Restored struct {
	// Present: restored with the tuple the entry had when it was trashed.
	Present int
	// Pending: restored with another tuple; the hash pass binds it.
	Pending int
	// Dropped: a scan indexed the restored path first and the trashed row was
	// redundant (C3).
	Dropped int
	// Kept: the path is taken by a row of another Asset; the trashed row stays
	// so its Asset keeps an entry (C3, U10).
	Kept []id.ID
	// Skipped: the entry is no longer trashed.
	Skipped []id.ID
	// Activated counts the Assets whose stages were requested again.
	Activated int
}

// CommitRestoreIn is the catalog commit of a Restore.
type CommitRestoreIn struct {
	OperationID string
	By          trash.By
	Files       []RestoredFile
}

// CommitRestore is R6 of the request or R11 of the recovery pass: each trashed
// entry becomes present (or pending_hash) at the restored path, its retention
// row goes (H6), the Asset is active again with its stages requested when they
// are missing, the events are invalidated (`asset_restored`, for every Asset of
// the journal) and the journal moves to catalog_committed (not completed:
// completing waits for the removal of the trash records).
func (Operations) CommitRestore(in CommitRestoreIn) db.Write[Restored] {
	return func(tx db.Tx) (Restored, error) {
		r, err := loadOperation(tx, in.OperationID)
		if err != nil {
			return Restored{}, err
		}
		if r.Kind != trash.KindRestoreAssets {
			return Restored{}, fmt.Errorf("%w: %s is not a Restore journal", ErrKind, in.OperationID)
		}
		from, err := r.RestoreState()
		if err != nil {
			return Restored{}, err
		}
		if _, _, err := trash.DecideCommitRestore(from, in.By); err != nil {
			return Restored{}, err
		}
		out, err := restoreFiles(tx, in.Files)
		if err != nil {
			return Restored{}, err
		}
		var payload trash.RestorePayload
		if err := unmarshalPayload(r.Payload, &payload); err != nil {
			return Restored{}, err
		}
		if err := invalidateEvents(tx, payload.AssetIDs, "asset_restored"); err != nil {
			return Restored{}, err
		}
		return out, advancePhase(tx, in.OperationID, string(from), trash.PhaseCatalogCommitted)
	}
}

// restoreFiles commits each restored file (legacy: Scanner.CommitRestore). A
// scan that indexed a restored file first owns it: an unbound row at the path
// is superseded (C7) and a row bound to this Asset makes the trashed row
// redundant (C3); one bound to another Asset leaves the trashed row (U10).
//
// Every file of the commit first gets its ancestor directory rows
// (assetstore.Entries.EnsureDirectories, repository-entry B7; legacy:
// scan/lifecycle.go:111), whatever the entry's state: the file is on disk
// there whether its row takes C2, C3 or C7 or is no longer trashed.
func restoreFiles(tx db.Tx, files []RestoredFile) (Restored, error) {
	var out Restored
	for _, f := range files {
		e := f.Move.EntryID
		if _, err := (assetstore.Entries{}).EnsureDirectories(tx, f.Move.RepositoryID, f.Move.RestoredPath, f.PathKey); err != nil {
			return out, fmt.Errorf("ensure directories of %s: %w", f.Move.RestoredPath, err)
		}
		cur, err := (assetstore.Entries{}).Get(tx, e)
		if err != nil && !errors.Is(err, assetstore.ErrNotFound) {
			return out, err
		}
		if errors.Is(err, assetstore.ErrNotFound) || cur.State != asset.EntryTrashed {
			out.Skipped = append(out.Skipped, e)
			continue
		}
		if _, err := (assetstore.Entries{}).SupersedeUnbound(tx, cur.Repository, f.PathKey); err != nil {
			return out, err
		}
		held, err := (Retention{}).state(tx, e)
		if err != nil {
			return out, err
		}
		if _, ok, err := (assetstore.Entries{}).LiveByKey(tx, cur.Repository, f.PathKey); err != nil {
			return out, err
		} else if ok {
			dropped, err := (assetstore.Entries{}).DropRestored(tx, e, f.PathKey)
			if err != nil {
				return out, err
			}
			if !dropped {
				out.Kept = append(out.Kept, e)
				continue
			}
			// The trashed row is gone and its retention row with it (ON DELETE
			// CASCADE); the cell is still asked, from the state it was in.
			if held != trash.RetentionNone {
				if err := trash.Take(trash.RetentionTable, held, trash.RetentionOnH6Restore, trash.RetentionNone); err != nil {
					return out, err
				}
			}
			out.Dropped++
			continue
		}
		restored, err := (assetstore.Entries{}).Restore(tx, assetstore.RestoreCommit{
			Entry: e, Path: f.Move.RestoredPath, PathKey: f.PathKey, ParentKey: f.ParentKey, Stat: f.Stat,
		})
		if err != nil {
			return out, fmt.Errorf("record restored file %s: %w", f.Move.RestoredPath, err)
		}
		if err := (Retention{}).leave(tx, e, held); err != nil {
			return out, err
		}
		if restored.State != asset.EntryPresent {
			out.Pending++
			continue
		}
		out.Present++
		requested, err := pipelinestore.Activate(tx, e)
		if err != nil {
			return out, err
		}
		if len(requested) > 0 {
			out.Activated++
		}
	}
	return out, nil
}

// FinishRestoreIn completes a Restore whose records are removed.
type FinishRestoreIn struct {
	OperationID string
	By          trash.By
	// Counts are the files the journal restored and the moves it left (a
	// recovery's details); a request's details are the files alone.
	Counts trash.Counts
	// Resumed says the recovery pass found the journal already at
	// catalog_committed (an earlier pass or the request committed it and
	// stopped before the records went). With no move left (Counts.NotMoved 0)
	// the audit row is `succeeded` with the files alone, as the old
	// finishRestore wrote it (legacy: recover.go:219-222 -> restore.go:309-315;
	// restore-assets-operation row 96). Ignored for a request.
	Resumed bool
}

// FinishRestore is R8 of the request or R11 of the recovery pass, from
// catalog_committed: the journal completes with its audit row.
func (Operations) FinishRestore(in FinishRestoreIn) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		r, err := loadOperation(tx, in.OperationID)
		if err != nil {
			return struct{}{}, err
		}
		if r.Kind != trash.KindRestoreAssets {
			return struct{}{}, fmt.Errorf("%w: %s is not a Restore journal", ErrKind, in.OperationID)
		}
		from, err := r.RestoreState()
		if err != nil {
			return struct{}{}, err
		}
		if _, _, err := trash.DecideFinishRestore(from, in.By); err != nil {
			return struct{}{}, err
		}
		details := map[string]any{"files": in.Counts.Files}
		settled := in.By
		if in.By == trash.ByRecover && in.Resumed && in.Counts.NotMoved == 0 {
			settled = trash.ByRun
		}
		if settled == trash.ByRecover {
			details["not_moved"] = in.Counts.NotMoved
		}
		return struct{}{}, settle(tx, r, settled, details)
	}
}

func unmarshalPayload(raw []byte, into any) error {
	if err := json.Unmarshal(raw, into); err != nil {
		return fmt.Errorf("read journal payload: %w", err)
	}
	return nil
}
