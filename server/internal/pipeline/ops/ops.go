// Package ops is the operations of the pipeline service unit: the four
// deliveries that run an Asset's stages (analyze_asset,
// generate_asset_derivatives, transcode_media, enrich_asset; DESIGN 7.2), the
// deriver source that asks for them, and the glue between a delivery and the
// stage machine: the gate in front of the work, the work, and the commit or
// the recorded failure after it. Every transaction body is a function of
// pipeline/compose or pipeline/store; this package decides when, on which
// lane, under which budget, and what a failure of the work means.
//
// What a delivery does to files goes through repofs (the original is read
// through repofs.Reads, an artifact is published through repofs.ArtifactFS),
// and what it does to the host goes through the governor (work.Governor) in
// the steps of the old demand catalogue. Native tools are reached through the
// interfaces of this package (DESIGN 12): the ones that are packages of
// internal/native are called in place under a pinned handle, as the layout
// allows.
package ops

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/pipeline"
	"lumilio.dev/server/internal/pipeline/compose"
)

// The kinds of the four stage deliveries (the old river kinds; DESIGN 7.2).
const (
	KindAnalyze     = "analyze_asset"
	KindDerivatives = "generate_asset_derivatives"
	KindTranscode   = "transcode_media"
	KindEnrich      = "enrich_asset"
)

// Kinds are the four kinds, in the order of pipeline.Stages' analysis, derivatives,
// transcode, enrich.
var Kinds = map[pipeline.Stage]string{
	pipeline.Analyze:     KindAnalyze,
	pipeline.Derivatives: KindDerivatives,
	pipeline.Transcode:   KindTranscode,
	pipeline.Enrich:      KindEnrich,
}

// DeriveBatch is how many deliveries one derive asks for (legacy: the
// scheduler's batch size, app.go:820).
const DeriveBatch = 256

// ErrKey is a delivery whose arguments are not an identity of its kind.
var ErrKey = errors.New("pipeline: the delivery arguments are not a stage identity")

// Key is the canonical arguments of a stage delivery: the Asset, the source
// content, the pipeline version and the desired generation, joined by ':'
// (legacy: jobs.AnalyzeAssetArgs and its siblings, whose uniqueness this is).
// None of the four parts holds a ':'.
func Key(i compose.Identity) string {
	return i.Asset.String() + ":" + i.Fence.String() + ":" + i.Version + ":" + strconv.FormatInt(i.Desired, 10)
}

// ParseKey is the identity a delivery of stage carries. A part that is not an
// identifier, a version with no text or a generation below one is ErrKey: the
// old workers refused the same fence (macro_asset_workers.go:51-57).
func ParseKey(stage pipeline.Stage, key string) (compose.Identity, error) {
	parts := strings.Split(key, ":")
	if len(parts) != 4 || parts[2] == "" {
		return compose.Identity{}, fmt.Errorf("%w: %q", ErrKey, key)
	}
	asset, err1 := id.Parse(parts[0])
	fence, err2 := id.Parse(parts[1])
	desired, err3 := strconv.ParseInt(parts[3], 10, 64)
	if err1 != nil || err2 != nil || err3 != nil || asset.IsZero() || fence.IsZero() || desired < 1 {
		return compose.Identity{}, fmt.Errorf("%w: %q", ErrKey, key)
	}
	return compose.Identity{Asset: asset, Fence: fence, Stage: stage, Version: parts[2], Desired: desired}, nil
}

// untilRetry is how long a delivery whose stage is backing off waits: the end
// of the cooldown (legacy: guardAssetExecution, river.JobSnooze).
func untilRetry(retryAfter, now time.Time) time.Duration {
	return max(retryAfter.Sub(now), 0)
}
