package processing

import (
	"time"

	"lumilio.dev/server/internal/work/states"
)

// DefaultErrorSamples and MaxErrorSamples bound the recent errors Deliveries
// attaches to each queue.
const (
	DefaultErrorSamples = 5
	MaxErrorSamples     = 20
)

// ClampErrorSamples is the number of error samples per queue for a requested
// count: a negative one is DefaultErrorSamples, and one above MaxErrorSamples
// is the maximum (legacy: deliveries.go).
func ClampErrorSamples(requested int) int {
	if requested < 0 {
		return DefaultErrorSamples
	}
	return min(requested, MaxErrorSamples)
}

// DeliveryError is a recent retryable, cancelled or discarded delivery.
type DeliveryError struct {
	JobID       int64
	Kind        string
	State       string
	Attempt     int
	MaxAttempts int
	LastError   string
	CreatedAt   time.Time
	ScheduledAt time.Time
	AttemptedAt *time.Time
	FinalizedAt *time.Time
}

// QueueActivity is one queue's aggregated deliveries.
type QueueActivity struct {
	Name              string
	TotalJobs         int64
	ProcessedJobs     int64
	RemainingJobs     int64
	RunningJobs       int64
	AttentionJobs     int64
	AverageLatencyMs  *int64
	AverageRuntimeMs  *int64
	OldestRemainingAt *time.Time
	LatestActivityAt  *time.Time
	ErrorSamples      []DeliveryError
}

// Deliveries are the ledger's delivery records: totals by state and per-queue
// activity. They describe job execution, not file progress, and are
// disposable diagnostics, never product truth.
type Deliveries struct {
	Available, Scheduled, Running, Retryable, Completed, Cancelled, Discarded int64
	Queues                                                                    []QueueActivity
}

// millis is a duration in whole milliseconds, half up (legacy:
// nullableMillis).
func millis(d *time.Duration) *int64 {
	if d == nil {
		return nil
	}
	v := int64(float64(d.Microseconds())/1000.0 + 0.5)
	return &v
}

// DeliveriesOf is the diagnostics of the ledger's snapshot with up to
// errorSamples recent errors on each queue (clamp the request first).
func DeliveriesOf(l states.LedgerFacts, errorSamples int) Deliveries {
	out := Deliveries{
		Available: l.Available, Scheduled: l.Scheduled, Running: l.Running, Retryable: l.Retryable,
		Completed: l.Completed, Cancelled: l.Cancelled, Discarded: l.Discarded,
		Queues: make([]QueueActivity, 0, len(l.Queues)),
	}
	for _, q := range l.Queues {
		qa := QueueActivity{
			Name: q.Name, TotalJobs: q.Total, ProcessedJobs: q.Processed, RemainingJobs: q.Remaining,
			RunningJobs: q.Running, AttentionJobs: q.Attention,
			AverageLatencyMs: millis(q.AverageLatency), AverageRuntimeMs: millis(q.AverageRuntime),
			OldestRemainingAt: q.OldestRemaining, LatestActivityAt: q.LatestActivity,
		}
		for i, s := range q.Samples {
			if i == errorSamples {
				break
			}
			qa.ErrorSamples = append(qa.ErrorSamples, DeliveryError{
				JobID: s.ID, Kind: s.Kind, State: string(s.State), Attempt: s.Attempt, MaxAttempts: s.MaxAttempts,
				LastError: s.LastError, CreatedAt: s.CreatedAt, ScheduledAt: s.ScheduledAt,
				AttemptedAt: s.AttemptedAt, FinalizedAt: s.FinalizedAt,
			})
		}
		out.Queues = append(out.Queues, qa)
	}
	return out
}
