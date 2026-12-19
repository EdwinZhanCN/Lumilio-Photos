package store

import (
	"fmt"
	"time"

	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	storagestore "lumilio.dev/server/internal/storage/store"
	"lumilio.dev/server/internal/trash"
)

// The actions a purge audit names (legacy: the action of purgeTx).
const (
	ActionExpire            = "trash_expired"
	ActionDeletePermanently = "delete_permanently"
	ActionEmptyTrash        = "empty_trash"
	ActionRemoveMissing     = "remove_missing"
)

// Expiry is the clock of an expiry purge: an entry is purged only while it is
// still expired at Now with Days of retention, so an acceptance of retention
// between the listing and the purge saves it.
type Expiry struct {
	Now  time.Time
	Days int
}

// PurgeIn is one batch of entries to purge.
type PurgeIn struct {
	Entries []trash.Candidate
	Action  string
	Actor   Actor
	// Confirmation is the confirmation type of the request.
	Confirmation string
	// Files and Bytes are what the caller unlinked before this transaction
	// (audit details only).
	Files int
	Bytes int64
	// Expiry is set for ActionExpire and nil for every other action.
	Expiry *Expiry
}

// Left is an entry the purge left out of its batch, and why: the loop goes past
// it and it is not an error of the call (amendment 035).
type Left struct {
	Entry id.ID
	Err   error
}

// PurgeOut is what a purge removed.
type PurgeOut struct {
	// Purged are the entries deleted.
	Purged []id.ID
	// Assets are the Assets deleted because no entry was left for them.
	Assets []id.ID
	// Left are the entries refused or dropped.
	Left []Left
}

// Purge is the purge of one batch (trash-purge P7, trash-retention H5 and H7,
// followers.tsv `trashstore.Purge`): each listed entry is read again, an
// entry that is no longer what was listed or whose purge would take the last
// entry of an Asset a running Delete or Restore journal names is left out
// (trash.DecidePurge), the rest go through asset/store.Purge, which deletes
// the entries and the Assets they leave without any (every other row follows
// by declaration, INV-33), and one audit row names the batch.
//
// It is the only caller of asset/store.Purge (rule sole-caller), so every purge
// of this server passes the journal guard; the unlink of a trashed file is the
// caller's step before it.
func Purge(tx db.Tx, in PurgeIn) (PurgeOut, error) {
	var out PurgeOut
	if len(in.Entries) == 0 {
		return out, nil
	}
	switch in.Action {
	case ActionExpire, ActionDeletePermanently, ActionEmptyTrash, ActionRemoveMissing:
	default:
		return out, fmt.Errorf("%w: purge action %q", trash.ErrInvalid, in.Action)
	}
	if (in.Action == ActionExpire) != (in.Expiry != nil) {
		return out, fmt.Errorf("%w: an expiry purge carries its clock and no other does", trash.ErrInvalid)
	}
	current := make(map[id.ID]trash.Current, len(in.Entries))
	var live []trash.Candidate
	byAsset := map[id.ID]int{}
	for _, c := range in.Entries {
		cur, err := readCurrent(tx, c.Entry)
		if err != nil {
			return out, err
		}
		current[c.Entry] = cur
		if in.Expiry != nil && !stillExpired(tx, c, in.Expiry) {
			out.Left = append(out.Left, Left{Entry: c.Entry, Err: trash.ErrEntryChanged})
			continue
		}
		if cur.Found && cur.State == c.State && cur.Revision == c.Revision && !c.Asset.IsZero() {
			byAsset[c.Asset]++
		}
		live = append(live, c)
	}
	assets := make([]id.ID, 0, len(byAsset))
	for a := range byAsset {
		assets = append(assets, a)
	}
	named, err := namedByRunning(tx, assets)
	if err != nil {
		return out, err
	}
	var accepted []id.ID
	for _, c := range live {
		cur := current[c.Entry]
		if cur.Found && !c.Asset.IsZero() {
			total, err := entriesOfAsset(tx, c.Asset)
			if err != nil {
				return out, err
			}
			cur.LastEntry, cur.Named = total == byAsset[c.Asset], named[c.Asset]
		}
		if err := trash.DecidePurge(c, cur); err != nil {
			if trash.Refused(err) {
				out.Left = append(out.Left, Left{Entry: c.Entry, Err: err})
				continue
			}
			return out, err
		}
		if err := forgetRetention(tx, c, in.Expiry); err != nil {
			return out, err
		}
		accepted = append(accepted, c.Entry)
	}
	if len(accepted) > 0 {
		res, err := assetstore.Purge(tx, assetstore.PurgeSet{Entries: accepted})
		if err != nil {
			return out, err
		}
		out.Purged, out.Assets = accepted, res.Assets
	}
	actor := in.Actor.Name
	if actor == "" {
		actor = "server"
	}
	details := map[string]any{"entries": len(out.Purged), "assets": len(out.Assets), "files_unlinked": in.Files, "bytes": in.Bytes}
	_, err = storagestore.RecordAudit(tx, auditInput(actor, in.Actor, in.Action, "asset", "", in.Confirmation, details))
	return out, err
}

// Purges is Purge as a write.
type Purges struct{}

// Batch is Purge of one batch as one write transaction.
func (Purges) Batch(in PurgeIn) db.Write[PurgeOut] {
	return func(tx db.Tx) (PurgeOut, error) { return Purge(tx, in) }
}

// forgetRetention asks the retention table for the purge of an entry: H5 for
// an entry the expiry found expired, H7 for every explicit purge. An entry with
// no row (a missing entry, which was never trashed) has no step.
func forgetRetention(tx db.Tx, c trash.Candidate, expiry *Expiry) error {
	r, err := loadRetention(tx, c.Entry)
	if err != nil || r == nil {
		return err
	}
	if expiry != nil {
		_, err = trash.DecideExpiry(trash.RetentionStateOf(r, expiry.Now, expiry.Days), true)
		return err
	}
	_, err = trash.DecidePurgeRetention(trash.RetentionStateOf(r, time.Time{}, 0))
	return err
}

// stillExpired reports whether the entry's row is expired at the expiry's
// clock now.
func stillExpired(q db.Query, c trash.Candidate, e *Expiry) bool {
	r, err := loadRetention(q, c.Entry)
	return err == nil && r != nil && trash.Expired(*r, e.Now, e.Days)
}

func readCurrent(q db.Query, entry id.ID) (trash.Current, error) {
	row, err := selectEntryRevision(q, selectEntryRevisionParams{EntryID: entry.String()})
	if noRows(err) {
		return trash.Current{}, nil
	}
	if err != nil {
		return trash.Current{}, err
	}
	return trash.Current{Found: true, State: assetState(row.State), Revision: row.Revision}, nil
}

func entriesOfAsset(q db.Query, asset id.ID) (int, error) {
	row, err := countEntriesOfAsset(q, countEntriesOfAssetParams{AssetID: idText(asset)})
	return int(row.Count), err
}

// PurgeRepository is the purge of every entry of one Repository (trash-purge
// via repository-entry D2, trash-retention H9; followers.tsv
// `trashstore.PurgeRepository`), called by the removal of a Repository inside
// its own transaction. It refuses (ErrJournalRunning) while a running Delete or
// Restore journal names an Asset that the removal would leave without an entry.
func PurgeRepository(tx db.Tx, repository id.ID) (assetstore.PurgeResult, error) {
	only, err := selectAssetsOnlyIn(tx, selectAssetsOnlyInParams{RepositoryID: repository.String()})
	assets, err := idsFrom(only, err, func(r selectAssetsOnlyInRow) *string { return r.AssetID })
	if err != nil {
		return assetstore.PurgeResult{}, err
	}
	named, err := namedByRunning(tx, assets)
	if err != nil {
		return assetstore.PurgeResult{}, err
	}
	for _, a := range assets {
		if named[a] {
			return assetstore.PurgeResult{}, fmt.Errorf("%w: Asset %s", trash.ErrJournalRunning, a)
		}
	}
	retained, err := selectRetentionIn(tx, selectRetentionInParams{RepositoryID: repository.String()})
	entries, err := idsFrom(retained, err, func(r selectRetentionInRow) *string { return &r.EntryID })
	if err != nil {
		return assetstore.PurgeResult{}, err
	}
	for _, e := range entries {
		from, err := (Retention{}).state(tx, e)
		if err != nil {
			return assetstore.PurgeResult{}, err
		}
		if _, err := trash.DecideRepositoryRemoval(from); err != nil {
			return assetstore.PurgeResult{}, err
		}
	}
	return assetstore.Purge(tx, assetstore.PurgeSet{Repository: repository})
}
