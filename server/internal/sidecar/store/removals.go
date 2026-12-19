package store

import (
	"fmt"
	"time"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/sidecar"
)

// Removals is the only Go writer of asset_sidecar_removals: machine
// asset-sidecar-removal. A path is queued by the followers of this schema when
// the catalog deletes a bound file entry (E1) or rebinds one to an Asset never
// queued (E2); the drain completes it (E3) or defers it (E4), each fenced by
// the updated_at the drain read, so a path queued again meanwhile stays.
type Removals struct{}

func loadRemoval(q db.Query, repository id.ID, path string) (*sidecar.RemovalRow, bool, error) {
	r, err := removalRow(q, removalRowParams{RepositoryID: repository.String(), Path: path})
	if noRows(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("read sidecar removal of %s: %w", path, err)
	}
	row := &sidecar.RemovalRow{Repository: repository, Path: path, UpdatedAt: instant(r.UpdatedAt), RetryAfter: instant(r.RetryAfter)}
	if r.EntryID != nil {
		e, err := parseID(*r.EntryID)
		if err != nil {
			return nil, false, err
		}
		row.Entry = e
	}
	return row, r.Active != 0, nil
}

// Row reads a queued removal, nil for none.
func (Removals) Row(repository id.ID, path string) db.Read[*sidecar.RemovalRow] {
	return func(q db.Query) (*sidecar.RemovalRow, error) {
		row, _, err := loadRemoval(q, repository, path)
		return row, err
	}
}

// State is the state of the removal of a path at an instant.
func (Removals) State(repository id.ID, path string, now time.Time) db.Read[sidecar.RemovalState] {
	return func(q db.Query) (sidecar.RemovalState, error) {
		row, active, err := loadRemoval(q, repository, path)
		return sidecar.RemovalOf(row, active, now), err
	}
}

// DueRemoval is a sidecar the drain may remove now.
type DueRemoval struct {
	sidecar.RemovalRow
	// Superseded marks a removal whose entry has been published to again since
	// it gave the sidecar up, which leaves the file alone.
	Superseded bool
}

// DueRemovals is a page of removals in repository, path order.
type DueRemovals struct {
	Rows []DueRemoval
	More bool
}

// Due lists up to limit removals at now (legacy: ListDueAssetSidecarRemovals):
// in an active Repository, past any retry.
func (Removals) Due(now time.Time, limit int) db.Read[DueRemovals] {
	return func(q db.Query) (DueRemovals, error) {
		var page DueRemovals
		if limit <= 0 {
			return page, nil
		}
		rows, err := dueRemovals(q, dueRemovalsParams{Now: micros(now), Limit: int64(limit) + 1})
		if err != nil {
			return DueRemovals{}, fmt.Errorf("read due sidecar removals: %w", err)
		}
		for _, r := range rows {
			d := DueRemoval{Superseded: r.Superseded != 0}
			if d.Repository, err = parseID(r.RepositoryID); err != nil {
				return DueRemovals{}, err
			}
			if r.EntryID != nil {
				if d.Entry, err = parseID(*r.EntryID); err != nil {
					return DueRemovals{}, err
				}
			}
			d.Path, d.UpdatedAt = r.Path, instant(r.UpdatedAt)
			page.Rows = append(page.Rows, d)
		}
		if len(page.Rows) > limit {
			page.Rows, page.More = page.Rows[:limit], true
		}
		return page, nil
	}
}

// Holders says which file entries other than one hold a path.
type Holders struct {
	// Occupied: a live or trashed entry is there, so a missing entry leaves
	// the path alone.
	Occupied bool
	// Held: the sidecar there is another entry's, so the drain never removes
	// it: a trashed entry's until purge, an unproven entry's, and a present
	// entry's whose Asset the drain publishes.
	Held bool
}

// Holders reads the entries holding a path by its comparison keys (legacy:
// GetAssetSidecarPathHolders); except is the entry to leave out, the zero id
// for none.
func (Removals) Holders(repository id.ID, parentKey, pathKey string, except id.ID) db.Read[Holders] {
	return func(q db.Query) (Holders, error) {
		ex := ""
		if !except.IsZero() {
			ex = except.String()
		}
		h, err := pathHolders(q, pathHoldersParams{RepositoryID: repository.String(), ParentKey: parentKey, PathKey: pathKey, EntryID: ex})
		if err != nil {
			return Holders{}, fmt.Errorf("read the entries holding a sidecar path: %w", err)
		}
		return Holders{Occupied: h.Occupied != 0, Held: h.Held != 0}, nil
	}
}

// Complete is event E3 (legacy: CompleteAssetSidecarRemoval): the drain removed
// the file or found another entry holds the path. A removal queued again for
// the path since the drain read it (another updated_at) stays. It reports
// whether the row was deleted.
func (Removals) Complete(tx db.Tx, repository id.ID, path string, updatedAt time.Time) (bool, error) {
	row, active, err := loadRemoval(tx, repository, path)
	if err != nil {
		return false, err
	}
	fenced := row != nil && row.UpdatedAt.Equal(updatedAt.UTC().Truncate(time.Microsecond))
	to, err := sidecar.DecideRemovalComplete(sidecar.RemovalOf(row, active, tx.Now()), fenced)
	if err != nil {
		if sidecar.Refused(err) {
			return false, nil
		}
		return false, err
	}
	if to != sidecar.RemovalAbsent {
		return false, nil
	}
	return changed("complete sidecar removal")(completeRemoval(tx, completeRemovalParams{RepositoryID: repository.String(), Path: path, UpdatedAt: micros(updatedAt)}))
}

// Defer is event E4 (legacy: DeferAssetSidecarRemoval): the Repository was
// busy or failing, so the removal waits until retryAfter, under the same
// updated_at fence; a parked row's retry time is written too. It reports
// whether the row changed.
func (Removals) Defer(tx db.Tx, repository id.ID, path string, updatedAt, retryAfter time.Time) (bool, error) {
	row, active, err := loadRemoval(tx, repository, path)
	if err != nil {
		return false, err
	}
	fenced := row != nil && row.UpdatedAt.Equal(updatedAt.UTC().Truncate(time.Microsecond))
	_, write, err := sidecar.DecideRemovalDefer(sidecar.RemovalOf(row, active, tx.Now()), fenced)
	if err != nil {
		if sidecar.Refused(err) {
			return false, nil
		}
		return false, err
	}
	if !write {
		return false, nil
	}
	return changed("defer sidecar removal")(deferRemoval(tx, deferRemovalParams{RepositoryID: repository.String(), Path: path, UpdatedAt: micros(updatedAt), RetryAfter: micros(retryAfter)}))
}
