package store

import (
	"errors"
	"fmt"
	"path"
	"time"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	pipelinestore "lumilio.dev/server/internal/pipeline/store"
	"lumilio.dev/server/internal/sidecar"
	sidecarstore "lumilio.dev/server/internal/sidecar/store"
	"lumilio.dev/server/internal/trash"
)

// AdoptRecord is a trashed file described by its info record, for the Trash of
// a catalog that does not know it (a Repository opened or copied into this
// catalog, a catalog restored from before the Delete).
type AdoptRecord struct {
	TrashID      id.ID
	OriginalPath string
	// PathKey and ParentKey are the keys of the original path under the
	// Repository's volume rules.
	PathKey   string
	ParentKey string
	// ContentHash is the record's blake3-v1 hash; Size is the file's.
	HashAlgorithm string
	ContentHash   string
	Size          int64
	MtimeNS       int64
	DeletedAt     time.Time
	// Type and MimeType are what validating the file name gives; a record whose
	// name is not a supported media file is not passed.
	Type     asset.Type
	MimeType string
	// Facts is the asset sidecar of the original path, read and proven to be of
	// this content by the caller before the transaction; nil when there is none,
	// it cannot be read or decoded, or it is of other content.
	Facts *sidecar.Record
}

// AdoptIn is one transaction of the trash rebuild: the records of one
// Repository, adopted for the Repository's owner.
type AdoptIn struct {
	Repository id.ID
	Owner      owner.UserID
	Records    []AdoptRecord
}

// Adopted says what an adopt transaction did.
type Adopted struct {
	// Adopted counts the records that became held trashed entries.
	Adopted int
	// Known are the trash ids an entry already has (skipped).
	Known []id.ID
	// Running are the trash ids a running trash journal names (skipped:
	// recovery commits them, amendment 063).
	Running []id.ID
	// Skipped are the trash ids of records this catalog cannot hold (a hash
	// that is not blake3-v1).
	Skipped []id.ID
}

// Adopt is event H2 for each record, in one transaction (legacy:
// Scanner.AdoptTrash). A record binds to the owner's Asset of its content, or to
// a new trashed Asset, with a trashed row (repository-entry C4) held out of
// automatic expiry (`inherited`) whose trashed_at is the record's deleted_at;
// a missing row of that Asset at the same path is superseded by the trashed one
// (C5). Every time the bind writes on a row it inserts (the content row, a new
// Asset's upload_time and updated_at, its media item, the entry's updated_at) is
// the record's deleted_at, as the retention row's trashed_at is; taken_time is
// the record's mtime (amendment 541; legacy: scan/lifecycle.go:229-295). A trash id an entry or a running journal names is skipped.
//
// A set Facts is applied after the record's bind, retention row and supersede
// by sidecarstore.RestoreFacts to the Asset that record bound, in the same
// transaction (amendment 446; legacy: scan/lifecycle.go:306-310). The pair
// (trash id, Asset) never leaves the transaction.
func (Retention) Adopt(scope owner.Scope, in AdoptIn) db.Write[Adopted] {
	return func(tx db.Tx) (Adopted, error) {
		var out Adopted
		if !scope.Sees(in.Owner) || in.Owner <= 0 || in.Repository.IsZero() {
			return out, fmt.Errorf("%w: an adoption names a Repository and the owner the scope sees", trash.ErrInvalid)
		}
		for _, rec := range in.Records {
			known, knownAs, err := knownTrashID(tx, rec.TrashID)
			if err != nil {
				return out, err
			}
			running, err := trashIDOfRunning(tx, rec.TrashID)
			if err != nil {
				return out, err
			}
			if _, err := trash.DecideAdopt(trash.AdoptFacts{Known: known, KnownAs: knownAs, Running: running}); err != nil {
				switch {
				case errors.Is(err, trash.ErrEntryKnown):
					out.Known = append(out.Known, rec.TrashID)
				case errors.Is(err, trash.ErrJournalRunning):
					out.Running = append(out.Running, rec.TrashID)
				default:
					return out, err
				}
				continue
			}
			if rec.HashAlgorithm != asset.HashAlgorithm || len(rec.ContentHash) != 64 || rec.PathKey == "" {
				out.Skipped = append(out.Skipped, rec.TrashID)
				continue
			}
			// TODO(port): a record without deleted_at has no instant to bind it at.
			// The record decoder refuses one (repofs TrashRecord.validate; legacy:
			// storage/trash/sidecar.go:93), so this input is unreachable and
			// neither repository-entry C4 nor amendment 541 decides it. As a
			// backstop it is refused (the most conservative behaviour), only after
			// C4's known, running and skipped outcomes, never bound at the
			// transaction's instant.
			if rec.DeletedAt.IsZero() {
				return out, fmt.Errorf("%w: trashed file %s has no deleted_at", trash.ErrInvalid, rec.OriginalPath)
			}
			bound, err := pipelinestore.Bind(tx, assetstore.Binding{
				Owner: in.Owner, Content: assetstore.Content{FullHash: rec.ContentHash, Size: rec.Size}, Type: rec.Type,
				MimeType: rec.MimeType, OriginalFilename: path.Base(rec.OriginalPath), TakenTime: time.Unix(0, rec.MtimeNS).UTC(),
				Stamp: rec.DeletedAt,
				New: &assetstore.NewEntry{
					Event: asset.EntryOnC4AdoptInsert, Repository: in.Repository, Path: rec.OriginalPath, PathKey: rec.PathKey,
					ParentKey: rec.ParentKey, Kind: asset.File, Stat: asset.Stat{Size: rec.Size, MtimeNS: rec.MtimeNS},
					State: asset.EntryTrashed, TrashID: rec.TrashID,
				},
			})
			if err != nil {
				return out, fmt.Errorf("record trashed file %s: %w", rec.OriginalPath, err)
			}
			hold := string(trash.HoldInherited)
			if err := insertHeldRetention(tx, insertHeldRetentionParams{EntryID: bound.Entry.String(), TrashedAt: micros(rec.DeletedAt), TrashHold: &hold}); err != nil {
				return out, fmt.Errorf("record trash retention: %w", err)
			}
			if _, err := (assetstore.Entries{}).SupersedeMissing(tx, bound.Asset, in.Repository, rec.PathKey); err != nil {
				return out, err
			}
			if rec.Facts != nil {
				if _, err := sidecarstore.RestoreFacts(tx, bound.Asset, *rec.Facts); err != nil {
					return out, fmt.Errorf("restore facts of %s: %w", rec.OriginalPath, err)
				}
			}
			out.Adopted++
		}
		return out, nil
	}
}

// knownTrashID reports whether an entry names the trash id, and the state of
// its retention row (retained for an entry that has none).
func knownTrashID(q db.Query, trashID id.ID) (bool, trash.RetentionState, error) {
	row, err := selectEntryOfTrashID(q, selectEntryOfTrashIDParams{TrashID: idText(trashID)})
	if noRows(err) {
		return false, trash.RetentionNone, nil
	}
	if err != nil {
		return false, "", err
	}
	entry, err := parseID(row.EntryID)
	if err != nil {
		return false, "", err
	}
	s, err := (Retention{}).state(q, entry)
	if err != nil {
		return false, "", err
	}
	if s == trash.RetentionNone {
		s = trash.RetentionRetained
	}
	return true, s, nil
}

// trashIDOfRunning reports whether a running trash journal names the trash id
// among its moves.
func trashIDOfRunning(q db.Query, trashID id.ID) (bool, error) {
	var n int
	// sqlc:unsupported json_each json_each(op.payload, '$.moves') as a table; sqlc v1.30.0 refuses its alias
	err := q.Row(`SELECT COUNT(*) FROM trash_operations op, json_each(op.payload, '$.moves') move
		WHERE op.status = 'running' AND json_extract(move.value, '$.trash_id') = ?1`, trashID.String()).Scan(&n)
	return n > 0, err
}
