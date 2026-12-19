package search

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine semantic-vector-index (DESIGN 5.3): the cells of
// migration/design/machines/semantic-vector-index.md, checked cell by cell by tabletest.Conform.

// VectorState is a state of semantic-vector-index; its text is the row label of the machine file.
type VectorState string

// VectorEvent is an event of semantic-vector-index; its text is the column of the machine file.
type VectorEvent string

// States of semantic-vector-index.
const (
	VectorFlatClean   VectorState = "flat_clean"
	VectorFlatPending VectorState = "flat_pending"
	VectorAnnClean    VectorState = "ann_clean"
	VectorAnnPending  VectorState = "ann_pending"
)

// Events of semantic-vector-index.
const (
	VectorE1EmbeddingInserted         VectorEvent = "E1 embedding_inserted"
	VectorE2EmbeddingDeleted          VectorEvent = "E2 embedding_deleted"
	VectorE3StartupReconcile          VectorEvent = "E3 startup_reconcile"
	VectorE4MaintainFlatToAnn         VectorEvent = "E4 maintain_flat_to_ann"
	VectorE5MaintainAnnRetrain        VectorEvent = "E5 maintain_ann_retrain"
	VectorE6MaintainToFlat            VectorEvent = "E6 maintain_to_flat"
	VectorE7MaintainClearPending      VectorEvent = "E7 maintain_clear_pending"
	VectorE8TrainingFailed            VectorEvent = "E8 training_failed"
	VectorE9TrainingSnapshotChanged   VectorEvent = "E9 training_snapshot_changed"
	VectorE10MaintainCalledAfterWrite VectorEvent = "E10 maintain_called_after_write"
	VectorE11SemanticReset            VectorEvent = "E11 semantic_reset"
)

var vectorTableStates = []VectorState{VectorFlatClean, VectorFlatPending, VectorAnnClean, VectorAnnPending}
var vectorTableEvents = []VectorEvent{VectorE1EmbeddingInserted, VectorE2EmbeddingDeleted, VectorE3StartupReconcile, VectorE4MaintainFlatToAnn, VectorE5MaintainAnnRetrain, VectorE6MaintainToFlat, VectorE7MaintainClearPending, VectorE8TrainingFailed, VectorE9TrainingSnapshotChanged, VectorE10MaintainCalledAfterWrite, VectorE11SemanticReset}

// VectorTable is migration/design/machines/semantic-vector-index.md.
var VectorTable = table.New("semantic-vector-index", vectorTableStates, vectorTableEvents,
	// flat_clean
	table.Go(VectorFlatClean, VectorE1EmbeddingInserted, VectorFlatPending, VectorFlatClean),
	table.Go(VectorFlatClean, VectorE2EmbeddingDeleted, VectorFlatClean),
	table.Go(VectorFlatClean, VectorE3StartupReconcile, VectorFlatClean, VectorFlatPending),
	table.Refuse[VectorState, VectorEvent](VectorFlatClean, VectorE4MaintainFlatToAnn, "requires rebuild_pending"),
	table.Refuse[VectorState, VectorEvent](VectorFlatClean, VectorE5MaintainAnnRetrain, "requires ann"),
	table.Refuse[VectorState, VectorEvent](VectorFlatClean, VectorE6MaintainToFlat, "requires ann"),
	table.Refuse[VectorState, VectorEvent](VectorFlatClean, VectorE7MaintainClearPending, "no pending to clear"),
	table.Refuse[VectorState, VectorEvent](VectorFlatClean, VectorE8TrainingFailed, "not-applicable"),
	table.Refuse[VectorState, VectorEvent](VectorFlatClean, VectorE9TrainingSnapshotChanged, "not-applicable"),
	table.Refuse[VectorState, VectorEvent](VectorFlatClean, VectorE10MaintainCalledAfterWrite, "not-applicable"),
	table.Go(VectorFlatClean, VectorE11SemanticReset, VectorFlatClean),
	// flat_pending
	table.Go(VectorFlatPending, VectorE1EmbeddingInserted, VectorFlatPending),
	table.Go(VectorFlatPending, VectorE2EmbeddingDeleted, VectorFlatPending),
	table.Go(VectorFlatPending, VectorE3StartupReconcile, VectorFlatPending),
	table.Go(VectorFlatPending, VectorE4MaintainFlatToAnn, VectorAnnClean),
	table.Refuse[VectorState, VectorEvent](VectorFlatPending, VectorE5MaintainAnnRetrain, "requires ann"),
	table.Refuse[VectorState, VectorEvent](VectorFlatPending, VectorE6MaintainToFlat, "requires ann: mode already flat"),
	table.Go(VectorFlatPending, VectorE7MaintainClearPending, VectorFlatClean),
	table.Go(VectorFlatPending, VectorE8TrainingFailed, VectorFlatClean),
	table.Go(VectorFlatPending, VectorE9TrainingSnapshotChanged, VectorFlatPending),
	table.Refuse[VectorState, VectorEvent](VectorFlatPending, VectorE10MaintainCalledAfterWrite, "not-applicable"),
	table.Go(VectorFlatPending, VectorE11SemanticReset, VectorFlatPending),
	// ann_clean
	table.Go(VectorAnnClean, VectorE1EmbeddingInserted, VectorAnnPending, VectorAnnClean),
	table.Go(VectorAnnClean, VectorE2EmbeddingDeleted, VectorAnnPending, VectorAnnClean),
	table.Go(VectorAnnClean, VectorE3StartupReconcile, VectorAnnClean, VectorAnnPending),
	table.Refuse[VectorState, VectorEvent](VectorAnnClean, VectorE4MaintainFlatToAnn, "requires flat"),
	table.Refuse[VectorState, VectorEvent](VectorAnnClean, VectorE5MaintainAnnRetrain, "requires pending"),
	table.Refuse[VectorState, VectorEvent](VectorAnnClean, VectorE6MaintainToFlat, "requires pending"),
	table.Refuse[VectorState, VectorEvent](VectorAnnClean, VectorE7MaintainClearPending, "no pending"),
	table.Refuse[VectorState, VectorEvent](VectorAnnClean, VectorE8TrainingFailed, "not-applicable"),
	table.Refuse[VectorState, VectorEvent](VectorAnnClean, VectorE9TrainingSnapshotChanged, "not-applicable"),
	table.Refuse[VectorState, VectorEvent](VectorAnnClean, VectorE10MaintainCalledAfterWrite, "not-applicable"),
	table.Go(VectorAnnClean, VectorE11SemanticReset, VectorAnnPending),
	// ann_pending
	table.Go(VectorAnnPending, VectorE1EmbeddingInserted, VectorAnnPending),
	table.Go(VectorAnnPending, VectorE2EmbeddingDeleted, VectorAnnPending),
	table.Go(VectorAnnPending, VectorE3StartupReconcile, VectorAnnPending),
	table.Refuse[VectorState, VectorEvent](VectorAnnPending, VectorE4MaintainFlatToAnn, "requires flat"),
	table.Go(VectorAnnPending, VectorE5MaintainAnnRetrain, VectorAnnClean),
	table.Go(VectorAnnPending, VectorE6MaintainToFlat, VectorFlatClean),
	table.Go(VectorAnnPending, VectorE7MaintainClearPending, VectorAnnClean),
	table.Go(VectorAnnPending, VectorE8TrainingFailed, VectorFlatClean),
	table.Go(VectorAnnPending, VectorE9TrainingSnapshotChanged, VectorAnnPending),
	table.Refuse[VectorState, VectorEvent](VectorAnnPending, VectorE10MaintainCalledAfterWrite, "not-applicable"),
	table.Go(VectorAnnPending, VectorE11SemanticReset, VectorAnnPending),
)
