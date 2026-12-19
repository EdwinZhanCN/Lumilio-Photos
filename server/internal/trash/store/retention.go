package store

import (
	"fmt"
	"time"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	storagestore "lumilio.dev/server/internal/storage/store"
	"lumilio.dev/server/internal/trash"
)

// Retention is the only writer of trash_retention: machine trash-retention,
// the row that says when a trashed entry was trashed and whether it is held out
// of automatic expiry. The writes of a trash commit, a restore, an adoption and
// a purge reach it through the functions here with the caller's transaction;
// the row of a purged entry goes by ON DELETE CASCADE.
//
// A row's state is derived: held when it has a hold, retained otherwise;
// `expired` is the clock's and is derived where a day count is known
// (trash.RetentionStateOf). The functions here that write take the state of
// the row as it is when no day count is given, which is held or retained: the
// cells of the events written here are the same for retained and expired.
type Retention struct{}

func loadRetention(q db.Query, entry id.ID) (*trash.Retention, error) {
	row, err := selectRetention(q, selectRetentionParams{EntryID: entry.String()})
	if noRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	r := &trash.Retention{Entry: entry, TrashedAt: row.TrashedAt.Time}
	if row.TrashHold != nil {
		r.Hold = trash.Hold(*row.TrashHold)
	}
	return r, nil
}

// Get reads the retention row of an entry; nil for none.
func (Retention) Get(entry id.ID) db.Read[*trash.Retention] {
	return func(q db.Query) (*trash.Retention, error) { return loadRetention(q, entry) }
}

// state is the state of the entry's row without a clock.
func (Retention) state(q db.Query, entry id.ID) (trash.RetentionState, error) {
	r, err := loadRetention(q, entry)
	if err != nil {
		return "", err
	}
	return trash.RetentionStateOf(r, time.Time{}, 0), nil
}

// record is event H1: the row of an entry the trash commit moved to trashed,
// at the time of the request. An entry that has a row is refused by the table
// and left as it is (a trashed entry is never committed again).
//
// The state H1 leads to is the one the written row derives at the commit's
// clock with days of retention (amendment 442, a derived state is derived
// again): retained, or expired when a recovery commits a journal whose
// request is older than the retention (amendment 500). Days of 0 is a caller
// that does not know the retention; the row then derives retained, as
// trash.Expired expires nothing without a positive retention.
func (Retention) record(tx db.Tx, entry id.ID, trashedAt time.Time, days int) error {
	from, err := (Retention{}).state(tx, entry)
	if err != nil {
		return err
	}
	after := trash.RetentionStateOf(&trash.Retention{Entry: entry, TrashedAt: micros(trashedAt).Time}, tx.Now(), days)
	if _, err := trash.DecideTrashCommit(from, after); err != nil {
		if trash.Refused(err) {
			return nil
		}
		return err
	}
	if err := insertRetention(tx, insertRetentionParams{EntryID: entry.String(), TrashedAt: micros(trashedAt)}); err != nil {
		return fmt.Errorf("record trash retention: %w", err)
	}
	return nil
}

// leave is event H6: a restored entry has no retention row. from is the state
// read before the entry left the trash; an entry that had no row has nothing
// to delete.
//
// TODO(port): a trashed entry with no retention row (one that Entries.Trash
// committed outside this unit's commits, as a test fixture does) is in no state
// of trash-retention, whose (none) is "no trashed entry"; it takes no step here
// and is listed by Trashed and TrashedOf but never by Expired.
func (Retention) leave(tx db.Tx, entry id.ID, from trash.RetentionState) error {
	if from == trash.RetentionNone {
		return nil
	}
	if _, err := trash.DecideRestoreRetention(from); err != nil {
		return err
	}
	if err := deleteRetention(tx, deleteRetentionParams{EntryID: entry.String()}); err != nil {
		return fmt.Errorf("delete trash retention: %w", err)
	}
	return nil
}

// AcceptIn is the acceptance of ordinary retention for held files: the
// selected Assets' held files, or every held file of one Repository, in the
// caller's scope.
type AcceptIn struct {
	Assets     []id.ID
	Repository id.ID
	Actor      Actor
	// Confirmation is the confirmation type of the request, recorded in the
	// audit row.
	Confirmation string
}

// Accepted is what one acceptance released.
type Accepted struct {
	Entries int64
}

// Accept is event H3: the hold of each held trashed entry in the selection is
// lifted and its trashed_at is the acceptance time, so the file follows the
// configured retention counted from now; nothing is unlinked. One audit row
// `trash_hold_released` is written when anything was released (legacy:
// Service.AcceptRetention). An Asset the scope does not see has nothing in it.
func (Retention) Accept(scope owner.Scope, in AcceptIn) db.Write[Accepted] {
	return func(tx db.Tx) (Accepted, error) {
		user, err := visible(scope)
		if err != nil {
			return Accepted{}, err
		}
		assets := trash.UniqueIDs(in.Assets)
		if len(assets) == 0 && in.Repository.IsZero() {
			return Accepted{}, fmt.Errorf("%w: retention acceptance needs a selection or a repository", trash.ErrInvalid)
		}
		var entries []id.ID
		if len(assets) > 0 {
			// sqlc:unsupported json_each a json_each(?1) parameter that another parameter follows, which sqlc v1.30.0 refuses
			entries, err = idsOf(tx.Rows(`SELECT e.entry_id FROM repository_entries e JOIN trash_retention r ON r.entry_id = e.entry_id
				WHERE e.state = 'trashed' AND r.trash_hold IS NOT NULL AND e.asset_id IN (SELECT value FROM json_each(?1))
				  AND (?2 = 0 OR EXISTS (SELECT 1 FROM assets a WHERE a.asset_id = e.asset_id AND a.owner_id = ?2))
				ORDER BY e.entry_id`, db.IDsParam(assets), user))
		} else {
			rows, lerr := selectHeldEntriesIn(tx, selectHeldEntriesInParams{RepositoryID: in.Repository.String(), OwnerID: user})
			entries, err = idsFrom(rows, lerr, func(r selectHeldEntriesInRow) *string { return &r.EntryID })
		}
		if err != nil {
			return Accepted{}, err
		}
		var released int64
		for _, e := range entries {
			from, err := (Retention{}).state(tx, e)
			if err != nil {
				return Accepted{}, err
			}
			if _, err := trash.DecideAccept(from); err != nil {
				return Accepted{}, err
			}
			n, err := releaseHold(tx, releaseHoldParams{EntryID: e.String(), TrashedAt: micros(tx.Now())})
			if err != nil {
				return Accepted{}, fmt.Errorf("release trash hold: %w", err)
			}
			released += n
		}
		if released == 0 {
			return Accepted{}, nil
		}
		actor := in.Actor.Name
		if actor == "" {
			actor = "server"
		}
		details := map[string]any{"entries": released}
		targetType, target := "repository", in.Repository.String()
		if len(assets) > 0 {
			targetType, target = "asset", assets[0].String()
			details["assets"] = len(assets)
		}
		_, err = storagestore.RecordAudit(tx, auditInput(actor, in.Actor, "trash_hold_released", targetType, target, in.Confirmation, details))
		return Accepted{Entries: released}, err
	}
}

// Held lists the Assets with at least one held trashed file, in one Repository
// (all when zero), in the scope (legacy: HeldAssetIDs).
func (Retention) Held(scope owner.Scope, repository id.ID) db.Read[[]id.ID] {
	return func(q db.Query) ([]id.ID, error) {
		user, err := visible(scope)
		if err != nil {
			return nil, err
		}
		var repo *string
		if !repository.IsZero() {
			repo = idText(repository)
		}
		rows, err := selectHeldAssets(q, selectHeldAssetsParams{RepositoryID: repo, OwnerID: user})
		return idsFrom(rows, err, func(r selectHeldAssetsRow) *string { return r.AssetID })
	}
}
