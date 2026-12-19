package store

import (
	"errors"
	"fmt"
	"strings"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/proof"
)

// Entries is the only writer of repository_entries: machine repository-entry
// (DESIGN 5.4). Every write names the event of its cell, asks the table
// whether the event takes the row from its state to the one written
// (asset.GuardEntry), writes, and recomputes the lifecycle of the Assets it
// touched in the same transaction (asset-lifecycle L1 to L4). Writes that the
// scan and the hash pass make are a compare-and-swap on revision (ErrStale);
// the trash commits match by state, as the old ones did.
//
// The bind of an entry to content and an Asset (B1, B4) is Bind, and a purge
// (D1, D2) is Purge: package-level functions with one caller each (DESIGN 6.3).
type Entries struct{}

// Get reads an entry; ErrNotFound when there is none.
func (Entries) Get(q db.Query, eid id.ID) (Entry, error) {
	r, err := entryByID(q, entryByIDParams{EntryID: eid.String()})
	if errors.Is(err, db.ErrNoRows) {
		return Entry{}, ErrNotFound
	}
	if err != nil {
		return Entry{}, err
	}
	return toEntry(r)
}

// Children lists the live and missing rows of one directory, for the walk's
// diff; trashed rows are not part of the tree.
func (Entries) Children(q db.Query, repository id.ID, parentKey string) ([]Entry, error) {
	rows, err := entryChildren(q, entryChildrenParams{RepositoryID: repository.String(), ParentKey: parentKey})
	return toEntries(rows, err, func(r entryChildrenRow) entryRow { return entryRow(r) })
}

// LiveByKey reads the pending_hash or present row at a path key.
func (Entries) LiveByKey(q db.Query, repository id.ID, pathKey string) (Entry, bool, error) {
	r, err := liveEntryByKey(q, liveEntryByKeyParams{RepositoryID: repository.String(), PathKey: pathKey})
	if errors.Is(err, db.ErrNoRows) {
		return Entry{}, false, nil
	}
	e, err := oneEntry(r, err, func(r liveEntryByKeyRow) entryRow { return entryRow(r) })
	return e, err == nil, err
}

// PendingHash lists the entries a hash pass has to bind, by entry id.
func (Entries) PendingHash(q db.Query, repository id.ID, limit int64) ([]Entry, error) {
	rows, err := pendingHashEntries(q, pendingHashEntriesParams{RepositoryID: repository.String(), Limit: limit})
	return toEntries(rows, err, func(r pendingHashEntriesRow) entryRow { return entryRow(r) })
}

// LiveUnder lists a page of the live rows at or below a vanished directory in
// descending path order, so every row below a directory comes before it and
// the directory's own row is last (amendment 449). before, when not empty,
// keeps the rows whose path sorts before it: the next page passes the last
// path of the previous one.
func (Entries) LiveUnder(q db.Query, repository id.ID, directory, before string, limit int64) ([]Entry, error) {
	rows, err := liveEntriesUnder(q, liveEntriesUnderParams{RepositoryID: repository.String(), Directory: directory, Before: before, Limit: limit})
	return toEntries(rows, err, func(r liveEntriesUnderRow) entryRow { return entryRow(r) })
}

// PresentForAsset lists the present file entries media I/O may open, in a
// stable order.
func (Entries) PresentForAsset(q db.Query, aid id.ID) ([]Entry, error) {
	a := aid.String()
	rows, err := presentEntriesForAsset(q, presentEntriesForAssetParams{AssetID: &a})
	return toEntries(rows, err, func(r presentEntriesForAssetRow) entryRow { return entryRow(r) })
}

// ForAssets lists every file entry of the Assets, for a delete's preflight.
func (Entries) ForAssets(q db.Query, ids []id.ID) ([]Entry, error) {
	// sqlc:unsupported json_each the id list is a json_each table
	return entries(q.Rows(`SELECT entry_id, repository_id, path, path_key, parent_key, kind, size, mtime_ns, ctime_ns, file_id, stat_checked_ns, state, content_id, quick_fingerprint, quick_fingerprint_version, asset_id, revision, missing_since, trash_id, updated_at FROM repository_entries
		WHERE asset_id IN (SELECT value FROM json_each(?1)) AND kind = 'file' ORDER BY asset_id, repository_id, path`, db.IDsParam(ids)))
}

// InState lists the entries of the Assets that are in a state.
func (Entries) InState(q db.Query, ids []id.ID, state asset.EntryState) ([]Entry, error) {
	if !state.Stored() {
		return nil, fmt.Errorf("%w: entry state %q", ErrInvalid, state)
	}
	// sqlc:unsupported json_each the id list is a json_each table
	return entries(q.Rows(`SELECT entry_id, repository_id, path, path_key, parent_key, kind, size, mtime_ns, ctime_ns, file_id, stat_checked_ns, state, content_id, quick_fingerprint, quick_fingerprint_version, asset_id, revision, missing_since, trash_id, updated_at FROM repository_entries
		WHERE asset_id IN (SELECT value FROM json_each(?1)) AND state = ?2 ORDER BY asset_id, repository_id, path`,
		db.IDsParam(ids), string(state)))
}

// MissingIn lists the missing file entries of a Repository, by entry id.
func (Entries) MissingIn(q db.Query, repository id.ID, limit int64) ([]Entry, error) {
	rows, err := missingEntriesIn(q, missingEntriesInParams{RepositoryID: repository.String(), Limit: limit})
	return toEntries(rows, err, func(r missingEntriesInRow) entryRow { return entryRow(r) })
}

// Trashed lists the trashed entries of a Repository (all when zero) of an
// owner (all when 0), by entry id, after an entry id.
func (Entries) Trashed(q db.Query, repository id.ID, user int64, after id.ID, limit int64) ([]Entry, error) {
	rows, err := trashedEntries(q, trashedEntriesParams{RepositoryID: optional(repository), OwnerID: user, After: afterText(after), Limit: limit})
	return toEntries(rows, err, func(r trashedEntriesRow) entryRow { return entryRow(r) })
}

func afterText(i id.ID) string {
	if i.IsZero() {
		return ""
	}
	return i.String()
}

// PresentByContent lists the present files of a Repository whose bound
// content has exactly this hash and size.
func (Entries) PresentByContent(q db.Query, repository id.ID, fullHash string, size int64) ([]Entry, error) {
	rows, err := presentEntriesByContent(q, presentEntriesByContentParams{
		RepositoryID: repository.String(), HashAlgorithm: asset.HashAlgorithm, FullHash: fullHash, FileSize: size,
	})
	return toEntries(rows, err, func(r presentEntriesByContentRow) entryRow { return entryRow(r) })
}

// CountWithTrashID counts the entries that name a trash id: more than none
// means the move was committed already.
func (Entries) CountWithTrashID(q db.Query, trashID id.ID) (int64, error) {
	t := trashID.String()
	r, err := countEntriesWithTrashID(q, countEntriesWithTrashIDParams{TrashID: &t})
	return r.Count, err
}

// HasOtherPresent reports whether the Asset has a present entry besides one.
func (Entries) HasOtherPresent(q db.Query, aid, except id.ID) (bool, error) {
	a := aid.String()
	r, err := countOtherPresentEntries(q, countOtherPresentEntriesParams{AssetID: &a, EntryID: except.String()})
	return r.Count > 0, err
}

// HasTrashedAt reports whether the Asset has a trashed entry, other than one,
// at a path key of a Repository.
func (Entries) HasTrashedAt(q db.Query, aid, repository id.ID, pathKey string, except id.ID) (bool, error) {
	a := aid.String()
	r, err := countOtherTrashedAt(q, countOtherTrashedAtParams{AssetID: &a, RepositoryID: repository.String(), PathKey: pathKey, EntryID: except.String()})
	return r.Count > 0, err
}

// RekeyPage lists one entry-id-ordered page of every row of a Repository,
// whatever its state, for the volume-semantics preflight and rekey.
func (Entries) RekeyPage(q db.Query, repository, after id.ID, limit int64) ([]Entry, error) {
	rows, err := entryRekeyPage(q, entryRekeyPageParams{RepositoryID: repository.String(), After: afterText(after), Limit: limit})
	return toEntries(rows, err, func(r entryRekeyPageRow) entryRow { return entryRow(r) })
}

// NewEntry is a row to insert. Event is the cell of (none) the insert takes:
// A1 for a file the walk saw (pending_hash) or a directory (present), B6 for
// the missing row a rebind leaves behind (its tuple is cleared, amendment
// 017), C1 for the trashed row a trash commit inserts when no row matched,
// C4 for the trashed row an adoption inserts.
type NewEntry struct {
	Event      asset.EntryEvent
	Repository id.ID
	Path       string
	PathKey    string
	ParentKey  string
	Kind       asset.EntryKind
	Stat       asset.Stat
	State      asset.EntryState
	Content    id.ID // B6, C1, C4: the binding
	Asset      id.ID
	TrashID    id.ID // C1, C4
}

func (n NewEntry) check() error {
	bad := func(format string, a ...any) error {
		return fmt.Errorf("%w: "+format, append([]any{ErrInvalid}, a...)...)
	}
	if n.Repository.IsZero() || n.Path == "" || n.PathKey == "" {
		return bad("an entry names a repository, a path and its key")
	}
	if n.Kind != asset.File && n.Kind != asset.Directory {
		return bad("entry kind %q", n.Kind)
	}
	if !n.State.Stored() {
		return bad("entry state %q", n.State)
	}
	if (n.Content.IsZero()) != (n.Asset.IsZero()) {
		return bad("an entry is bound to a content and an Asset, or to neither")
	}
	if n.Event == asset.EntryOnB7AncestorDirectoryEnsured {
		return bad("B7 is written only by EnsureDirectories, with its own ancestors")
	}
	if n.Event == asset.EntryOnA1FileAppeared {
		want := asset.EntryPendingHash
		if n.Kind == asset.Directory {
			want = asset.EntryPresent
		}
		if n.State != want || !n.Asset.IsZero() {
			return bad("a new %s is %s and unbound", n.Kind, want)
		}
		return nil
	}
	if n.Event == asset.EntryOnB6ContentReplacedKeepMissing {
		if n.State != asset.EntryMissing || n.Kind != asset.File || n.Asset.IsZero() {
			return bad("B6 inserts a bound missing file")
		}
		return nil
	}
	if n.Event == asset.EntryOnC1TrashCommit || n.Event == asset.EntryOnC4AdoptInsert {
		if n.State != asset.EntryTrashed || n.Kind != asset.File || n.Asset.IsZero() || n.TrashID.IsZero() {
			return bad("%s inserts a bound trashed file with a trash id", n.Event)
		}
		return nil
	}
	return bad("event %q does not insert an entry", n.Event)
}

// Insert writes a new entry (revision 1) and recomputes the lifecycle of its
// Asset. A pending_hash or present insert at a path key that a live row holds
// is the (none) cell's refusal, the unique live path (amendment 527):
// ErrRefused wrapping the *table.Refusal, nothing written.
//
// B6 (a bound missing file) is refused with ErrInvalid: only MarkMissing and
// Bind's B6 insert write missing (DESIGN 11, INV-37).
func (e Entries) Insert(tx db.Tx, n NewEntry) (Entry, error) {
	if n.Event == asset.EntryOnB6ContentReplacedKeepMissing {
		return Entry{}, fmt.Errorf("%w: B6 is written only by Bind", ErrInvalid)
	}
	return e.insertChecked(tx, n)
}

// insertChecked is Insert without the B6 refusal: Bind's own path.
func (e Entries) insertChecked(tx db.Tx, n NewEntry) (Entry, error) {
	if err := n.check(); err != nil {
		return Entry{}, err
	}
	return e.insert(tx, n, db.TimeOf(tx.Now()))
}

// insert steps the insert from (none) (asset.DecideEntryWrite) with the fact
// its fence reads: whether a live row holds the path key when the new row
// would hold it too. A1's cell refuses a taken key; B4 and B7, whose writers
// read the key in the same transaction, name no refusal (ErrNoOutcome). at is
// the row's instant: the transaction's, but for an adoption's bind (amendment
// 541).
func (Entries) insert(tx db.Tx, n NewEntry, at db.Time) (Entry, error) {
	taken := false
	if n.State.HoldsLivePath() {
		live, err := liveAtKey(tx, n.Repository, n.PathKey)
		if err != nil {
			return Entry{}, err
		}
		taken = live > 0
	}
	if err := asset.DecideEntryWrite(asset.EntryNone, n.Event, n.State, taken); err != nil {
		return Entry{}, fmt.Errorf("insert entry at %q: %w", n.PathKey, err)
	}
	st := n.Stat
	if n.Event == asset.EntryOnB6ContentReplacedKeepMissing {
		st = asset.Stat{} // the row records no tuple (amendment 017)
	}
	var missing db.Time
	if n.State == asset.EntryMissing {
		missing = at
	}
	eid := tx.NewID()
	err := insertEntry(tx, insertEntryParams{
		EntryID: eid.String(), RepositoryID: n.Repository.String(), Path: n.Path, PathKey: n.PathKey, ParentKey: n.ParentKey,
		Kind: string(n.Kind), Size: st.Size, MtimeNs: st.MtimeNS, CtimeNs: st.CtimeNS, FileID: st.FileID,
		StatCheckedNs: st.CheckedNS, State: string(n.State), ContentID: optional(n.Content), QuickFingerprint: st.QuickFingerprint,
		QuickFingerprintVersion: st.QuickFingerprintVersion, AssetID: optional(n.Asset), MissingSince: missing,
		TrashID: optional(n.TrashID), UpdatedAt: at,
	})
	if err != nil {
		return Entry{}, fmt.Errorf("insert entry: %w", err)
	}
	if err := recompute(tx, n.Asset); err != nil {
		return Entry{}, err
	}
	return Entries{}.Get(tx, eid)
}

// EnsureDirectories is event B7 for each ancestor directory of the file at
// path, outermost first: a present, unbound directory row with no stat tuple at
// every ancestor key that has no live (pending_hash or present) row; a key with
// a live row of any kind is left as it is. It returns how many rows it
// inserted. path and pathKey are repository-relative and split into the same
// number of names (a key is made name by name and no name key holds "/"); a
// pair that does not, or an empty path, is refused before any statement
// (legacy: storage/scan/known.go:140-169).
func (e Entries) EnsureDirectories(tx db.Tx, repository id.ID, path, pathKey string) (int, error) {
	if repository.IsZero() || path == "" || pathKey == "" {
		return 0, fmt.Errorf("%w: B7 names a repository, a path and its key", ErrInvalid)
	}
	names, keys := strings.Split(path, "/"), strings.Split(pathKey, "/")
	if len(names) != len(keys) {
		return 0, fmt.Errorf("%w: B7 path %q and key %q have different element counts", ErrInvalid, path, pathKey)
	}
	for i := range names {
		if names[i] == "" || keys[i] == "" {
			return 0, fmt.Errorf("%w: B7 path %q has an empty element", ErrInvalid, path)
		}
	}
	made := 0
	for i := 1; i < len(names); i++ { // the ancestors: every proper prefix
		dir, key := strings.Join(names[:i], "/"), strings.Join(keys[:i], "/")
		live, err := liveAtKey(tx, repository, key)
		if err != nil {
			return made, err
		}
		if live > 0 {
			continue // B7 on pending_hash / present: no write
		}
		if err := asset.GuardEntry(asset.EntryNone, asset.EntryOnB7AncestorDirectoryEnsured, asset.EntryPresent); err != nil {
			return made, err
		}
		if _, err := e.insert(tx, NewEntry{
			Event: asset.EntryOnB7AncestorDirectoryEnsured, Repository: repository, Path: dir, PathKey: key,
			ParentKey: strings.Join(keys[:i-1], "/"), Kind: asset.Directory, State: asset.EntryPresent,
		}, db.TimeOf(tx.Now())); err != nil {
			return made, err
		}
		made++
	}
	return made, nil
}

// liveAtKey counts the live (pending_hash or present) rows at a path key.
func liveAtKey(q db.Query, repository id.ID, pathKey string) (int64, error) {
	r, err := countLiveAtKey(q, countLiveAtKeyParams{RepositoryID: repository.String(), PathKey: pathKey})
	return r.Count, err
}

// load reads an entry for a compare-and-swap: ErrStale when it is gone or its
// revision is not the one the caller saw.
func load(tx db.Tx, eid id.ID, revision int64) (Entry, error) {
	e, err := Entries{}.Get(tx, eid)
	if errors.Is(err, ErrNotFound) {
		return Entry{}, ErrStale
	}
	if err != nil {
		return Entry{}, err
	}
	if revision != 0 && e.Revision != revision {
		return Entry{}, ErrStale
	}
	return e, nil
}

// Observation is what the walk saw of an entry's path.
type Observation struct {
	Path string // the path as last seen (a case-only rename changes it)
	Stat asset.Stat
}

// Observe records what a walk saw of a live or missing entry: A2 (a changed
// tuple: a file goes to pending_hash, a directory stays present), A3 (an
// unchanged tuple: the row is re-recorded in its state), A4a (a missing file
// returned unchanged: present) and A4b (returned changed: pending_hash). The
// binding is kept so the hash commit applies the in-place carry-over rule.
// An observe that makes the row pending_hash or present while another live
// row holds its path key is the observed row's cell refusal, the unique live
// path (amendment 527: unsupported x A2, missing x A4a and A4b): ErrRefused
// wrapping the *table.Refusal, the row unchanged.
func (Entries) Observe(tx db.Tx, eid id.ID, revision int64, ev asset.EntryEvent, o Observation) (Entry, error) {
	cur, err := load(tx, eid, revision)
	if err != nil {
		return Entry{}, err
	}
	to := cur.State
	if ev == asset.EntryOnA2TupleChanged {
		if cur.Kind == asset.File {
			to = asset.EntryPendingHash
		}
	} else if ev == asset.EntryOnA4aFileReturnedUnchanged {
		to = asset.EntryPresent
	} else if ev == asset.EntryOnA4bFileReturnedChanged {
		to = asset.EntryPendingHash
	} else if ev != asset.EntryOnA3Unchanged {
		return Entry{}, fmt.Errorf("%w: event %q is not an observation", ErrInvalid, ev)
	}
	taken := false
	if to.HoldsLivePath() {
		live, err := liveAtKey(tx, cur.Repository, cur.PathKey)
		if err != nil {
			return Entry{}, err
		}
		if cur.State.HoldsLivePath() {
			live-- // the row itself
		}
		taken = live > 0
	}
	if err := asset.DecideEntryWrite(cur.State, ev, to, taken); err != nil {
		return Entry{}, fmt.Errorf("observe entry %s: %w", eid, err)
	}
	if o.Path == "" {
		o.Path = cur.Path
	}
	n, err := observeEntry(tx, observeEntryParams{
		EntryID: eid.String(), Path: o.Path, Size: o.Stat.Size, MtimeNs: o.Stat.MtimeNS, CtimeNs: o.Stat.CtimeNS,
		FileID: o.Stat.FileID, StatCheckedNs: o.Stat.CheckedNS, State: string(to), UpdatedAt: db.TimeOf(tx.Now()),
		CheckedRevision: cur.Revision,
	})
	if err != nil {
		return Entry{}, fmt.Errorf("observe entry: %w", err)
	}
	if n != 1 {
		return Entry{}, ErrStale
	}
	if err := recompute(tx, cur.AssetID); err != nil {
		return Entry{}, err
	}
	return Entries{}.Get(tx, eid)
}

// Vanished is what a walk did to an entry whose file it proved absent.
type Vanished struct {
	Deleted bool // the entry is gone; false: it is now missing
}

// MarkMissing applies a proven absence to one live entry (amendment 449): ev
// is A6 or A7 (the file or directory is gone; asset.DecideVanish chooses
// which from the facts read here) or A8 (the path holds the other kind). It
// is the only function of the package that writes missing, besides Bind's B6
// insert, which claims no absence. Refused before any statement: an invalid
// proof or another event (ErrInvalid). Then a row that is not there
// (ErrNotFound) or whose revision moved (ErrStale), a row the proof
// does not cover (ErrInvalid), and a directory row while a live row is below
// its path (ErrStale: a sweep goes children first). A moved revision is
// stepped (asset.DecideVanishStep) before it answers ErrStale, nothing
// written (amendment 492).
func MarkMissing(tx db.Tx, absent proof.Absence, eid id.ID, revision int64, ev asset.EntryEvent) (Vanished, error) {
	if !absent.Valid() {
		return Vanished{}, fmt.Errorf("%w: an absence proof is required", ErrInvalid)
	}
	if ev != asset.EntryOnA6VanishedSoleCopy && ev != asset.EntryOnA7VanishedDropped && ev != asset.EntryOnA8KindChanged {
		return Vanished{}, fmt.Errorf("%w: event %q is not a vanish", ErrInvalid, ev)
	}
	cur, err := Entries{}.Get(tx, eid)
	if err != nil {
		return Vanished{}, err
	}
	moved := revision != 0 && cur.Revision != revision
	if !moved {
		if !absent.Covers(cur.Repository, cur.Path, cur.Kind == asset.Directory) {
			return Vanished{}, fmt.Errorf("%w: the absence proof does not cover entry %s", ErrInvalid, eid)
		}
		if cur.Kind == asset.Directory {
			below, err := countLiveBelow(tx, countLiveBelowParams{RepositoryID: cur.Repository.String(), Directory: cur.Path})
			if err != nil {
				return Vanished{}, fmt.Errorf("count live rows below a directory: %w", err)
			}
			if below.Count > 0 {
				return Vanished{}, ErrStale
			}
		}
	}
	facts := asset.VanishFacts{Kind: cur.Kind, Bound: !cur.AssetID.IsZero()}
	if facts.Bound {
		if facts.OtherPresent, err = (Entries{}).HasOtherPresent(tx, cur.AssetID, cur.ID); err != nil {
			return Vanished{}, err
		}
		if facts.TrashedTwin, err = (Entries{}).HasTrashedAt(tx, cur.AssetID, cur.Repository, cur.PathKey, cur.ID); err != nil {
			return Vanished{}, err
		}
	}
	step, err := asset.DecideVanishStep(cur.State, ev, moved, facts)
	switch {
	case moved && errors.Is(err, asset.ErrRefused):
		return Vanished{}, ErrStale // trashed, missing: the cell's refusal; nothing written
	case err != nil:
		return Vanished{}, err // not moved: the cell's refusal; ErrNoOutcome: a design error
	case moved:
		return Vanished{}, ErrStale // the cell's -> s (present, pending_hash); nothing written (amendment 492)
	case step.To == cur.State:
		return Vanished{}, nil // missing x A8: the row is not matched (legacy storage/scan/walk.go:527)
	case step.To == asset.EntryGone:
		n, err := deleteEntryAtRevision(tx, deleteEntryAtRevisionParams{EntryID: eid.String(), Revision: cur.Revision})
		if err != nil {
			return Vanished{}, fmt.Errorf("delete vanished entry: %w", err)
		}
		if n != 1 {
			return Vanished{}, ErrStale
		}
		return Vanished{Deleted: true}, recompute(tx, cur.AssetID)
	}
	// A row that was never hashed under its last tuple keeps no tuple, so a
	// file that returns is hashed (amendment 017).
	clearTuple := cur.State == asset.EntryPendingHash || cur.State == asset.EntryUnsupported
	n, err := markEntryMissing(tx, markEntryMissingParams{
		EntryID: eid.String(), MissingSince: db.TimeOf(tx.Now()), Revision: cur.Revision, Clear: boolInt(clearTuple),
	})
	if err != nil {
		return Vanished{}, fmt.Errorf("mark entry missing: %w", err)
	}
	if n != 1 {
		return Vanished{}, ErrStale
	}
	return Vanished{}, recompute(tx, cur.AssetID)
}

// Unsupported records that the hash pass found the file not a supported
// media type (B2): pending_hash to unsupported, the binding kept, the tuple
// the file was read under recorded.
func (Entries) Unsupported(tx db.Tx, eid id.ID, revision int64, st asset.Stat) error {
	cur, err := load(tx, eid, revision)
	if err != nil {
		return err
	}
	if err := asset.GuardEntry(cur.State, asset.EntryOnB2HashUnsupported, asset.EntryUnsupported); err != nil {
		return err
	}
	n, err := markEntryUnsupported(tx, markEntryUnsupportedParams{
		EntryID: eid.String(), Size: st.Size, MtimeNs: st.MtimeNS, CtimeNs: st.CtimeNS, FileID: st.FileID,
		StatCheckedNs: st.CheckedNS, UpdatedAt: db.TimeOf(tx.Now()), CheckedRevision: cur.Revision,
	})
	if err != nil {
		return fmt.Errorf("mark entry unsupported: %w", err)
	}
	if n != 1 {
		return ErrStale
	}
	return recompute(tx, cur.AssetID)
}

// TrashCommit is a file moved into the Repository trash, as the journal or
// its recovery commits it.
type TrashCommit struct {
	Entry   id.ID
	Asset   id.ID
	Content id.ID // the moved file's content
	TrashID id.ID
}

// TrashOutcome says what a TrashCommit did.
type TrashOutcome int

const (
	// Trashed: the entry took C1 and is trashed.
	Trashed TrashOutcome = iota + 1
	// Recorded: a row already names the trash id, so the move was committed
	// (one move committed twice: amendment 042); nothing was written.
	Recorded
	// NeedsRow: no row matched the entry, the Asset and the content in a state
	// C1 takes, and none names the trash id: the caller inserts a trashed row
	// bound by content through Bind (amendment 019).
	NeedsRow
)

// Trash commits a move to the trash (C1): present or missing to trashed by the
// entry, its Asset and the moved file's content, whatever the revision.
func (Entries) Trash(tx db.Tx, c TrashCommit) (TrashOutcome, error) {
	if c.Entry.IsZero() || c.Asset.IsZero() || c.Content.IsZero() || c.TrashID.IsZero() {
		return 0, fmt.Errorf("%w: a trash commit names entry, Asset, content and trash id", ErrInvalid)
	}
	cur, err := Entries{}.Get(tx, c.Entry)
	switch {
	case errors.Is(err, ErrNotFound):
		cur = Entry{}
	case err != nil:
		return 0, err
	}
	if cur.ID == c.Entry && cur.AssetID == c.Asset && cur.ContentID == c.Content &&
		(cur.State == asset.EntryPresent || cur.State == asset.EntryMissing) {
		if err := asset.GuardEntry(cur.State, asset.EntryOnC1TrashCommit, asset.EntryTrashed); err != nil {
			return 0, err
		}
		if err := trashEntry(tx, trashEntryParams{EntryID: c.Entry.String(), TrashID: optional(c.TrashID), UpdatedAt: db.TimeOf(tx.Now())}); err != nil {
			return 0, fmt.Errorf("trash entry: %w", err)
		}
		return Trashed, recompute(tx, c.Asset)
	}
	n, err := Entries{}.CountWithTrashID(tx, c.TrashID)
	if err != nil {
		return 0, err
	}
	if n > 0 {
		return Recorded, nil
	}
	return NeedsRow, nil
}

// RestoreCommit is a trashed file moved back into the tree.
type RestoreCommit struct {
	Entry     id.ID
	Path      string
	PathKey   string
	ParentKey string
	Stat      asset.Stat // of the file at the restored path
}

// Restore commits a restore (C2): trashed to present when the file's tuple is
// the one the row had when it was trashed, else to pending_hash with the new
// stat (amendment 017). trash_id is cleared (the retention rows are the trash
// unit's).
func (Entries) Restore(tx db.Tx, c RestoreCommit) (Entry, error) {
	cur, err := Entries{}.Get(tx, c.Entry)
	if err != nil {
		return Entry{}, err
	}
	to := asset.RestoredState(cur.Stat, c.Stat)
	if err := asset.GuardEntry(cur.State, asset.EntryOnC2RestoreCommit, to); err != nil {
		return Entry{}, err
	}
	if err := restoreEntry(tx, restoreEntryParams{
		EntryID: c.Entry.String(), State: string(to), Path: c.Path, PathKey: c.PathKey, ParentKey: c.ParentKey,
		Size: c.Stat.Size, MtimeNs: c.Stat.MtimeNS, CtimeNs: c.Stat.CtimeNS, FileID: c.Stat.FileID,
		StatCheckedNs: c.Stat.CheckedNS, UpdatedAt: db.TimeOf(tx.Now()),
	}); err != nil {
		return Entry{}, fmt.Errorf("restore entry: %w", err)
	}
	if err := recompute(tx, cur.AssetID); err != nil {
		return Entry{}, err
	}
	// The Asset is active again: it needs the media item the Trash view and the
	// timeline show it by (legacy storage/scan/lifecycle.go:144-152, Activate in
	// assets/activation.go:48-69).
	if _, err := ensureMediaItem(tx, cur.AssetID, cur.Repository, db.TimeOf(tx.Now())); err != nil {
		return Entry{}, err
	}
	return Entries{}.Get(tx, c.Entry)
}

// DropRestored deletes the trashed row of a restore whose path a scan indexed
// first (C3), when the live row at the restore path key is bound to this
// Asset: that row is then the Asset's entry and the trashed one is redundant.
// When the live row is another Asset's, or there is none, the trashed row stays
// so the Asset keeps an entry (INV-33; DESIGN U10). It reports whether the row
// went.
func (Entries) DropRestored(tx db.Tx, eid id.ID, pathKey string) (bool, error) {
	cur, err := Entries{}.Get(tx, eid)
	if err != nil {
		return false, err
	}
	if err := asset.GuardEntry(cur.State, asset.EntryOnC3RestorePathTaken, asset.EntryGone); err != nil {
		return false, err
	}
	live, ok, err := Entries{}.LiveByKey(tx, cur.Repository, pathKey)
	if err != nil || !ok || live.AssetID.IsZero() || live.AssetID != cur.AssetID {
		return false, err
	}
	if err := deleteTrashedEntry(tx, deleteTrashedEntryParams{EntryID: eid.String()}); err != nil {
		return false, fmt.Errorf("drop restored entry: %w", err)
	}
	return true, recompute(tx, cur.AssetID)
}

// SupersedeUnbound deletes the unbound rows at a restore path (C7): a walk
// listed the restored file before the hash pass, as pending_hash, present or
// unsupported. A bound row there is C3's, and is not touched. It reports
// whether a row went.
func (Entries) SupersedeUnbound(tx db.Tx, repository id.ID, pathKey string) (bool, error) {
	rows, err := unboundEntriesAtKey(tx, unboundEntriesAtKeyParams{RepositoryID: repository.String(), PathKey: pathKey})
	found, err := toEntries(rows, err, func(r unboundEntriesAtKeyRow) entryRow { return entryRow(r) })
	if err != nil {
		return false, err
	}
	for _, cur := range found {
		if err := asset.GuardEntry(cur.State, asset.EntryOnC7RestoreSupersedesUnbound, asset.EntryGone); err != nil {
			return false, err
		}
		if err := deleteUnboundEntry(tx, deleteUnboundEntryParams{EntryID: cur.ID.String()}); err != nil {
			return false, fmt.Errorf("supersede unbound entry: %w", err)
		}
	}
	return len(found) > 0, nil
}

// SupersedeMissing deletes the Asset's missing rows at a path key of a
// Repository (C5): an adoption recorded a trashed row for the file a scan had
// marked missing. It deletes only while the Asset keeps another entry (the
// adopted trashed row), so no write takes an Asset's last entry (INV-33). It
// returns how many rows went.
func (Entries) SupersedeMissing(tx db.Tx, aid, repository id.ID, pathKey string) (int64, error) {
	if err := asset.GuardEntry(asset.EntryMissing, asset.EntryOnC5AdoptSupersedesMissing, asset.EntryGone); err != nil {
		return 0, err
	}
	n, err := deleteMissingAtKey(tx, deleteMissingAtKeyParams{AssetID: optional(aid), RepositoryID: repository.String(), PathKey: pathKey})
	if err != nil {
		return 0, fmt.Errorf("supersede missing entries: %w", err)
	}
	return n, recompute(tx, aid)
}

// Rekey rewrites the comparison keys of one row under the Repository's new
// volume rule (D3); the path is unchanged and the revision fences a row
// something else wrote since the preflight read it.
func (Entries) Rekey(tx db.Tx, eid id.ID, revision int64, pathKey, parentKey string) error {
	cur, err := load(tx, eid, revision)
	if err != nil {
		return err
	}
	if err := asset.GuardEntry(cur.State, asset.EntryOnD3RekeyOrRelocate, cur.State); err != nil {
		return err
	}
	n, err := rekeyEntry(tx, rekeyEntryParams{
		EntryID: eid.String(), PathKey: pathKey, ParentKey: parentKey, UpdatedAt: db.TimeOf(tx.Now()), CheckedRevision: cur.Revision,
	})
	if err != nil {
		return fmt.Errorf("rekey entry: %w", err)
	}
	if n != 1 {
		return ErrStale
	}
	return nil
}

// ForgetFileIdentity nulls the change time and file id of every entry of a
// Repository after it moved to another volume (D3): they identify nothing
// there, and the next scan records them afresh.
func (Entries) ForgetFileIdentity(tx db.Tx, repository id.ID) (int64, error) {
	for _, s := range []asset.EntryState{asset.EntryPendingHash, asset.EntryPresent, asset.EntryMissing, asset.EntryUnsupported, asset.EntryTrashed} {
		if err := asset.GuardEntry(s, asset.EntryOnD3RekeyOrRelocate, s); err != nil {
			return 0, err
		}
	}
	n, err := forgetFileIdentity(tx, forgetFileIdentityParams{RepositoryID: repository.String(), UpdatedAt: db.TimeOf(tx.Now())})
	if err != nil {
		return 0, fmt.Errorf("forget file identity: %w", err)
	}
	return n, nil
}
