package store

import (
	"fmt"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

// Content is the identity of bytes: exact byte identity is a content object
// (hash algorithm, full hash, size).
type Content struct {
	FullHash string // lower-case blake3-v1, 64 hex digits
	Size     int64
}

// ExistingEntry is the pending_hash entry a hash pass binds.
type ExistingEntry struct {
	ID       id.ID
	Revision int64
	// Stat is the tuple the content was hashed under, which the pass proved
	// stable; the revision proves the row did not move on.
	Stat asset.Stat
	// Known: a file Lumilio itself placed (an upload or an import) binds in the
	// same transaction that observed it: event B4 instead of B1.
	Known bool
}

// Binding is one bind of an entry to content and an Asset. Exactly one of
// Existing and New is set: the hash pass binds a pending_hash row (B1, B4);
// an insert that is bound from the start is a known-content bind (B4, a new
// present row), the trash commit's fallback row (C1) or an adoption (C4).
type Binding struct {
	Owner            owner.UserID
	Content          Content
	Type             asset.Type
	MimeType         string
	OriginalFilename string
	TakenTime        time.Time
	// Stamp is the instant this bind records; zero for every bind but an
	// adoption (C4), whose Stamp is the record's deleted_at (amendment 541).
	// Bind writes it, in UTC truncated to the microsecond (DESIGN 6.2), for
	// every time of a row it inserts; zero means the transaction's instant.
	Stamp    time.Time
	Existing *ExistingEntry
	New      *NewEntry
}

// Bound is what a bind did.
type Bound struct {
	Asset     id.ID
	Content   id.ID
	Entry     id.ID
	MediaItem id.ID // the media item the bind created; zero when it made none
	Created   bool  // the Asset is new
	Rebind    asset.Rebind
	// CopyFrom is the Asset whose user metadata, tags and album memberships
	// the new Asset inherits (the entry was bound to another Asset of other
	// content that keeps its other entries); zero otherwise.
	CopyFrom id.ID
	// SupersededMissing counts the missing entries of the Asset the bind
	// deleted (B5: moves and deleted copies, as Syncthing's findRename).
	SupersededMissing int64
}

// Bind binds an entry to its content and its Asset, and activates the Asset
// the bind makes: the content object, the Asset (inserted, re-pointed to the
// new content, or found; INV-09, INV-38, INV-39), the entry in its new state,
// the deletion of the Asset's missing entries, the lifecycle of every Asset
// touched, and the media item of an Asset that has none. It is the one insert
// of an Asset and the one re-point of an Asset to new content (INV-09), and its
// one caller is pipeline/store, which requests the stages of the bound Asset in
// the same transaction (followers.tsv, amendments 233, 303).
func Bind(tx db.Tx, b Binding) (Bound, error) {
	if err := b.check(); err != nil {
		return Bound{}, err
	}
	var prev Entry
	var prevAsset Asset
	if b.Existing != nil {
		cur, err := load(tx, b.Existing.ID, b.Existing.Revision)
		if err != nil {
			return Bound{}, err
		}
		prev = cur
		ev := asset.EntryOnB1HashBound
		if b.Existing.Known {
			ev = asset.EntryOnB4KnownContentBind
		}
		if cur.State != asset.EntryPendingHash {
			return Bound{}, ErrStale // WHERE state = 'pending_hash' (errStale)
		}
		if err := asset.GuardEntry(cur.State, ev, asset.EntryPresent); err != nil {
			return Bound{}, err
		}
		if b.Existing.Known {
			// B7 (amendment 446; legacy known.go:77): the walk reaches the file's directories.
			if _, err := (Entries{}).EnsureDirectories(tx, cur.Repository, cur.Path, cur.PathKey); err != nil {
				return Bound{}, err
			}
		}
		if !cur.AssetID.IsZero() {
			a, err := (Assets{}).ByID(tx, cur.AssetID)
			if err != nil {
				return Bound{}, fmt.Errorf("load bound asset: %w", err)
			}
			prevAsset = a
		}
	} else {
		if b.New.Event == asset.EntryOnB4KnownContentBind {
			// B7 (legacy known.go:77): every known-content bind ensures the ancestors.
			if _, err := (Entries{}).EnsureDirectories(tx, b.New.Repository, b.New.Path, b.New.PathKey); err != nil {
				return Bound{}, err
			}
		}
		if err := asset.GuardEntry(asset.EntryNone, b.New.Event, b.New.State); err != nil {
			return Bound{}, err
		}
	}

	// now is the instant of the rows this bind updates; at, of the rows it
	// inserts (amendment 541: an adoption records the record's deleted_at).
	now := db.TimeOf(tx.Now())
	at := now
	if !b.Stamp.IsZero() {
		at = db.TimeOf(b.Stamp.UTC().Truncate(time.Microsecond))
	}
	if err := insertContentObject(tx, insertContentObjectParams{
		ContentID: tx.NewID().String(), HashAlgorithm: asset.HashAlgorithm, FullHash: b.Content.FullHash,
		FileSize: b.Content.Size, CreatedAt: at,
	}); err != nil {
		return Bound{}, fmt.Errorf("insert content identity: %w", err)
	}
	cs, err := contentObjectID(tx, contentObjectIDParams{HashAlgorithm: asset.HashAlgorithm, FullHash: b.Content.FullHash, FileSize: b.Content.Size})
	if err != nil {
		return Bound{}, fmt.Errorf("read content identity: %w", err)
	}
	content, err := parseID(cs.ContentID)
	if err != nil {
		return Bound{}, err
	}

	existing, hasExisting, err := (Assets{}).ByOwnerContent(tx, b.Owner, content)
	if err != nil {
		return Bound{}, err
	}
	facts := asset.RebindFacts{
		Bound:              !prevAsset.ID.IsZero(),
		SameContent:        !prevAsset.ID.IsZero() && prevAsset.ContentID == content,
		ExistingForContent: hasExisting,
	}
	if facts.Bound {
		a := prevAsset.ID.String()
		others, err := countOtherUnmissingEntries(tx, countOtherUnmissingEntriesParams{AssetID: &a, EntryID: prev.ID.String()})
		if err != nil {
			return Bound{}, err
		}
		facts.OtherEntries = others.Count > 0
	}
	out := Bound{Content: content, Rebind: asset.DecideRebind(facts)}
	switch out.Rebind {
	case asset.KeepAsset:
		out.Asset = prevAsset.ID
	case asset.UseExisting:
		out.Asset = existing.ID
		if facts.Bound {
			// The old Asset keeps its metadata as a missing entry when this was
			// its only present file (legacy keepAsMissingTx; B6).
			elsewhere, err := (Entries{}).HasOtherPresent(tx, prevAsset.ID, prev.ID)
			if err != nil {
				return Bound{}, err
			}
			if !elsewhere {
				if _, err := (Entries{}).insertChecked(tx, NewEntry{
					Event: asset.EntryOnB6ContentReplacedKeepMissing, Repository: prev.Repository, Path: prev.Path,
					PathKey: prev.PathKey, ParentKey: prev.ParentKey, Kind: asset.File, State: asset.EntryMissing,
					Content: prevAsset.ContentID, Asset: prevAsset.ID,
				}); err != nil {
					return Bound{}, err
				}
			}
		}
	case asset.Repoint:
		// sqlc:unsupported confine Bind
		// The colours are those of the content that is gone.
		res, err := tx.Exec(`UPDATE assets SET content_id = ?1, colors = NULL, updated_at = ?2 WHERE asset_id = ?3 AND content_id = ?4`,
			content.String(), now, prevAsset.ID.String(), prevAsset.ContentID.String())
		if err != nil {
			return Bound{}, fmt.Errorf("re-point asset content: %w", err)
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return Bound{}, ErrStale
		}
		out.Asset = prevAsset.ID
	case asset.NewAsset:
		aid := tx.NewID()
		var taken db.Time
		if !b.TakenTime.IsZero() {
			taken = db.TimeOf(b.TakenTime)
		}
		// sqlc:unsupported confine Bind
		if _, err := tx.Exec(`INSERT INTO assets (asset_id, owner_id, content_id, type, original_filename, mime_type, upload_time, taken_time,
				rating, status, updated_at)
			VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, 0, ?9, ?7)
			ON CONFLICT (owner_id, content_id) DO UPDATE SET updated_at = assets.updated_at`,
			aid.String(), int64(b.Owner), content.String(), string(b.Type), b.OriginalFilename, b.MimeType, at, taken, asset.DefaultStatus); err != nil {
			return Bound{}, fmt.Errorf("insert asset: %w", err)
		}
		// The row is the one this bind inserted or, when another bind of the
		// same owner and content won, that one (UNIQUE (owner_id, content_id)).
		a, _, err := (Assets{}).ByOwnerContent(tx, b.Owner, content)
		if err != nil {
			return Bound{}, err
		}
		out.Asset, out.Created = a.ID, a.ID == aid
		if facts.Bound && out.Created {
			out.CopyFrom = prevAsset.ID
		}
	default:
		return Bound{}, fmt.Errorf("asset: no rebind decision for %+v", facts)
	}

	var finalState asset.EntryState
	var repository id.ID
	if b.Existing != nil {
		st := b.Existing.Stat
		n, err := bindEntry(tx, bindEntryParams{
			EntryID: prev.ID.String(), ContentID: optional(content), AssetID: optional(out.Asset), Size: st.Size,
			MtimeNs: st.MtimeNS, CtimeNs: st.CtimeNS, FileID: st.FileID, QuickFingerprint: st.QuickFingerprint,
			QuickFingerprintVersion: st.QuickFingerprintVersion, StatCheckedNs: st.CheckedNS, UpdatedAt: now, Revision: prev.Revision,
		})
		if err != nil {
			return Bound{}, fmt.Errorf("bind entry: %w", err)
		}
		if n != 1 {
			return Bound{}, ErrStale
		}
		out.Entry, finalState, repository = prev.ID, asset.EntryPresent, prev.Repository
	} else {
		n := *b.New
		n.Content, n.Asset = content, out.Asset
		e, err := (Entries{}).insert(tx, n, at)
		if err != nil {
			return Bound{}, err
		}
		out.Entry, finalState, repository = e.ID, e.State, e.Repository
	}

	if finalState == asset.EntryPresent {
		// B5: a present entry now stands for the Asset, so its missing entries
		// were moves or deletions of copies.
		if err := asset.GuardEntry(asset.EntryMissing, asset.EntryOnB5AssetGainsPresentEntry, asset.EntryGone); err != nil {
			return Bound{}, err
		}
		n, err := deleteMissingEntriesOfAsset(tx, deleteMissingEntriesOfAssetParams{AssetID: optional(out.Asset)})
		if err != nil {
			return Bound{}, fmt.Errorf("delete missing entries of asset: %w", err)
		}
		out.SupersededMissing = n
	}
	if err := recompute(tx, out.Asset, prevAsset.ID); err != nil {
		return Bound{}, err
	}
	// Whatever the entry's state, an Asset the Trash or the timeline lists needs
	// its media item: an adoption or the trash commit's fallback row makes a
	// trashed Asset (legacy storage/scan/lifecycle.go:255-272).
	mid, err := ensureMediaItem(tx, out.Asset, repository, at)
	if err != nil {
		return Bound{}, err
	}
	out.MediaItem = mid
	return out, nil
}

func (b Binding) check() error {
	bad := func(format string, a ...any) error {
		return fmt.Errorf("%w: "+format, append([]any{ErrInvalid}, a...)...)
	}
	if b.Owner <= 0 {
		return bad("a bind names the owner")
	}
	if len(b.Content.FullHash) != 64 || b.Content.Size < 0 {
		return bad("content hash %q size %d", b.Content.FullHash, b.Content.Size)
	}
	if !b.Type.Valid() || b.MimeType == "" || b.OriginalFilename == "" {
		return bad("asset type, mime type and file name")
	}
	if (b.Existing == nil) == (b.New == nil) {
		return bad("exactly one of an existing and a new entry")
	}
	if b.Existing != nil && b.Existing.ID.IsZero() {
		return bad("an existing entry has an id")
	}
	if b.New != nil {
		if b.New.State != asset.EntryPresent && b.New.State != asset.EntryTrashed {
			return bad("a bound insert is present or trashed, not %q", b.New.State)
		}
		if b.New.Event != asset.EntryOnB4KnownContentBind && b.New.Event != asset.EntryOnC1TrashCommit && b.New.Event != asset.EntryOnC4AdoptInsert {
			return bad("event %q does not insert a bound entry", b.New.Event)
		}
		if b.New.Repository.IsZero() || b.New.Path == "" || b.New.PathKey == "" || b.New.Kind != asset.File {
			return bad("a bound insert names a repository and a file path")
		}
		if b.New.State == asset.EntryTrashed && b.New.TrashID.IsZero() {
			return bad("a trashed insert has a trash id")
		}
	}
	if !b.Stamp.IsZero() && (b.New == nil || b.New.Event != asset.EntryOnC4AdoptInsert) {
		return bad("only an adoption (C4) records a stamp")
	}
	return nil
}

// ensureMediaItem makes the media item of an Asset that is a component of none,
// with the Asset as its primary and its "original" component, and returns its
// id; zero when the Asset already had one. at is the instant of the rows it
// inserts.
func ensureMediaItem(tx db.Tx, aid, repository id.ID, at db.Time) (id.ID, error) {
	if _, has, err := (MediaItems{}).ForAsset(tx, aid); err != nil || has {
		return id.ID{}, err
	}
	a, err := (Assets{}).ByID(tx, aid)
	if err != nil {
		return id.ID{}, err
	}
	return (MediaItems{}).create(tx, aid, a.Owner, repository, a.Type.MediaKind(), at)
}
