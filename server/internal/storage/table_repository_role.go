package storage

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine repository-role (DESIGN 5.3): the cells of
// migration/design/machines/repository-role.md, checked cell by cell by tabletest.Conform.

// RoleState is a state of repository-role; its text is the row label of the machine file.
type RoleState string

// RoleEvent is an event of repository-role; its text is the column of the machine file.
type RoleEvent string

// States of repository-role.
const (
	RoleNone    RoleState = "(none)"
	RolePrimary RoleState = "primary"
	RoleRegular RoleState = "regular"
)

// Events of repository-role.
const (
	RoleOnCreatePrimary       RoleEvent = "create-primary"
	RoleOnAdoptPrimary        RoleEvent = "adopt-primary"
	RoleOnCreateRegular       RoleEvent = "create-regular"
	RoleOnOpenExistingRegular RoleEvent = "open-existing-regular"
	RoleOnOpenExistingPrimary RoleEvent = "open-existing-primary"
	RoleOnRegisterCopy        RoleEvent = "register-copy"
	RoleOnDetach              RoleEvent = "detach"
	RoleOnCrashRestart        RoleEvent = "crash-restart"
	RoleOnTimeout             RoleEvent = "timeout"
)

var roleTableStates = []RoleState{RoleNone, RolePrimary, RoleRegular}
var roleTableEvents = []RoleEvent{RoleOnCreatePrimary, RoleOnAdoptPrimary, RoleOnCreateRegular, RoleOnOpenExistingRegular, RoleOnOpenExistingPrimary, RoleOnRegisterCopy, RoleOnDetach, RoleOnCrashRestart, RoleOnTimeout}

// RoleTable is migration/design/machines/repository-role.md.
var RoleTable = table.New("repository-role", roleTableStates, roleTableEvents,
	// (none)
	table.Go(RoleNone, RoleOnCreatePrimary, RolePrimary),
	table.Go(RoleNone, RoleOnAdoptPrimary, RolePrimary),
	table.Refuse[RoleState, RoleEvent](RoleNone, RoleOnCreateRegular, "ErrPrimaryRepositoryRequired 'primary repository must be cre"),
	table.Refuse[RoleState, RoleEvent](RoleNone, RoleOnOpenExistingRegular, "UNKNOWN: whether OpenRepository without a primary is refused"),
	table.Refuse[RoleState, RoleEvent](RoleNone, RoleOnOpenExistingPrimary, "ErrPathNotAllowed 'an existing repository cannot become the "),
	table.Refuse[RoleState, RoleEvent](RoleNone, RoleOnRegisterCopy, "UNKNOWN: no primary-exists check read in `RegisterRepository"),
	table.Refuse[RoleState, RoleEvent](RoleNone, RoleOnDetach, "not-applicable"),
	table.Go(RoleNone, RoleOnCrashRestart, RoleNone),
	table.Go(RoleNone, RoleOnTimeout, RoleNone),
	// primary
	table.Refuse[RoleState, RoleEvent](RolePrimary, RoleOnCreatePrimary, "ErrPrimaryRepositoryExists"),
	table.Refuse[RoleState, RoleEvent](RolePrimary, RoleOnAdoptPrimary, "ErrPrimaryRepositoryExists"),
	table.Go(RolePrimary, RoleOnCreateRegular, RoleRegular),
	table.Go(RolePrimary, RoleOnOpenExistingRegular, RoleRegular),
	table.Refuse[RoleState, RoleEvent](RolePrimary, RoleOnOpenExistingPrimary, "ErrPathNotAllowed"),
	table.Go(RolePrimary, RoleOnRegisterCopy, RoleRegular),
	table.Refuse[RoleState, RoleEvent](RolePrimary, RoleOnDetach, "`primary_protected`"),
	table.Go(RolePrimary, RoleOnCrashRestart, RolePrimary),
	table.Go(RolePrimary, RoleOnTimeout, RolePrimary),
	// regular
	table.Refuse[RoleState, RoleEvent](RoleRegular, RoleOnCreatePrimary, "not-applicable"),
	table.Refuse[RoleState, RoleEvent](RoleRegular, RoleOnAdoptPrimary, "not-applicable"),
	table.Go(RoleRegular, RoleOnCreateRegular, RoleRegular),
	table.Go(RoleRegular, RoleOnOpenExistingRegular, RoleRegular),
	table.Refuse[RoleState, RoleEvent](RoleRegular, RoleOnOpenExistingPrimary, "ErrPathNotAllowed"),
	table.Go(RoleRegular, RoleOnRegisterCopy, RoleRegular),
	table.Delete[RoleState, RoleEvent](RoleRegular, RoleOnDetach),
	table.Go(RoleRegular, RoleOnCrashRestart, RoleRegular),
	table.Go(RoleRegular, RoleOnTimeout, RoleRegular),
)
