package store

import (
	"errors"
	"fmt"
	"path"
	"strings"
	"time"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/proof"
	pipelinestore "lumilio.dev/server/internal/pipeline/store"
	"lumilio.dev/server/internal/scan"
	uploadstore "lumilio.dev/server/internal/upload/store"
)

// MaxBatchRows bounds the rows of one writer transaction of a walk (legacy:
// scan.MaxBatchRows); the walk sizes its batches below it by the cost it
// measures.
const MaxBatchRows = 256

// Commits are the scan's transactions over the tables of earlier units (the
// followers.tsv rows "(scan commit)" and "(materialize)").
type Commits struct{}

// DirectoryCommit is one batch of one directory's diff: the rows proven gone,
// the planned writes, and the progress that rides with them.
type DirectoryCommit struct {
	Scan id.ID
	// Gone are the rows the walk proved absent, each under its own proof: A6
	// for a file or an empty directory row whose path is gone, A8 for a file
	// row whose path now holds a directory. A directory row is never a Gone: a
	// vanished directory is swept first (Sweep), children before it.
	Gone []scan.Gone
	// Writes are the planned entry changes of scan.PlanDirectory: A1 inserts and
	// A2 to A4b observations.
	Writes []scan.Write
	// Cursor is the last directory whose diff is committed with this batch; nil
	// keeps the cursor.
	Cursor *string
	// Counters are the counts the batch carries (the plan's and the turn's
	// pending); the moved and missing the vanishes make are added here.
	Counters scan.Counters
}

// Applied is what a batch did beyond the counters it was given.
type Applied struct {
	Scan scan.Scan
	// Vanished are the counters the vanishes made: moved (an Asset with another
	// copy) and missing (an Asset's sole entry).
	Vanished scan.Counters
	// Stale are the rows whose revision moved on since the plan, or that are
	// gone: they are skipped, with the write at their path key, as the old
	// compare-and-swap skipped them, and the next walk sees them again.
	Stale int
}

// check refuses, before any statement, a batch the plan could not have made:
// a directory-kind Gone, a vanish event other than A6 or A8, an invalid
// proof, or a Write that is not an insert or an observation of a row.
func (c DirectoryCommit) check() error {
	for _, g := range c.Gone {
		switch {
		case g.Row.Kind == asset.Directory:
			return fmt.Errorf("%w: %s is a directory row: sweep it before its directory's batch", scan.ErrInvalid, g.Row.Path)
		case g.Event != asset.EntryOnA6VanishedSoleCopy && g.Event != asset.EntryOnA8KindChanged:
			return fmt.Errorf("%w: event %q is not a vanish", scan.ErrInvalid, g.Event)
		case !g.Absent.Valid():
			return fmt.Errorf("%w: %s has no absence proof", scan.ErrInvalid, g.Row.Path)
		}
	}
	for _, w := range c.Writes {
		switch {
		case w.Event == asset.EntryOnA1FileAppeared:
		case !observation(w.Event):
			return fmt.Errorf("%w: event %q is not a walk write", scan.ErrInvalid, w.Event)
		case w.Row == nil:
			return fmt.Errorf("%w: %s names no row", scan.ErrInvalid, w.Event)
		}
	}
	return nil
}

// ApplyDirectory commits a batch of a directory's diff and the scan's progress
// in one transaction (legacy: walk.go apply, :675-740): the vanishes first
// (assetstore.MarkMissing under each row's proof), so a new entry never
// collides with the live row it replaces, then the inserts and observations,
// then `progress`. A row that is gone or whose revision moved is skipped, and
// so is the write at its path key. The batch is refused before any statement
// by check.
func (Commits) ApplyDirectory(c DirectoryCommit) db.Write[Applied] {
	return func(tx db.Tx) (Applied, error) {
		if err := c.check(); err != nil {
			return Applied{}, err
		}
		cur, ok, err := byID(tx, c.Scan)
		if err != nil {
			return Applied{}, err
		}
		if !ok {
			return Applied{}, scan.DecideAbsentProgress(false)
		}
		// The cell first: a scan that is not running writes no entry.
		if _, err := scan.DecideProgress(cur, false); err != nil {
			return Applied{}, err
		}
		var out Applied
		skipped := map[string]bool{}
		for _, g := range c.Gone {
			stale, err := vanish(tx, g.Absent, g.Row.ID, g.Row.Revision, g.Event, &out)
			if err != nil {
				return Applied{}, err
			}
			if stale {
				skipped[g.Row.PathKey] = true
			}
		}
		ev := assetstore.Entries{}
		for _, w := range c.Writes {
			if w.Event == asset.EntryOnA1FileAppeared {
				if skipped[w.Seen.Key] {
					// The write at a stale row's key is skipped and counted with it.
					out.Stale++
					continue
				}
				state := asset.EntryPendingHash
				if w.Seen.Kind == asset.Directory {
					state = asset.EntryPresent
				}
				if _, err := ev.Insert(tx, assetstore.NewEntry{
					Event: asset.EntryOnA1FileAppeared, Repository: cur.Repository, Path: w.Seen.Path, PathKey: w.Seen.Key,
					ParentKey: w.ParentKey, Kind: w.Seen.Kind, Stat: w.Seen.Stat, State: state,
				}); err != nil {
					return Applied{}, fmt.Errorf("insert entry %s: %w", w.Seen.Path, err)
				}
				continue
			}
			if skipped[w.Row.PathKey] {
				out.Stale++
				continue
			}
			_, err := ev.Observe(tx, w.Row.ID, w.Row.Revision, w.Event, assetstore.Observation{Path: w.Seen.Path, Stat: w.Seen.Stat})
			if errors.Is(err, assetstore.ErrStale) {
				out.Stale++
				continue
			}
			if err != nil {
				return Applied{}, fmt.Errorf("observe entry %s: %w", w.Seen.Path, err)
			}
		}
		counters := c.Counters.Add(out.Vanished)
		out.Scan, err = advance(tx, Progress{Scan: c.Scan, Cursor: c.Cursor, Counters: counters})
		return out, err
	}
}

// observation reports the events of a walk that re-record a live or missing
// row: A2, A3, A4a and A4b.
func observation(ev asset.EntryEvent) bool {
	return ev == asset.EntryOnA2TupleChanged || ev == asset.EntryOnA3Unchanged ||
		ev == asset.EntryOnA4aFileReturnedUnchanged || ev == asset.EntryOnA4bFileReturnedChanged
}

// vanish applies the proven absence of an entry and counts what it did: an
// entry that became missing counts missing; a file entry deleted because its
// Asset is present elsewhere (and not because the Trash holds it at that path)
// counts moved (legacy: removeEntryTx). stale reports a row that is not there
// or whose revision moved: it is counted and skipped. Any other refusal of
// MarkMissing (a proof that does not cover the row) is an error.
func vanish(tx db.Tx, absent proof.Absence, entry id.ID, revision int64, ev asset.EntryEvent, out *Applied) (stale bool, err error) {
	e, err := (assetstore.Entries{}).Get(tx, entry)
	if errors.Is(err, assetstore.ErrNotFound) {
		out.Stale++
		return true, nil
	}
	if err != nil {
		return false, err
	}
	twin, elsewhere := false, false
	if e.Kind == asset.File && !e.AssetID.IsZero() {
		if twin, err = (assetstore.Entries{}).HasTrashedAt(tx, e.AssetID, e.Repository, e.PathKey, e.ID); err != nil {
			return false, err
		}
		if elsewhere, err = (assetstore.Entries{}).HasOtherPresent(tx, e.AssetID, e.ID); err != nil {
			return false, err
		}
	}
	v, err := assetstore.MarkMissing(tx, absent, entry, revision, ev)
	if errors.Is(err, assetstore.ErrStale) || errors.Is(err, assetstore.ErrNotFound) {
		out.Stale++
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("vanish entry %s: %w", e.Path, err)
	}
	switch {
	case !v.Deleted && e.State != asset.EntryMissing:
		out.Vanished.Missing++
	case v.Deleted && elsewhere && !twin:
		out.Vanished.Moved++
	}
	return false, nil
}

// SweepCommit is one page of a vanished directory's subtree.
type SweepCommit struct {
	Scan id.ID
	// Directory is the vanished directory's row; Absent is the proof of it,
	// minted again for this page (the old per-page marker check), and covers
	// every row below its path.
	Directory scan.Row
	Absent    proof.Absence
	// Rows are the live rows at or below the vanished directory, a page in
	// descending path order (asset/store Entries.LiveUnder): every row below a
	// directory row before it, the vanished directory's own row last.
	Rows   []scan.Row
	Cursor *string
}

// Sweep is `sweep`: every row of the page is marked missing, or removed when
// it is a directory, unbound, a copy or held by the Trash at its path, by
// assetstore.MarkMissing in the page's order, and the scan's status is
// sweeping, in one transaction (legacy: walk.go sweep, :744-772). MarkMissing
// refuses a directory row while a live row is below it, so a page that ends
// before the directory leaves it live and the next walk sweeps again.
func (Commits) Sweep(c SweepCommit) db.Write[Applied] {
	return func(tx db.Tx) (Applied, error) {
		switch {
		case c.Directory.Kind != asset.Directory || c.Directory.Path == "":
			return Applied{}, fmt.Errorf("%w: a sweep names the vanished directory's row", scan.ErrInvalid)
		case !c.Absent.Valid() || !c.Absent.Dir():
			return Applied{}, fmt.Errorf("%w: a sweep needs the absence proof of a directory", scan.ErrInvalid)
		}
		for _, r := range c.Rows {
			if !scan.Within(c.Directory.Path, r.Path) {
				return Applied{}, fmt.Errorf("%w: %s is not at or below %s", scan.ErrInvalid, r.Path, c.Directory.Path)
			}
		}
		cur, ok, err := byID(tx, c.Scan)
		if err != nil {
			return Applied{}, err
		}
		if !ok {
			return Applied{}, scan.DecideAbsentProgress(true)
		}
		if !c.Absent.Covers(cur.Repository, c.Directory.Path, true) {
			return Applied{}, fmt.Errorf("%w: the proof does not cover %s", scan.ErrInvalid, c.Directory.Path)
		}
		if _, err := scan.DecideProgress(cur, true); err != nil {
			return Applied{}, err
		}
		var out Applied
		for _, r := range c.Rows {
			if _, err := vanish(tx, c.Absent, r.ID, r.Revision, asset.EntryOnA6VanishedSoleCopy, &out); err != nil {
				return Applied{}, err
			}
		}
		out.Scan, err = advance(tx, Progress{Scan: c.Scan, Sweeping: true, Cursor: c.Cursor, Counters: out.Vanished})
		return out, err
	}
}

// KnownContent is a file Lumilio committed into a Repository itself, from an
// upload or a cloud import, with its content already hashed from the handle it
// committed: binding it needs no rehash (legacy: known.go KnownContent).
type KnownContent struct {
	Repository id.ID
	Owner      owner.UserID
	// Path, PathKey and ParentKey are the file's repository-relative path and
	// the keys of it and of its directory under the Repository's volume rule.
	Path, PathKey, ParentKey string
	Type                     asset.Type
	MimeType                 string
	FullHash                 string // 64 hex digits, lower-cased here
	// Stat is a stat of the committed file taken after the commit; its
	// CheckedNS is set here.
	Stat asset.Stat
	// Commit is the staging commit this bind completes in the same transaction
	// (repository-staging-commit `complete`); zero for none.
	Commit id.ID
}

// KnownBound is what a known-content bind did.
type KnownBound struct {
	Entry, Asset, Content id.ID
	Created               bool
	// CopyFrom is the Asset whose user facts (metadata, album memberships,
	// tags) the new Asset inherits under the in-place carry-over rule (rule 2),
	// or zero. BindKnownContent copies nothing: the caller, built after
	// album, does (DESIGN 6.3, amendment 449).
	CopyFrom id.ID
}

func (k KnownContent) check() error {
	bad := func(format string, a ...any) error {
		return fmt.Errorf("%w: "+format, append([]any{scan.ErrInvalid}, a...)...)
	}
	switch {
	case k.Repository.IsZero() || k.Owner <= 0:
		return bad("known content needs a repository and an owner")
	case k.Path == "" || k.PathKey == "":
		return bad("known content needs its path and its key")
	case len(k.FullHash) != 64 || k.Stat.Size < 0:
		return bad("known content needs a stable identity")
	case !k.Type.Valid() || k.MimeType == "":
		return bad("known content needs a media type")
	}
	return nil
}

// BindKnown indexes a file Lumilio just committed, in one transaction: the
// entry is upserted (event B4: a new present row, or the live row re-observed
// as pending_hash and bound) and bound to its Asset under the same rules as a
// scan's hash commit, including the in-place carry-over rule and reactivation
// of an Asset whose content was already known; every ancestor directory gets
// its row (B7, inside asset/store.Bind). The hash progress is credited to the
// latest scan, and the staging commit of the file, when named, is completed in
// the same transaction (amendment 446). It is idempotent for a repeated commit.
//
// It copies nothing and restores nothing: a new Asset that inherits another's
// user facts (the carry-over rule 2) says so in KnownBound.CopyFrom, and
// upload/compose.BindKnown, which calls this inside its own transaction and is
// built after album, copies metadata, album memberships and tags and then
// restores the sidecar, last (DESIGN 6.3, amendments 449, 450). Its only
// caller is there (rule sole-caller), so it takes the caller's transaction.
func BindKnownContent(tx db.Tx, scope owner.Scope, k KnownContent) (KnownBound, error) {
	if err := k.check(); err != nil {
		return KnownBound{}, err
	}
	if !scope.Sees(k.Owner) {
		return KnownBound{}, fmt.Errorf("%w: the scope does not see owner %d", scan.ErrInvalid, k.Owner)
	}
	hash := strings.ToLower(k.FullHash)
	// Lumilio wrote the file itself, so no other writer can race its mtime:
	// it is recorded as checked past the racy window and the next scan does
	// not rehash it (legacy: hashCommit.checkedNs).
	st := k.Stat
	st.CheckedNS = max(tx.Now().UnixNano(), st.MtimeNS+scan.RacyGranularity.Nanoseconds()+1)
	binding := assetstore.Binding{
		Owner: k.Owner, Content: assetstore.Content{FullHash: hash, Size: st.Size}, Type: k.Type, MimeType: k.MimeType,
		OriginalFilename: path.Base(k.Path), TakenTime: time.Unix(0, st.MtimeNS),
	}
	row, live, err := (assetstore.Entries{}).LiveByKey(tx, k.Repository, k.PathKey)
	if err != nil {
		return KnownBound{}, err
	}
	if live {
		if row.Kind != asset.File {
			return KnownBound{}, fmt.Errorf("known content path %s is a directory in the catalog", k.Path)
		}
		seen, err := (assetstore.Entries{}).Observe(tx, row.ID, row.Revision, asset.EntryOnA2TupleChanged,
			assetstore.Observation{Path: k.Path, Stat: st})
		if err != nil {
			return KnownBound{}, fmt.Errorf("observe known content %s: %w", k.Path, err)
		}
		binding.Existing = &assetstore.ExistingEntry{ID: seen.ID, Revision: seen.Revision, Stat: st, Known: true}
	} else {
		binding.New = &assetstore.NewEntry{
			Event: asset.EntryOnB4KnownContentBind, Repository: k.Repository, Path: k.Path, PathKey: k.PathKey,
			ParentKey: k.ParentKey, Kind: asset.File, Stat: st, State: asset.EntryPresent,
		}
	}
	bound, err := pipelinestore.Bind(tx, binding)
	if err != nil {
		return KnownBound{}, fmt.Errorf("bind known content %s: %w", k.Path, err)
	}
	out := KnownBound{Entry: bound.Entry, Asset: bound.Asset, Content: bound.Content, Created: bound.Created, CopyFrom: bound.CopyFrom}
	if _, err := creditHash(tx, k.Repository, HashCredit{Bytes: st.Size, Moved: bound.SupersededMissing}); err != nil {
		return KnownBound{}, err
	}
	if !k.Commit.IsZero() {
		if _, err := (uploadstore.StagingCommits{}).Complete(scope, k.Commit, bound.Entry, bound.Asset)(tx); err != nil {
			return KnownBound{}, fmt.Errorf("complete staging commit: %w", err)
		}
	}
	return out, nil
}
