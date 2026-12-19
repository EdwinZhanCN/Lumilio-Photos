package store

import (
	"math"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/trash"
)

// Listings are the reads of the trash unit over entries: what a Delete, a
// Restore and a purge select. Every function takes the scope first and sees
// only the Assets of its owner (Everyone and System see every Asset); the
// invalid scope is ErrScope. Nothing here writes.
type Listings struct{}

// Listed is an entry a listing returned.
type Listed struct {
	Candidate  trash.Candidate
	Repository id.ID
	Path       string
	Size       int64
	TrashID    id.ID
	// Retention is the entry's row; the zero value for an entry that has none
	// (a missing entry, or a trashed one no commit of this unit wrote).
	Retention trash.Retention
	// At is the instant the listings are ordered by: the row's trashed_at, else
	// the entry's own last change.
	At time.Time
}

// Cursor is the keyset position of a listing ordered by (trashed_at,
// entry_id): the last entry the call listed; the zero Cursor starts at the
// beginning (amendment 035: one call lists an entry once).
type Cursor struct {
	TrashedAt time.Time
	Entry     id.ID
}

// After is the cursor just past a listed entry: its At, the instant the
// listing ordered it by (a trashed entry with no retention row is ordered by
// its own last change, so its zero Retention would restart the listing;
// trash-purge P3, amendment 035).
func After(l Listed) Cursor {
	return Cursor{TrashedAt: l.At, Entry: l.Candidate.Entry}
}

func (c Cursor) args() (int64, string) {
	if c.TrashedAt.IsZero() && c.Entry.IsZero() {
		return math.MinInt64, ""
	}
	return c.TrashedAt.UTC().UnixMicro(), c.Entry.String()
}

const listedColumns = `e.entry_id, e.asset_id, e.state, e.revision, e.repository_id, e.path, e.size, e.trash_id, r.trashed_at, r.trash_hold, COALESCE(r.trashed_at, e.updated_at)`

// listedRow is one row of a listing, the columns of listedColumns: the
// generated listings' rows convert to it.
type listedRow struct {
	EntryID      string
	AssetID      *string
	State        string
	Revision     int64
	RepositoryID string
	Path         string
	Size         int64
	TrashID      *string
	TrashedAt    db.Time
	TrashHold    *string
	OrderAt      db.Time
}

func scanListed(s scanner) (Listed, error) {
	var r listedRow
	if err := s.Scan(&r.EntryID, &r.AssetID, &r.State, &r.Revision, &r.RepositoryID, &r.Path, &r.Size, &r.TrashID, &r.TrashedAt, &r.TrashHold, &r.OrderAt); err != nil {
		return Listed{}, err
	}
	return listedOf(r)
}

func listedOf(r listedRow) (Listed, error) {
	l := Listed{Path: r.Path, Size: r.Size, At: r.OrderAt.Time}
	l.Candidate.Revision, l.Candidate.State = r.Revision, asset.EntryState(r.State)
	var err error
	if l.Candidate.Entry, err = parseID(r.EntryID); err != nil {
		return Listed{}, err
	}
	if l.Candidate.Asset, err = idOf(r.AssetID); err != nil {
		return Listed{}, err
	}
	if l.Repository, err = parseID(r.RepositoryID); err != nil {
		return Listed{}, err
	}
	if r.TrashID != nil {
		if l.TrashID, err = parseID(*r.TrashID); err != nil {
			return Listed{}, err
		}
	}
	if r.TrashedAt.Valid {
		l.Retention = trash.Retention{Entry: l.Candidate.Entry, TrashedAt: r.TrashedAt.Time}
		if r.TrashHold != nil {
			l.Retention.Hold = trash.Hold(*r.TrashHold)
		}
	}
	return l, nil
}

// listedFrom converts the rows of a generated listing.
func listedFrom[R any](rows []R, err error, row func(R) listedRow) ([]Listed, error) {
	if err != nil {
		return nil, err
	}
	var out []Listed
	for _, r := range rows {
		l, err := listedOf(row(r))
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, nil
}

func listed(rows db.Rows) ([]Listed, error) {
	defer func() { _ = rows.Close() }()
	var out []Listed
	for rows.Next() {
		l, err := scanListed(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// Expired lists, by (trashed_at, entry_id) after the cursor, at most limit
// unheld trashed entries of one Repository trashed before the cutoff (P1;
// legacy: ListExpiredTrashedRepositoryEntries). A held entry is never listed.
func (Listings) Expired(scope owner.Scope, repository id.ID, cutoff time.Time, after Cursor, limit int64) db.Read[[]Listed] {
	return func(q db.Query) ([]Listed, error) {
		user, err := visible(scope)
		if err != nil {
			return nil, err
		}
		at, eid := after.args()
		rows, err := selectExpired(q, selectExpiredParams{
			RepositoryID: repository.String(), Cutoff: micros(cutoff), AfterAt: at, AfterEntry: eid, OwnerID: user, Limit: limit,
		})
		return listedFrom(rows, err, func(r selectExpiredRow) listedRow { return listedRow(r) })
	}
}

// Trashed lists, by (trashed_at, entry_id) after the cursor, at most limit
// trashed entries of one Repository (all when zero) in the scope, held or not
// (P3 empty trash; legacy: ListScopedTrashedRepositoryEntries). A trashed entry
// with no retention row is listed too, ordered by its own last change: it can be
// restored and emptied, and Expired never lists it.
func (Listings) Trashed(scope owner.Scope, repository id.ID, after Cursor, limit int64) db.Read[[]Listed] {
	return func(q db.Query) ([]Listed, error) {
		user, err := visible(scope)
		if err != nil {
			return nil, err
		}
		at, eid := after.args()
		var repo *string
		if !repository.IsZero() {
			repo = idText(repository)
		}
		rows, err := selectTrashed(q, selectTrashedParams{RepositoryID: repo, AfterAt: at, AfterEntry: eid, OwnerID: user, Limit: limit})
		return listedFrom(rows, err, func(r selectTrashedRow) listedRow { return listedRow(r) })
	}
}

// TrashedOf lists the trashed entries of the Assets, by Asset, Repository and
// path (P2 delete permanently and the Restore; legacy:
// ListTrashedRepositoryEntriesForAssets).
func (Listings) TrashedOf(scope owner.Scope, assets []id.ID) db.Read[[]Listed] {
	return func(q db.Query) ([]Listed, error) {
		user, err := visible(scope)
		if err != nil {
			return nil, err
		}
		// sqlc:unsupported json_each a json_each(?1) parameter that another parameter follows, which sqlc v1.30.0 refuses
		return listed(q.Rows(`SELECT `+listedColumns+` FROM repository_entries e LEFT JOIN trash_retention r ON r.entry_id = e.entry_id
			WHERE e.state = 'trashed' AND e.asset_id IN (SELECT value FROM json_each(?1))
			  AND (?2 = 0 OR EXISTS (SELECT 1 FROM assets a WHERE a.asset_id = e.asset_id AND a.owner_id = ?2))
			ORDER BY e.asset_id, e.repository_id, e.path`, db.IDsParam(assets), user))
	}
}

// MissingOf lists the missing file entries of the Assets (P4 by selection).
func (Listings) MissingOf(scope owner.Scope, assets []id.ID) db.Read[[]Listed] {
	return func(q db.Query) ([]Listed, error) {
		user, err := visible(scope)
		if err != nil {
			return nil, err
		}
		// sqlc:unsupported json_each a json_each(?1) parameter that another parameter follows, which sqlc v1.30.0 refuses
		return listed(q.Rows(`SELECT `+missingColumns+` FROM repository_entries e
			WHERE e.state = 'missing' AND e.kind = 'file' AND e.asset_id IN (SELECT value FROM json_each(?1))
			  AND (?2 = 0 OR EXISTS (SELECT 1 FROM assets a WHERE a.asset_id = e.asset_id AND a.owner_id = ?2))
			ORDER BY e.asset_id, e.repository_id, e.path`, db.IDsParam(assets), user))
	}
}

// MissingIn lists, by entry id after an entry, at most limit missing file
// entries of one Repository (P4 by Repository).
func (Listings) MissingIn(scope owner.Scope, repository, after id.ID, limit int64) db.Read[[]Listed] {
	return func(q db.Query) ([]Listed, error) {
		user, err := visible(scope)
		if err != nil {
			return nil, err
		}
		afterText := ""
		if !after.IsZero() {
			afterText = after.String()
		}
		rows, err := selectMissingIn(q, selectMissingInParams{RepositoryID: repository.String(), AfterEntry: afterText, OwnerID: user, Limit: limit})
		return listedFrom(rows, err, func(r selectMissingInRow) listedRow {
			// A missing entry has no retention row: trashed_at and the hold
			// are NULL, and it is ordered by its own last change.
			return listedRow{
				EntryID: r.EntryID, AssetID: r.AssetID, State: r.State, Revision: r.Revision, RepositoryID: r.RepositoryID,
				Path: r.Path, Size: r.Size, TrashID: r.TrashID, OrderAt: r.UpdatedAt,
			}
		})
	}
}

const missingColumns = `e.entry_id, e.asset_id, e.state, e.revision, e.repository_id, e.path, e.size, e.trash_id, NULL, NULL, e.updated_at`

// DeleteFacts reads what DecideDelete needs of the selected Assets in the
// scope: each Asset and its file entries, in the order of the Assets given (an
// Asset the scope does not see has none, which the decision answers as an Asset
// with no file to move). Content is the content id of each entry; the content
// identity is read with Content.
func (Listings) DeleteFacts(scope owner.Scope, assets []id.ID) db.Read[[]trash.AssetFacts] {
	return func(q db.Query) ([]trash.AssetFacts, error) {
		user, err := visible(scope)
		if err != nil {
			return nil, err
		}
		// sqlc:unsupported json_each a json_each(?1) parameter that another parameter follows, which sqlc v1.30.0 refuses
		rows := q.Rows(`SELECT e.asset_id, e.entry_id, e.repository_id, e.content_id, e.path, e.size, e.mtime_ns, e.ctime_ns, e.file_id,
				e.stat_checked_ns, e.state, e.trash_id
			FROM repository_entries e
			WHERE e.kind = 'file' AND e.asset_id IN (SELECT value FROM json_each(?1))
			  AND (?2 = 0 OR EXISTS (SELECT 1 FROM assets a WHERE a.asset_id = e.asset_id AND a.owner_id = ?2))
			ORDER BY e.asset_id, e.repository_id, e.path`, db.IDsParam(assets), user)
		defer func() { _ = rows.Close() }()
		byAsset := map[id.ID][]trash.EntryFacts{}
		for rows.Next() {
			var (
				aid, eid, repo, state string
				content, trashID      *string
				ctime                 *int64
				fileID                *string
				f                     trash.EntryFacts
			)
			if err := rows.Scan(&aid, &eid, &repo, &content, &f.Path, &f.Size, &f.MtimeNS, &ctime, &fileID, &f.Stat.CheckedNS, &state, &trashID); err != nil {
				return nil, err
			}
			var err error
			if f.Asset, err = parseID(aid); err != nil {
				return nil, err
			}
			if f.Entry, err = parseID(eid); err != nil {
				return nil, err
			}
			if f.Repository, err = parseID(repo); err != nil {
				return nil, err
			}
			if content != nil {
				if f.Content, err = parseID(*content); err != nil {
					return nil, err
				}
			}
			if trashID != nil {
				if f.TrashID, err = parseID(*trashID); err != nil {
					return nil, err
				}
			}
			f.State = asset.EntryState(state)
			f.Stat.Size, f.Stat.MtimeNS, f.Stat.CtimeNS, f.Stat.FileID = f.Size, f.MtimeNS, ctime, fileID
			byAsset[f.Asset] = append(byAsset[f.Asset], f)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		out := make([]trash.AssetFacts, 0, len(assets))
		for _, a := range assets {
			out = append(out, trash.AssetFacts{Asset: a, Entries: byAsset[a]})
		}
		return out, nil
	}
}

// ContentIdentity is the identity of the bytes of a content object.
type ContentIdentity struct {
	Algorithm string
	Hash      string
}

// Content reads the identity of content objects by id (legacy:
// GetContentObjectByID, for the journal's moves). A content that does not exist
// is absent from the map.
func (Listings) Content(contents []id.ID) db.Read[map[id.ID]ContentIdentity] {
	return func(q db.Query) (map[id.ID]ContentIdentity, error) {
		// sqlc:unsupported json_each the one parameter is the array json_each reads, which sqlc v1.30.0 drops
		rows := q.Rows(`SELECT content_id, hash_algorithm, full_hash FROM content_objects WHERE content_id IN (SELECT value FROM json_each(?1))`, db.IDsParam(contents))
		defer func() { _ = rows.Close() }()
		out := map[id.ID]ContentIdentity{}
		for rows.Next() {
			var cid, alg, hash string
			if err := rows.Scan(&cid, &alg, &hash); err != nil {
				return nil, err
			}
			v, err := parseID(cid)
			if err != nil {
				return nil, err
			}
			out[v] = ContentIdentity{Algorithm: alg, Hash: hash}
		}
		return out, rows.Err()
	}
}

// Restorable reads what DecideRestore needs: the trashed file entries of the
// Assets in the scope.
func (l Listings) Restorable(scope owner.Scope, assets []id.ID) db.Read[[]trash.TrashedEntry] {
	return func(q db.Query) ([]trash.TrashedEntry, error) {
		rows, err := l.TrashedOf(scope, assets)(q)
		if err != nil {
			return nil, err
		}
		out := make([]trash.TrashedEntry, 0, len(rows))
		for _, r := range rows {
			out = append(out, trash.TrashedEntry{Entry: r.Candidate.Entry, Repository: r.Repository, Asset: r.Candidate.Asset, TrashID: r.TrashID, Path: r.Path})
		}
		return out, nil
	}
}
