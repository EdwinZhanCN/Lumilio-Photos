package queue

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/riverqueue/river/riverdriver"
	"github.com/riverqueue/river/rivertype"
)

// requeueBatch bounds one requeue transaction on the QueueDB.
const requeueBatch = 256

// OrphanedJobError is the attempt error a requeued job records.
const OrphanedJobError = "the Server stopped while the job was running; requeued at startup"

// RequeueResult counts what RequeueOrphanedJobs did with the jobs a stopped
// Server left running.
type RequeueResult struct {
	Requeued  int
	Discarded int
	Cancelled int
}

// RequeueOrphanedJobs returns every River job left running by a Server that
// stopped without finishing it to available, so it runs again right after
// startup instead of waiting out River's stuck-job rescue (an hour). It is
// the startup counterpart of River's JobRescuer and decides like it: a job
// whose cancellation was requested becomes cancelled, a job on its last
// attempt is discarded, and every other job becomes available now with the
// forced stop recorded as its attempt's error.
//
// It must run only once this process has proved that no other process owns
// the QueueDB, and before the River client starts: a job running in a live
// client looks the same as an orphan, and River's rescue update does not
// re-check the state. The Server proves the ownership with its QueueDB
// ownership lock.
func RequeueOrphanedJobs(ctx context.Context, driver riverdriver.Driver[*sql.Tx], now time.Time) (RequeueResult, error) {
	var result RequeueResult
	if driver == nil {
		return result, fmt.Errorf("requeue orphaned jobs: River requires the QueueDB driver")
	}
	executor := driver.GetExecutor()
	now = now.UTC()
	var afterID int64
	for {
		stuck, err := executor.JobGetStuck(ctx, &riverdriver.JobGetStuckParams{
			AfterID: afterID, Max: requeueBatch, StuckHorizon: now.Add(time.Second),
		})
		if err != nil {
			return result, fmt.Errorf("list orphaned River jobs: %w", err)
		}
		if len(stuck) == 0 {
			return result, nil
		}
		afterID = stuck[len(stuck)-1].ID
		params := &riverdriver.JobRescueManyParams{StuckHorizon: now.Add(time.Second)}
		for _, job := range stuck {
			encoded, err := json.Marshal(rivertype.AttemptError{At: now, Attempt: max(job.Attempt, 0), Error: OrphanedJobError})
			if err != nil {
				return result, err
			}
			var metadata struct {
				CancelAttemptedAt time.Time `json:"cancel_attempted_at"`
			}
			if err := json.Unmarshal(job.Metadata, &metadata); err != nil {
				return result, fmt.Errorf("read River job %d metadata: %w", job.ID, err)
			}
			state, finalizedAt, scheduledAt := rivertype.JobStateAvailable, (*time.Time)(nil), now
			switch {
			case !metadata.CancelAttemptedAt.IsZero():
				state, finalizedAt, scheduledAt = rivertype.JobStateCancelled, &now, job.ScheduledAt
				result.Cancelled++
			case job.Attempt >= job.MaxAttempts:
				state, finalizedAt, scheduledAt = rivertype.JobStateDiscarded, &now, job.ScheduledAt
				result.Discarded++
			default:
				result.Requeued++
			}
			params.ID = append(params.ID, job.ID)
			params.Error = append(params.Error, encoded)
			params.FinalizedAt = append(params.FinalizedAt, finalizedAt)
			params.ScheduledAt = append(params.ScheduledAt, scheduledAt)
			params.State = append(params.State, string(state))
		}
		if _, err := executor.JobRescueMany(ctx, params); err != nil {
			return result, fmt.Errorf("requeue orphaned River jobs: %w", err)
		}
		if len(stuck) < requeueBatch {
			return result, nil
		}
	}
}
