package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.uber.org/zap"

	"server/internal/catalog"
	"server/internal/ingest/queue"
	"server/internal/storage"
)

// queueOwnershipWait bounds the wait for the QueueDB ownership lock. A
// Server restarting in this process released it before run returned, so the
// wait only absorbs another process that is still shutting down.
const queueOwnershipWait = 5 * time.Second

// claimQueueOwnership takes the exclusive OS lock beside the QueueDB that
// makes this process its only owner, and returns its release. owned is false
// when the queue's filesystem has no reliable lock (a network filesystem):
// the Server then runs without the proof and leaves orphaned jobs to River's
// own stuck-job rescue. A lock another process holds fails startup: two
// Servers must never deliver one queue.
func claimQueueOwnership(ctx context.Context, queueDatabase *catalog.QueueDB, logger *zap.Logger) (release func(), owned bool, err error) {
	claimCtx, cancel := context.WithTimeout(ctx, queueOwnershipWait)
	defer cancel()
	lockPath := queueDatabase.Path + ".lock"
	release, err = storage.OSRepositoryLockProvider{}.Acquire(claimCtx, lockPath, true)
	switch {
	case err == nil:
		return release, true, nil
	case errors.Is(err, storage.ErrRepositoryLockUnsupported):
		logger.Warn("SQLite queue ownership cannot be proved on this filesystem; jobs a forced stop left running wait for River's rescue",
			zap.String("lock_path", lockPath), zap.Error(err))
		return func() {}, false, nil
	default:
		return nil, false, fmt.Errorf("claim SQLite queue ownership (another Server may be running on this queue): %w", err)
	}
}

// requeueOrphanedJobs returns the jobs a stopped Server left running to
// available, before this Server's River client starts.
func requeueOrphanedJobs(ctx context.Context, queueDatabase *catalog.QueueDB, logger *zap.Logger) error {
	result, err := queue.RequeueOrphanedJobs(ctx, queueDatabase.RiverDriver(), time.Now())
	if err != nil {
		return err
	}
	if result != (queue.RequeueResult{}) {
		logger.Info("requeued River jobs a stopped Server left running",
			zap.Int("requeued", result.Requeued), zap.Int("discarded", result.Discarded), zap.Int("cancelled", result.Cancelled))
	}
	return nil
}
