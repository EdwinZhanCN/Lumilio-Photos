// Package http is the HTTP edge of the processing unit: how a person's own
// files stand, for everyone signed in, and the four operations of the
// administrator's monitor (the stage cards, the delivery diagnostics, a
// stage's items and a stage's retry), registered through huma as the old
// server registered them (DESIGN 9.1, amendment 483; legacy:
// server/internal/api/system/processing.go, processing_types.go). huma has
// already checked the gates of gates.tsv (signed in, administrator,
// initialized) and every parameter, among them the two states of the items; a
// handler maps what it is given to the operations of internal/processing/ops
// and the answers to the contract's DTOs.
package http

import (
	"errors"
	nethttp "net/http"
	"time"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/processing"
	"lumilio.dev/server/internal/processing/ops"
)

// Reads is what the Read routes ask of the unit: the summary and the items
// read on the reader of the request's own read scope, the diagnostics on the
// ledger's snapshot. It holds no writer (DESIGN 9.3).
type Reads interface {
	Of(r *catalog.Reader, dl wait.Deadline, user owner.UserID) (processing.MediaFacts, error)
	Summary(r *catalog.Reader, dl wait.Deadline) (processing.Summary, error)
	Deliveries(errorSamples int) processing.Deliveries
	Items(r *catalog.Reader, dl wait.Deadline, id processing.StageID, state processing.ItemState, limit int, cursor string) (processing.ItemsPage, error)
}

// Writes is the one write: the whole-stage retry.
type Writes interface {
	Retry(dl wait.Deadline, id processing.StageID) (processing.RetryResult, error)
}

var (
	_ Reads  = (*ops.Reads)(nil)
	_ Writes = (*ops.Service)(nil)
)

var queueTags = []string{"Queue"}

// Register adds the person's own state, then the four operations of the
// monitor in the old registration order: the literal diagnostics path before
// the stage paths (legacy: api/system/processing.go:50-140). The gates are
// gates.tsv's: signed in and initialized, and an administrator for the monitor.
func Register(api *httpapi.API, reads Reads, writes Writes) {
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/processing",
		Summary:     "Get how your own files are processing",
		Description: "How many of the signed-in person's own assets are still being processed and how many failed. An administrator gets the same: the whole Server's work is the admin operations'.",
		Tags:        queueTags,
		Access:      httpapi.Read,
	}, read(reads, own))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/admin/processing",
		Summary:     "Get processing stages",
		Description: "One card per processing stage in a declared unit, plus overall totals. Catalog facts, with River supplying only running and retryable deliveries; not an atomic cross-database snapshot.",
		Tags:        queueTags,
		Access:      httpapi.Read,
	}, read(reads, summary))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/admin/processing/diagnostics",
		Summary:     "Get processing delivery diagnostics",
		Description: "Disposable River delivery totals and per-queue summaries with recent error samples. Delivery records are not file progress.",
		Tags:        queueTags,
		Access:      httpapi.Read,
	}, read(reads, diagnostics))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/admin/processing/stages/{stage}/items",
		Summary:     "List a processing stage's items",
		Description: "One bounded page of a stage's failed (newest first) or queued (oldest first) subjects. Failures carry reason codes, never raw errors.",
		Tags:        queueTags,
		Access:      httpapi.Read,
	}, read(reads, stageItems))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/admin/processing/stages/{stage}/retry",
		Summary:     "Retry a processing stage's failures",
		Description: "Re-requests at most 500 failed subjects of a stage through the Catalog. Import, Scan, and Backup are not retryable here.",
		Tags:        queueTags,
		Access:      httpapi.Write,
	}, write(writes, stageRetry))
}

func read[I, O any](reads Reads, f func(Reads, *httpapi.Call, *I) (*O, error)) func(*httpapi.Call, *I) (*O, error) {
	return func(c *httpapi.Call, in *I) (*O, error) { return f(reads, c, in) }
}

func write[I, O any](writes Writes, f func(Writes, *httpapi.Call, *I) (*O, error)) func(*httpapi.Call, *I) (*O, error) {
	return func(c *httpapi.Call, in *I) (*O, error) { return f(writes, c, in) }
}

// ---- inputs and outputs (legacy: api/system/processing.go:27-48) ----

// DiagnosticsInput asks for recent error samples per queue; ops clamps the
// count.
type DiagnosticsInput struct {
	ErrorLimit int `query:"error_limit" default:"5" doc:"Recent error samples per queue; a negative value is 5 and one above 20 is 20"`
}

// StageItemsInput is one page of a stage's failed or queued subjects. huma
// refuses a missing or unknown state before the handler; ops clamps the limit
// and ignores a cursor it cannot read.
type StageItemsInput struct {
	Stage string `path:"stage" doc:"Stage ID: import, scan, metadata, thumbnails, video, analysis, events, places, text_search, or backup; any other is not found"`
	State string `query:"state" required:"true" enum:"failed,queued" doc:"Item state"`
	Limit int    `query:"limit" default:"50" doc:"Page size; a value outside 1–50 is 50"`
	// Cursor is the next_cursor of the previous page.
	Cursor string `query:"cursor" doc:"Cursor from the previous page"`
}

// StageRetryInput names the stage whose failures are retried.
type StageRetryInput struct {
	Stage string `path:"stage" doc:"Stage ID: metadata, thumbnails, video, analysis, events, places, or text_search; import, scan, and backup are not retryable, and any other is not found"`
}

// OwnStateOutput is how a person's own files stand.
type OwnStateOutput struct{ Body ProcessingStateDTO }

// ProcessingStateDTO is how the processing of the signed-in person's own assets
// stands: attention while any of them failed, else busy while any is waiting or
// running, else idle.
type ProcessingStateDTO struct {
	State   string `json:"state" enum:"idle,busy,attention"`
	Waiting int64  `json:"waiting" example:"12"`
	Failed  int64  `json:"failed" example:"0"`
}

// SummaryOutput is the stage cards and the overview.
type SummaryOutput struct{ Body Summary }

// DiagnosticsOutput is the delivery diagnostics.
type DiagnosticsOutput struct{ Body DeliveryStatsDTO }

// StageItemsOutput is one page of a stage's items.
type StageItemsOutput struct{ Body ItemsPage }

// StageRetryOutput is what a retry accepted.
type StageRetryOutput struct{ Body RetryResult }

// ---- the DTOs, field for field and tag for tag the old server's (legacy:
// work/processing/summary.go:26-60, items.go:34-48, retry.go:23-28,
// api/system/processing_types.go:9-50) ----

// StageSummary is one stage card.
type StageSummary struct {
	ID             string           `json:"id" enum:"import,scan,metadata,thumbnails,video,analysis,events,places,text_search,backup"`
	Group          string           `json:"group" enum:"media,catalog"`
	Unit           string           `json:"unit" enum:"files,repositories,updates,runs"`
	Status         string           `json:"status" enum:"attention,working,retrying,waiting,idle"`
	Remaining      int64            `json:"remaining"`
	Queued         int64            `json:"queued"`
	Running        int64            `json:"running"`
	Retrying       int64            `json:"retrying"`
	Failed         int64            `json:"failed"`
	Done           *int64           `json:"done,omitempty"`
	Sources        map[string]int64 `json:"sources,omitempty"`
	OldestQueuedAt *time.Time       `json:"oldest_queued_at,omitempty"`
	LastActivityAt *time.Time       `json:"last_activity_at,omitempty"`
	Retryable      bool             `json:"retryable"`
}

// Overview is the idle panel: totals across stages.
type Overview struct {
	MediaTotal      int64      `json:"media_total"`
	MediaInProgress int64      `json:"media_in_progress"`
	Running         int64      `json:"running"`
	FailedMedia     int64      `json:"failed_media"`
	CatalogPending  int64      `json:"catalog_pending"`
	AwaitingNode    int64      `json:"awaiting_node" doc:"Of media_in_progress, the assets that only wait for Lumi: no connected node offers a capability that is turned on for them"`
	LastActivityAt  *time.Time `json:"last_activity_at,omitempty"`
}

// Summary is the complete processing snapshot.
type Summary struct {
	GeneratedAt time.Time                  `json:"generated_at"`
	Overview    Overview                   `json:"overview"`
	Stages      httpapi.List[StageSummary] `json:"stages"`
}

// Item is one subject of a stage's list. A failure carries a reason code,
// never the raw error.
type Item struct {
	SubjectID  string    `json:"subject_id"`
	AssetID    *string   `json:"asset_id,omitempty"`
	Label      string    `json:"label"`
	ReasonCode *string   `json:"reason_code,omitempty" enum:"unsupported_media,processing_retry_exhausted,processing_failed"`
	Attempts   *int64    `json:"attempts,omitempty"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// ItemsPage is one page of a stage's list.
type ItemsPage struct {
	Items      httpapi.List[Item] `json:"items"`
	NextCursor string             `json:"next_cursor,omitempty"`
}

// RetryResult is what a retry accepted, what it left, and the receipt that
// names it when it accepted something.
type RetryResult struct {
	Accepted  int64   `json:"accepted"`
	Remaining int64   `json:"remaining"`
	ReceiptID *string `json:"receipt_id,omitempty"`
}

// QueueErrorSampleDTO is a recent failed or retryable delivery of a queue.
type QueueErrorSampleDTO struct {
	JobID       int64      `json:"job_id"`
	Kind        string     `json:"kind"`
	State       string     `json:"state"`
	Attempt     int        `json:"attempt"`
	MaxAttempts int        `json:"max_attempts"`
	LastError   string     `json:"last_error"`
	CreatedAt   time.Time  `json:"created_at"`
	ScheduledAt time.Time  `json:"scheduled_at"`
	AttemptedAt *time.Time `json:"attempted_at,omitempty"`
	FinalizedAt *time.Time `json:"finalized_at,omitempty"`
}

// QueueSummaryDTO is one queue's aggregated activity.
type QueueSummaryDTO struct {
	Name              string                            `json:"name"`
	TotalJobs         int64                             `json:"total_jobs"`
	ProcessedJobs     int64                             `json:"processed_jobs"`
	RemainingJobs     int64                             `json:"remaining_jobs"`
	RunningJobs       int64                             `json:"running_jobs"`
	AttentionJobs     int64                             `json:"attention_jobs"`
	AverageLatencyMs  *int64                            `json:"average_latency_ms,omitempty"`
	AverageRuntimeMs  *int64                            `json:"average_runtime_ms,omitempty"`
	OldestRemainingAt *time.Time                        `json:"oldest_remaining_at,omitempty"`
	LatestActivityAt  *time.Time                        `json:"latest_activity_at,omitempty"`
	ErrorSamples      httpapi.List[QueueErrorSampleDTO] `json:"error_samples,omitempty"`
}

// DeliveryStatsDTO is the delivery diagnostics, not file completion counts.
type DeliveryStatsDTO struct {
	Available int64                         `json:"available"`
	Scheduled int64                         `json:"scheduled"`
	Running   int64                         `json:"running"`
	Retryable int64                         `json:"retryable"`
	Completed int64                         `json:"completed"`
	Cancelled int64                         `json:"cancelled"`
	Discarded int64                         `json:"discarded"`
	Queues    httpapi.List[QueueSummaryDTO] `json:"queues"`
}

func summaryDTO(s processing.Summary) Summary {
	out := Summary{
		GeneratedAt: s.GeneratedAt,
		Overview: Overview{
			MediaTotal: s.Overview.MediaTotal, MediaInProgress: s.Overview.MediaInProgress, Running: s.Overview.Running,
			FailedMedia: s.Overview.FailedMedia, CatalogPending: s.Overview.CatalogPending, AwaitingNode: s.Overview.AwaitingNode, LastActivityAt: s.Overview.LastActivityAt,
		},
		Stages: make(httpapi.List[StageSummary], 0, len(s.Stages)),
	}
	for _, st := range s.Stages {
		out.Stages = append(out.Stages, StageSummary{
			ID: string(st.ID), Group: string(st.Group), Unit: string(st.Unit), Status: string(st.Status),
			Remaining: st.Remaining, Queued: st.Queued, Running: st.Running, Retrying: st.Retrying, Failed: st.Failed,
			Done: st.Done, Sources: st.Sources, OldestQueuedAt: st.OldestQueuedAt, LastActivityAt: st.LastActivityAt,
			Retryable: st.Retryable,
		})
	}
	return out
}

func deliveriesDTO(d processing.Deliveries) DeliveryStatsDTO {
	out := DeliveryStatsDTO{
		Available: d.Available, Scheduled: d.Scheduled, Running: d.Running, Retryable: d.Retryable,
		Completed: d.Completed, Cancelled: d.Cancelled, Discarded: d.Discarded,
		Queues: make(httpapi.List[QueueSummaryDTO], 0, len(d.Queues)),
	}
	for _, q := range d.Queues {
		dto := QueueSummaryDTO{
			Name: q.Name, TotalJobs: q.TotalJobs, ProcessedJobs: q.ProcessedJobs, RemainingJobs: q.RemainingJobs,
			RunningJobs: q.RunningJobs, AttentionJobs: q.AttentionJobs, AverageLatencyMs: q.AverageLatencyMs,
			AverageRuntimeMs: q.AverageRuntimeMs, OldestRemainingAt: q.OldestRemainingAt, LatestActivityAt: q.LatestActivityAt,
		}
		for _, s := range q.ErrorSamples {
			dto.ErrorSamples = append(dto.ErrorSamples, QueueErrorSampleDTO{
				JobID: s.JobID, Kind: s.Kind, State: s.State, Attempt: s.Attempt, MaxAttempts: s.MaxAttempts, LastError: s.LastError,
				CreatedAt: s.CreatedAt, ScheduledAt: s.ScheduledAt, AttemptedAt: s.AttemptedAt, FinalizedAt: s.FinalizedAt,
			})
		}
		out.Queues = append(out.Queues, dto)
	}
	return out
}

func itemsDTO(p processing.ItemsPage) ItemsPage {
	out := ItemsPage{Items: make(httpapi.List[Item], 0, len(p.Items)), NextCursor: p.NextCursor}
	for _, it := range p.Items {
		out.Items = append(out.Items, Item{
			SubjectID: it.SubjectID, AssetID: it.AssetID, Label: it.Label, ReasonCode: it.ReasonCode,
			Attempts: it.Attempts, UpdatedAt: it.UpdatedAt,
		})
	}
	return out
}

// refuse is the refusal of a stage error: an unknown stage is not found, a
// stage with no retry a conflict; anything else is the caller's to log.
func refuse(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, processing.ErrUnknownStage):
		return problem.Refuse(problem.AboutNotFound, err)
	case errors.Is(err, processing.ErrNotRetryable):
		return problem.Refuse(problem.AboutConflict, err)
	}
	return err
}

func own(reads Reads, c *httpapi.Call, _ *struct{}) (*OwnStateOutput, error) {
	p, err := c.RequirePrincipal()
	if err != nil {
		return nil, err
	}
	m, err := reads.Of(c.Read.Reader, c.Deadline(wait.ReadSnapshot), p.User)
	if err != nil {
		return nil, err
	}
	return &OwnStateOutput{Body: ProcessingStateDTO{State: string(m.Overall()), Waiting: m.InProgress, Failed: m.Failed}}, nil
}

// summary is GET /api/v1/admin/processing (legacy: processing.go:50-65).
func summary(svc Reads, c *httpapi.Call, _ *struct{}) (*SummaryOutput, error) {
	s, err := svc.Summary(c.Read.Reader, c.Deadline(wait.ReadSnapshot))
	if err != nil {
		return nil, err
	}
	return &SummaryOutput{Body: summaryDTO(s)}, nil
}

// diagnostics is GET /api/v1/admin/processing/diagnostics (legacy:
// processing.go:67-84).
func diagnostics(svc Reads, _ *httpapi.Call, in *DiagnosticsInput) (*DiagnosticsOutput, error) {
	return &DiagnosticsOutput{Body: deliveriesDTO(svc.Deliveries(in.ErrorLimit))}, nil
}

// stageItems is GET /api/v1/admin/processing/stages/{stage}/items (legacy:
// processing.go:86-104).
func stageItems(svc Reads, c *httpapi.Call, in *StageItemsInput) (*StageItemsOutput, error) {
	page, err := svc.Items(c.Read.Reader, c.Deadline(wait.ReadSnapshot), processing.StageID(in.Stage), processing.ItemState(in.State), in.Limit, in.Cursor)
	if err != nil {
		return nil, refuse(err)
	}
	return &StageItemsOutput{Body: itemsDTO(page)}, nil
}

// stageRetry is POST /api/v1/admin/processing/stages/{stage}/retry (legacy:
// processing.go:106-131).
func stageRetry(svc Writes, c *httpapi.Call, in *StageRetryInput) (*StageRetryOutput, error) {
	r, err := svc.Retry(c.Deadline(wait.WriteForeground), processing.StageID(in.Stage))
	if err != nil {
		return nil, refuse(err)
	}
	out := RetryResult{Accepted: r.Accepted, Remaining: r.Remaining}
	if r.ReceiptID != "" {
		out.ReceiptID = &r.ReceiptID
	}
	return &StageRetryOutput{Body: out}, nil
}
