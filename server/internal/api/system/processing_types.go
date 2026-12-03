package system

import (
	"time"

	"server/internal/work/processing"
)

// DeliveryStatsDTO contains queue execution diagnostics, not file completion counts.
type DeliveryStatsDTO struct {
	Available int64             `json:"available"`
	Scheduled int64             `json:"scheduled"`
	Running   int64             `json:"running"`
	Retryable int64             `json:"retryable"`
	Completed int64             `json:"completed"`
	Cancelled int64             `json:"cancelled"`
	Discarded int64             `json:"discarded"`
	Queues    []QueueSummaryDTO `json:"queues"`
}

// QueueSummaryDTO represents a single queue's aggregated activity.
type QueueSummaryDTO struct {
	Name              string                `json:"name"`
	TotalJobs         int64                 `json:"total_jobs"`
	ProcessedJobs     int64                 `json:"processed_jobs"`
	RemainingJobs     int64                 `json:"remaining_jobs"`
	RunningJobs       int64                 `json:"running_jobs"`
	AttentionJobs     int64                 `json:"attention_jobs"`
	AverageLatencyMs  *int64                `json:"average_latency_ms,omitempty"`
	AverageRuntimeMs  *int64                `json:"average_runtime_ms,omitempty"`
	OldestRemainingAt *time.Time            `json:"oldest_remaining_at,omitempty"`
	LatestActivityAt  *time.Time            `json:"latest_activity_at,omitempty"`
	ErrorSamples      []QueueErrorSampleDTO `json:"error_samples,omitempty"`
}

// QueueErrorSampleDTO represents a recent failed or retryable job for a queue.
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

// ToDeliveryStatsDTO converts River's delivery diagnostics to their wire
// shape.
func ToDeliveryStatsDTO(deliveries processing.Deliveries) DeliveryStatsDTO {
	queues := make([]QueueSummaryDTO, 0, len(deliveries.Queues))
	for _, queue := range deliveries.Queues {
		var samples []QueueErrorSampleDTO
		for _, sample := range queue.ErrorSamples {
			samples = append(samples, QueueErrorSampleDTO(sample))
		}
		queues = append(queues, QueueSummaryDTO{
			Name:              queue.Name,
			TotalJobs:         queue.TotalJobs,
			ProcessedJobs:     queue.ProcessedJobs,
			RemainingJobs:     queue.RemainingJobs,
			RunningJobs:       queue.RunningJobs,
			AttentionJobs:     queue.AttentionJobs,
			AverageLatencyMs:  queue.AverageLatencyMs,
			AverageRuntimeMs:  queue.AverageRuntimeMs,
			OldestRemainingAt: queue.OldestRemainingAt,
			LatestActivityAt:  queue.LatestActivityAt,
			ErrorSamples:      samples,
		})
	}
	return DeliveryStatsDTO{
		Available: deliveries.Available,
		Scheduled: deliveries.Scheduled,
		Running:   deliveries.Running,
		Retryable: deliveries.Retryable,
		Completed: deliveries.Completed,
		Cancelled: deliveries.Cancelled,
		Discarded: deliveries.Discarded,
		Queues:    queues,
	}
}
