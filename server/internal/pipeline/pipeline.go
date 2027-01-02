// Package pipeline is the pure domain of the asset stages (DESIGN 5.4, INV-68,
// INV-71): the state table of the machine asset-pipeline-stage, the derivation
// of each state from the facts of a stage row, the decisions a store takes along
// a cell, the stage graph (what an Asset of a type needs and what its enrich
// stage waits for), the order in which due stages are taken, the product
// status an Asset shows, and the settlement of the receipts that wait for
// stages. This package touches no file and no database.
//
// What has to be done is always a query over catalog facts: a stage whose
// desired generation is ahead of its applied one. No attempt count of a
// delivery reaches a decision here (DESIGN 7.1, INV-68): the failures a
// decision reads are the catalog's own, on the stage's failure row.
package pipeline

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/table"
)

var (
	// ErrTarget is a decision asked for a state the cell does not take; it is
	// a defect of the caller, not a refusal of the table.
	ErrTarget = errors.New("pipeline: the cell does not take that state")
	// ErrInvalid is a request with a value outside the closed sets.
	ErrInvalid = errors.New("pipeline: invalid request")
	// ErrUnsupportedMedia is what a worker wraps when the media cannot be
	// processed at all: the failure is terminal at once (legacy:
	// work/pipeline/failure.go ErrUnsupportedMedia).
	ErrUnsupportedMedia = errors.New("unsupported media type")
)

// Version is the pipeline version of every asset stage; it is also the
// version directory of the artifacts (contract/repository-format.md; legacy:
// work/pipeline/contracts.go AssetPipelineVersion).
const Version = "asset-v1"

// FailureLimit counts failed executions of one generation of a stage; the
// last one makes the stage terminal. Exhaustion means a user must act, not
// that the media is corrupt (legacy: AssetFailureLimit).
const FailureLimit = 5

// Stage is one stage of an Asset's processing; its text is stage in the
// catalog. The ingest, scan, projection and backup stages of the old
// contracts are other machines, not asset stages.
type Stage string

// The four asset stages.
const (
	Analyze     Stage = "analyze"
	Derivatives Stage = "derivatives"
	Transcode   Stage = "transcode"
	Enrich      Stage = "enrich"
)

// Stages lists the four stages in the order the old activation requested them.
var Stages = []Stage{Analyze, Derivatives, Enrich, Transcode}

// Valid reports whether s is one of the closed set.
func (s Stage) Valid() bool { return slices.Contains(Stages, s) }

// Terminal error codes: the failure codes that end a stage, stored in
// terminal_error and shown by the processing monitor.
const (
	CodeUnsupportedMedia = "unsupported_media"
	CodeRetryExhausted   = "processing_retry_exhausted"
	// CodeRetryPending is the code of a failure row that is not terminal.
	CodeRetryPending = "processing_retry_pending"
)

// Hold names the kinds of Asset whose enrichment waits: something turned on for
// them is offered by no connected Lumi node. An enrichment is done whole, so it
// waits for all of it. A held stage stays pending and spends no failure.
type Hold struct{ Photos, Videos bool }

const failureDelayBase = 15 * time.Second

// FailureDelay is the cooldown after the nth failure of a generation: 15s,
// 30s, 60s, 120s, 240s, n below 1 counted as 1 and above the limit as the
// limit (legacy: AssetFailureDelay).
func FailureDelay(failures int) time.Duration {
	failures = min(max(failures, 1), FailureLimit)
	return failureDelayBase * time.Duration(1<<(failures-1))
}

// Class is the service class a stage is requested at; a lower value is taken
// first. Its number is the stored priority (legacy: work/qos).
type Class int

// The classes.
const (
	Interactive Class = 1
	Background  Class = 2
	Maintenance Class = 3
)

// Valid reports whether c is one of the three classes.
func (c Class) Valid() bool { return c >= Interactive && c <= Maintenance }

// ---------------------------------------------------------------------------
// The stage row and its state

// Row is one row of asset_pipeline_state.
type Row struct {
	Asset    id.ID
	Stage    Stage
	Fence    id.ID // source_content_id: the content the stage was requested for
	Version  string
	Desired  int64
	Applied  int64
	Priority Class
	// Terminal is the terminal error code, empty for none.
	Terminal  string
	UpdatedAt time.Time
}

// Failure is one row of asset_pipeline_failures.
type Failure struct {
	Fence      id.ID
	Version    string
	Desired    int64
	Count      int
	RetryAfter time.Time
	Code       string
}

// Facts is what the state of a stage is derived from.
type Facts struct {
	// Row is nil for a stage never requested (or whose Asset was purged).
	Row *Row
	// Failure is the failure row of the stage, nil for none; it counts only
	// while it is current (Current).
	Failure *Failure
	Now     time.Time
}

// currentFailure is the failure row when it is the one of the row's generation:
// its source, pipeline version and desired version are the row's.
func (f Facts) currentFailure() *Failure {
	r, x := f.Row, f.Failure
	if r == nil || x == nil || x.Fence != r.Fence || x.Version != r.Version || x.Desired != r.Desired {
		return nil
	}
	return x
}

// Failures is the failure count of the row's generation, 0 when the failure
// row is another generation's.
func (f Facts) Failures() int {
	if x := f.currentFailure(); x != nil {
		return x.Count
	}
	return 0
}

// RetryAfter is the instant the cooldown of the current failure ends, the zero
// time for none.
func (f Facts) RetryAfter() time.Time {
	if x := f.currentFailure(); x != nil {
		return x.RetryAfter
	}
	return time.Time{}
}

// StageOf is the state of a stage (the Derivation column of the machine file),
// an ordered partition: none without a row; applied once the applied
// generation reaches the desired one; terminal while the row carries a
// terminal error and has not applied; backing_off while the current failure's
// cooldown is in the future; pending otherwise.
func StageOf(f Facts) StageState {
	r := f.Row
	switch {
	case r == nil:
		return StageAbsent
	case r.Applied >= r.Desired:
		return StageApplied
	case r.Terminal != "":
		return StageTerminal
	}
	if x := f.currentFailure(); x != nil && x.RetryAfter.After(f.Now) {
		return StageBackingOff
	}
	return StagePending
}

// Executable reports whether a stage in state s still has work for the
// generation it is in: the states a job of that generation may run from.
func Executable(s StageState) bool { return s == StagePending || s == StageBackingOff }

// ---------------------------------------------------------------------------
// The stage graph

// ForAsset is the stages an Asset of type t is activated with: analysis,
// derivatives and enrichment, and for video and audio the transcode (legacy:
// assets/activation.go).
func ForAsset(t asset.Type) []Stage {
	out := []Stage{Analyze, Derivatives, Enrich}
	if t == asset.Video || t == asset.Audio {
		out = append(out, Transcode)
	}
	return out
}

// Prerequisites are the stages of the same generation that stage waits for:
// the enrich stage of a photo waits for its derivatives, of a video for its
// derivatives and transcode, of an audio for its transcode; no other stage
// waits (legacy: work/pipeline AssetStageReady).
func Prerequisites(stage Stage, t asset.Type) []Stage {
	if stage != Enrich {
		return nil
	}
	switch t {
	case asset.Photo:
		return []Stage{Derivatives}
	case asset.Video:
		return []Stage{Derivatives, Transcode}
	case asset.Audio:
		return []Stage{Transcode}
	}
	return nil
}

// Blocks reports whether row stands in the way of a stage requested for source
// fence and version: it is of the same generation and is unapplied or
// terminal. A row of another source or version does not block (legacy:
// AssetStageReady).
func Blocks(row Row, fence id.ID, version string) bool {
	return row.Fence == fence && row.Version == version && (row.Terminal != "" || row.Applied < row.Desired)
}

// Ready reports whether a stage may run: always, but for the enrich stage,
// which waits while a prerequisite of the same generation is unapplied or
// terminal. rows are the Asset's stage rows. A prerequisite with no row does
// not block (it was never requested).
func Ready(stage Stage, t asset.Type, fence id.ID, version string, rows []Row) bool {
	for _, p := range Prerequisites(stage, t) {
		for _, r := range rows {
			if r.Stage == p && Blocks(r, fence, version) {
				return false
			}
		}
	}
	return true
}

// Existing is what an Asset's stage row says about the content it was
// requested for.
type Existing struct {
	Fence   id.ID
	Version string
}

// PlanActivation decides which stages the activation of an Asset of type t
// with content requests: every stage when any existing row is of other content
// or another pipeline version (a reset), else the stages that have no row, else
// none. The order is that of ForAsset (legacy: ApplyAssetActivationTx).
func PlanActivation(t asset.Type, content id.ID, existing map[Stage]Existing) []Stage {
	all := ForAsset(t)
	var missing []Stage
	for _, s := range all {
		e, ok := existing[s]
		switch {
		case !ok:
			missing = append(missing, s)
		case e.Fence != content || e.Version != Version:
			return all
		}
	}
	return missing
}

// Dedup validates the stages of one request and collapses repeats, keeping
// the first appearance of each (legacy: RequestAssetStagesTx).
func Dedup(stages []Stage) ([]Stage, error) {
	if len(stages) == 0 {
		return nil, fmt.Errorf("%w: a request names a stage", ErrInvalid)
	}
	var out []Stage
	for _, s := range stages {
		if !s.Valid() {
			return nil, fmt.Errorf("%w: stage %q", ErrInvalid, string(s))
		}
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Order (INV-71)

// Priority is the rank of a due stage, lower first:
// the first analysis of an Asset (analyze with nothing applied yet) is rank 0,
// ahead of every other stage, so a large upload arrives at the pace of
// metadata reads instead of behind thumbnails and enrichment (legacy:
// ingest/queue/scheduler.go, ORDER BY (stage='analyze' AND applied_version=0) DESC).
func Priority(stage Stage, applied int64) int {
	if stage == Analyze && applied == 0 {
		return 0
	}
	return 1
}

// Due is a stage that may run now, in the order it is taken.
type Due struct {
	Row Row
	// Type is the Asset's type.
	Type asset.Type
}

// Before is the order stages are taken in: by Priority, then by class, so that a
// rebuild of a whole library keeps no new file waiting, then by when the stage
// was last requested, then by Asset and stage.
func Before(a, b Row) bool {
	if pa, pb := Priority(a.Stage, a.Applied), Priority(b.Stage, b.Applied); pa != pb {
		return pa < pb
	}
	if a.Priority != b.Priority {
		return a.Priority < b.Priority
	}
	if !a.UpdatedAt.Equal(b.UpdatedAt) {
		return a.UpdatedAt.Before(b.UpdatedAt)
	}
	if c := cmpID(a.Asset, b.Asset); c != 0 {
		return c < 0
	}
	return a.Stage < b.Stage
}

func cmpID(a, b id.ID) int {
	x, y := a.String(), b.String()
	switch {
	case x < y:
		return -1
	case x > y:
		return 1
	}
	return 0
}

// DueOf is the one predicate of the stage deriver (DESIGN 7.3): a stage is
// taken when its state at now is pending, its Asset is active and holds the
// source the row names, and its prerequisites are applied. Every fact the
// handler compares with before it runs is here: the row, the Asset's
// lifecycle and content, whether it has a present file entry, the failure's
// cooldown and the prerequisite rows. present is K3 of DESIGN 7.3 (amendment
// 462): an Asset whose entries are only pending_hash or unsupported (active by
// the lifecycle's L4) has no source to read, so no stage of it is due until a
// commit gives it a present file.
func DueOf(f Facts, t asset.Type, assetActive, present bool, assetContent id.ID, rows []Row) bool {
	if StageOf(f) != StagePending || !assetActive || !present || f.Row == nil || assetContent != f.Row.Fence {
		return false
	}
	return Ready(f.Row.Stage, t, f.Row.Fence, f.Row.Version, rows)
}

// ---------------------------------------------------------------------------
// The product status

// StatusAfterRequest is the status a stage request leaves: the Asset is
// processing again, whatever the other stages say (legacy: work/pipeline
// RequestAssetStagesTx, UPDATE assets SET status = processing).
const StatusAfterRequest = asset.StatusProcessing

// StatusOf is the status an acknowledgement leaves, decided from the states of
// all the Asset's stages: failed while any stage has ended terminally, else
// processing while any is pending or backing off, else completed (legacy:
// refreshAssetProductStatus).
func StatusOf(states []StageState) asset.Status {
	pending := false
	for _, s := range states {
		switch s {
		case StageTerminal:
			return asset.StatusFailed
		case StagePending, StageBackingOff:
			pending = true
		case StageAbsent, StageApplied:
		}
	}
	if pending {
		return asset.StatusProcessing
	}
	return asset.StatusCompleted
}

// ---------------------------------------------------------------------------
// The thumbnails

// ThumbnailSize is thumbnails.size.
type ThumbnailSize string

// The sizes: the three image sizes of every photo and video and the waveform
// of an audio (contract/repository-format.md).
const (
	Small    ThumbnailSize = "small"
	Medium   ThumbnailSize = "medium"
	Large    ThumbnailSize = "large"
	Waveform ThumbnailSize = "waveform"
)

// Valid reports whether s is one of the closed set.
func (s ThumbnailSize) Valid() bool {
	return s == Small || s == Medium || s == Large || s == Waveform
}

// MaxEdge is the longest edge, in pixels, an image size is cut to; 0 for the
// waveform (legacy: ingest/processors/photo_helpers.go).
func (s ThumbnailSize) MaxEdge() int {
	switch s {
	case Small:
		return 400
	case Medium:
		return 800
	case Large:
		return 1920
	case Waveform:
	}
	return 0
}

// FileName is the name of the artifact of a size: small.webp, medium.webp,
// large.webp and waveform.png.
func (s ThumbnailSize) FileName() string {
	if s == Waveform {
		return "waveform.png"
	}
	return string(s) + ".webp"
}

// MimeType is the media type of the artifact of a size.
func (s ThumbnailSize) MimeType() string {
	if s == Waveform {
		return "image/png"
	}
	return "image/webp"
}

// ---------------------------------------------------------------------------

// take is one step of a table towards want: the state want when the cell names
// it; the same state when the cell takes the event and leaves it; the table's
// refusal when the cell refuses; ErrTarget otherwise.
func take[S, E comparable](t *table.Table[S, E], from S, ev E, want S) (S, error) {
	outs, refusal := t.Step(from, ev)
	stays := false
	for _, o := range outs {
		if o.Kind != table.To {
			continue
		}
		if o.State == want {
			return want, nil
		}
		stays = stays || o.State == from
	}
	if refusal != nil {
		return from, refusal
	}
	if stays {
		return from, nil
	}
	return from, fmt.Errorf("%w: %s x %v, wanted %v", ErrTarget, fmt.Sprint(from), ev, want)
}

// only is the one state a cell with a single outcome leads to: the cell's own
// answer, not a constant of the caller.
func only[S, E comparable](t *table.Table[S, E], from S, ev E) (S, error) {
	outs, refusal := t.Step(from, ev)
	var to []S
	for _, o := range outs {
		if o.Kind == table.To {
			to = append(to, o.State)
		}
	}
	if len(to) == 1 && len(outs) == 1 {
		return to[0], nil
	}
	if len(outs) == 0 && refusal != nil {
		return from, refusal
	}
	return from, fmt.Errorf("%w: %s x %v has %d outcomes", ErrTarget, fmt.Sprint(from), ev, len(outs))
}

// Refused reports a refusal of a cell: the old statement matched no row or the
// guard of the old function returned early, which a store treats as nothing
// to do.
func Refused(err error) bool {
	var r *table.Refusal
	return errors.As(err, &r)
}
