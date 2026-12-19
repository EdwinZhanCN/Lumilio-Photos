package compose

import (
	"fmt"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

// The relocation of a Storage Location and every Repository it holds is three
// transactions: the maintenance of the Location and its children, the cutover,
// and the restore when the cutover did not commit (legacy: storage_locations.go
// :644-907 reconnectStorageLocation, called with allowDefault false by the
// external Location reconnect and true by the default switch, :238; amendments
// 477, 479, 480). Each is a composition of exported writers of storage/store and
// Reanchor; ops.relocateLocation orders them under the barrier.

// LocationChild is one child Repository of a relocation as the command found it
// under the barrier: Path is its path under the new root (legacy
// relocatedRepositoryPath, storage_locations.go:1277-1283), Name and Config are
// those of the Repository marker there.
type LocationChild struct {
	Repository id.ID
	Path       string
	Name       string
	Config     db.JSON
}

// LocationMove is the cutover of one Storage Location and every Repository it
// holds, in storagestore.Repositories{}.ByLocation order.
type LocationMove struct {
	Location id.ID
	// Name is the root marker's name at Path.
	Name string
	Path string
	// MountFingerprint is hostfs.InspectPath(Path).MountFingerprint, read by ops
	// before the transaction.
	MountFingerprint string
	Children         []LocationChild
	// Default is the default switch: Locations.CommitReconnect(..., true), the
	// kind stays `default` (event switch-default). False is the external
	// reconnect, which refuses the default (storage.ErrStorageLocationNotRemovable).
	// Legacy allowDefault, storage_locations.go:653-655.
	Default bool
}

// LocationEntered is what the maintenance transaction found: the Location's
// status and each child's row before it.
type LocationEntered struct {
	Previous storage.LocationStatus
	Children []storagestore.Repo
}

// EnterLocationMaintenance is the maintenance transaction (legacy
// storage_locations.go:768-794): the Location's `maintenance`, then every
// child's, in one transaction. A refusal of any cell (a busy child:
// storage.ErrRepositoryBusy) refuses the whole transaction.
func EnterLocationMaintenance(lid id.ID, children []id.ID) db.Write[LocationEntered] {
	return func(tx db.Tx) (LocationEntered, error) {
		prev, err := (storagestore.Locations{}).BeginReconnect(lid)(tx)
		if err != nil {
			return LocationEntered{}, err
		}
		out := LocationEntered{Previous: prev}
		for _, c := range children {
			r, err := (storagestore.Repositories{}).BeginMaintenance(c)(tx)
			if err != nil {
				return LocationEntered{}, err
			}
			out.Children = append(out.Children, r)
		}
		return out, nil
	}
}

// ChildRestore is the reachability a child in maintenance ends at when the
// cutover did not commit.
type ChildRestore struct {
	Repository id.ID
	To         storage.ReachState
}

// AbortLocationMaintenance gives the maintenance back when the cutover did not
// commit (legacy storage_locations.go:795-812; the recovery's release,
// lifecycle_operation.go:846-864), in one transaction. When the Location row is
// no longer at oldPath (the cutover committed) nothing is written. Otherwise
// each listed child whose row is in maintenance ends it, then the Location, when
// in maintenance, takes AbortReconnect(previous) for EndByCommand and
// ReleaseMaintenance for EndByRecovery. A Location that names no row is the
// store's answer for that event (amendment 504): the command's
// `(none) x reconnect-abort` refuses ErrStorageLocationNotFound, the recovery's
// `(none) x crash-restart` writes nothing and answers nil. No child is read
// then: a Repository's row names its Location.
func AbortLocationMaintenance(lid id.ID, oldPath string, previous storage.LocationStatus, children []ChildRestore, by storagestore.EndEvent) db.Write[struct{}] {
	end := func(tx db.Tx) error {
		var err error
		if by == storagestore.EndByRecovery {
			_, err = (storagestore.Locations{}).ReleaseMaintenance(lid)(tx)
		} else {
			_, err = (storagestore.Locations{}).AbortReconnect(lid, previous)(tx)
		}
		return err
	}
	return func(tx db.Tx) (struct{}, error) {
		l, err := (storagestore.Locations{}).ByID(lid)(tx)
		if err != nil {
			return struct{}{}, err
		}
		if !l.Found {
			return struct{}{}, end(tx)
		}
		if l.Location.Path != oldPath {
			return struct{}{}, nil
		}
		for _, c := range children {
			got, err := (storagestore.Repositories{}).ByID(c.Repository)(tx)
			if err != nil {
				return struct{}{}, err
			}
			if !got.Found || got.Repo.Reachability != storage.ReachMaintenance {
				continue
			}
			if _, err := (storagestore.Repositories{}).EndMaintenance(c.Repository, c.To, by)(tx); err != nil {
				return struct{}{}, err
			}
		}
		if l.Location.Status != storage.LocationStatusMaintenance {
			return struct{}{}, nil
		}
		return struct{}{}, end(tx)
	}
}

// CommitLocationMove is the cutover (legacy storage_locations.go:829-892), in
// one transaction. Per child, in order: CutOver (rules unchanged), Update with
// the marker's name and config and the row's owner, Reanchor (amendment 477) and
// EndMaintenance to `active`; then the Location's CommitReconnect (the old
// upsert, which keeps a set fingerprint) and SetMountFingerprint (the old
// overwrite). Any refusal (another Repository at a child's path:
// storage.ErrRepositoryExistsAtPath; the default Location without m.Default:
// storage.ErrStorageLocationNotRemovable) refuses the whole transaction: no
// child moves without the Location and the re-anchor.
func CommitLocationMove(m LocationMove) db.Write[storage.Location] {
	return func(tx db.Tx) (storage.Location, error) {
		repos := storagestore.Repositories{}
		for _, c := range m.Children {
			cut, err := repos.CutOver(c.Repository, storagestore.Cutover{Path: c.Path, Location: m.Location})(tx)
			if err != nil {
				return storage.Location{}, fmt.Errorf("move repository %s: %w", c.Repository, err)
			}
			if _, err := repos.Update(c.Repository, storagestore.Update{Name: c.Name, Config: c.Config, Owner: cut.DefaultOwner})(tx); err != nil {
				return storage.Location{}, err
			}
			if _, err := Reanchor(c.Repository)(tx); err != nil {
				return storage.Location{}, err
			}
			if _, err := repos.EndMaintenance(c.Repository, storage.ReachActive, storagestore.EndByCommand)(tx); err != nil {
				return storage.Location{}, err
			}
		}
		locs := storagestore.Locations{}
		if _, err := locs.CommitReconnect(storagestore.Move{ID: m.Location, Name: m.Name, Path: m.Path, MountFingerprint: m.MountFingerprint}, m.Default)(tx); err != nil {
			return storage.Location{}, err
		}
		return locs.SetMountFingerprint(m.Location, m.MountFingerprint)(tx)
	}
}
