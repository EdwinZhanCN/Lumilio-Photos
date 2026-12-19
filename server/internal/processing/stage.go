// Package processing is the model of the administrator's processing monitor
// (legacy: server/internal/work/processing, server/internal/api/system/processing.go):
// the closed catalog of the ten stages, the status each stage card shows
// (the derived machine processing-stage-status), the summary of every stage
// and of the library from catalog facts and the ledger's snapshot, the
// delivery diagnostics, the item pages and the whole-stage retry decision.
// Every function is pure; the facts it takes are read by processing/store and
// processing/ops (DESIGN 3.2, 7.1, INV-70).
package processing

import (
	"errors"

	"lumilio.dev/server/internal/pipeline"
)

// StageID is a closed, user-facing processing stage identity.
type StageID string

// The ten stages, in presentation order.
const (
	StageImport     StageID = "import"
	StageScan       StageID = "scan"
	StageMetadata   StageID = "metadata"
	StageThumbnails StageID = "thumbnails"
	StageVideo      StageID = "video"
	StageAnalysis   StageID = "analysis"
	StageEvents     StageID = "events"
	StagePlaces     StageID = "places"
	StageTextSearch StageID = "text_search"
	StageBackup     StageID = "backup"
)

// Group separates per-file media work from whole-catalog rebuilds and backup.
type Group string

// The two groups of a stage card.
const (
	GroupMedia   Group = "media"
	GroupCatalog Group = "catalog"
)

// Unit names what one count on a stage card means.
type Unit string

// The four units of a count.
const (
	UnitFiles        Unit = "files"
	UnitRepositories Unit = "repositories"
	UnitUpdates      Unit = "updates"
	UnitRuns         Unit = "runs"
)

var (
	// ErrUnknownStage is a stage id outside the catalog (HTTP 404).
	ErrUnknownStage = errors.New("unknown processing stage")
	// ErrNotRetryable is a stage without a whole-stage retry (HTTP 409).
	ErrNotRetryable = errors.New("processing stage is not retryable")
)

// The delivery kinds the stages are read from (DESIGN 7.2).
const (
	kindIngest      = "ingest_asset"
	kindScan        = "scan_repository_batch"
	kindAnalyze     = "analyze_asset"
	kindDerivatives = "generate_asset_derivatives"
	kindTranscode   = "transcode_media"
	kindEnrich      = "enrich_asset"
	kindProjection  = "rebuild_projection_batch"
	kindBackup      = "backup_catalog"
)

// deliveryMatch identifies the deliveries that execute a stage; the group is
// the projection kind of a rebuild_projection_batch, empty for the others.
type deliveryMatch struct{ Kind, Group string }

// StageSpec is one entry of the closed stage catalog.
type StageSpec struct {
	ID    StageID
	Group Group
	Unit  Unit
	// AssetStage is set for the four per-file pipeline stages.
	AssetStage pipeline.Stage
	// Retryable reports whether a whole-stage retry exists.
	Retryable  bool
	deliveries []deliveryMatch
}

// Stages is the ordered catalog (legacy: stages.go). Order is presentation order.
var Stages = []StageSpec{
	{ID: StageImport, Group: GroupMedia, Unit: UnitFiles, deliveries: []deliveryMatch{{kindIngest, ""}}},
	{ID: StageScan, Group: GroupMedia, Unit: UnitRepositories, deliveries: []deliveryMatch{{kindScan, ""}}},
	{ID: StageMetadata, Group: GroupMedia, Unit: UnitFiles, AssetStage: pipeline.Analyze, Retryable: true, deliveries: []deliveryMatch{{kindAnalyze, ""}}},
	{ID: StageThumbnails, Group: GroupMedia, Unit: UnitFiles, AssetStage: pipeline.Derivatives, Retryable: true, deliveries: []deliveryMatch{{kindDerivatives, ""}}},
	{ID: StageVideo, Group: GroupMedia, Unit: UnitFiles, AssetStage: pipeline.Transcode, Retryable: true, deliveries: []deliveryMatch{{kindTranscode, ""}}},
	{ID: StageAnalysis, Group: GroupMedia, Unit: UnitFiles, AssetStage: pipeline.Enrich, Retryable: true, deliveries: []deliveryMatch{{kindEnrich, ""}, {kindProjection, "asset_reindex"}}},
	{ID: StageEvents, Group: GroupCatalog, Unit: UnitUpdates, Retryable: true, deliveries: []deliveryMatch{{kindProjection, "event"}}},
	{ID: StagePlaces, Group: GroupCatalog, Unit: UnitUpdates, Retryable: true, deliveries: []deliveryMatch{{kindProjection, "location"}, {kindProjection, "location_resolution"}}},
	{ID: StageTextSearch, Group: GroupCatalog, Unit: UnitUpdates, Retryable: true, deliveries: []deliveryMatch{{kindProjection, "ocr"}}},
	{ID: StageBackup, Group: GroupCatalog, Unit: UnitRuns, deliveries: []deliveryMatch{{kindBackup, ""}}},
}

// Lookup returns the catalog entry for id.
func Lookup(id StageID) (StageSpec, bool) {
	for _, spec := range Stages {
		if spec.ID == id {
			return spec, true
		}
	}
	return StageSpec{}, false
}

// StageOfDelivery maps one delivery kind and group back to its stage. The
// asset_sidecar projection group belongs to no stage.
func StageOfDelivery(kind, group string) (StageID, bool) {
	for _, spec := range Stages {
		for _, m := range spec.deliveries {
			if m.Kind == kind && m.Group == group {
				return spec.ID, true
			}
		}
	}
	return "", false
}

// DecideRetry is the whole-stage retry's one decision: an id outside the
// catalog is ErrUnknownStage, a stage with no retry ErrNotRetryable (legacy:
// retry.go:49-56, in this order).
func DecideRetry(id StageID) (StageSpec, error) {
	spec, ok := Lookup(id)
	if !ok {
		return StageSpec{}, ErrUnknownStage
	}
	if !spec.Retryable {
		return StageSpec{}, ErrNotRetryable
	}
	return spec, nil
}
