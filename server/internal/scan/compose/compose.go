// Package compose is the scan service unit's transactions and reads over the
// stores of several units: the hash commit with the copy of a re-hashed
// Asset's user facts and the sidecar restore (DESIGN 6.3, amendment 305), the
// unsupported mark of a hashed file, and the reads the walk, the hash pass and
// the deriver take of the entries and the scans.
package compose

import (
	"errors"
	"fmt"
	"path"
	"time"

	albumstore "lumilio.dev/server/internal/album/store"
	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	pipelinestore "lumilio.dev/server/internal/pipeline/store"
	"lumilio.dev/server/internal/scan"
	scanstore "lumilio.dev/server/internal/scan/store"
	"lumilio.dev/server/internal/sidecar"
	sidecarstore "lumilio.dev/server/internal/sidecar/store"
	"lumilio.dev/server/internal/work/states"
)

// KindScan is the delivery kind of a Repository's scan (DESIGN 7.2).
const KindScan = "scan_repository_batch"

// HashCommit is one hashed file ready to be bound: the pending_hash row it was
// read for, what the hash observed, and the sidecar proven for that content
// (legacy: storage/scan/hash.go hashCommit).
type HashCommit struct {
	// Entry and Revision are the pending_hash row the file was read for; the
	// commit is a compare-and-swap on them.
	Entry      id.ID
	Revision   int64
	Repository id.ID
	Owner      owner.UserID
	// Path is the row's path; its base is the Asset's original filename.
	Path string
	// FullHash is the lower-case hex BLAKE3-256 of the content.
	FullHash string
	// Stat is what the hashing observed: size, mtime, ctime, file identity and
	// the quick fingerprint pair of every file the scan hashes. CheckedNS is the
	// instant before the hashing started (legacy: `checked`), so a file touched
	// while it was read stays racily clean.
	Stat     asset.Stat
	Type     asset.Type
	MimeType string
	// Facts is the sidecar of the path proven for this content, read by the
	// caller before the transaction; nil when there is none.
	Facts *sidecar.Record
}

func (h HashCommit) check() error {
	bad := func(format string, a ...any) error {
		return fmt.Errorf("%w: "+format, append([]any{scan.ErrInvalid}, a...)...)
	}
	switch {
	case h.Entry.IsZero() || h.Repository.IsZero() || h.Owner <= 0:
		return bad("a hash commit names its entry, its Repository and its owner")
	case h.Path == "" || len(h.FullHash) != 64 || h.Stat.Size < 0:
		return bad("a hash commit names the path and the content it hashed")
	case !h.Type.Valid() || h.MimeType == "":
		return bad("a hash commit names the media type")
	}
	return nil
}

// Hashed is what a hash commit did.
type Hashed struct {
	Asset, Content id.ID
	Created        bool
	// Restore is the outcome of the sidecar restore; sidecar.RestoreNone when
	// the commit carried no sidecar.
	Restore sidecar.Restore
}

// CommitHash binds a hashed pending_hash row to its Asset, in one transaction
// and in this order (legacy: hash.go commitHashTx): pipelinestore.Bind, which
// applies the in-place carry-over rule (re-point, a new Asset, or the Asset
// the content already has), requests the stages and deletes the Asset's
// missing entries; then, when the bind made a new Asset out of another's
// entry, the copy of that Asset's user metadata, album memberships and user
// tags; then the sidecar facts restore, which reads what the copy wrote; last,
// the hash credit of the latest started scan. A row whose revision moved or
// that is no longer pending_hash is assetstore.ErrStale: the next pass sees it
// as it is.
func CommitHash(scope owner.Scope, h HashCommit) db.Write[Hashed] {
	return func(tx db.Tx) (Hashed, error) {
		if err := h.check(); err != nil {
			return Hashed{}, err
		}
		if !scope.Sees(h.Owner) {
			return Hashed{}, fmt.Errorf("%w: the scope does not see owner %d", scan.ErrInvalid, h.Owner)
		}
		taken := time.Unix(0, h.Stat.MtimeNS)
		bound, err := pipelinestore.Bind(tx, assetstore.Binding{
			Owner: h.Owner, Content: assetstore.Content{FullHash: h.FullHash, Size: h.Stat.Size}, Type: h.Type, MimeType: h.MimeType,
			OriginalFilename: path.Base(h.Path), TakenTime: taken,
			Existing: &assetstore.ExistingEntry{ID: h.Entry, Revision: h.Revision, Stat: h.Stat},
		})
		if err != nil {
			return Hashed{}, err
		}
		out := Hashed{Asset: bound.Asset, Content: bound.Content, Created: bound.Created}
		if !bound.CopyFrom.IsZero() {
			if err := (assetstore.Assets{}).CopyUserMetadata(tx, bound.CopyFrom, bound.Asset); err != nil {
				return Hashed{}, fmt.Errorf("copy user metadata: %w", err)
			}
			if err := albumstore.CopyMemberships(tx, bound.CopyFrom, bound.Asset); err != nil {
				return Hashed{}, fmt.Errorf("copy album memberships: %w", err)
			}
			if err := (assetstore.Tags{}).CopyUser(tx, bound.CopyFrom, bound.Asset); err != nil {
				return Hashed{}, fmt.Errorf("copy user tags: %w", err)
			}
		}
		if h.Facts != nil {
			restore, err := sidecarstore.RestoreFacts(tx, bound.Asset, *h.Facts)
			if err != nil {
				return Hashed{}, fmt.Errorf("restore sidecar facts: %w", err)
			}
			out.Restore = restore
		}
		if _, err := (scanstore.Scans{}).CreditHash(h.Repository, scanstore.HashCredit{
			Bytes: h.Stat.Size, Moved: bound.SupersededMissing,
		})(tx); err != nil {
			return Hashed{}, err
		}
		return out, nil
	}
}

// MarkUnsupported is B2: a pending_hash row whose file is not a supported media
// type becomes unsupported, under the tuple the file was read under. ErrStale
// when the row moved.
func MarkUnsupported(entry id.ID, revision int64, st asset.Stat) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		return struct{}{}, (assetstore.Entries{}).Unsupported(tx, entry, revision, st)
	}
}

// IsStale reports a row that moved on since it was read.
func IsStale(err error) bool { return errors.Is(err, assetstore.ErrStale) }

// RowOf is the facts of a catalog entry the diff reads.
func RowOf(e assetstore.Entry) scan.Row {
	return scan.Row{
		ID: e.ID, Revision: e.Revision, Path: e.Path, PathKey: e.PathKey, Kind: e.Kind, State: e.State, Stat: e.Stat,
		Bound: !e.AssetID.IsZero(), UpdatedAt: e.UpdatedAt,
	}
}

func rows(es []assetstore.Entry) []scan.Row {
	out := make([]scan.Row, 0, len(es))
	for _, e := range es {
		out = append(out, RowOf(e))
	}
	return out
}

// Children are the live and missing children of a directory (parent_key = its
// key), trashed rows excluded, as scan.PlanDirectory takes them.
func Children(repository id.ID, directoryKey string) db.Read[[]scan.Row] {
	return func(q db.Query) ([]scan.Row, error) {
		es, err := (assetstore.Entries{}).Children(q, repository, directoryKey)
		return rows(es), err
	}
}

// Directory is the live row at a path key when it is a directory.
type Directory struct {
	Row   scan.Row
	Found bool
}

// LiveDirectory reads the live directory row at a path key (legacy:
// GetLiveRepositoryEntryByKey): not Found when there is none or it is a file.
func LiveDirectory(repository id.ID, pathKey string) db.Read[Directory] {
	return func(q db.Query) (Directory, error) {
		e, ok, err := (assetstore.Entries{}).LiveByKey(q, repository, pathKey)
		if err != nil || !ok || e.Kind != asset.Directory {
			return Directory{}, err
		}
		return Directory{Row: RowOf(e), Found: true}, nil
	}
}

// LiveUnder is a page of the live rows at or below a directory, in descending
// path order, with a path before `before` when it is not empty.
func LiveUnder(repository id.ID, directory, before string, limit int64) db.Read[[]scan.Row] {
	return func(q db.Query) ([]scan.Row, error) {
		es, err := (assetstore.Entries{}).LiveUnder(q, repository, directory, before, limit)
		return rows(es), err
	}
}

// Pending are the pending_hash rows of a Repository, oldest first, at most
// limit of them.
func Pending(repository id.ID, limit int64) db.Read[[]scan.Row] {
	return func(q db.Query) ([]scan.Row, error) {
		es, err := (assetstore.Entries{}).PendingHash(q, repository, limit)
		return rows(es), err
	}
}

// Derive is the deriver's source of scan deliveries (legacy:
// ingest/queue/scheduler.go:253-293): a Repository has scan work while it has a
// walking or sweeping scan, a queued scan that is due, or, when it is active,
// entries waiting for their hash. A manual scan is delivered at the interactive
// class, every other at the background class. Next is the earliest start of a
// queued scan that is not due yet.
func Derive(now time.Time, limit int64) db.Read[states.Plan] {
	return func(q db.Query) (states.Plan, error) {
		var plan states.Plan
		rows, err := scanWork(q, scanWorkParams{Now: db.TimeOf(now), MaxRepositories: limit})
		if err != nil {
			return states.Plan{}, err
		}
		for _, r := range rows {
			class := states.Background
			if scan.Trigger(r.ScanTrigger) == scan.TriggerManual {
				class = states.Interactive
			}
			plan.Due = append(plan.Due, states.Insert{Kind: KindScan, Key: r.RepoID, Priority: class})
		}
		next, err := (scanstore.Scans{}).NextDeferred(now)(q)
		if err != nil {
			return states.Plan{}, err
		}
		if next.OK {
			plan.Next = next.At
		}
		return plan, nil
	}
}

// AlbumsHolding is the number of Albums that hold an Asset present in a
// Repository (legacy: PreviewRepositoryRemoval, the album_count of a detach
// preview). The album tables belong to a unit built after storage-svc, so this
// read is wired into the storage service by the first unit built after both
// (internal/app/wire_scan.go).
func AlbumsHolding(repository id.ID) db.Read[int64] {
	return func(q db.Query) (int64, error) {
		r, err := albumsHolding(q, albumsHoldingParams{RepositoryID: repository.String()})
		return r.AlbumCount, err
	}
}
