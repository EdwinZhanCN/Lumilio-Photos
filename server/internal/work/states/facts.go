package states

import "time"

// LedgerFacts is the one snapshot of the ledger (amendment 251): the number
// of deliveries per state, the activity of each queue and the recent error
// samples. processing.Summarize reads it; it is a disposable diagnostic, never
// product truth (legacy: server/internal/work/processing/deliveries.go).
type LedgerFacts struct {
	Available int64
	Scheduled int64
	Running   int64
	Retryable int64
	Completed int64
	Cancelled int64
	Discarded int64
	Queues    []QueueFacts
	// Groups are the deliveries per kind and projection kind
	// (legacy: server/internal/work/jobs/deliveries.go).
	Groups []GroupFacts
}

// QueueFacts is one queue's aggregated deliveries.
type QueueFacts struct {
	Name            string
	Total           int64
	Processed       int64
	Remaining       int64
	Running         int64
	Attention       int64
	AverageLatency  *time.Duration
	AverageRuntime  *time.Duration
	OldestRemaining *time.Time
	LatestActivity  *time.Time
	// Samples are the most recent retryable, cancelled and discarded
	// deliveries, newest first.
	Samples []ErrorSample
}

// ErrorSample is a recent retryable, cancelled or discarded delivery.
type ErrorSample struct {
	ID          int64
	Kind        string
	State       JobState
	Attempt     int
	MaxAttempts int
	LastError   string
	CreatedAt   time.Time
	ScheduledAt time.Time
	AttemptedAt *time.Time
	FinalizedAt *time.Time
}

// GroupFacts is the running and retryable count of one kind (and projection
// kind) and when it last did something.
type GroupFacts struct {
	Kind         string
	Group        string
	Running      int64
	Retryable    int64
	LastActivity *time.Time
}
