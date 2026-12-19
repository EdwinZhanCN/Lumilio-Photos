package store

import (
	"errors"
	"fmt"
	"time"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/storage"
)

// Locations is the only writer of storage_locations: machines
// storage-location-kind and storage-location-status (DESIGN 5.4). Every
// function that changes a column of a machine asks the table of internal/storage
// first, through storage.Take.
type Locations struct{}

// LocationFound is a Location lookup that says whether there was one.
type LocationFound struct {
	Location storage.Location
	Found    bool
}

// ByID reads a Location.
func (Locations) ByID(lid id.ID) db.Read[LocationFound] {
	return func(q db.Query) (LocationFound, error) {
		l, found, err := locByID(q, lid)
		return LocationFound{Location: l, Found: found}, err
	}
}

// ByPath reads the Location registered at a canonical path.
func (Locations) ByPath(path string) db.Read[LocationFound] {
	return func(q db.Query) (LocationFound, error) {
		l, found, err := byPath(q, path)
		return LocationFound{Location: l, Found: found}, err
	}
}

// Default reads the Default Storage Location.
func (Locations) Default() db.Read[LocationFound] {
	return func(q db.Query) (LocationFound, error) {
		r, err := defaultLocation(q)
		l, found, err := oneLocation(locationRow(r), err)
		return LocationFound{Location: l, Found: found}, err
	}
}

// List reads every Location, default first, then by registration.
func (Locations) List() db.Read[[]storage.Location] {
	return func(q db.Query) ([]storage.Location, error) {
		rows, err := listLocations(q)
		if err != nil {
			return nil, err
		}
		var out []storage.Location
		for _, row := range rows {
			l, err := toLocation(locationRow(row))
			if err != nil {
				return nil, err
			}
			out = append(out, l)
		}
		return out, nil
	}
}

// ChildCount is the number of Repositories a Location holds.
func (Locations) ChildCount(lid id.ID) db.Read[int64] {
	return func(q db.Query) (int64, error) { return children(q, lid) }
}

func children(q db.Query, lid id.ID) (int64, error) {
	r, err := childCount(q, childCountParams{StorageLocationID: lid.String()})
	return r.Count, err
}

// FreshFacts reads the three counts DecideFreshDefault decides on for the
// registered default old.
func (Locations) FreshFacts(old id.ID) db.Read[storage.FreshFacts] {
	return func(q db.Query) (storage.FreshFacts, error) { return freshFacts(q, old) }
}

func freshFacts(q db.Query, old id.ID) (storage.FreshFacts, error) {
	var f storage.FreshFacts
	p, err := countPrimaries(q)
	if err != nil {
		return f, err
	}
	f.Primaries = p.Count
	if f.Children, err = children(q, old); err != nil {
		return f, err
	}
	target := old.String()
	n, err := pendingLocationCommands(q, pendingLocationCommandsParams{TargetID: &target})
	f.Pending = n.Count
	return f, err
}

// NewLocation is a Location to register.
type NewLocation struct {
	ID               id.ID
	Name             string
	Path             string
	MountFingerprint string
	// CreatedAt is the row's created_at: the root marker's, for an adopted
	// Location (legacy storage_locations.go:966-984). Zero is the transaction's
	// now. List orders by it, so an older root lists first.
	CreatedAt time.Time
	// MarkedAt is read by AdmitExternal and AddExternal only: a path the ID
	// is registered at that the caller found, before the transaction, still
	// carrying ID's root marker (legacy storage_locations.go:954-958 reads it
	// outside the catalog writer). "" is no marker read.
	MarkedAt string
}

// Registered is a registration and whether it wrote a row.
type Registered struct {
	Location storage.Location
	Created  bool
}

// registerLocation inserts a Location row: its kind is the `(none)` x ev
// cell of storage-location-kind (ensure-default, add-external,
// replace-unused-default) and its status the `(none)` x register cell of
// storage-location-status, both bound into the insert (amendment 504).
// refuse selects the kind cell's refusal (a path another row holds or
// overlaps); nothing is written then.
func registerLocation(tx db.Tx, p NewLocation, ev storage.LocationKindEvent, refuse error) (storage.Location, error) {
	if err := checkNew(p); err != nil {
		return storage.Location{}, err
	}
	kind, err := storage.StepCreate(storage.LocationKindTable, storage.LocationKindNone, ev, refuse)
	if err != nil {
		return storage.Location{}, err
	}
	return insertLocationRow(tx, p, kind)
}

func checkNew(p NewLocation) error {
	if p.ID.IsZero() || p.Path == "" {
		return fmt.Errorf("store: a Location needs an id and a path")
	}
	return nil
}

// insertLocationRow writes p with kind, the state its `(none)` cell of
// storage-location-kind answered, and the status of the `(none)` x register
// cell of storage-location-status.
func insertLocationRow(tx db.Tx, p NewLocation, kind storage.LocationKind) (storage.Location, error) {
	status, err := storage.StepCreate(storage.LocationStatusTable, storage.LocationStatusNone, storage.LocationStatusOnRegister, nil)
	if err != nil {
		return storage.Location{}, err
	}
	at := now(tx)
	created := at
	if !p.CreatedAt.IsZero() {
		created = db.TimeOf(p.CreatedAt)
	}
	err = insertLocation(tx, insertLocationParams{
		StorageLocationID: p.ID.String(), Name: p.Name, Path: p.Path, Kind: string(kind), Status: string(status), MountFingerprint: p.MountFingerprint,
		CreatedAt: created, UpdatedAt: at,
	})
	if err != nil {
		return storage.Location{}, err
	}
	l, _, err := locByID(tx, p.ID)
	return l, err
}

// EnsureDefault registers the Default Storage Location at startup
// (`ensure-default`): no row yet writes one as `default`; a default registered
// at the same path is written nothing new; a default registered at another
// path is the switch-default and replace-unused-default flows' (the path moved
// by the command that owns it), so it is refused here.
func (Locations) EnsureDefault(p NewLocation) db.Write[Registered] {
	return func(tx db.Tx) (Registered, error) {
		row, err := defaultLocation(tx)
		var cur storage.Location
		if err == nil {
			if cur, err = toLocation(locationRow(row)); err != nil {
				return Registered{}, err
			}
		}
		switch {
		case err == nil:
			if cur.Path != p.Path {
				return Registered{}, storage.ErrStorageLocationExists
			}
			if err := storage.Take(storage.LocationKindTable, storage.LocationKindDefault, storage.LocationKindOnEnsureDefault, storage.LocationKindDefault); err != nil {
				return Registered{}, err
			}
			return Registered{Location: cur}, nil
		case !errors.Is(err, db.ErrNoRows):
			return Registered{}, err
		}
		// (none) x ensure-default: `-> default`, or refused when another
		// row holds the configured path (UNIQUE(path)).
		other, found, err := byPath(tx, p.Path)
		if err != nil {
			return Registered{}, err
		}
		var refuse error
		if found {
			refuse = storage.ErrStorageLocationExists
		}
		l, err := registerLocation(tx, p, storage.LocationKindOnEnsureDefault, refuse)
		if err != nil {
			if found {
				return Registered{Location: other}, err
			}
			return Registered{}, err
		}
		return Registered{Location: l, Created: true}, nil
	}
}

func byPath(q db.Query, path string) (storage.Location, bool, error) {
	r, err := locationByPath(q, locationByPathParams{Path: path})
	return oneLocation(locationRow(r), err)
}

// AdmitExternal is the add's first step of `add-external` (amendment 535):
// the instance's cell stepped against the rows as they are, writing nothing.
// It answers the cell's refusal in the cell's order, as AddExternal does, or
// admits: Found with the instance's own row at the path (the add answers it
// unchanged), or not Found (an insert to come). The add runs it after the
// claim and before any disk write, so a refusal fails the journal at
// `prepared`; AddExternal steps the same cell again in its write transaction,
// through the same decision, against the rows then.
func (Locations) AdmitExternal(p NewLocation) db.Read[LocationFound] {
	return func(q db.Query) (LocationFound, error) {
		a, err := admitExternal(q, p)
		if err != nil {
			return LocationFound{}, err
		}
		return LocationFound{Location: a.held, Found: a.found}, nil
	}
}

// AddExternal registers a user-attached Location (`add-external`). p.ID is
// the identity the root marker at p.Path carries (a new id when the path has
// none), and the instance of storage-location-kind the event is stepped on:
// its row, or `(none)`. The decision is admitExternal's, shared with
// AdmitExternal; an admitted insert writes the row `external`.
func (Locations) AddExternal(p NewLocation) db.Write[Registered] {
	return func(tx db.Tx) (Registered, error) {
		a, err := admitExternal(tx, p)
		if err != nil {
			return Registered{}, err
		}
		if a.found {
			return Registered{Location: a.held}, nil
		}
		l, err := insertLocationRow(tx, p, a.kind)
		if err != nil {
			return Registered{}, err
		}
		return Registered{Location: l, Created: true}, nil
	}
}

// externalAdmission is the outcome of the add-external cell: the instance's
// own row at the path (found), or the kind `(none)` x add-external inserts.
type externalAdmission struct {
	held  storage.Location
	found bool
	kind  storage.LocationKind
}

// admitExternal steps the instance's add-external cell against the rows q
// reads, in the old add's order (storage_locations.go:525-561, 949-961;
// amendments 534, 535), each refusal the cell's:
//
//   - a row of another id holds the path: ErrStorageLocationInvalid;
//   - the instance's row holds the path: it is answered unchanged, nothing
//     written (a retry is a replay);
//   - the path overlaps a registered Location: ErrStorageLocationOverlap;
//   - the instance is registered at another path: a
//     *storage.LocationConflictError whose action is `relocate`, none when
//     p.MarkedAt is the registered path (it still carries the marker);
//   - otherwise `(none)` x add-external answers the kind of the insert.
//
// It writes nothing.
func admitExternal(q db.Query, p NewLocation) (externalAdmission, error) {
	if err := checkNew(p); err != nil {
		return externalAdmission{}, err
	}
	ev := storage.LocationKindOnAddExternal
	cur, registered, err := locByID(q, p.ID)
	if err != nil {
		return externalAdmission{}, err
	}
	from := storage.LocationKindNone
	if registered {
		from = cur.Kind
	}
	held, found, err := byPath(q, p.Path)
	if err != nil {
		return externalAdmission{}, err
	}
	if found {
		if held.ID != p.ID {
			return externalAdmission{}, storage.StepRefusal(storage.LocationKindTable, from, ev, "ErrStorageLocationInvalid",
				fmt.Errorf("%w: database and .lumilioroot identities differ", storage.ErrStorageLocationInvalid))
		}
		if err := storage.Take(storage.LocationKindTable, held.Kind, ev, held.Kind); err != nil {
			return externalAdmission{}, err
		}
		return externalAdmission{held: held, found: true}, nil
	}
	rows, err := listLocations(q)
	if err != nil {
		return externalAdmission{}, err
	}
	for _, r := range rows {
		if storage.PathsOverlap(r.Path, p.Path) {
			return externalAdmission{}, storage.StepRefusal(storage.LocationKindTable, from, ev, "ErrStorageLocationOverlap",
				fmt.Errorf("%w: %s and %s", storage.ErrStorageLocationOverlap, p.Path, r.Path))
		}
	}
	if registered {
		actions := []string{"relocate"}
		if p.MarkedAt != "" && p.MarkedAt == cur.Path {
			actions = nil
		}
		return externalAdmission{}, storage.StepRefusal(storage.LocationKindTable, from, ev, "StorageLocationConflictError",
			&storage.LocationConflictError{LocationID: p.ID.String(), RegisteredPath: cur.Path, RequestedPath: p.Path, Actions: actions})
	}
	kind, err := storage.StepCreate(storage.LocationKindTable, storage.LocationKindNone, ev, nil)
	if err != nil {
		return externalAdmission{}, err
	}
	return externalAdmission{kind: kind}, nil
}

// Move is the cutover of a Location to a new path and name.
type Move struct {
	ID               id.ID
	Name             string
	Path             string
	MountFingerprint string
}

// BeginReconnect enters the Location's maintenance (`reconnect-begin`) in its
// own transaction and answers the status it read, which an abort restores.
// A Location already in maintenance is busy: a second reconnect cannot hold
// the Location's lifecycle lease.
func (Locations) BeginReconnect(lid id.ID) db.Write[storage.LocationStatus] {
	return func(tx db.Tx) (storage.LocationStatus, error) {
		l, found, err := locByID(tx, lid)
		if err != nil {
			return "", err
		}
		if !found {
			return "", noLocation(storage.LocationStatusOnReconnectBegin)
		}
		if err := storage.Take(storage.LocationStatusTable, l.Status, storage.LocationStatusOnReconnectBegin, storage.LocationStatusMaintenance); err != nil {
			return "", locationRefusal(err)
		}
		if err := setStatus(tx, lid, storage.LocationStatusMaintenance); err != nil {
			return "", err
		}
		return l.Status, nil
	}
}

// AbortReconnect restores the status BeginReconnect read (`reconnect-abort`):
// a restore of the previous status, never `maintenance`.
func (Locations) AbortReconnect(lid id.ID, previous storage.LocationStatus) db.Write[storage.Location] {
	return func(tx db.Tx) (storage.Location, error) {
		l, found, err := locByID(tx, lid)
		if err != nil {
			return storage.Location{}, err
		}
		if !found {
			return storage.Location{}, noLocation(storage.LocationStatusOnReconnectAbort)
		}
		if previous == storage.LocationStatusMaintenance {
			return storage.Location{}, fmt.Errorf("store: an abort never restores maintenance")
		}
		if err := storage.Take(storage.LocationStatusTable, l.Status, storage.LocationStatusOnReconnectAbort, previous); err != nil {
			return storage.Location{}, locationRefusal(err)
		}
		if l.Status != previous {
			if err := setStatus(tx, lid, previous); err != nil {
				return storage.Location{}, err
			}
		}
		l, _, err = locByID(tx, lid)
		return l, err
	}
}

// CommitReconnect is the cutover transaction of a reconnect: the row moves to
// the new path and goes `active` (`reconnect-commit`), its kind written back
// (`reconnect-external`, or `switch-default` for the default row, which the
// caller names by allowDefault). The default row is otherwise not
// reconnectable through the generic path.
func (Locations) CommitReconnect(m Move, allowDefault bool) db.Write[storage.Location] {
	return func(tx db.Tx) (storage.Location, error) {
		l, found, err := locByID(tx, m.ID)
		if err != nil {
			return storage.Location{}, err
		}
		// The kind's column: switch-default for the default row the caller
		// allows, reconnect-external otherwise (whose default cell refuses
		// with ErrStorageLocationNotRemovable unless allowDefault).
		kindEvent := storage.LocationKindOnReconnectExternal
		if allowDefault && (!found || l.Kind == storage.LocationKindDefault) {
			kindEvent = storage.LocationKindOnSwitchDefault
		}
		if !found {
			if err := noLocationKind(kindEvent); err != nil {
				return storage.Location{}, err
			}
			return storage.Location{}, noLocation(storage.LocationStatusOnReconnectCommit)
		}
		if err := storage.Take(storage.LocationKindTable, l.Kind, kindEvent, l.Kind); err != nil {
			if storage.Refused(err) {
				return storage.Location{}, fmt.Errorf("%w: %w", storage.ErrStorageLocationNotRemovable, err)
			}
			return storage.Location{}, err
		}
		// maintenance x reconnect-commit: `-> active`, or refused when
		// another Location's row holds the path (UNIQUE(path); amendment 504).
		other, taken, err := byPath(tx, m.Path)
		if err != nil {
			return storage.Location{}, err
		}
		var refuse error
		if taken && other.ID != m.ID {
			refuse = storage.ErrStorageLocationExists
		}
		to := storage.LocationStatusActive
		if err := storage.StepTo(storage.LocationStatusTable, l.Status, storage.LocationStatusOnReconnectCommit, to, refuse); err != nil {
			if refuse != nil && errors.Is(err, refuse) {
				return storage.Location{}, err
			}
			return storage.Location{}, locationRefusal(err)
		}
		// The fingerprint is kept once set (the old upsert), set when empty.
		err = commitReconnect(tx, commitReconnectParams{
			StorageLocationID: m.ID.String(), Name: m.Name, Path: m.Path, Status: string(to), MountFingerprint: m.MountFingerprint, UpdatedAt: now(tx),
		})
		if err != nil {
			return storage.Location{}, err
		}
		l, _, err = locByID(tx, m.ID)
		return l, err
	}
}

// ReleaseMaintenance releases a Location left in maintenance by a command
// that is gone: after startup recovery (`crash-restart`), or by the
// reconciler under the Location's lease with no running journal naming it
// (`reconcile-*`, amendment 077). The caller proves those preconditions; the
// row goes `active`, and the lease-holding caller reconciles again from disk in the same pass
// before releasing the lease (repository-reachability.md, amendment 086).
func (Locations) ReleaseMaintenance(lid id.ID) db.Write[storage.Location] {
	return func(tx db.Tx) (storage.Location, error) {
		l, found, err := locByID(tx, lid)
		if err != nil {
			return storage.Location{}, err
		}
		if !found {
			// (none) x crash-restart: `-> (none)`, no row and nothing written.
			return storage.Location{}, noLocation(storage.LocationStatusOnCrashRestart)
		}
		if l.Status != storage.LocationStatusMaintenance {
			return l, nil
		}
		if err := storage.Take(storage.LocationStatusTable, l.Status, storage.LocationStatusOnCrashRestart, storage.LocationStatusActive); err != nil {
			return storage.Location{}, locationRefusal(err)
		}
		if err := setStatus(tx, lid, storage.LocationStatusActive); err != nil {
			return storage.Location{}, err
		}
		l, _, err = locByID(tx, lid)
		return l, err
	}
}

// Observation is what a reconcile pass found on disk for one Location.
type Observation uint8

// The three observations.
const (
	ObservedHealthy   Observation = iota // directory present, marker loadable and matching
	ObservedAbsent                       // path missing or not a directory
	ObservedBadMarker                    // marker unreadable or another identity
)

// Reconciled is the result of one Location's reconcile write.
type Reconciled struct {
	Location storage.Location
	// Skipped is a Location in maintenance the pass did not own.
	Skipped bool
}

// Reconcile writes what a pass observed (`reconcile-healthy`, `-absent`,
// `-bad-marker`); a healthy pass refreshes the name from the marker. A
// Location in maintenance is skipped (`refused(skipped)`) unless the caller
// holds its lease and no running journal names it (released), when the flag
// is cleared to `active`; the lease-holding caller reconciles again from disk in
// the same pass before releasing (repository-reachability.md, amendment 086).
func (Locations) Reconcile(lid id.ID, observed Observation, markerName string, released bool) db.Write[Reconciled] {
	return func(tx db.Tx) (Reconciled, error) {
		var ev storage.LocationStatusEvent
		var to storage.LocationStatus
		switch observed {
		case ObservedHealthy:
			ev, to = storage.LocationStatusOnReconcileHealthy, storage.LocationStatusActive
		case ObservedAbsent:
			ev, to = storage.LocationStatusOnReconcileAbsent, storage.LocationStatusOffline
		case ObservedBadMarker:
			ev, to = storage.LocationStatusOnReconcileBadMarker, storage.LocationStatusError
		default:
			return Reconciled{}, fmt.Errorf("store: observation %d", observed)
		}
		l, found, err := locByID(tx, lid)
		if err != nil {
			return Reconciled{}, err
		}
		if !found {
			return Reconciled{}, noLocation(ev)
		}
		if l.Status == storage.LocationStatusMaintenance {
			if !released {
				// The cell is `-> active ; refused(skipped)`: a pass that does
				// not own the flag skips the row.
				if _, refusal := storage.LocationStatusTable.Step(l.Status, ev); refusal == nil {
					return Reconciled{}, fmt.Errorf("store: reconcile of a maintenance Location has no skip outcome")
				}
				return Reconciled{Location: l, Skipped: true}, nil
			}
			to = storage.LocationStatusActive
		}
		if err := storage.Take(storage.LocationStatusTable, l.Status, ev, to); err != nil {
			return Reconciled{}, locationRefusal(err)
		}
		name := l.Name
		if observed == ObservedHealthy && l.Status != storage.LocationStatusMaintenance && markerName != "" {
			name = markerName
		}
		if name != l.Name || to != l.Status {
			if err := reconcileLocation(tx, reconcileLocationParams{
				StorageLocationID: lid.String(), Name: name, Status: string(to), UpdatedAt: now(tx),
			}); err != nil {
				return Reconciled{}, err
			}
		}
		l, _, err = locByID(tx, lid)
		return Reconciled{Location: l}, err
	}
}

// SetMountFingerprint records the mount fingerprint of a Location.
func (Locations) SetMountFingerprint(lid id.ID, fingerprint string) db.Write[storage.Location] {
	return func(tx db.Tx) (storage.Location, error) {
		res, err := setMountFingerprint(tx, setMountFingerprintParams{StorageLocationID: lid.String(), MountFingerprint: fingerprint, UpdatedAt: now(tx)})
		if err != nil {
			return storage.Location{}, err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return storage.Location{}, storage.ErrStorageLocationNotFound
		}
		l, _, err := locByID(tx, lid)
		return l, err
	}
}

// Delete removes an external Location with no Repository (`delete`): the
// default is not removable, a Location in maintenance is busy, and one with a
// child is in use.
func (Locations) Delete(lid id.ID) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		l, found, err := locByID(tx, lid)
		if err != nil {
			return struct{}{}, err
		}
		if !found {
			if err := noLocationKind(storage.LocationKindOnDelete); err != nil {
				return struct{}{}, err
			}
			return struct{}{}, noLocation(storage.LocationStatusOnDelete)
		}
		if err := storage.TakeDelete(storage.LocationKindTable, l.Kind, storage.LocationKindOnDelete); err != nil {
			return struct{}{}, storage.ErrStorageLocationNotRemovable
		}
		if err := storage.TakeDelete(storage.LocationStatusTable, l.Status, storage.LocationStatusOnDelete); err != nil {
			return struct{}{}, storage.ErrRepositoryBusy
		}
		if n, err := children(tx, lid); err != nil {
			return struct{}{}, err
		} else if n > 0 {
			return struct{}{}, storage.ErrStorageLocationInUse
		}
		return struct{}{}, deleteLocation(tx, deleteLocationParams{StorageLocationID: lid.String()})
	}
}

// ReplaceUnusedDefault deletes the registered default Location while nothing
// uses it and registers a new one as the default in the same transaction
// (`replace-unused-default`): two instances, two steps (amendment 504):
// `default` x replace-unused-default deletes the old row, then `(none)` x
// replace-unused-default inserts the fresh one. An old id that names no row
// is `(none)` x delete of storage-location-status, refused. After the kind and status tables, the write reads
// FreshFacts in its own transaction and returns storage.DecideFreshDefault's
// refusal as it is: a Primary under any Location, a Repository under the old
// default, or a pending command on it (DESIGN 8.2 step 4, amendment 455).
func (Locations) ReplaceUnusedDefault(old id.ID, fresh NewLocation) db.Write[storage.Location] {
	return func(tx db.Tx) (storage.Location, error) {
		l, found, err := locByID(tx, old)
		if err != nil {
			return storage.Location{}, err
		}
		if !found {
			return storage.Location{}, noLocation(storage.LocationStatusOnDelete)
		}
		if err := storage.TakeDelete(storage.LocationKindTable, l.Kind, storage.LocationKindOnReplaceUnusedDefault); err != nil {
			return storage.Location{}, err
		}
		if err := storage.TakeDelete(storage.LocationStatusTable, l.Status, storage.LocationStatusOnDelete); err != nil {
			return storage.Location{}, storage.ErrRepositoryBusy
		}
		facts, err := freshFacts(tx, old)
		if err != nil {
			return storage.Location{}, err
		}
		if err := storage.DecideFreshDefault(facts); err != nil {
			return storage.Location{}, err
		}
		if err := deleteLocation(tx, deleteLocationParams{StorageLocationID: old.String()}); err != nil {
			return storage.Location{}, err
		}
		// TODO(port): a fresh path another row holds is `(none)` x
		// replace-unused-default's refusal, ErrStorageLocationExists
		// (amendment 505): the transaction writes nothing, the unused
		// default's delete above included, so the old default is kept. The
		// old code answered an internal error after deleting the unused
		// default outside a transaction: its upsert conflicts on the id only
		// (ON CONFLICT (storage_location_id)), so `UNIQUE(path)` failed
		// (server/internal/storage/storage_locations.go:376-383,982). The path is read after the
		// delete, so a fresh path equal to the old default's own is not held.
		var refuse error
		if _, taken, err := byPath(tx, fresh.Path); err != nil {
			return storage.Location{}, err
		} else if taken {
			refuse = storage.ErrStorageLocationExists
		}
		return registerLocation(tx, fresh, storage.LocationKindOnReplaceUnusedDefault, refuse)
	}
}

func setStatus(tx db.Tx, lid id.ID, status storage.LocationStatus) error {
	return setLocationStatus(tx, setLocationStatusParams{StorageLocationID: lid.String(), Status: string(status), UpdatedAt: now(tx)})
}

// noLocation is the answer for a Location id that names no row: the `(none)`
// x ev cell of storage-location-status. A refusal is ErrStorageLocationNotFound
// joined with it; nil is a `-> (none)` cell, no row and nothing written
// (DESIGN 5.3, amendments 443, 504).
func noLocation(ev storage.LocationStatusEvent) error {
	return storage.StepAbsent(storage.LocationStatusTable, storage.LocationStatusNone, ev, storage.ErrStorageLocationNotFound)
}

// noLocationKind is noLocation of storage-location-kind.
func noLocationKind(ev storage.LocationKindEvent) error {
	return storage.StepAbsent(storage.LocationKindTable, storage.LocationKindNone, ev, storage.ErrStorageLocationNotFound)
}

// locationRefusal maps a table refusal of a Location's machines to the
// refusal the old statements answered; other errors pass through.
func locationRefusal(err error) error {
	if storage.Refused(err) {
		return fmt.Errorf("%w: %w", storage.ErrRepositoryBusy, err)
	}
	return err
}
