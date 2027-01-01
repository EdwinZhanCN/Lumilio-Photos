package compose

import (
	"fmt"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

// LocationDetach is the removal of an external Storage Location's registration.
type LocationDetach struct {
	Location id.ID
	Name     string
	Path     string
	// Audit carries the actor of the command; its Action, TargetType, TargetID
	// and confirmation are set here.
	Audit storage.AuditInput
}

// DetachLocation removes an empty, idle, external Storage Location and writes
// its audit row in one transaction (legacy: storage/storage_locations.go
// DeleteStorageLocation). It is not journaled: the barrier is in memory, and
// a catalog `maintenance` status would outlive a crash with nothing to settle
// it. The refusal of `Locations.Delete` while a running journal names the
// Location belongs here, not in the store (DESIGN 8.2 step 4): the store knows
// no journal of another machine's rows.
func DetachLocation(d LocationDetach) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		ops, err := locationActiveOperations(tx, locationActiveOperationsParams{TargetID: d.Location.String()})
		if err != nil {
			return struct{}{}, fmt.Errorf("inspect Storage Location lifecycle operations: %w", err)
		}
		if ops.Running != 0 {
			return struct{}{}, fmt.Errorf("%w: Storage Location has an active lifecycle operation", storage.ErrRepositoryBusy)
		}
		if _, err := (storagestore.Locations{}).Delete(d.Location)(tx); err != nil {
			return struct{}{}, err
		}
		in := d.Audit
		in.Action, in.TargetType, in.TargetID, in.TargetName = "remove_storage_location", "storage_location", d.Location.String(), d.Name
		in.OldPath, in.ConfirmationType = d.Path, "summary"
		if in.Result == "" {
			in.Result = storage.AuditResultSucceeded
		}
		in.Details = map[string]any{"storage_location_name": d.Name, "files_preserved": true}
		if _, err := storagestore.RecordAudit(tx, in); err != nil {
			return struct{}{}, fmt.Errorf("audit Storage Location removal: %w", err)
		}
		return struct{}{}, nil
	}
}
