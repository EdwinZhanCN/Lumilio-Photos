package asset

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine asset-lifecycle (DESIGN 5.3): the cells of
// migration/design/machines/asset-lifecycle.md, checked cell by cell by tabletest.Conform.

// LifecycleState is a state of asset-lifecycle; its text is the row label of the machine file.
type LifecycleState string

// LifecycleEvent is an event of asset-lifecycle; its text is the column of the machine file.
type LifecycleEvent string

// States of asset-lifecycle.
const (
	LifecycleNone    LifecycleState = "(none)"
	LifecycleActive  LifecycleState = "active"
	LifecycleMissing LifecycleState = "missing"
	LifecycleTrashed LifecycleState = "trashed"
	LifecycleGone    LifecycleState = "(gone)"
)

// Events of asset-lifecycle.
const (
	LifecycleOnL1RecomputeActive  LifecycleEvent = "L1 recompute_active"
	LifecycleOnL2RecomputeMissing LifecycleEvent = "L2 recompute_missing"
	LifecycleOnL3RecomputeTrashed LifecycleEvent = "L3 recompute_trashed"
	LifecycleOnL4RecomputeNull    LifecycleEvent = "L4 recompute_null"
	LifecycleOnL5AssetInsert      LifecycleEvent = "L5 asset_insert"
	LifecycleOnL6AssetPurged      LifecycleEvent = "L6 asset_purged"
	LifecycleOnL7DirectWrite      LifecycleEvent = "L7 direct_write"
	LifecycleOnL8RestartOrCrash   LifecycleEvent = "L8 restart_or_crash"
)

var lifecycleTableStates = []LifecycleState{LifecycleNone, LifecycleActive, LifecycleMissing, LifecycleTrashed, LifecycleGone}
var lifecycleTableEvents = []LifecycleEvent{LifecycleOnL1RecomputeActive, LifecycleOnL2RecomputeMissing, LifecycleOnL3RecomputeTrashed, LifecycleOnL4RecomputeNull, LifecycleOnL5AssetInsert, LifecycleOnL6AssetPurged, LifecycleOnL7DirectWrite, LifecycleOnL8RestartOrCrash}

// LifecycleTable is migration/design/machines/asset-lifecycle.md.
var LifecycleTable = table.New("asset-lifecycle", lifecycleTableStates, lifecycleTableEvents,
	// (none)
	table.Refuse[LifecycleState, LifecycleEvent](LifecycleNone, LifecycleOnL1RecomputeActive, "no Asset row; trigger UPDATE matches 0 rows"),
	table.Refuse[LifecycleState, LifecycleEvent](LifecycleNone, LifecycleOnL2RecomputeMissing, "same"),
	table.Refuse[LifecycleState, LifecycleEvent](LifecycleNone, LifecycleOnL3RecomputeTrashed, "same"),
	table.Refuse[LifecycleState, LifecycleEvent](LifecycleNone, LifecycleOnL4RecomputeNull, "same"),
	// active
	table.Go(LifecycleActive, LifecycleOnL1RecomputeActive, LifecycleActive),
	table.Go(LifecycleActive, LifecycleOnL2RecomputeMissing, LifecycleMissing),
	table.Go(LifecycleActive, LifecycleOnL3RecomputeTrashed, LifecycleTrashed),
	table.Go(LifecycleActive, LifecycleOnL4RecomputeNull, LifecycleActive),
	// missing
	table.Go(LifecycleMissing, LifecycleOnL1RecomputeActive, LifecycleActive),
	table.Go(LifecycleMissing, LifecycleOnL2RecomputeMissing, LifecycleMissing),
	table.Go(LifecycleMissing, LifecycleOnL3RecomputeTrashed, LifecycleTrashed),
	table.Go(LifecycleMissing, LifecycleOnL4RecomputeNull, LifecycleMissing),
	// trashed
	table.Go(LifecycleTrashed, LifecycleOnL1RecomputeActive, LifecycleActive),
	table.Go(LifecycleTrashed, LifecycleOnL2RecomputeMissing, LifecycleMissing),
	table.Go(LifecycleTrashed, LifecycleOnL3RecomputeTrashed, LifecycleTrashed),
	table.Go(LifecycleTrashed, LifecycleOnL4RecomputeNull, LifecycleTrashed),
	// (gone)
	table.Refuse[LifecycleState, LifecycleEvent](LifecycleGone, LifecycleOnL1RecomputeActive, "no row"),
	table.Refuse[LifecycleState, LifecycleEvent](LifecycleGone, LifecycleOnL2RecomputeMissing, "no row"),
	table.Refuse[LifecycleState, LifecycleEvent](LifecycleGone, LifecycleOnL3RecomputeTrashed, "no row"),
	table.Refuse[LifecycleState, LifecycleEvent](LifecycleGone, LifecycleOnL4RecomputeNull, "no row"),
	// (none)
	table.Go(LifecycleNone, LifecycleOnL5AssetInsert, LifecycleActive),
	table.Refuse[LifecycleState, LifecycleEvent](LifecycleNone, LifecycleOnL6AssetPurged, "no row; the delete of Assets by id matches nothing"),
	table.Refuse[LifecycleState, LifecycleEvent](LifecycleNone, LifecycleOnL7DirectWrite, "no row"),
	table.Go(LifecycleNone, LifecycleOnL8RestartOrCrash, LifecycleNone),
	// active
	table.Refuse[LifecycleState, LifecycleEvent](LifecycleActive, LifecycleOnL5AssetInsert, "asset_id PRIMARY KEY, UNIQUE(owner_id, content_id)"),
	table.Go(LifecycleActive, LifecycleOnL6AssetPurged, LifecycleGone),
	table.Refuse[LifecycleState, LifecycleEvent](LifecycleActive, LifecycleOnL7DirectWrite, "not-applicable"),
	table.Go(LifecycleActive, LifecycleOnL8RestartOrCrash, LifecycleActive),
	// missing
	table.Refuse[LifecycleState, LifecycleEvent](LifecycleMissing, LifecycleOnL5AssetInsert, "same PK/UNIQUE"),
	table.Go(LifecycleMissing, LifecycleOnL6AssetPurged, LifecycleGone),
	table.Refuse[LifecycleState, LifecycleEvent](LifecycleMissing, LifecycleOnL7DirectWrite, "not-applicable"),
	table.Go(LifecycleMissing, LifecycleOnL8RestartOrCrash, LifecycleMissing),
	// trashed
	table.Refuse[LifecycleState, LifecycleEvent](LifecycleTrashed, LifecycleOnL5AssetInsert, "same PK/UNIQUE"),
	table.Go(LifecycleTrashed, LifecycleOnL6AssetPurged, LifecycleGone),
	table.Refuse[LifecycleState, LifecycleEvent](LifecycleTrashed, LifecycleOnL7DirectWrite, "not-applicable"),
	table.Go(LifecycleTrashed, LifecycleOnL8RestartOrCrash, LifecycleTrashed),
	// (gone)
	table.Go(LifecycleGone, LifecycleOnL5AssetInsert, LifecycleActive),
	table.Refuse[LifecycleState, LifecycleEvent](LifecycleGone, LifecycleOnL6AssetPurged, "no row"),
	table.Refuse[LifecycleState, LifecycleEvent](LifecycleGone, LifecycleOnL7DirectWrite, "no row"),
	table.Refuse[LifecycleState, LifecycleEvent](LifecycleGone, LifecycleOnL8RestartOrCrash, "no row"),
)
