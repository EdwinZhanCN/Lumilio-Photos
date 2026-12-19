package store

import (
	"fmt"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
)

// PurgeSet names what a purge removes: the given entries (D1: expiry, delete
// permanently, empty trash, remove missing) or every entry of one Repository
// (D2: repository removal). Exactly one is set.
type PurgeSet struct {
	Entries    []id.ID
	Repository id.ID
}

// PurgeResult reports what one purge removed.
type PurgeResult struct {
	Entries int64
	// Assets are the Assets deleted because no entry was left for them.
	Assets []id.ID
}

// Purge is the only way an Asset is deleted (INV-33). It removes the entries
// of the set and then, in the same transaction, every Asset they referenced
// that has no entry left anywhere, with the rows that follow it by their own
// references (components, tags, avatars, and what later units declare).
// Media items that lose their last component are dissolved and the others
// re-pick their primary; an Asset that keeps an entry elsewhere has its
// lifecycle recomputed. Files are never touched here: the caller unlinks
// trashed files before it purges. Its one caller is trash/store, which
// refuses a purge while a trash journal runs (DESIGN 6.3, amendments 015, 303).
//
// TODO(port): the old PurgeEntriesTx had no state guard; D1 here refuses a
// present, pending_hash or unsupported entry, as the cells of repository-entry
// say (no purge action selects them).
//
// An entry is purged along the cell of its state: D1 takes a missing or a
// trashed entry, D2 every state; D1 on any other state is refused.
func Purge(tx db.Tx, set PurgeSet) (PurgeResult, error) {
	var res PurgeResult
	if (len(set.Entries) == 0) == set.Repository.IsZero() {
		if len(set.Entries) == 0 && set.Repository.IsZero() {
			return res, nil
		}
		return res, fmt.Errorf("%w: a purge names entries or one repository", ErrInvalid)
	}
	type stateRow struct {
		state string
		asset *string
	}
	var (
		candidates []id.ID
		ev         = asset.EntryOnD1PurgeEntry
		listed     []stateRow
	)
	if set.Repository.IsZero() {
		// sqlc:unsupported json_each the entry list is a json_each table
		rows := tx.Rows(`SELECT state, asset_id FROM repository_entries WHERE entry_id IN (SELECT value FROM json_each(?1))`, db.IDsParam(set.Entries))
		for rows.Next() {
			var r stateRow
			if err := rows.Scan(&r.state, &r.asset); err != nil {
				_ = rows.Close()
				return res, err
			}
			listed = append(listed, r)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return res, err
		}
		if err := rows.Close(); err != nil {
			return res, err
		}
	} else {
		ev = asset.EntryOnD2PurgeRepository
		rows, err := purgeRepositoryEntryStates(tx, purgeRepositoryEntryStatesParams{RepositoryID: set.Repository.String()})
		if err != nil {
			return res, err
		}
		for _, r := range rows {
			listed = append(listed, stateRow{state: r.State, asset: r.AssetID})
		}
	}
	seen := map[string]bool{}
	for _, r := range listed {
		if err := asset.GuardEntry(asset.EntryState(r.state), ev, asset.EntryGone); err != nil {
			return res, err
		}
		if r.asset != nil && !seen[*r.asset] {
			seen[*r.asset] = true
			v, err := parseID(*r.asset)
			if err != nil {
				return res, err
			}
			candidates = append(candidates, v)
		}
	}

	if set.Repository.IsZero() {
		// sqlc:unsupported json_each the entry list is a json_each table
		del, err := tx.Exec("DELETE FROM repository_entries WHERE entry_id IN (SELECT value FROM json_each(?1))", db.IDsParam(set.Entries))
		if err != nil {
			return res, fmt.Errorf("purge entries: %w", err)
		}
		res.Entries, _ = del.RowsAffected()
	} else {
		n, err := purgeRepositoryEntries(tx, purgeRepositoryEntriesParams{RepositoryID: set.Repository.String()})
		if err != nil {
			return res, fmt.Errorf("purge entries: %w", err)
		}
		res.Entries = n
	}

	var orphans, survivors []id.ID
	for _, c := range candidates {
		a := c.String()
		left, err := countEntriesOfAsset(tx, countEntriesOfAssetParams{AssetID: &a})
		if err != nil {
			return res, err
		}
		if left.Count == 0 {
			orphans = append(orphans, c)
		} else {
			survivors = append(survivors, c)
		}
	}
	if err := recompute(tx, survivors...); err != nil {
		return res, err
	}
	if len(orphans) == 0 {
		return res, nil
	}
	var items []id.ID
	// sqlc:unsupported json_each the Asset list is a json_each table
	itemRows := tx.Rows("SELECT DISTINCT media_item_id FROM media_item_assets WHERE asset_id IN (SELECT value FROM json_each(?1))", db.IDsParam(orphans))
	for itemRows.Next() {
		var s string
		if err := itemRows.Scan(&s); err != nil {
			_ = itemRows.Close()
			return res, err
		}
		v, err := parseID(s)
		if err != nil {
			_ = itemRows.Close()
			return res, err
		}
		items = append(items, v)
	}
	if err := itemRows.Err(); err != nil {
		_ = itemRows.Close()
		return res, err
	}
	if err := itemRows.Close(); err != nil {
		return res, err
	}
	// sqlc:unsupported confine Purge
	if _, err := tx.Exec("DELETE FROM assets WHERE asset_id IN (SELECT value FROM json_each(?1))", db.IDsParam(orphans)); err != nil {
		return res, fmt.Errorf("delete assets: %w", err)
	}
	for _, m := range items {
		if err := (MediaItems{}).settle(tx, m); err != nil {
			return res, err
		}
	}
	res.Assets = orphans
	return res, nil
}
