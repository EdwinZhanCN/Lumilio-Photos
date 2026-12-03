package processing

import (
	"context"
	"database/sql"
	"time"
)

// DefaultErrorSamples and MaxErrorSamples bound the recent errors
// [Reader.Deliveries] attaches to each queue.
const (
	DefaultErrorSamples = 5
	MaxErrorSamples     = 20
)

// Deliveries are River's delivery records: totals by state and per-queue
// activity. They describe job execution, not file progress, and are
// disposable diagnostics, never product truth.
type Deliveries struct {
	Available int64
	Scheduled int64
	Running   int64
	Retryable int64
	Completed int64
	Cancelled int64
	Discarded int64
	Queues    []QueueActivity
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

// DeliveryError is a recent retryable, cancelled, or discarded delivery of a
// queue.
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

// ClampErrorSamples is the number of error samples per queue for a
// requested count: a negative one is [DefaultErrorSamples], and one above
// [MaxErrorSamples] is the maximum.
func ClampErrorSamples(requested int) int {
	if requested < 0 {
		return DefaultErrorSamples
	}
	return min(requested, MaxErrorSamples)
}

// Deliveries reads River's delivery totals and per-queue activity from the
// QueueDB, with up to errorSamples recent errors per queue.
func (r *Reader) Deliveries(ctx context.Context, errorSamples int) (Deliveries, error) {
	queues, err := r.queueActivity(ctx)
	if err != nil {
		return Deliveries{}, err
	}
	if len(queues) > 0 && errorSamples > 0 {
		if err := r.attachDeliveryErrors(ctx, queues, errorSamples); err != nil {
			return Deliveries{}, err
		}
	}
	deliveries := Deliveries{Queues: queues}
	err = r.queue.Statements().QueryRowContext(ctx, `SELECT
 COUNT(*) FILTER (WHERE state='available'), COUNT(*) FILTER (WHERE state='scheduled'),
 COUNT(*) FILTER (WHERE state='running'), COUNT(*) FILTER (WHERE state='retryable'),
 COUNT(*) FILTER (WHERE state='completed'), COUNT(*) FILTER (WHERE state='cancelled'),
 COUNT(*) FILTER (WHERE state='discarded') FROM river_job`).Scan(
		&deliveries.Available, &deliveries.Scheduled, &deliveries.Running, &deliveries.Retryable,
		&deliveries.Completed, &deliveries.Cancelled, &deliveries.Discarded)
	if err != nil {
		return Deliveries{}, err
	}
	return deliveries, nil
}

func (r *Reader) queueActivity(ctx context.Context) ([]QueueActivity, error) {
	const query = `
WITH queue_names AS (
  SELECT name FROM river_queue
  UNION
  SELECT DISTINCT queue AS name FROM river_job
)
SELECT
  qn.name,
  COUNT(j.id) AS total_jobs,
  COUNT(j.id) FILTER (WHERE j.state = 'completed') AS processed_jobs,
  COUNT(j.id) FILTER (WHERE j.state IN ('available', 'scheduled', 'running', 'retryable')) AS remaining_jobs,
  COUNT(j.id) FILTER (WHERE j.state = 'running') AS running_jobs,
  COUNT(j.id) FILTER (WHERE j.state IN ('retryable', 'cancelled', 'discarded')) AS attention_jobs,
  AVG((julianday(j.finalized_at) - julianday(j.created_at)) * 86400000.0)
    FILTER (WHERE j.finalized_at IS NOT NULL) AS average_latency_ms,
  AVG((julianday(j.finalized_at) - julianday(j.attempted_at)) * 86400000.0)
    FILTER (WHERE j.finalized_at IS NOT NULL AND j.attempted_at IS NOT NULL) AS average_runtime_ms,
  CAST(
    unixepoch(
      MIN(j.created_at) FILTER (
        WHERE j.state IN ('available', 'scheduled', 'running', 'retryable')
      ),
      'subsec'
    ) * 1000000
    AS INTEGER
  ) AS oldest_remaining_micros,
  CAST(
    unixepoch(
      COALESCE(
        MAX(max(
          j.created_at,
          j.scheduled_at,
          coalesce(j.attempted_at, j.created_at),
          coalesce(j.finalized_at, j.created_at)
        )),
        MAX(rq.updated_at)
      ),
      'subsec'
    ) * 1000000
    AS INTEGER
  ) AS latest_activity_micros
FROM queue_names qn
LEFT JOIN river_queue rq ON rq.name = qn.name
LEFT JOIN river_job j ON j.queue = qn.name
GROUP BY qn.name
ORDER BY
  attention_jobs DESC,
  remaining_jobs DESC,
  latest_activity_micros IS NULL,
  latest_activity_micros DESC,
  qn.name
`

	rows, err := r.queue.Statements().QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	queues := make([]QueueActivity, 0)
	for rows.Next() {
		var queue QueueActivity
		var averageLatency sql.NullFloat64
		var averageRuntime sql.NullFloat64
		var oldestRemaining sql.NullInt64
		var latestActivity sql.NullInt64

		if err := rows.Scan(
			&queue.Name,
			&queue.TotalJobs,
			&queue.ProcessedJobs,
			&queue.RemainingJobs,
			&queue.RunningJobs,
			&queue.AttentionJobs,
			&averageLatency,
			&averageRuntime,
			&oldestRemaining,
			&latestActivity,
		); err != nil {
			return nil, err
		}

		queue.AverageLatencyMs = nullableMillis(averageLatency)
		queue.AverageRuntimeMs = nullableMillis(averageRuntime)
		queue.OldestRemainingAt = nullableUnixMicros(oldestRemaining)
		queue.LatestActivityAt = nullableUnixMicros(latestActivity)
		queues = append(queues, queue)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return queues, nil
}

func (r *Reader) attachDeliveryErrors(ctx context.Context, queues []QueueActivity, limit int) error {
	const query = `
WITH ranked_errors AS (
  SELECT
    queue,
    id,
    kind,
    state,
    attempt,
    max_attempts,
    created_at,
    scheduled_at,
    attempted_at,
    finalized_at,
    COALESCE(json_extract(errors, '$[#-1].error'), '') AS last_error,
    row_number() OVER (
      PARTITION BY queue
      ORDER BY COALESCE(attempted_at, finalized_at, created_at) DESC, id DESC
    ) AS rn
  FROM river_job
  WHERE state IN ('retryable', 'cancelled', 'discarded')
)
SELECT
  queue,
  id,
  kind,
  state,
  attempt,
  max_attempts,
  CAST(unixepoch(created_at, 'subsec') * 1000000 AS INTEGER) AS created_at_micros,
  CAST(unixepoch(scheduled_at, 'subsec') * 1000000 AS INTEGER) AS scheduled_at_micros,
  CAST(unixepoch(attempted_at, 'subsec') * 1000000 AS INTEGER) AS attempted_at_micros,
  CAST(unixepoch(finalized_at, 'subsec') * 1000000 AS INTEGER) AS finalized_at_micros,
  last_error
FROM ranked_errors
WHERE rn <= ?
ORDER BY queue, rn
`

	rows, err := r.queue.Statements().QueryContext(ctx, query, limit)
	if err != nil {
		return err
	}
	defer rows.Close()

	samplesByQueue := make(map[string][]DeliveryError)
	for rows.Next() {
		var queueName string
		var sample DeliveryError
		var createdAt int64
		var scheduledAt int64
		var attemptedAt sql.NullInt64
		var finalizedAt sql.NullInt64

		if err := rows.Scan(
			&queueName,
			&sample.JobID,
			&sample.Kind,
			&sample.State,
			&sample.Attempt,
			&sample.MaxAttempts,
			&createdAt,
			&scheduledAt,
			&attemptedAt,
			&finalizedAt,
			&sample.LastError,
		); err != nil {
			return err
		}

		sample.CreatedAt = time.UnixMicro(createdAt).UTC()
		sample.ScheduledAt = time.UnixMicro(scheduledAt).UTC()
		sample.AttemptedAt = nullableUnixMicros(attemptedAt)
		sample.FinalizedAt = nullableUnixMicros(finalizedAt)
		samplesByQueue[queueName] = append(samplesByQueue[queueName], sample)
	}
	if err := rows.Err(); err != nil {
		return err
	}

	for i := range queues {
		queues[i].ErrorSamples = samplesByQueue[queues[i].Name]
	}

	return nil
}

func nullableMillis(value sql.NullFloat64) *int64 {
	if !value.Valid {
		return nil
	}
	millis := int64(value.Float64 + 0.5)
	return &millis
}

func nullableUnixMicros(value sql.NullInt64) *time.Time {
	if !value.Valid {
		return nil
	}
	timestamp := time.UnixMicro(value.Int64).UTC()
	return &timestamp
}
