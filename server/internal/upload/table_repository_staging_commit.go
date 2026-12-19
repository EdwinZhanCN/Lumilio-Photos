package upload

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine repository-staging-commit (DESIGN 5.3): the cells of
// migration/design/machines/repository-staging-commit.md, checked cell by cell by tabletest.Conform.
// Generated from the machine file once; the file is the authority.
//
// It is the row of repository_staging_commits; the only writer is upload/store.StagingCommits (DESIGN 5.4).

// StagingState is a state of repository-staging-commit; its text is the row label of the machine file.
type StagingState string

// StagingEvent is an event of repository-staging-commit; its text is the column of the machine file.
type StagingEvent string

// States of repository-staging-commit.
const (
	StagingNoRow       StagingState = "(no row)"
	StagingPrepared    StagingState = "prepared"
	StagingCommitting  StagingState = "committing"
	StagingCommitted   StagingState = "committed"
	StagingQuarantined StagingState = "quarantined"
	StagingCompleted   StagingState = "completed"
)

// Events of repository-staging-commit.
const (
	StagingOnCreate            StagingEvent = "create"
	StagingOnClaim             StagingEvent = "claim"
	StagingOnSetTarget         StagingEvent = "set-target"
	StagingOnMarkOnDisk        StagingEvent = "mark-on-disk"
	StagingOnComplete          StagingEvent = "complete"
	StagingOnQuarantine        StagingEvent = "quarantine"
	StagingOnCrashRestart      StagingEvent = "crash-restart"
	StagingOnRepositoryDeleted StagingEvent = "repository-deleted"
	StagingOnTimeout           StagingEvent = "timeout"
)

var stagingStates = []StagingState{StagingNoRow, StagingPrepared, StagingCommitting, StagingCommitted, StagingQuarantined, StagingCompleted}
var stagingEvents = []StagingEvent{StagingOnCreate, StagingOnClaim, StagingOnSetTarget, StagingOnMarkOnDisk, StagingOnComplete, StagingOnQuarantine, StagingOnCrashRestart, StagingOnRepositoryDeleted, StagingOnTimeout}

// StagingTable is migration/design/machines/repository-staging-commit.md.
var StagingTable = table.New("repository-staging-commit", stagingStates, stagingEvents,
	// (no row)
	table.Go(StagingNoRow, StagingOnCreate, StagingPrepared),
	table.Refuse[StagingState, StagingEvent](StagingNoRow, StagingOnClaim, "row not found: `GetRepositoryStagingCommit` errors \"load staging commit\"); the caller settles the..."),
	table.Refuse[StagingState, StagingEvent](StagingNoRow, StagingOnSetTarget, "not-applicable"),
	table.Refuse[StagingState, StagingEvent](StagingNoRow, StagingOnMarkOnDisk, "not-applicable"),
	table.Refuse[StagingState, StagingEvent](StagingNoRow, StagingOnComplete, "not-applicable"),
	table.Refuse[StagingState, StagingEvent](StagingNoRow, StagingOnQuarantine, "not-applicable"),
	table.Go(StagingNoRow, StagingOnCrashRestart, StagingNoRow),
	table.Delete[StagingState, StagingEvent](StagingNoRow, StagingOnRepositoryDeleted),
	table.Go(StagingNoRow, StagingOnTimeout, StagingNoRow),
	// prepared
	table.Refuse[StagingState, StagingEvent](StagingPrepared, StagingOnCreate, "UNKNOWN: duplicate commit_id fails on the primary key; the caller handling is not read"),
	table.Go(StagingPrepared, StagingOnClaim, StagingCommitting),
	table.Go(StagingPrepared, StagingOnSetTarget, StagingPrepared),
	table.Go(StagingPrepared, StagingOnMarkOnDisk, StagingCommitted),
	table.Refuse[StagingState, StagingEvent](StagingPrepared, StagingOnComplete, "status guard: not in committing/committed/completed; zero rows"),
	table.Go(StagingPrepared, StagingOnQuarantine, StagingQuarantined),
	table.Go(StagingPrepared, StagingOnCrashRestart, StagingPrepared),
	table.Delete[StagingState, StagingEvent](StagingPrepared, StagingOnRepositoryDeleted),
	table.Go(StagingPrepared, StagingOnTimeout, StagingPrepared),
	// committing
	table.Refuse[StagingState, StagingEvent](StagingCommitting, StagingOnCreate, "primary key"),
	table.Go(StagingCommitting, StagingOnClaim, StagingCommitting),
	table.Go(StagingCommitting, StagingOnSetTarget, StagingCommitting),
	table.Go(StagingCommitting, StagingOnMarkOnDisk, StagingCommitted),
	table.Go(StagingCommitting, StagingOnComplete, StagingCompleted),
	table.Go(StagingCommitting, StagingOnQuarantine, StagingQuarantined),
	table.Go(StagingCommitting, StagingOnCrashRestart, StagingCommitting),
	table.Delete[StagingState, StagingEvent](StagingCommitting, StagingOnRepositoryDeleted),
	table.Go(StagingCommitting, StagingOnTimeout, StagingCommitting),
	// committed
	table.Refuse[StagingState, StagingEvent](StagingCommitted, StagingOnCreate, "primary key"),
	table.Go(StagingCommitted, StagingOnClaim, StagingCommitting),
	table.Refuse[StagingState, StagingEvent](StagingCommitted, StagingOnSetTarget, "status guard: only prepared/committing"),
	table.Go(StagingCommitted, StagingOnMarkOnDisk, StagingCommitted),
	table.Go(StagingCommitted, StagingOnComplete, StagingCompleted),
	table.Go(StagingCommitted, StagingOnQuarantine, StagingQuarantined),
	table.Go(StagingCommitted, StagingOnCrashRestart, StagingCommitted),
	table.Delete[StagingState, StagingEvent](StagingCommitted, StagingOnRepositoryDeleted),
	table.Go(StagingCommitted, StagingOnTimeout, StagingCommitted),
	// quarantined
	table.Refuse[StagingState, StagingEvent](StagingQuarantined, StagingOnCreate, "primary key"),
	table.Refuse[StagingState, StagingEvent](StagingQuarantined, StagingOnClaim, "materialize returns ErrStagingQuarantined before Claim"),
	table.Refuse[StagingState, StagingEvent](StagingQuarantined, StagingOnSetTarget, "status guard"),
	table.Refuse[StagingState, StagingEvent](StagingQuarantined, StagingOnMarkOnDisk, "status guard"),
	table.Refuse[StagingState, StagingEvent](StagingQuarantined, StagingOnComplete, "status guard"),
	table.Refuse[StagingState, StagingEvent](StagingQuarantined, StagingOnQuarantine, "already quarantined"),
	table.Go(StagingQuarantined, StagingOnCrashRestart, StagingQuarantined),
	table.Delete[StagingState, StagingEvent](StagingQuarantined, StagingOnRepositoryDeleted),
	table.Go(StagingQuarantined, StagingOnTimeout, StagingQuarantined),
	// completed
	table.Refuse[StagingState, StagingEvent](StagingCompleted, StagingOnCreate, "primary key"),
	table.Refuse[StagingState, StagingEvent](StagingCompleted, StagingOnClaim, "materialize returns the existing asset before Claim"),
	table.Refuse[StagingState, StagingEvent](StagingCompleted, StagingOnSetTarget, "status guard"),
	table.Refuse[StagingState, StagingEvent](StagingCompleted, StagingOnMarkOnDisk, "status guard"),
	table.Go(StagingCompleted, StagingOnComplete, StagingCompleted),
	table.Refuse[StagingState, StagingEvent](StagingCompleted, StagingOnQuarantine, "status guard `<> completed`"),
	table.Go(StagingCompleted, StagingOnCrashRestart, StagingCompleted),
	table.Delete[StagingState, StagingEvent](StagingCompleted, StagingOnRepositoryDeleted),
	table.Go(StagingCompleted, StagingOnTimeout, StagingCompleted),
)
