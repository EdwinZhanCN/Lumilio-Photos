package pipeline

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine asset-pipeline-stage (DESIGN 5.3): the cells of
// migration/design/machines/asset-pipeline-stage.md, checked cell by cell by tabletest.Conform.

// StageState is a state of asset-pipeline-stage; its text is the row label of the machine file.
type StageState string

// StageEvent is an event of asset-pipeline-stage; its text is the column of the machine file.
type StageEvent string

// States of asset-pipeline-stage.
const (
	StageAbsent     StageState = "(none)"
	StagePending    StageState = "pending"
	StageBackingOff StageState = "backing_off"
	StageApplied    StageState = "applied"
	StageTerminal   StageState = "terminal"
)

// Events of asset-pipeline-stage.
const (
	StageE1RequestStage                  StageEvent = "E1 request_stage"
	StageE2StageSuccess                  StageEvent = "E2 stage_success"
	StageE3FailureRetriable              StageEvent = "E3 failure_retriable"
	StageE4FailureUnsupported            StageEvent = "E4 failure_unsupported"
	StageE5FailureExhausted              StageEvent = "E5 failure_exhausted"
	StageE6CooldownElapsed               StageEvent = "E6 cooldown_elapsed"
	StageE7AssetPurged                   StageEvent = "E7 asset_purged"
	StageE8AssetInactiveOrContentChanged StageEvent = "E8 asset_inactive_or_content_changed"
	StageE9Restart                       StageEvent = "E9 restart"
	StageE10EnrichPrerequisiteUnready    StageEvent = "E10 enrich_prerequisite_unready"
)

var stageStates = []StageState{StageAbsent, StagePending, StageBackingOff, StageApplied, StageTerminal}
var stageEvents = []StageEvent{StageE1RequestStage, StageE2StageSuccess, StageE3FailureRetriable, StageE4FailureUnsupported, StageE5FailureExhausted, StageE6CooldownElapsed, StageE7AssetPurged, StageE8AssetInactiveOrContentChanged, StageE9Restart, StageE10EnrichPrerequisiteUnready}

// StageTable is migration/design/machines/asset-pipeline-stage.md.
var StageTable = table.New("asset-pipeline-stage", stageStates, stageEvents,
	// (none)
	table.Go(StageAbsent, StageE1RequestStage, StagePending),
	table.Refuse[StageState, StageEvent](StageAbsent, StageE2StageSuccess, "stale: no row, OutcomeStale"),
	table.Refuse[StageState, StageEvent](StageAbsent, StageE3FailureRetriable, "stale: not current, OutcomeStale"),
	table.Refuse[StageState, StageEvent](StageAbsent, StageE4FailureUnsupported, "stale: not current"),
	table.Refuse[StageState, StageEvent](StageAbsent, StageE5FailureExhausted, "stale: not current"),
	// pending
	table.Go(StagePending, StageE1RequestStage, StagePending),
	table.Go(StagePending, StageE2StageSuccess, StageApplied).OrRefuse("stale: the outcome's source fence, pipeline version or desired version is not the row's, OutcomeStale"),
	table.Go(StagePending, StageE3FailureRetriable, StageBackingOff).OrRefuse("duplicate"),
	table.Go(StagePending, StageE4FailureUnsupported, StageTerminal).OrRefuse("duplicate"),
	table.Go(StagePending, StageE5FailureExhausted, StageTerminal).OrRefuse("duplicate"),
	// backing_off
	table.Go(StageBackingOff, StageE1RequestStage, StagePending),
	table.Go(StageBackingOff, StageE2StageSuccess, StageApplied).OrRefuse("stale: the outcome's source fence, pipeline version or desired version is not the row's, OutcomeStale"),
	table.Go(StageBackingOff, StageE3FailureRetriable, StageBackingOff).OrRefuse("duplicate"),
	table.Go(StageBackingOff, StageE4FailureUnsupported, StageTerminal).OrRefuse("duplicate"),
	table.Go(StageBackingOff, StageE5FailureExhausted, StageTerminal).OrRefuse("duplicate"),
	// applied
	table.Go(StageApplied, StageE1RequestStage, StagePending),
	table.Refuse[StageState, StageEvent](StageApplied, StageE2StageSuccess, "duplicate, OutcomeDuplicate, receipts re-settled; or stale: the outcome's generation is not the row's, OutcomeStale (amendment 499)"),
	table.Refuse[StageState, StageEvent](StageApplied, StageE3FailureRetriable, "stale: applied<desired false"),
	table.Refuse[StageState, StageEvent](StageApplied, StageE4FailureUnsupported, "stale"),
	table.Refuse[StageState, StageEvent](StageApplied, StageE5FailureExhausted, "stale"),
	// terminal
	table.Go(StageTerminal, StageE1RequestStage, StagePending),
	table.Go(StageTerminal, StageE2StageSuccess, StageApplied).OrRefuse("stale: the outcome's source fence, pipeline version or desired version is not the row's, OutcomeStale"),
	table.Refuse[StageState, StageEvent](StageTerminal, StageE3FailureRetriable, "stale: terminal_error IS NULL required"),
	table.Refuse[StageState, StageEvent](StageTerminal, StageE4FailureUnsupported, "stale"),
	table.Refuse[StageState, StageEvent](StageTerminal, StageE5FailureExhausted, "stale"),
	// (none)
	table.Go(StageAbsent, StageE6CooldownElapsed, StageAbsent),
	table.Go(StageAbsent, StageE7AssetPurged, StageAbsent),
	table.Go(StageAbsent, StageE8AssetInactiveOrContentChanged, StageAbsent),
	table.Go(StageAbsent, StageE9Restart, StageAbsent),
	table.Go(StageAbsent, StageE10EnrichPrerequisiteUnready, StageAbsent),
	// pending
	table.Refuse[StageState, StageEvent](StagePending, StageE6CooldownElapsed, "no cooldown pending"),
	table.Go(StagePending, StageE7AssetPurged, StageAbsent),
	table.Go(StagePending, StageE8AssetInactiveOrContentChanged, StagePending),
	table.Go(StagePending, StageE9Restart, StagePending),
	table.Go(StagePending, StageE10EnrichPrerequisiteUnready, StagePending),
	// backing_off
	table.Go(StageBackingOff, StageE6CooldownElapsed, StagePending),
	table.Go(StageBackingOff, StageE7AssetPurged, StageAbsent),
	table.Go(StageBackingOff, StageE8AssetInactiveOrContentChanged, StageBackingOff),
	table.Go(StageBackingOff, StageE9Restart, StageBackingOff),
	table.Go(StageBackingOff, StageE10EnrichPrerequisiteUnready, StageBackingOff),
	// applied
	table.Go(StageApplied, StageE6CooldownElapsed, StageApplied),
	table.Go(StageApplied, StageE7AssetPurged, StageAbsent),
	table.Go(StageApplied, StageE8AssetInactiveOrContentChanged, StageApplied),
	table.Go(StageApplied, StageE9Restart, StageApplied),
	table.Go(StageApplied, StageE10EnrichPrerequisiteUnready, StageApplied),
	// terminal
	table.Go(StageTerminal, StageE6CooldownElapsed, StageTerminal),
	table.Go(StageTerminal, StageE7AssetPurged, StageAbsent),
	table.Go(StageTerminal, StageE8AssetInactiveOrContentChanged, StageTerminal),
	table.Go(StageTerminal, StageE9Restart, StageTerminal),
	table.Go(StageTerminal, StageE10EnrichPrerequisiteUnready, StageTerminal),
)
