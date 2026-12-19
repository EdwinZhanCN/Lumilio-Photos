package people

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine person-cluster (DESIGN 5.3): the cells of
// migration/design/machines/person-cluster.md, checked cell by cell by tabletest.Conform.

// PersonState is a state of person-cluster; its text is the row label of the machine file.
type PersonState string

// PersonEvent is an event of person-cluster; its text is the column of the machine file.
type PersonEvent string

// States of person-cluster.
const (
	PersonAbsent          PersonState = "Absent"
	PersonAuto            PersonState = "auto"
	PersonAutoHidden      PersonState = "auto-hidden"
	PersonConfirmed       PersonState = "confirmed"
	PersonConfirmedHidden PersonState = "confirmed-hidden"
)

// Events of person-cluster.
const (
	PerRecognizeCreate PersonEvent = "recognize-create"
	PerRename          PersonEvent = "rename"
	PerHide            PersonEvent = "hide"
	PerUnhide          PersonEvent = "unhide"
	PerSetCover        PersonEvent = "set-cover"
	PerMergeTarget     PersonEvent = "merge-target"
	PerMergeSource     PersonEvent = "merge-source"
	PerEmptied         PersonEvent = "emptied"
	PerRebuildSweep    PersonEvent = "rebuild-sweep"
	PerOwnerDelete     PersonEvent = "owner-delete"
	PerRestart         PersonEvent = "restart"
)

var personTableStates = []PersonState{PersonAbsent, PersonAuto, PersonAutoHidden, PersonConfirmed, PersonConfirmedHidden}
var personTableEvents = []PersonEvent{PerRecognizeCreate, PerRename, PerHide, PerUnhide, PerSetCover, PerMergeTarget, PerMergeSource, PerEmptied, PerRebuildSweep, PerOwnerDelete, PerRestart}

// renameRefusal is the refusal of a live person x rename: the person read
// sees no member face on an active Asset; the row is unchanged (amendment 560).
const renameRefusal = "404: the person read finds no member face on an active Asset, GetPersonByIDScoped, people.sql:123-137, :188"

// mergeTargetRefusal is the two refusals of a live target x merge-target, in
// this order: ErrCrossOwner, then ErrMergeNoSource (amendment 561).
const mergeTargetRefusal = "ErrCrossOwner -> 400: the target and a source have different owners; " +
	"ErrMergeNoSource -> person/merge-into-self, 500: no source is left once repeats and the target are dropped, service.go:777-783, 795-797"

// PersonTable is migration/design/machines/person-cluster.md.
var PersonTable = table.New("person-cluster", personTableStates, personTableEvents,
	// Absent
	table.Go(PersonAbsent, PerRecognizeCreate, PersonAuto),
	table.Refuse[PersonState, PersonEvent](PersonAbsent, PerRename, "sql.ErrNoRows from the handler's scope check -> 404, api/people/people.go:286-288, 595-598"),
	table.Refuse[PersonState, PersonEvent](PersonAbsent, PerHide, "404, service.go:919-921"),
	table.Refuse[PersonState, PersonEvent](PersonAbsent, PerUnhide, "404"),
	table.Refuse[PersonState, PersonEvent](PersonAbsent, PerSetCover, "404, service.go:891-893"),
	table.Refuse[PersonState, PersonEvent](PersonAbsent, PerMergeTarget, "404 from authorizePerson, service.go:772-775"),
	table.Refuse[PersonState, PersonEvent](PersonAbsent, PerMergeSource, "404, service.go:782-785"),
	table.Go(PersonAbsent, PerEmptied, PersonAbsent),
	table.Go(PersonAbsent, PerRebuildSweep, PersonAbsent),
	table.Go(PersonAbsent, PerOwnerDelete, PersonAbsent),
	table.Go(PersonAbsent, PerRestart, PersonAbsent),
	// auto
	table.Refuse[PersonState, PersonEvent](PersonAuto, PerRecognizeCreate, "creation always inserts a new row; event does not apply to an existing cluster"),
	table.Go(PersonAuto, PerRename, PersonConfirmed).OrRefuse(renameRefusal),
	table.Go(PersonAuto, PerHide, PersonAutoHidden),
	table.Go(PersonAuto, PerUnhide, PersonAuto),
	table.Go(PersonAuto, PerSetCover, PersonAuto).OrRefuse("404: the face is not a member of the person"),
	table.Go(PersonAuto, PerMergeTarget, PersonAuto).OrRefuse(mergeTargetRefusal),
	table.Go(PersonAuto, PerMergeSource, PersonAbsent).OrRefuse("ErrCrossOwner -> 400: the target and a source have different owners"),
	table.Go(PersonAuto, PerEmptied, PersonAbsent),
	table.Go(PersonAuto, PerRebuildSweep, PersonAbsent),
	table.Go(PersonAuto, PerOwnerDelete, PersonAbsent),
	table.Go(PersonAuto, PerRestart, PersonAuto),
	// auto-hidden
	table.Refuse[PersonState, PersonEvent](PersonAutoHidden, PerRecognizeCreate, "same"),
	table.Go(PersonAutoHidden, PerRename, PersonConfirmedHidden).OrRefuse(renameRefusal),
	table.Go(PersonAutoHidden, PerHide, PersonAutoHidden),
	table.Go(PersonAutoHidden, PerUnhide, PersonAuto),
	table.Go(PersonAutoHidden, PerSetCover, PersonAutoHidden).OrRefuse("404: the face is not a member of the person"),
	table.Go(PersonAutoHidden, PerMergeTarget, PersonAutoHidden).OrRefuse(mergeTargetRefusal),
	table.Go(PersonAutoHidden, PerMergeSource, PersonAbsent).OrRefuse("ErrCrossOwner -> 400: the target and a source have different owners"),
	table.Go(PersonAutoHidden, PerEmptied, PersonAbsent),
	table.Go(PersonAutoHidden, PerRebuildSweep, PersonAbsent),
	table.Go(PersonAutoHidden, PerOwnerDelete, PersonAbsent),
	table.Go(PersonAutoHidden, PerRestart, PersonAutoHidden),
	// confirmed
	table.Refuse[PersonState, PersonEvent](PersonConfirmed, PerRecognizeCreate, "same"),
	table.Go(PersonConfirmed, PerRename, PersonConfirmed).OrRefuse(renameRefusal),
	table.Go(PersonConfirmed, PerHide, PersonConfirmedHidden),
	table.Go(PersonConfirmed, PerUnhide, PersonConfirmed),
	table.Go(PersonConfirmed, PerSetCover, PersonConfirmed).OrRefuse("404: the face is not a member of the person"),
	table.Go(PersonConfirmed, PerMergeTarget, PersonConfirmed).OrRefuse(mergeTargetRefusal),
	table.Go(PersonConfirmed, PerMergeSource, PersonAbsent).OrRefuse("ErrCrossOwner -> 400: the target and a source have different owners"),
	table.Go(PersonConfirmed, PerEmptied, PersonAbsent),
	table.Go(PersonConfirmed, PerRebuildSweep, PersonAbsent, PersonConfirmed),
	table.Go(PersonConfirmed, PerOwnerDelete, PersonAbsent),
	table.Go(PersonConfirmed, PerRestart, PersonConfirmed),
	// confirmed-hidden
	table.Refuse[PersonState, PersonEvent](PersonConfirmedHidden, PerRecognizeCreate, "same"),
	table.Go(PersonConfirmedHidden, PerRename, PersonConfirmedHidden).OrRefuse(renameRefusal),
	table.Go(PersonConfirmedHidden, PerHide, PersonConfirmedHidden),
	table.Go(PersonConfirmedHidden, PerUnhide, PersonConfirmed),
	table.Go(PersonConfirmedHidden, PerSetCover, PersonConfirmedHidden).OrRefuse("404: the face is not a member of the person"),
	table.Go(PersonConfirmedHidden, PerMergeTarget, PersonConfirmedHidden).OrRefuse(mergeTargetRefusal),
	table.Go(PersonConfirmedHidden, PerMergeSource, PersonAbsent).OrRefuse("ErrCrossOwner -> 400: the target and a source have different owners"),
	table.Go(PersonConfirmedHidden, PerEmptied, PersonAbsent),
	table.Go(PersonConfirmedHidden, PerRebuildSweep, PersonAbsent, PersonConfirmedHidden),
	table.Go(PersonConfirmedHidden, PerOwnerDelete, PersonAbsent),
	table.Go(PersonConfirmedHidden, PerRestart, PersonConfirmedHidden),
)
