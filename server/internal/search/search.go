// Package search is the pure side of the search unit: the state tables of the
// machines asset-reindex-request, ocr-index-outbox, ocr-projection-pass and
// semantic-vector-index (DESIGN 5), the decisions that choose among the
// outcomes of a cell, and the pure parts of text, semantic and OCR search: the
// reindex request and its pages, the keys of the two deliveries the unit
// derives, the weighted reciprocal-rank fusion, the vector arithmetic of the
// old retrievers (exact, DESIGN 6.2, amendment 415), the set-retrieval policy,
// the tokenizers and the OCR document. The rows live in the tables of
// search/store and are written only by its types (DESIGN 6.3). The behaviour
// is the old server's (legacy: server/internal/search).
package search

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/table"
)

// The delivery kind and the two groups the unit registers (DESIGN 7.4
// "Routing"): rebuild_projection_batch with the groups ocr and asset_reindex.
const (
	Kind         = "rebuild_projection_batch"
	GroupOCR     = "ocr"
	GroupReindex = "asset_reindex"
	// DeriveBatch is how many deliveries one derive asks for (legacy: the
	// scheduler's batch size, scheduler.go:395).
	DeriveBatch = 256
)

// The old numbers.
const (
	// ReindexDefaultLimit and ReindexMaxLimit are the page size of a rebuild
	// (legacy: indexing/service.go:35-36, api/search/search.go:67): a limit of
	// zero or below is the default, one above the maximum is the maximum.
	ReindexDefaultLimit = 200
	ReindexMaxLimit     = 500
	// OutboxBatch is the OCR outbox page one projection step reads
	// (legacy: bleveocr/writer.go DefaultOutboxBatchSize).
	OutboxBatch = 128
	// RebuildBatch is the Assets one step of the OCR index rebuild reads
	// (legacy: bleveocr/rebuild.go).
	RebuildBatch = 256

	// SearchPageDefault is the page of a search whose limit is outside
	// 1..SearchPageMax (legacy: search/service.go normalizeLimit, the
	// description of POST /api/v1/assets/search: "a limit outside 1-100 is 20").
	SearchPageDefault = 20
	// CandidatePoolMin, CandidatePoolMax and CandidateMultiplier decide how
	// many candidates each retriever is asked for (legacy: service.go:19-22).
	CandidatePoolMin    = 50
	CandidatePoolMax    = 1000
	CandidateMultiplier = 4
	// RRFK is the constant of the reciprocal-rank fusion.
	RRFK = 60
)

// Refusals of the unit that are not cells of a table. A store returns them (or
// a *table.Refusal of a table) and writes nothing.
var (
	// ErrInvalid is a value the old validator refused (400).
	ErrInvalid = errors.New("search: invalid request")
	// ErrResetNeedsGlobalScope is a semantic reset scoped to one Repository
	// (legacy: ErrSemanticResetRequiresGlobalScope, answered 400).
	ErrResetNeedsGlobalScope = fmt.Errorf("%w: semantic reset cannot be scoped to one repository", ErrInvalid)
	// ErrEmptyQuery is an aggregate search with a blank query (legacy:
	// ErrEmptyQuery).
	ErrEmptyQuery = errors.New("search: aggregate search query is empty")
	// ErrNoTasks is a rebuild whose task list holds nothing the unit knows.
	//
	// BUG(port): the old service answered a plain error here that no handler
	// mapped, a 500 (indexing/service.go "no valid indexing tasks requested");
	// the handler rejects every unknown name first, so it cannot be reached
	// from HTTP. It is a typed refusal of its own, not ErrInvalid.
	ErrNoTasks = errors.New("search: no valid indexing tasks requested")
	// ErrCursor is a reindex cursor that is not a non-negative decimal offset
	// (legacy: "invalid reindex cursor", a plain error).
	ErrCursor = errors.New("search: invalid reindex cursor")
	// ErrIncomplete is a prepared page, a batch or a request that names no
	// receipt, revision or task (legacy: "reindex commit is incomplete").
	ErrIncomplete = errors.New("search: the request is incomplete")
	// ErrStale is a prepared result computed against an obsolete revision
	// (legacy: ErrReindexProjectionStale); a stale commit is a successful
	// no-op at the delivery boundary.
	ErrStale = errors.New("search: the prepared result is stale")
	// ErrNotFound is a rebuild receipt that does not exist (legacy:
	// ErrReindexReceiptNotFound, 404).
	ErrNotFound = errors.New("search: rebuild receipt not found")
	// ErrSemanticUnavailable is a query embedding whose model or size is not
	// the default space's (legacy: ErrSemanticSearchUnavailable, 503).
	ErrSemanticUnavailable = errors.New("search: semantic search unavailable")
	// ErrEmbeddingMissing is a visual-similarity query by an Asset that has
	// no vector (legacy: assets.ErrEmbeddingMissing, answered 409).
	ErrEmbeddingMissing = errors.New("search: the asset has no semantic embedding")
	// ErrTarget is a decision asked for a state the cell does not take; it is
	// a programming error of the caller, never a user's refusal.
	ErrTarget = errors.New("search: the cell does not take that state")
)

func invalidf(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrInvalid}, args...)...)
}

// take is the one place a decision reads a cell.
//
//   - the cell has want as an outcome: (want, nil).
//   - the cell refuses and want is not an outcome: the refusal.
//   - the cell takes the event and leaves the state as it is and want is not
//     an outcome: the event is ignored, (from, nil).
//   - otherwise the caller asked for a state the cell does not take: ErrTarget.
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

// ---------------------------------------------------------------------------
// Indexing tasks and the rebuild request

// Task is one indexing task of a rebuild (legacy: indexing.Task).
type Task string

// The tasks. BioCLIP is rebuilt per album, never by a rebuild request.
const (
	TaskSemantic      Task = "semantic"
	TaskBioCLIP       Task = "bioclip"
	TaskOCR           Task = "ocr"
	TaskFace          Task = "face"
	TaskVideoSemantic Task = "video_semantic"
)

func hasTask(tasks []Task, t Task) bool {
	for _, x := range tasks {
		if x == t {
			return true
		}
	}
	return false
}

// ParseTasks reads the task names of a rebuild request, in any case; none
// means every task. BioCLIP is album-scoped and any other name is invalid
// (legacy: api/search/search.go parseIndexingTasks, answered 400).
func ParseTasks(names []string) ([]Task, error) {
	if len(names) == 0 {
		return nil, nil
	}
	out := make([]Task, 0, len(names))
	for _, raw := range names {
		t := Task(strings.ToLower(strings.TrimSpace(raw)))
		switch t {
		case TaskSemantic, TaskOCR, TaskFace, TaskVideoSemantic:
			out = append(out, t)
		case TaskBioCLIP:
			return nil, invalidf("bioclip indexing is album-scoped")
		default:
			return nil, invalidf("invalid indexing task: %s", raw)
		}
	}
	return out, nil
}

// NormalizeTasks is the requested task list of a rebuild: none is every task
// but bioclip in the old order; otherwise the known tasks of the list without
// repeats, in alphabetical order (legacy: normalizeRequestedIndexingTasks).
func NormalizeTasks(tasks []Task) []Task {
	if len(tasks) == 0 {
		return []Task{TaskSemantic, TaskOCR, TaskFace, TaskVideoSemantic}
	}
	seen := map[Task]bool{}
	out := make([]Task, 0, len(tasks))
	for _, t := range tasks {
		switch t {
		case TaskSemantic, TaskOCR, TaskFace, TaskVideoSemantic:
			if !seen[t] {
				seen[t] = true
				out = append(out, t)
			}
		case TaskBioCLIP:
			// Album-scoped: a rebuild never runs it.
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// ExpandResetTasks adds the video lane to a semantic reset: search_embeddings
// is one index of photos and videos, so a reset must refill both (legacy:
// expandSemanticResetTasks).
func ExpandResetTasks(tasks []Task) []Task {
	if !hasTask(tasks, TaskSemantic) || hasTask(tasks, TaskVideoSemantic) {
		return tasks
	}
	out := append(append([]Task(nil), tasks...), TaskVideoSemantic)
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// ML is the part of the effective ML configuration a rebuild reads: which
// tasks are on (legacy: settings.ML).
type ML struct {
	SemanticEnabled      bool
	BioCLIPEnabled       bool
	OCREnabled           bool
	FaceEnabled          bool
	VideoSemanticEnabled bool
}

// EnabledTasks keeps the tasks the configuration has on, in order (legacy:
// filterEnabledIndexingTasks). A video task also needs the semantic task on.
func EnabledTasks(tasks []Task, ml ML) []Task {
	out := make([]Task, 0, len(tasks))
	for _, t := range tasks {
		on := false
		switch t {
		case TaskSemantic:
			on = ml.SemanticEnabled
		case TaskBioCLIP:
			on = ml.BioCLIPEnabled
		case TaskOCR:
			on = ml.OCREnabled
		case TaskFace:
			on = ml.FaceEnabled
		case TaskVideoSemantic:
			on = ml.SemanticEnabled && ml.VideoSemanticEnabled
		}
		if on {
			out = append(out, t)
		}
	}
	return out
}

// DisabledTasks are the requested tasks that are not enabled, in order.
func DisabledTasks(requested, enabled []Task) []Task {
	out := make([]Task, 0, len(requested))
	for _, t := range requested {
		if !hasTask(enabled, t) {
			out = append(out, t)
		}
	}
	return out
}

// PhotoTasks and VideoTasks split a task list by the Assets each reads.
func PhotoTasks(tasks []Task) []Task {
	out := make([]Task, 0, len(tasks))
	for _, t := range tasks {
		switch t {
		case TaskSemantic, TaskOCR, TaskFace, TaskBioCLIP:
			out = append(out, t)
		case TaskVideoSemantic:
		}
	}
	return out
}

// VideoTasks is PhotoTasks' other half.
func VideoTasks(tasks []Task) []Task {
	out := make([]Task, 0, len(tasks))
	for _, t := range tasks {
		if t == TaskVideoSemantic {
			out = append(out, t)
		}
	}
	return out
}

// NormalizeLimit is the page size of a rebuild: zero or below is the default,
// above the maximum is the maximum.
func NormalizeLimit(limit int) int {
	if limit <= 0 {
		return ReindexDefaultLimit
	}
	if limit > ReindexMaxLimit {
		return ReindexMaxLimit
	}
	return limit
}

// ReindexInput is a rebuild request as the handler read it.
type ReindexInput struct {
	// Repository is the Repository to rebuild, the zero id for every one.
	Repository id.ID
	// Tasks is the requested tasks, none for every task.
	Tasks       []Task
	Limit       int
	MissingOnly bool
	// ResetSemantic wipes every semantic vector and demotes the default space
	// before the rebuild, for a model swap; honoured on the first page only.
	ResetSemantic bool
}

// ReindexPlan is what a rebuild request comes to once the configuration has
// been read.
type ReindexPlan struct {
	// Requested are the tasks the rebuild will run; Disabled the requested
	// ones the configuration has off.
	Requested []Task
	Disabled  []Task
	Limit     int
	// MissingOnly is the request's, false after a reset.
	MissingOnly bool
	// Create is true when at least one task is enabled: a receipt and a
	// request row are written. A request whose tasks are all disabled
	// creates nothing and is answered "skipped" (event E1's note).
	Create bool
}

// PlanReindex decides a rebuild request (legacy: EnqueueReindexAssets). A
// semantic reset of one Repository is ErrResetNeedsGlobalScope, checked
// before anything else; a reset expands to both semantic lanes and ignores
// missing_only; an empty task list is ErrNoTasks.
func PlanReindex(in ReindexInput, ml ML) (ReindexPlan, error) {
	limit := NormalizeLimit(in.Limit)
	requested := NormalizeTasks(in.Tasks)
	missing := in.MissingOnly
	if in.ResetSemantic {
		if !in.Repository.IsZero() {
			return ReindexPlan{}, ErrResetNeedsGlobalScope
		}
		requested = ExpandResetTasks(requested)
		missing = false
	}
	if len(requested) == 0 {
		return ReindexPlan{}, ErrNoTasks
	}
	enabled := EnabledTasks(requested, ml)
	return ReindexPlan{
		Requested:   enabled,
		Disabled:    DisabledTasks(requested, enabled),
		Limit:       limit,
		MissingOnly: missing,
		Create:      len(enabled) > 0,
	}, nil
}

// ParseCursor reads the cursor of a reindex page: empty is offset 0, else a
// non-negative decimal offset (legacy: PrepareReindexReceipt).
func ParseCursor(s string) (int, error) {
	if s == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return 0, ErrCursor
	}
	return n, nil
}

// NextPage is where the page after one that returned candidates starts, and
// whether there is one: a missing-only rebuild is one page, and a page shorter
// than the limit is the last (legacy: nextReindexPageOffset).
func NextPage(missingOnly bool, candidates, limit, offset int) (next int, more bool) {
	if missingOnly || limit <= 0 || candidates < limit {
		return 0, false
	}
	return offset + limit, true
}

// ResetOnPage says whether a page resets the semantic index (legacy:
// search/indexing/service.go:455-456, 487). When no task is enabled at page
// time the prepared page keeps the raw flag, whatever the offset, and the
// apply clears the semantic space (:512-519). When tasks are enabled only the
// first page of a reset rebuild that has the semantic task enabled resets.
func ResetOnPage(reset bool, offset int, enabled []Task) bool {
	if len(enabled) == 0 {
		return reset
	}
	return reset && offset == 0 && hasTask(enabled, TaskSemantic)
}

// ---------------------------------------------------------------------------
// The keys of the two deliveries

// OCRKey names the one OCR delivery: the pass's source revision and its
// projection version (legacy: Scope "all", SourceRevision, ProjectionVersion).
type OCRKey struct {
	Source  uint64
	Version uint64
}

// String is the canonical arguments: "all:<source>:<version>".
func (k OCRKey) String() string { return fmt.Sprintf("all:%d:%d", k.Source, k.Version) }

// ParseOCRKey reads the arguments of an OCR delivery.
func ParseOCRKey(s string) (OCRKey, error) {
	parts := strings.Split(s, ":")
	if len(parts) != 3 || parts[0] != "all" {
		return OCRKey{}, invalidf("OCR delivery scope %q", s)
	}
	source, err := strconv.ParseUint(parts[1], 10, 64)
	if err != nil || source == 0 {
		return OCRKey{}, invalidf("OCR delivery revision %q", parts[1])
	}
	version, err := strconv.ParseUint(parts[2], 10, 64)
	if err != nil || version == 0 {
		return OCRKey{}, invalidf("OCR delivery version %q", parts[2])
	}
	return OCRKey{Source: source, Version: version}, nil
}

// ReindexKey names one reindex delivery: the receipt and the requested
// revision, which is also the projection version (legacy: Scope receipt,
// SourceRevision = ProjectionVersion = revision).
type ReindexKey struct {
	Receipt  id.ID
	Revision uint64
}

// String is the canonical arguments: "<receipt>:<revision>".
func (k ReindexKey) String() string {
	return k.Receipt.String() + ":" + strconv.FormatUint(k.Revision, 10)
}

// ParseReindexKey reads the arguments of a reindex delivery.
func ParseReindexKey(s string) (ReindexKey, error) {
	parts := strings.Split(s, ":")
	if len(parts) != 2 {
		return ReindexKey{}, invalidf("reindex delivery scope %q", s)
	}
	rid, err := id.Parse(parts[0])
	if err != nil || rid.IsZero() {
		return ReindexKey{}, invalidf("reindex delivery receipt %q", parts[0])
	}
	rev, err := strconv.ParseUint(parts[1], 10, 64)
	if err != nil || rev == 0 {
		return ReindexKey{}, invalidf("reindex delivery revision %q", parts[1])
	}
	return ReindexKey{Receipt: rid, Revision: rev}, nil
}

// ---------------------------------------------------------------------------
// Vector spaces

// EmbeddingType is what a vector is of (legacy: indexing.EmbeddingType).
type EmbeddingType string

const (
	EmbeddingSemantic EmbeddingType = "semantic"
	EmbeddingFace     EmbeddingType = "face"
	EmbeddingPHash    EmbeddingType = "phash"
)

// DistanceL2 is the only distance of a space.
const DistanceL2 = "l2"

// Space is the catalog vector space a query is searched in: its id scopes the
// stored vectors and Model and Dimensions describe them (legacy:
// search.EmbeddingSpace).
type Space struct {
	ID         int64
	Model      string
	Dimensions int64
}

// Frame is one sampled video frame's semantic vector.
type Frame struct {
	TsMs   int32
	Vector []float32
}

// CanonicalFrames checks and canonicalizes the frames of a video (legacy:
// ApplyVideoFrameEmbeddingsTx): there is at least one, each has a timestamp of
// zero or more and a vector, and no two share a timestamp; every vector is
// brought into the canonical space. An error is ErrIncomplete.
func CanonicalFrames(frames []Frame) ([]Frame, error) {
	if len(frames) == 0 {
		return nil, fmt.Errorf("%w: video frame embedding commit", ErrIncomplete)
	}
	seen := make(map[int32]bool, len(frames))
	out := make([]Frame, 0, len(frames))
	for _, f := range frames {
		if f.TsMs < 0 || len(f.Vector) == 0 {
			return nil, fmt.Errorf("%w: invalid video frame embedding at ts=%d", ErrIncomplete, f.TsMs)
		}
		if seen[f.TsMs] {
			return nil, fmt.Errorf("%w: duplicate frame timestamp: %d", ErrIncomplete, f.TsMs)
		}
		seen[f.TsMs] = true
		out = append(out, Frame{TsMs: f.TsMs, Vector: CanonicalizeSemantic(f.Vector)})
	}
	return out, nil
}
