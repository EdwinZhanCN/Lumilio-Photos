package setup

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine setup-primary-state (DESIGN 5.3): the cells of
// migration/design/machines/setup-primary-state.md, checked cell by cell by tabletest.Conform.

// PrimaryState is a state of setup-primary-state; its text is the row label of the machine file.
type PrimaryState string

// PrimaryEvent is an event of setup-primary-state; its text is the column of the machine file.
type PrimaryEvent string

// States of setup-primary-state.
const (
	PrimaryCreatable         PrimaryState = "creatable"
	PrimaryAdoptable         PrimaryState = "adoptable"
	PrimaryLayoutRepairable  PrimaryState = "layout_repairable"
	PrimaryRegistered        PrimaryState = "registered"
	PrimaryNonemptyUnmarked  PrimaryState = "nonempty_unmarked"
	PrimaryMarkerInvalid     PrimaryState = "marker_invalid"
	PrimaryMarkerUnsupported PrimaryState = "marker_unsupported"
	PrimaryUnavailable       PrimaryState = "unavailable"
)

// Events of setup-primary-state.
const (
	PrimaryOnMarkerWritten   PrimaryEvent = "marker-written"
	PrimaryOnMarkerCorrupted PrimaryEvent = "marker-corrupted"
	PrimaryOnMarkerNewer     PrimaryEvent = "marker-newer"
	PrimaryOnFilesAdded      PrimaryEvent = "files-added"
	PrimaryOnLayoutRemoved   PrimaryEvent = "layout-removed"
	PrimaryOnLayoutRestored  PrimaryEvent = "layout-restored"
	PrimaryOnRegistered      PrimaryEvent = "registered"
	PrimaryOnAccessLost      PrimaryEvent = "access-lost"
)

var primaryTableStates = []PrimaryState{PrimaryCreatable, PrimaryAdoptable, PrimaryLayoutRepairable, PrimaryRegistered, PrimaryNonemptyUnmarked, PrimaryMarkerInvalid, PrimaryMarkerUnsupported, PrimaryUnavailable}
var primaryTableEvents = []PrimaryEvent{PrimaryOnMarkerWritten, PrimaryOnMarkerCorrupted, PrimaryOnMarkerNewer, PrimaryOnFilesAdded, PrimaryOnLayoutRemoved, PrimaryOnLayoutRestored, PrimaryOnRegistered, PrimaryOnAccessLost}

// PrimaryTable is migration/design/machines/setup-primary-state.md.
var PrimaryTable = table.New("setup-primary-state", primaryTableStates, primaryTableEvents,
	// creatable
	table.Go(PrimaryCreatable, PrimaryOnMarkerWritten, PrimaryAdoptable, PrimaryLayoutRepairable, PrimaryRegistered),
	table.Go(PrimaryCreatable, PrimaryOnMarkerCorrupted, PrimaryMarkerInvalid),
	table.Go(PrimaryCreatable, PrimaryOnMarkerNewer, PrimaryMarkerUnsupported),
	table.Go(PrimaryCreatable, PrimaryOnFilesAdded, PrimaryNonemptyUnmarked),
	table.Go(PrimaryCreatable, PrimaryOnLayoutRemoved, PrimaryCreatable),
	table.Refuse[PrimaryState, PrimaryEvent](PrimaryCreatable, PrimaryOnLayoutRestored, "not-applicable"),
	table.Go(PrimaryCreatable, PrimaryOnRegistered, PrimaryRegistered),
	table.Go(PrimaryCreatable, PrimaryOnAccessLost, PrimaryUnavailable),
	// adoptable
	table.Go(PrimaryAdoptable, PrimaryOnMarkerWritten, PrimaryAdoptable),
	table.Go(PrimaryAdoptable, PrimaryOnMarkerCorrupted, PrimaryMarkerInvalid),
	table.Go(PrimaryAdoptable, PrimaryOnMarkerNewer, PrimaryMarkerUnsupported),
	table.Go(PrimaryAdoptable, PrimaryOnFilesAdded, PrimaryAdoptable),
	table.Go(PrimaryAdoptable, PrimaryOnLayoutRemoved, PrimaryLayoutRepairable),
	table.Refuse[PrimaryState, PrimaryEvent](PrimaryAdoptable, PrimaryOnLayoutRestored, "not-applicable"),
	table.Go(PrimaryAdoptable, PrimaryOnRegistered, PrimaryRegistered),
	table.Go(PrimaryAdoptable, PrimaryOnAccessLost, PrimaryUnavailable),
	// layout_repairable
	table.Go(PrimaryLayoutRepairable, PrimaryOnMarkerWritten, PrimaryLayoutRepairable),
	table.Go(PrimaryLayoutRepairable, PrimaryOnMarkerCorrupted, PrimaryMarkerInvalid),
	table.Go(PrimaryLayoutRepairable, PrimaryOnMarkerNewer, PrimaryMarkerUnsupported),
	table.Go(PrimaryLayoutRepairable, PrimaryOnFilesAdded, PrimaryLayoutRepairable),
	table.Go(PrimaryLayoutRepairable, PrimaryOnLayoutRemoved, PrimaryLayoutRepairable),
	table.Go(PrimaryLayoutRepairable, PrimaryOnLayoutRestored, PrimaryAdoptable),
	table.Go(PrimaryLayoutRepairable, PrimaryOnRegistered, PrimaryRegistered),
	table.Go(PrimaryLayoutRepairable, PrimaryOnAccessLost, PrimaryUnavailable),
	// registered
	table.Go(PrimaryRegistered, PrimaryOnMarkerWritten, PrimaryRegistered),
	table.Go(PrimaryRegistered, PrimaryOnMarkerCorrupted, PrimaryMarkerInvalid),
	table.Go(PrimaryRegistered, PrimaryOnMarkerNewer, PrimaryMarkerUnsupported),
	table.Go(PrimaryRegistered, PrimaryOnFilesAdded, PrimaryRegistered),
	table.Go(PrimaryRegistered, PrimaryOnLayoutRemoved, PrimaryRegistered),
	table.Go(PrimaryRegistered, PrimaryOnLayoutRestored, PrimaryRegistered),
	table.Refuse[PrimaryState, PrimaryEvent](PrimaryRegistered, PrimaryOnRegistered, "not-applicable"),
	table.Go(PrimaryRegistered, PrimaryOnAccessLost, PrimaryUnavailable),
	// nonempty_unmarked
	table.Go(PrimaryNonemptyUnmarked, PrimaryOnMarkerWritten, PrimaryAdoptable, PrimaryLayoutRepairable, PrimaryRegistered),
	table.Go(PrimaryNonemptyUnmarked, PrimaryOnMarkerCorrupted, PrimaryMarkerInvalid),
	table.Go(PrimaryNonemptyUnmarked, PrimaryOnMarkerNewer, PrimaryMarkerUnsupported),
	table.Go(PrimaryNonemptyUnmarked, PrimaryOnFilesAdded, PrimaryNonemptyUnmarked),
	table.Go(PrimaryNonemptyUnmarked, PrimaryOnLayoutRemoved, PrimaryNonemptyUnmarked),
	table.Refuse[PrimaryState, PrimaryEvent](PrimaryNonemptyUnmarked, PrimaryOnLayoutRestored, "not-applicable"),
	table.Refuse[PrimaryState, PrimaryEvent](PrimaryNonemptyUnmarked, PrimaryOnRegistered, "not-applicable"),
	table.Go(PrimaryNonemptyUnmarked, PrimaryOnAccessLost, PrimaryUnavailable),
	// marker_invalid
	table.Go(PrimaryMarkerInvalid, PrimaryOnMarkerWritten, PrimaryAdoptable, PrimaryLayoutRepairable, PrimaryRegistered),
	table.Go(PrimaryMarkerInvalid, PrimaryOnMarkerCorrupted, PrimaryMarkerInvalid),
	table.Go(PrimaryMarkerInvalid, PrimaryOnMarkerNewer, PrimaryMarkerUnsupported),
	table.Go(PrimaryMarkerInvalid, PrimaryOnFilesAdded, PrimaryMarkerInvalid),
	table.Go(PrimaryMarkerInvalid, PrimaryOnLayoutRemoved, PrimaryMarkerInvalid),
	table.Refuse[PrimaryState, PrimaryEvent](PrimaryMarkerInvalid, PrimaryOnLayoutRestored, "not-applicable"),
	table.Refuse[PrimaryState, PrimaryEvent](PrimaryMarkerInvalid, PrimaryOnRegistered, "not-applicable"),
	table.Go(PrimaryMarkerInvalid, PrimaryOnAccessLost, PrimaryUnavailable),
	// marker_unsupported
	table.Go(PrimaryMarkerUnsupported, PrimaryOnMarkerWritten, PrimaryAdoptable, PrimaryLayoutRepairable),
	table.Go(PrimaryMarkerUnsupported, PrimaryOnMarkerCorrupted, PrimaryMarkerInvalid),
	table.Go(PrimaryMarkerUnsupported, PrimaryOnMarkerNewer, PrimaryMarkerUnsupported),
	table.Go(PrimaryMarkerUnsupported, PrimaryOnFilesAdded, PrimaryMarkerUnsupported),
	table.Go(PrimaryMarkerUnsupported, PrimaryOnLayoutRemoved, PrimaryMarkerUnsupported),
	table.Refuse[PrimaryState, PrimaryEvent](PrimaryMarkerUnsupported, PrimaryOnLayoutRestored, "not-applicable"),
	table.Refuse[PrimaryState, PrimaryEvent](PrimaryMarkerUnsupported, PrimaryOnRegistered, "not-applicable"),
	table.Go(PrimaryMarkerUnsupported, PrimaryOnAccessLost, PrimaryUnavailable),
	// unavailable
	table.Recompute[PrimaryState, PrimaryEvent](PrimaryUnavailable, PrimaryOnMarkerWritten),
	table.Recompute[PrimaryState, PrimaryEvent](PrimaryUnavailable, PrimaryOnMarkerCorrupted),
	table.Recompute[PrimaryState, PrimaryEvent](PrimaryUnavailable, PrimaryOnMarkerNewer),
	table.Recompute[PrimaryState, PrimaryEvent](PrimaryUnavailable, PrimaryOnFilesAdded),
	table.Go(PrimaryUnavailable, PrimaryOnLayoutRemoved, PrimaryUnavailable),
	table.Refuse[PrimaryState, PrimaryEvent](PrimaryUnavailable, PrimaryOnLayoutRestored, "not-applicable"),
	table.Refuse[PrimaryState, PrimaryEvent](PrimaryUnavailable, PrimaryOnRegistered, "not-applicable"),
	table.Go(PrimaryUnavailable, PrimaryOnAccessLost, PrimaryUnavailable),
)
