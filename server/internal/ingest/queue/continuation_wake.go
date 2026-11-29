package queue

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/riverqueue/river/riverdriver"
	"github.com/riverqueue/river/rivertype"
)

// continuationWake carries committed wake hints to the local listener: jobs a
// worker snoozed briefly, and jobs this process inserted. River sends at most
// one insert notification per queue per fetch cooldown, so the second insert
// of a burst would otherwise wait for the fetch poll; a local hint per
// committed insert reaches the producer, whose own debounce still bounds the
// fetch rate. A timer per Wait call covers all pending jobs; no detached
// timer goroutines or QueueDB writes are needed. Durable jobs and fallback
// polling own recovery.
type continuationWake struct {
	mu      sync.Mutex
	due     map[int64]continuationDeadline
	changed chan struct{}
}
type continuationDeadline struct {
	queue string
	at    time.Time
}

func newContinuationWake() *continuationWake {
	return &continuationWake{due: make(map[int64]continuationDeadline), changed: make(chan struct{}, 1)}
}
func (w *continuationWake) add(rows []*rivertype.JobRow) {
	w.mu.Lock()
	for _, row := range rows {
		if row.State == rivertype.JobStateAvailable {
			w.due[row.ID] = continuationDeadline{row.Queue, row.ScheduledAt}
		} else {
			delete(w.due, row.ID)
		}
	}
	w.mu.Unlock()
	select {
	case w.changed <- struct{}{}:
	default:
	}
}
func (w *continuationWake) next(now time.Time) (*riverdriver.Notification, time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	var earliest time.Time
	var queue string
	for _, d := range w.due {
		if !d.at.After(now) {
			queue = d.queue
			break
		}
		if earliest.IsZero() || d.at.Before(earliest) {
			earliest = d.at
		}
	}
	if queue == "" {
		return nil, earliest
	}
	for id, d := range w.due {
		if d.queue == queue && !d.at.After(now) {
			delete(w.due, id)
		}
	}
	payload, _ := json.Marshal(struct {
		Queue string `json:"queue"`
	}{queue})
	return &riverdriver.Notification{Topic: "river_insert", Payload: string(payload)}, time.Time{}
}

type continuationExecutor struct {
	riverdriver.Executor
	wake *continuationWake
	// settled, when set, runs after a committed state change has finished at
	// least one job; see New.
	settled func()
}

func (e *continuationExecutor) JobSetStateIfRunningMany(ctx context.Context, params *riverdriver.JobSetStateIfRunningManyParams) ([]*rivertype.JobRow, error) {
	rows, err := e.Executor.JobSetStateIfRunningMany(ctx, params)
	if err == nil { // upstream commits before returning
		e.wake.add(rows)
		if e.settled != nil && anyFinished(rows) {
			e.settled()
		}
	}
	return rows, err
}

// Begin wraps River's own transactions (InsertMany, the periodic enqueuer) so
// the jobs they insert reach the wake once the transaction commits.
func (e *continuationExecutor) Begin(ctx context.Context) (riverdriver.ExecutorTx, error) {
	tx, err := e.Executor.Begin(ctx)
	if err != nil {
		return nil, err
	}
	return &continuationTx{ExecutorTx: tx, wake: e.wake}, nil
}

// continuationTx records the rows a transaction inserts and hands them to the
// wake after Commit, never before: a hint for an uncommitted job would send
// the producer to fetch nothing. Rows skipped as unique duplicates are not
// new work and are left out. JobInsertFastManyNoReturning returns no rows, so
// InsertManyFast inserts keep relying on River's notification and the poll.
type continuationTx struct {
	riverdriver.ExecutorTx
	wake     *continuationWake
	inserted []*rivertype.JobRow
}

func (t *continuationTx) JobInsertFastMany(ctx context.Context, params *riverdriver.JobInsertFastManyParams) ([]*riverdriver.JobInsertFastResult, error) {
	results, err := t.ExecutorTx.JobInsertFastMany(ctx, params)
	if err == nil {
		for _, result := range results {
			if result != nil && result.Job != nil && !result.UniqueSkippedAsDuplicate {
				t.inserted = append(t.inserted, result.Job)
			}
		}
	}
	return results, err
}

func (t *continuationTx) Commit(ctx context.Context) error {
	if err := t.ExecutorTx.Commit(ctx); err != nil {
		return err
	}
	if len(t.inserted) > 0 {
		t.wake.add(t.inserted)
		t.inserted = nil
	}
	return nil
}

// anyFinished reports whether a state change left at least one job in a state
// that no longer holds its unique slot (see jobs.activeUniqueStates).
func anyFinished(rows []*rivertype.JobRow) bool {
	for _, row := range rows {
		switch row.State {
		case rivertype.JobStateCompleted, rivertype.JobStateCancelled, rivertype.JobStateDiscarded:
			return true
		}
	}
	return false
}

type continuationListener struct {
	riverdriver.Listener
	wake    *continuationWake
	pending *riverdriver.Notification
}

func (l *continuationListener) WaitForNotification(ctx context.Context) (*riverdriver.Notification, error) {
	if l.pending != nil {
		n := l.pending
		l.pending = nil
		return n, nil
	}
	child, cancel := context.WithCancel(ctx)
	type result struct {
		notification *riverdriver.Notification
		err          error
	}
	received := make(chan result, 1)
	go func() { n, err := l.Listener.WaitForNotification(child); received <- result{n, err} }()
	joined := false
	defer func() {
		cancel()
		if !joined {
			// Preserve an upstream notification racing a local wake.
			l.pending = (<-received).notification
		}
	}()
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		notification, at := l.wake.next(time.Now())
		if notification != nil {
			return notification, nil
		}
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		var due <-chan time.Time
		if !at.IsZero() {
			timer.Reset(time.Until(at))
			due = timer.C
		}
		select {
		case result := <-received:
			joined = true
			return result.notification, result.err
		case <-l.wake.changed:
		case <-due:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}
