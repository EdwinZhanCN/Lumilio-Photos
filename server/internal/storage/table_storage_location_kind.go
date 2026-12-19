package storage

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine storage-location-kind (DESIGN 5.3): the cells of
// migration/design/machines/storage-location-kind.md, checked cell by cell by tabletest.Conform.

// LocationKind is a state of storage-location-kind; its text is the row label of the machine file.
type LocationKind string

// LocationKindEvent is an event of storage-location-kind; its text is the column of the machine file.
type LocationKindEvent string

// States of storage-location-kind.
const (
	LocationKindNone     LocationKind = "(none)"
	LocationKindDefault  LocationKind = "default"
	LocationKindExternal LocationKind = "external"
)

// Events of storage-location-kind.
const (
	LocationKindOnEnsureDefault        LocationKindEvent = "ensure-default"
	LocationKindOnAddExternal          LocationKindEvent = "add-external"
	LocationKindOnSwitchDefault        LocationKindEvent = "switch-default"
	LocationKindOnReplaceUnusedDefault LocationKindEvent = "replace-unused-default"
	LocationKindOnReconnectExternal    LocationKindEvent = "reconnect-external"
	LocationKindOnDelete               LocationKindEvent = "delete"
	LocationKindOnCrashRestart         LocationKindEvent = "crash-restart"
	LocationKindOnTimeout              LocationKindEvent = "timeout"
)

var locationKindTableStates = []LocationKind{LocationKindNone, LocationKindDefault, LocationKindExternal}
var locationKindTableEvents = []LocationKindEvent{LocationKindOnEnsureDefault, LocationKindOnAddExternal, LocationKindOnSwitchDefault, LocationKindOnReplaceUnusedDefault, LocationKindOnReconnectExternal, LocationKindOnDelete, LocationKindOnCrashRestart, LocationKindOnTimeout}

// The refusals of add-external, in the old add's order (amendment 534;
// storage_locations.go:525-527, :537-539, :949-961).
const (
	locationHeldRefusal     = "ErrStorageLocationInvalid: another row holds the path, \"database and .lumilioroot identities differ\", SL:525-527"
	locationOverlapRefusal  = "ErrStorageLocationOverlap: the path overlaps a registered Location, SL:537-539"
	locationIdentityRefusal = "StorageLocationConflictError: the row is registered at another path, actions relocate or none when its registered path still carries the marker, SL:949-961"
)

// LocationKindTable is migration/design/machines/storage-location-kind.md.
var LocationKindTable = table.New("storage-location-kind", locationKindTableStates, locationKindTableEvents,
	// (none)
	table.Go(LocationKindNone, LocationKindOnEnsureDefault, LocationKindDefault).OrRefuse("ErrStorageLocationExists: another row holds the configured path"),
	table.Go(LocationKindNone, LocationKindOnAddExternal, LocationKindExternal).OrRefuse(locationHeldRefusal+" ; "+locationOverlapRefusal),
	table.Refuse[LocationKind, LocationKindEvent](LocationKindNone, LocationKindOnSwitchDefault, "ErrStorageLocationNotFound"),
	table.Go(LocationKindNone, LocationKindOnReplaceUnusedDefault, LocationKindDefault).OrRefuse("ErrStorageLocationExists: another row holds the fresh path"),
	table.Refuse[LocationKind, LocationKindEvent](LocationKindNone, LocationKindOnReconnectExternal, "ErrStorageLocationNotFound"),
	table.Refuse[LocationKind, LocationKindEvent](LocationKindNone, LocationKindOnDelete, "ErrStorageLocationNotFound"),
	table.Go(LocationKindNone, LocationKindOnCrashRestart, LocationKindNone),
	table.Go(LocationKindNone, LocationKindOnTimeout, LocationKindNone),
	// default
	table.Go(LocationKindDefault, LocationKindOnEnsureDefault, LocationKindDefault),
	table.Go(LocationKindDefault, LocationKindOnAddExternal, LocationKindDefault).OrRefuse(locationHeldRefusal+" ; "+locationOverlapRefusal+" ; "+locationIdentityRefusal),
	table.Go(LocationKindDefault, LocationKindOnSwitchDefault, LocationKindDefault),
	table.Delete[LocationKind, LocationKindEvent](LocationKindDefault, LocationKindOnReplaceUnusedDefault).OrRefuse("refused"),
	table.Refuse[LocationKind, LocationKindEvent](LocationKindDefault, LocationKindOnReconnectExternal, "ErrStorageLocationNotRemovable unless allowDefault"),
	table.Refuse[LocationKind, LocationKindEvent](LocationKindDefault, LocationKindOnDelete, "ErrStorageLocationNotRemovable"),
	table.Go(LocationKindDefault, LocationKindOnCrashRestart, LocationKindDefault),
	table.Go(LocationKindDefault, LocationKindOnTimeout, LocationKindDefault),
	// external
	table.Refuse[LocationKind, LocationKindEvent](LocationKindExternal, LocationKindOnEnsureDefault, "not-applicable"),
	table.Go(LocationKindExternal, LocationKindOnAddExternal, LocationKindExternal).OrRefuse(locationHeldRefusal+" ; "+locationOverlapRefusal+" ; "+locationIdentityRefusal),
	table.Refuse[LocationKind, LocationKindEvent](LocationKindExternal, LocationKindOnSwitchDefault, "ErrStorageLocationNotRemovable"),
	table.Refuse[LocationKind, LocationKindEvent](LocationKindExternal, LocationKindOnReplaceUnusedDefault, "not-applicable"),
	table.Go(LocationKindExternal, LocationKindOnReconnectExternal, LocationKindExternal),
	table.Delete[LocationKind, LocationKindEvent](LocationKindExternal, LocationKindOnDelete).OrRefuse("refused"),
	table.Go(LocationKindExternal, LocationKindOnCrashRestart, LocationKindExternal),
	table.Go(LocationKindExternal, LocationKindOnTimeout, LocationKindExternal),
)
