package storage

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine default-storage-state (DESIGN 5.3): the cells of
// migration/design/machines/default-storage-state.md, checked cell by cell by tabletest.Conform.

// DefaultStorageState is a state of default-storage-state; its text is the row label of the machine file.
type DefaultStorageState string

// DefaultStorageEvent is an event of default-storage-state; its text is the column of the machine file.
type DefaultStorageEvent string

// States of default-storage-state.
const (
	DefaultStorageReady             DefaultStorageState = "ready"
	DefaultStorageOffline           DefaultStorageState = "offline"
	DefaultStoragePathChanged       DefaultStorageState = "path_changed"
	DefaultStorageMarkerMissing     DefaultStorageState = "marker_missing"
	DefaultStorageMarkerInvalid     DefaultStorageState = "marker_invalid"
	DefaultStorageMarkerUnsupported DefaultStorageState = "marker_unsupported"
	DefaultStorageIdentityMismatch  DefaultStorageState = "identity_mismatch"
	DefaultStorageRepositoryMarker  DefaultStorageState = "repository_marker"
	DefaultStorageUnregistered      DefaultStorageState = "unregistered"
	DefaultStorageUnavailable       DefaultStorageState = "unavailable"
)

// Events of default-storage-state.
const (
	DefaultStorageOnPathAbsent              DefaultStorageEvent = "path-absent"
	DefaultStorageOnPathPresent             DefaultStorageEvent = "path-present"
	DefaultStorageOnAccessDenied            DefaultStorageEvent = "access-denied"
	DefaultStorageOnMarkerValidMatching     DefaultStorageEvent = "marker-valid-matching"
	DefaultStorageOnMarkerValidOtherId      DefaultStorageEvent = "marker-valid-other-id"
	DefaultStorageOnRepositoryMarkerPresent DefaultStorageEvent = "repository-marker-present"
	DefaultStorageOnMarkerRemoved           DefaultStorageEvent = "marker-removed"
	DefaultStorageOnMarkerCorrupt           DefaultStorageEvent = "marker-corrupt"
	DefaultStorageOnConfiguredPathChanges   DefaultStorageEvent = "configured-path-changes"
	DefaultStorageOnRowRegistered           DefaultStorageEvent = "row-registered"
)

var defaultStorageTableStates = []DefaultStorageState{DefaultStorageReady, DefaultStorageOffline, DefaultStoragePathChanged, DefaultStorageMarkerMissing, DefaultStorageMarkerInvalid, DefaultStorageMarkerUnsupported, DefaultStorageIdentityMismatch, DefaultStorageRepositoryMarker, DefaultStorageUnregistered, DefaultStorageUnavailable}
var defaultStorageTableEvents = []DefaultStorageEvent{DefaultStorageOnPathAbsent, DefaultStorageOnPathPresent, DefaultStorageOnAccessDenied, DefaultStorageOnMarkerValidMatching, DefaultStorageOnMarkerValidOtherId, DefaultStorageOnRepositoryMarkerPresent, DefaultStorageOnMarkerRemoved, DefaultStorageOnMarkerCorrupt, DefaultStorageOnConfiguredPathChanges, DefaultStorageOnRowRegistered}

// DefaultStorageTable is migration/design/machines/default-storage-state.md.
var DefaultStorageTable = table.New("default-storage-state", defaultStorageTableStates, defaultStorageTableEvents,
	// ready
	table.Go(DefaultStorageReady, DefaultStorageOnPathAbsent, DefaultStorageOffline),
	table.Go(DefaultStorageReady, DefaultStorageOnPathPresent, DefaultStorageReady),
	table.Go(DefaultStorageReady, DefaultStorageOnAccessDenied, DefaultStorageUnavailable),
	table.Go(DefaultStorageReady, DefaultStorageOnMarkerValidMatching, DefaultStorageReady),
	table.Go(DefaultStorageReady, DefaultStorageOnMarkerValidOtherId, DefaultStorageIdentityMismatch),
	table.Go(DefaultStorageReady, DefaultStorageOnRepositoryMarkerPresent, DefaultStorageRepositoryMarker),
	table.Go(DefaultStorageReady, DefaultStorageOnMarkerRemoved, DefaultStorageMarkerMissing),
	table.Go(DefaultStorageReady, DefaultStorageOnMarkerCorrupt, DefaultStorageMarkerInvalid, DefaultStorageMarkerUnsupported),
	table.Go(DefaultStorageReady, DefaultStorageOnConfiguredPathChanges, DefaultStoragePathChanged, DefaultStorageOffline, DefaultStorageUnavailable),
	table.Refuse[DefaultStorageState, DefaultStorageEvent](DefaultStorageReady, DefaultStorageOnRowRegistered, "not-applicable"),
	// offline
	table.Go(DefaultStorageOffline, DefaultStorageOnPathAbsent, DefaultStorageOffline),
	table.Recompute[DefaultStorageState, DefaultStorageEvent](DefaultStorageOffline, DefaultStorageOnPathPresent),
	table.Go(DefaultStorageOffline, DefaultStorageOnAccessDenied, DefaultStorageUnavailable),
	table.Go(DefaultStorageOffline, DefaultStorageOnMarkerValidMatching, DefaultStorageReady),
	table.Go(DefaultStorageOffline, DefaultStorageOnMarkerValidOtherId, DefaultStorageIdentityMismatch),
	table.Go(DefaultStorageOffline, DefaultStorageOnRepositoryMarkerPresent, DefaultStorageRepositoryMarker),
	table.Go(DefaultStorageOffline, DefaultStorageOnMarkerRemoved, DefaultStorageMarkerMissing),
	table.Go(DefaultStorageOffline, DefaultStorageOnMarkerCorrupt, DefaultStorageMarkerInvalid, DefaultStorageMarkerUnsupported),
	table.Go(DefaultStorageOffline, DefaultStorageOnConfiguredPathChanges, DefaultStoragePathChanged, DefaultStorageOffline, DefaultStorageUnavailable),
	table.Refuse[DefaultStorageState, DefaultStorageEvent](DefaultStorageOffline, DefaultStorageOnRowRegistered, "not-applicable"),
	// path_changed
	table.Go(DefaultStoragePathChanged, DefaultStorageOnPathAbsent, DefaultStorageOffline),
	table.Go(DefaultStoragePathChanged, DefaultStorageOnPathPresent, DefaultStoragePathChanged),
	table.Go(DefaultStoragePathChanged, DefaultStorageOnAccessDenied, DefaultStorageUnavailable),
	table.Refuse[DefaultStorageState, DefaultStorageEvent](DefaultStoragePathChanged, DefaultStorageOnMarkerValidMatching, "not-applicable"),
	table.Refuse[DefaultStorageState, DefaultStorageEvent](DefaultStoragePathChanged, DefaultStorageOnMarkerValidOtherId, "not-applicable"),
	table.Refuse[DefaultStorageState, DefaultStorageEvent](DefaultStoragePathChanged, DefaultStorageOnRepositoryMarkerPresent, "not-applicable"),
	table.Go(DefaultStoragePathChanged, DefaultStorageOnMarkerRemoved, DefaultStoragePathChanged),
	table.Refuse[DefaultStorageState, DefaultStorageEvent](DefaultStoragePathChanged, DefaultStorageOnMarkerCorrupt, "not-applicable"),
	table.Recompute[DefaultStorageState, DefaultStorageEvent](DefaultStoragePathChanged, DefaultStorageOnConfiguredPathChanges),
	table.Refuse[DefaultStorageState, DefaultStorageEvent](DefaultStoragePathChanged, DefaultStorageOnRowRegistered, "not-applicable"),
	// marker_missing
	table.Go(DefaultStorageMarkerMissing, DefaultStorageOnPathAbsent, DefaultStorageOffline),
	table.Go(DefaultStorageMarkerMissing, DefaultStorageOnPathPresent, DefaultStorageMarkerMissing),
	table.Go(DefaultStorageMarkerMissing, DefaultStorageOnAccessDenied, DefaultStorageUnavailable),
	table.Go(DefaultStorageMarkerMissing, DefaultStorageOnMarkerValidMatching, DefaultStorageReady),
	table.Go(DefaultStorageMarkerMissing, DefaultStorageOnMarkerValidOtherId, DefaultStorageIdentityMismatch),
	table.Go(DefaultStorageMarkerMissing, DefaultStorageOnRepositoryMarkerPresent, DefaultStorageRepositoryMarker),
	table.Go(DefaultStorageMarkerMissing, DefaultStorageOnMarkerRemoved, DefaultStorageMarkerMissing),
	table.Go(DefaultStorageMarkerMissing, DefaultStorageOnMarkerCorrupt, DefaultStorageMarkerInvalid, DefaultStorageMarkerUnsupported),
	table.Go(DefaultStorageMarkerMissing, DefaultStorageOnConfiguredPathChanges, DefaultStoragePathChanged, DefaultStorageOffline, DefaultStorageUnavailable),
	table.Refuse[DefaultStorageState, DefaultStorageEvent](DefaultStorageMarkerMissing, DefaultStorageOnRowRegistered, "not-applicable"),
	// marker_invalid
	table.Go(DefaultStorageMarkerInvalid, DefaultStorageOnPathAbsent, DefaultStorageOffline),
	table.Go(DefaultStorageMarkerInvalid, DefaultStorageOnPathPresent, DefaultStorageMarkerInvalid),
	table.Go(DefaultStorageMarkerInvalid, DefaultStorageOnAccessDenied, DefaultStorageUnavailable),
	table.Go(DefaultStorageMarkerInvalid, DefaultStorageOnMarkerValidMatching, DefaultStorageReady),
	table.Go(DefaultStorageMarkerInvalid, DefaultStorageOnMarkerValidOtherId, DefaultStorageIdentityMismatch),
	table.Go(DefaultStorageMarkerInvalid, DefaultStorageOnRepositoryMarkerPresent, DefaultStorageRepositoryMarker),
	table.Go(DefaultStorageMarkerInvalid, DefaultStorageOnMarkerRemoved, DefaultStorageMarkerMissing),
	table.Go(DefaultStorageMarkerInvalid, DefaultStorageOnMarkerCorrupt, DefaultStorageMarkerInvalid, DefaultStorageMarkerUnsupported),
	table.Go(DefaultStorageMarkerInvalid, DefaultStorageOnConfiguredPathChanges, DefaultStoragePathChanged),
	table.Refuse[DefaultStorageState, DefaultStorageEvent](DefaultStorageMarkerInvalid, DefaultStorageOnRowRegistered, "not-applicable"),
	// marker_unsupported
	table.Go(DefaultStorageMarkerUnsupported, DefaultStorageOnPathAbsent, DefaultStorageOffline),
	table.Go(DefaultStorageMarkerUnsupported, DefaultStorageOnPathPresent, DefaultStorageMarkerUnsupported),
	table.Go(DefaultStorageMarkerUnsupported, DefaultStorageOnAccessDenied, DefaultStorageUnavailable),
	table.Go(DefaultStorageMarkerUnsupported, DefaultStorageOnMarkerValidMatching, DefaultStorageReady),
	table.Go(DefaultStorageMarkerUnsupported, DefaultStorageOnMarkerValidOtherId, DefaultStorageIdentityMismatch),
	table.Go(DefaultStorageMarkerUnsupported, DefaultStorageOnRepositoryMarkerPresent, DefaultStorageRepositoryMarker),
	table.Go(DefaultStorageMarkerUnsupported, DefaultStorageOnMarkerRemoved, DefaultStorageMarkerMissing),
	table.Go(DefaultStorageMarkerUnsupported, DefaultStorageOnMarkerCorrupt, DefaultStorageMarkerInvalid, DefaultStorageMarkerUnsupported),
	table.Go(DefaultStorageMarkerUnsupported, DefaultStorageOnConfiguredPathChanges, DefaultStoragePathChanged),
	table.Refuse[DefaultStorageState, DefaultStorageEvent](DefaultStorageMarkerUnsupported, DefaultStorageOnRowRegistered, "not-applicable"),
	// identity_mismatch
	table.Go(DefaultStorageIdentityMismatch, DefaultStorageOnPathAbsent, DefaultStorageOffline),
	table.Go(DefaultStorageIdentityMismatch, DefaultStorageOnPathPresent, DefaultStorageIdentityMismatch),
	table.Go(DefaultStorageIdentityMismatch, DefaultStorageOnAccessDenied, DefaultStorageUnavailable),
	table.Go(DefaultStorageIdentityMismatch, DefaultStorageOnMarkerValidMatching, DefaultStorageReady),
	table.Go(DefaultStorageIdentityMismatch, DefaultStorageOnMarkerValidOtherId, DefaultStorageIdentityMismatch),
	table.Go(DefaultStorageIdentityMismatch, DefaultStorageOnRepositoryMarkerPresent, DefaultStorageRepositoryMarker),
	table.Go(DefaultStorageIdentityMismatch, DefaultStorageOnMarkerRemoved, DefaultStorageMarkerMissing),
	table.Go(DefaultStorageIdentityMismatch, DefaultStorageOnMarkerCorrupt, DefaultStorageMarkerInvalid, DefaultStorageMarkerUnsupported),
	table.Go(DefaultStorageIdentityMismatch, DefaultStorageOnConfiguredPathChanges, DefaultStoragePathChanged, DefaultStorageOffline, DefaultStorageUnavailable),
	table.Refuse[DefaultStorageState, DefaultStorageEvent](DefaultStorageIdentityMismatch, DefaultStorageOnRowRegistered, "not-applicable"),
	// repository_marker
	table.Go(DefaultStorageRepositoryMarker, DefaultStorageOnPathAbsent, DefaultStorageOffline),
	table.Go(DefaultStorageRepositoryMarker, DefaultStorageOnPathPresent, DefaultStorageRepositoryMarker),
	table.Go(DefaultStorageRepositoryMarker, DefaultStorageOnAccessDenied, DefaultStorageUnavailable),
	table.Go(DefaultStorageRepositoryMarker, DefaultStorageOnMarkerValidMatching, DefaultStorageReady, DefaultStorageRepositoryMarker),
	table.Go(DefaultStorageRepositoryMarker, DefaultStorageOnMarkerValidOtherId, DefaultStorageRepositoryMarker),
	table.Go(DefaultStorageRepositoryMarker, DefaultStorageOnRepositoryMarkerPresent, DefaultStorageRepositoryMarker),
	table.Go(DefaultStorageRepositoryMarker, DefaultStorageOnMarkerRemoved, DefaultStorageMarkerMissing),
	table.Go(DefaultStorageRepositoryMarker, DefaultStorageOnMarkerCorrupt, DefaultStorageMarkerInvalid, DefaultStorageMarkerUnsupported),
	table.Go(DefaultStorageRepositoryMarker, DefaultStorageOnConfiguredPathChanges, DefaultStoragePathChanged),
	table.Refuse[DefaultStorageState, DefaultStorageEvent](DefaultStorageRepositoryMarker, DefaultStorageOnRowRegistered, "not-applicable"),
	// unregistered
	table.Go(DefaultStorageUnregistered, DefaultStorageOnPathAbsent, DefaultStorageUnregistered),
	table.Go(DefaultStorageUnregistered, DefaultStorageOnPathPresent, DefaultStorageUnregistered),
	table.Go(DefaultStorageUnregistered, DefaultStorageOnAccessDenied, DefaultStorageUnavailable),
	table.Go(DefaultStorageUnregistered, DefaultStorageOnMarkerValidMatching, DefaultStorageUnregistered),
	table.Go(DefaultStorageUnregistered, DefaultStorageOnMarkerValidOtherId, DefaultStorageUnregistered),
	table.Go(DefaultStorageUnregistered, DefaultStorageOnRepositoryMarkerPresent, DefaultStorageRepositoryMarker),
	table.Go(DefaultStorageUnregistered, DefaultStorageOnMarkerRemoved, DefaultStorageUnregistered),
	table.Go(DefaultStorageUnregistered, DefaultStorageOnMarkerCorrupt, DefaultStorageMarkerInvalid, DefaultStorageMarkerUnsupported),
	table.Go(DefaultStorageUnregistered, DefaultStorageOnConfiguredPathChanges, DefaultStorageUnregistered),
	table.Go(DefaultStorageUnregistered, DefaultStorageOnRowRegistered, DefaultStorageReady),
	// unavailable
	table.Go(DefaultStorageUnavailable, DefaultStorageOnPathAbsent, DefaultStorageOffline, DefaultStorageUnregistered),
	table.Recompute[DefaultStorageState, DefaultStorageEvent](DefaultStorageUnavailable, DefaultStorageOnPathPresent),
	table.Go(DefaultStorageUnavailable, DefaultStorageOnAccessDenied, DefaultStorageUnavailable),
	table.Go(DefaultStorageUnavailable, DefaultStorageOnMarkerValidMatching, DefaultStorageReady),
	table.Go(DefaultStorageUnavailable, DefaultStorageOnMarkerValidOtherId, DefaultStorageIdentityMismatch),
	table.Go(DefaultStorageUnavailable, DefaultStorageOnRepositoryMarkerPresent, DefaultStorageRepositoryMarker),
	table.Go(DefaultStorageUnavailable, DefaultStorageOnMarkerRemoved, DefaultStorageMarkerMissing, DefaultStorageUnregistered),
	table.Go(DefaultStorageUnavailable, DefaultStorageOnMarkerCorrupt, DefaultStorageMarkerInvalid, DefaultStorageMarkerUnsupported),
	table.Recompute[DefaultStorageState, DefaultStorageEvent](DefaultStorageUnavailable, DefaultStorageOnConfiguredPathChanges),
	table.Refuse[DefaultStorageState, DefaultStorageEvent](DefaultStorageUnavailable, DefaultStorageOnRowRegistered, "not-applicable"),
)
