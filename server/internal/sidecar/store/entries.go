package store

import (
	"fmt"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/sidecar"
)

// Entries is the only writer of asset_sidecar_entries: machine
// asset-sidecar-entry. The drain records an entry it brought up to an Asset's
// revision, or skipped (E1, E2, E7); the rest of the machine are followers of
// this schema: an entry that moves leaves its record stale (E4), one rebound
// to an Asset never queued loses it (E5), a deleted entry or Asset takes it
// (E6).
type Entries struct{}

func loadEntry(q db.Query, entry id.ID) (*sidecar.EntryRow, error) {
	r, err := entryRecord(q, entryRecordParams{EntryID: entry.String()})
	if noRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read sidecar record of entry %s: %w", entry, err)
	}
	a, err := parseID(r.AssetID)
	if err != nil {
		return nil, err
	}
	row := &sidecar.EntryRow{Entry: entry, Asset: a, Path: r.Path, Revision: r.Revision, UpdatedAt: instant(r.UpdatedAt)}
	if r.Skip != nil {
		row.Skip = sidecar.Skip(*r.Skip)
	}
	return row, nil
}

// Row reads the drain's record of an entry, nil for none.
func (Entries) Row(entry id.ID) db.Read[*sidecar.EntryRow] {
	return func(q db.Query) (*sidecar.EntryRow, error) { return loadEntry(q, entry) }
}

// binding reads what an entry's record is compared with: the entry's current
// Asset and path and its Asset's outbox revision. found is false for an entry
// that does not exist.
func binding(q db.Query, entry id.ID) (b sidecar.EntryBinding, found bool, err error) {
	r, err := entryBinding(q, entryBindingParams{EntryID: entry.String()})
	if noRows(err) {
		return b, false, nil
	}
	if err != nil {
		return b, false, fmt.Errorf("read entry %s: %w", entry, err)
	}
	b.Path = r.Path
	if r.AssetID != "" {
		if b.Asset, err = parseID(r.AssetID); err != nil {
			return b, false, err
		}
	}
	if r.Revision != nil {
		b.Revision = *r.Revision
	}
	return b, true, nil
}

// State is the state of an entry's record against the entry's current Asset
// and path and its Asset's outbox revision. An entry that does not exist, or
// is bound to no Asset, has no record.
func (Entries) State(entry id.ID) db.Read[sidecar.EntryState] {
	return func(q db.Query) (sidecar.EntryState, error) {
		row, err := loadEntry(q, entry)
		if err != nil || row == nil {
			return sidecar.EntryAbsent, err
		}
		b, found, err := binding(q, entry)
		if err != nil || !found {
			return sidecar.EntryAbsent, err
		}
		return sidecar.EntryOf(row, b), nil
	}
}

// Target is a file entry an Asset's facts are published to, with the drain's
// record of it (legacy: ListAssetSidecarEntries): a present or missing entry
// carries the sidecar; a trashed entry keeps its sidecar until purge, and an
// entry waiting for a rehash is left alone until its content is proven.
type Target struct {
	Entry      id.ID
	Repository id.ID
	Path       string
	State      string
	// Content is the identity of the entry's bytes; the zero Content when the
	// entry has none.
	Content sidecar.Content
	// Record is the drain's record, nil for none.
	Record *sidecar.EntryRow
}

// ForAsset lists the targets of an Asset in repository, path, entry order.
func (Entries) ForAsset(asset id.ID) db.Read[[]Target] {
	return func(q db.Query) ([]Target, error) {
		a := asset.String()
		rows, err := entryTargets(q, entryTargetsParams{AssetID: &a})
		if err != nil {
			return nil, fmt.Errorf("read sidecar targets of %s: %w", asset, err)
		}
		var out []Target
		for _, r := range rows {
			t := Target{Path: r.Path, State: r.State,
				Content: sidecar.Content{HashAlgorithm: r.HashAlgorithm, ContentHash: r.FullHash, Size: r.FileSize}}
			if t.Entry, err = parseID(r.EntryID); err != nil {
				return nil, err
			}
			if t.Repository, err = parseID(r.RepositoryID); err != nil {
				return nil, err
			}
			if r.RecordAssetID != nil {
				rec := &sidecar.EntryRow{Entry: t.Entry, Path: *r.RecordPath, Revision: *r.RecordRevision, UpdatedAt: instant(r.RecordUpdatedAt)}
				if rec.Asset, err = parseID(*r.RecordAssetID); err != nil {
					return nil, err
				}
				if r.RecordSkip != nil {
					rec.Skip = sidecar.Skip(*r.RecordSkip)
				}
				t.Record = rec
			}
			out = append(out, t)
		}
		return out, nil
	}
}

// Recording is what the drain records of one entry.
type Recording struct {
	Entry    id.ID
	Asset    id.ID
	Path     string
	Revision int64
	// Skip is the typed reason the sidecar was left alone, "" for written.
	Skip sidecar.Skip
}

// Record is the events E1, E2 and E7 (legacy: RecordAssetSidecarEntry): the
// entry is brought up to the Asset's revision, or skipped. A record never falls
// back to an older revision of the same Asset (E7 is refused), and an entry or
// Asset deleted since the drain read it records nothing, without an error and
// leaving an existing record as it was. It reports whether a row was written.
func (Entries) Record(tx db.Tx, r Recording) (bool, error) {
	if r.Entry.IsZero() || r.Asset.IsZero() || r.Path == "" || r.Revision <= 0 || !r.Skip.Valid() {
		return false, fmt.Errorf("sidecar store: incomplete record of an entry")
	}
	row, err := loadEntry(tx, r.Entry)
	if err != nil {
		return false, err
	}
	b, entryFound, err := binding(tx, r.Entry)
	if err != nil {
		return false, err
	}
	af, err := assetExists(tx, assetExistsParams{AssetID: r.Asset.String()})
	if err != nil {
		return false, fmt.Errorf("read the Asset of a sidecar record: %w", err)
	}
	// The state a record is in is derived against the entry's binding as it
	// is now, not against what the drain read (amendment 442): the existing
	// record's state is the cell's row, and the written row's is its target.
	from := sidecar.EntryAbsent
	if entryFound {
		from = sidecar.EntryOf(row, b)
	}
	written := sidecar.EntryOf(&sidecar.EntryRow{Entry: r.Entry, Asset: r.Asset, Path: r.Path, Revision: r.Revision, Skip: r.Skip}, b)
	exists := entryFound && af.Found != 0
	lower := row != nil && row.Asset == r.Asset && row.Revision > r.Revision
	if _, err := sidecar.DecideRecord(from, r.Skip, exists, lower, written); err != nil {
		if sidecar.Refused(err) {
			return false, nil
		}
		return false, err
	}
	if !exists {
		return false, nil
	}
	var skip *string
	if r.Skip != "" {
		s := string(r.Skip)
		skip = &s
	}
	return changed("record sidecar entry")(recordEntry(tx, recordEntryParams{
		EntryID: r.Entry.String(), AssetID: r.Asset.String(), Path: r.Path, Revision: r.Revision, Skip: skip, UpdatedAt: micros(tx.Now()),
	}))
}
