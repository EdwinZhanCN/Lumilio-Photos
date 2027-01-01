// Package compose is the storage service unit's transactions over several
// units: the removal of a Repository from the catalog (DESIGN 6.3 rule B,
// amendment 304). The stores it calls belong to units built before
// storage-svc, so the coupling is written here, in the later unit.
package compose

import (
	"fmt"

	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	stackstore "lumilio.dev/server/internal/stack/store"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
	trashstore "lumilio.dev/server/internal/trash/store"
)

// Removed is what one removal did.
type Removed struct {
	// MediaItems and Stacks are the rows given to another Repository.
	MediaItems, Stacks int64
	// Purged are the entries purged and the Assets deleted with their last one.
	Purged assetstore.PurgeResult
}

// Removal is the Repository to remove and the audit row of the removal.
type Removal struct {
	Repository id.ID
	// Audit is the `remove_repository` row written in the same transaction
	// (legacy: storage/repo_manager.go:1117-1127). Its Action, TargetType and
	// TargetID are set here.
	Audit storage.AuditInput
	// Name and Path are the Repository's, recorded in the audit details.
	Name, Path string
}

// RemoveRepository removes a Repository row in the old order, in one
// transaction (legacy: storage/repo_manager.go:1053-1124):
//
//  1. assetstore.RehomeMediaItems,
//  2. stackstore.RehomeStacks, which reads the media items step 1 left,
//  3. trashstore.PurgeRepository (the one purge; Assets with an entry
//     elsewhere survive),
//  4. storagestore.DeleteRepository, the only statement that deletes the row,
//     and the audit row.
//
// The order is a convention held by this package's storage test (DESIGN 10):
// a stack re-homed with its media item. No file is touched. The Repository must
// be in maintenance (the caller entered it before the barrier drained).
func RemoveRepository(r Removal) db.Write[Removed] {
	return func(tx db.Tx) (Removed, error) {
		var out Removed
		var err error
		if out.MediaItems, err = (assetstore.MediaItems{}).RehomeMediaItems(tx, r.Repository); err != nil {
			return Removed{}, err
		}
		if out.Stacks, err = (stackstore.Stacks{}).RehomeStacks(owner.Everyone(), r.Repository)(tx); err != nil {
			return Removed{}, err
		}
		if out.Purged, err = trashstore.PurgeRepository(tx, r.Repository); err != nil {
			return Removed{}, err
		}
		if err = storagestore.DeleteRepository(tx, r.Repository); err != nil {
			return Removed{}, err
		}
		in := r.Audit
		in.Action, in.TargetType, in.TargetID, in.TargetName = "remove_repository", "repository", r.Repository.String(), r.Name
		in.OldPath = r.Path
		if in.Result == "" {
			in.Result = storage.AuditResultSucceeded
		}
		if in.ConfirmationType == "" {
			in.ConfirmationType = "exact_repository_name"
		}
		in.Details = map[string]any{"repository_name": r.Name, "files_preserved": true}
		if _, err = storagestore.RecordAudit(tx, in); err != nil {
			return Removed{}, fmt.Errorf("audit repository removal: %w", err)
		}
		return out, nil
	}
}
