package storage

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine repository-candidate-class (DESIGN 5.3): the cells of
// migration/design/machines/repository-candidate-class.md, checked cell by cell by tabletest.Conform.

// CandidateClass is a state of repository-candidate-class; its text is the row label of the machine file.
type CandidateClass string

// CandidateEvent is an event of repository-candidate-class; its text is the column of the machine file.
type CandidateEvent string

// States of repository-candidate-class.
const (
	CandidateRegisteredRepository CandidateClass = "registered_repository"
	CandidateExistingRepository   CandidateClass = "existing_repository"
	CandidateIdentityError        CandidateClass = "identity_error"
	CandidateMarkerInvalid        CandidateClass = "marker_invalid"
	CandidateEmptyWritable        CandidateClass = "empty_writable"
	CandidateNonemptyUnmarked     CandidateClass = "nonempty_unmarked"
	CandidateUnavailable          CandidateClass = "unavailable"
)

// Events of repository-candidate-class.
const (
	CandidateOnMarkerAppears    CandidateEvent = "marker-appears"
	CandidateOnMarkerRemoved    CandidateEvent = "marker-removed"
	CandidateOnDirectoryFills   CandidateEvent = "directory-fills"
	CandidateOnDirectoryEmpties CandidateEvent = "directory-empties"
	CandidateOnRegister         CandidateEvent = "register"
	CandidateOnUpdateLocation   CandidateEvent = "update-location"
	CandidateOnDetach           CandidateEvent = "detach"
	CandidateOnUnreadable       CandidateEvent = "unreadable"
)

var candidateTableStates = []CandidateClass{CandidateRegisteredRepository, CandidateExistingRepository, CandidateIdentityError, CandidateMarkerInvalid, CandidateEmptyWritable, CandidateNonemptyUnmarked, CandidateUnavailable}
var candidateTableEvents = []CandidateEvent{CandidateOnMarkerAppears, CandidateOnMarkerRemoved, CandidateOnDirectoryFills, CandidateOnDirectoryEmpties, CandidateOnRegister, CandidateOnUpdateLocation, CandidateOnDetach, CandidateOnUnreadable}

// CandidateTable is migration/design/machines/repository-candidate-class.md.
var CandidateTable = table.New("repository-candidate-class", candidateTableStates, candidateTableEvents,
	// registered_repository
	table.Go(CandidateRegisteredRepository, CandidateOnMarkerAppears, CandidateRegisteredRepository),
	table.Go(CandidateRegisteredRepository, CandidateOnMarkerRemoved, CandidateRegisteredRepository),
	table.Go(CandidateRegisteredRepository, CandidateOnDirectoryFills, CandidateRegisteredRepository),
	table.Go(CandidateRegisteredRepository, CandidateOnDirectoryEmpties, CandidateRegisteredRepository),
	table.Refuse[CandidateClass, CandidateEvent](CandidateRegisteredRepository, CandidateOnRegister, "not-applicable"),
	table.Go(CandidateRegisteredRepository, CandidateOnUpdateLocation, CandidateRegisteredRepository),
	table.Go(CandidateRegisteredRepository, CandidateOnDetach, CandidateExistingRepository),
	table.Go(CandidateRegisteredRepository, CandidateOnUnreadable, CandidateRegisteredRepository),
	// existing_repository
	table.Go(CandidateExistingRepository, CandidateOnMarkerAppears, CandidateExistingRepository),
	table.Go(CandidateExistingRepository, CandidateOnMarkerRemoved, CandidateEmptyWritable, CandidateNonemptyUnmarked),
	table.Go(CandidateExistingRepository, CandidateOnDirectoryFills, CandidateExistingRepository),
	table.Go(CandidateExistingRepository, CandidateOnDirectoryEmpties, CandidateExistingRepository),
	table.Go(CandidateExistingRepository, CandidateOnRegister, CandidateRegisteredRepository),
	table.Refuse[CandidateClass, CandidateEvent](CandidateExistingRepository, CandidateOnUpdateLocation, "not-applicable"),
	table.Refuse[CandidateClass, CandidateEvent](CandidateExistingRepository, CandidateOnDetach, "not-applicable"),
	table.Go(CandidateExistingRepository, CandidateOnUnreadable, CandidateUnavailable, CandidateMarkerInvalid),
	// identity_error
	table.Go(CandidateIdentityError, CandidateOnMarkerAppears, CandidateIdentityError),
	table.Go(CandidateIdentityError, CandidateOnMarkerRemoved, CandidateEmptyWritable, CandidateNonemptyUnmarked),
	table.Go(CandidateIdentityError, CandidateOnDirectoryFills, CandidateIdentityError),
	table.Go(CandidateIdentityError, CandidateOnDirectoryEmpties, CandidateIdentityError),
	table.Go(CandidateIdentityError, CandidateOnRegister, CandidateRegisteredRepository),
	table.Go(CandidateIdentityError, CandidateOnUpdateLocation, CandidateRegisteredRepository),
	table.Go(CandidateIdentityError, CandidateOnDetach, CandidateExistingRepository),
	table.Go(CandidateIdentityError, CandidateOnUnreadable, CandidateUnavailable, CandidateMarkerInvalid),
	// marker_invalid
	table.Go(CandidateMarkerInvalid, CandidateOnMarkerAppears, CandidateExistingRepository, CandidateIdentityError, CandidateMarkerInvalid),
	table.Go(CandidateMarkerInvalid, CandidateOnMarkerRemoved, CandidateEmptyWritable, CandidateNonemptyUnmarked),
	table.Go(CandidateMarkerInvalid, CandidateOnDirectoryFills, CandidateMarkerInvalid),
	table.Go(CandidateMarkerInvalid, CandidateOnDirectoryEmpties, CandidateMarkerInvalid),
	table.Refuse[CandidateClass, CandidateEvent](CandidateMarkerInvalid, CandidateOnRegister, "not-applicable"),
	table.Refuse[CandidateClass, CandidateEvent](CandidateMarkerInvalid, CandidateOnUpdateLocation, "not-applicable"),
	table.Refuse[CandidateClass, CandidateEvent](CandidateMarkerInvalid, CandidateOnDetach, "not-applicable"),
	table.Go(CandidateMarkerInvalid, CandidateOnUnreadable, CandidateUnavailable, CandidateMarkerInvalid),
	// empty_writable
	table.Go(CandidateEmptyWritable, CandidateOnMarkerAppears, CandidateExistingRepository, CandidateIdentityError, CandidateMarkerInvalid),
	table.Go(CandidateEmptyWritable, CandidateOnMarkerRemoved, CandidateEmptyWritable),
	table.Go(CandidateEmptyWritable, CandidateOnDirectoryFills, CandidateNonemptyUnmarked),
	table.Go(CandidateEmptyWritable, CandidateOnDirectoryEmpties, CandidateEmptyWritable),
	table.Go(CandidateEmptyWritable, CandidateOnRegister, CandidateRegisteredRepository),
	table.Refuse[CandidateClass, CandidateEvent](CandidateEmptyWritable, CandidateOnUpdateLocation, "not-applicable"),
	table.Refuse[CandidateClass, CandidateEvent](CandidateEmptyWritable, CandidateOnDetach, "not-applicable"),
	table.Go(CandidateEmptyWritable, CandidateOnUnreadable, CandidateUnavailable),
	// nonempty_unmarked
	table.Go(CandidateNonemptyUnmarked, CandidateOnMarkerAppears, CandidateExistingRepository, CandidateIdentityError, CandidateMarkerInvalid),
	table.Go(CandidateNonemptyUnmarked, CandidateOnMarkerRemoved, CandidateNonemptyUnmarked),
	table.Go(CandidateNonemptyUnmarked, CandidateOnDirectoryFills, CandidateNonemptyUnmarked),
	table.Go(CandidateNonemptyUnmarked, CandidateOnDirectoryEmpties, CandidateEmptyWritable, CandidateNonemptyUnmarked),
	table.Refuse[CandidateClass, CandidateEvent](CandidateNonemptyUnmarked, CandidateOnRegister, "not-applicable"),
	table.Refuse[CandidateClass, CandidateEvent](CandidateNonemptyUnmarked, CandidateOnUpdateLocation, "not-applicable"),
	table.Refuse[CandidateClass, CandidateEvent](CandidateNonemptyUnmarked, CandidateOnDetach, "not-applicable"),
	table.Go(CandidateNonemptyUnmarked, CandidateOnUnreadable, CandidateUnavailable),
	// unavailable
	table.Go(CandidateUnavailable, CandidateOnMarkerAppears, CandidateExistingRepository, CandidateIdentityError, CandidateMarkerInvalid),
	table.Go(CandidateUnavailable, CandidateOnMarkerRemoved, CandidateEmptyWritable, CandidateNonemptyUnmarked),
	table.Refuse[CandidateClass, CandidateEvent](CandidateUnavailable, CandidateOnDirectoryFills, "not-applicable"),
	table.Refuse[CandidateClass, CandidateEvent](CandidateUnavailable, CandidateOnDirectoryEmpties, "not-applicable"),
	table.Refuse[CandidateClass, CandidateEvent](CandidateUnavailable, CandidateOnRegister, "not-applicable"),
	table.Refuse[CandidateClass, CandidateEvent](CandidateUnavailable, CandidateOnUpdateLocation, "not-applicable"),
	table.Refuse[CandidateClass, CandidateEvent](CandidateUnavailable, CandidateOnDetach, "not-applicable"),
	table.Go(CandidateUnavailable, CandidateOnUnreadable, CandidateUnavailable),
)
