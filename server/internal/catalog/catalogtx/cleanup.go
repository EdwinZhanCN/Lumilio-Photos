package catalogtx

import (
	"context"
	"time"
)

// CleanupWait bounds cleanup that must still land after its caller's context
// ended: ending a maintenance or activity marker, finishing an Agent run, or
// removing a staged file. It bounds the wait for SQLite's writer or for the
// Repository lease such cleanup needs.
const CleanupWait = 30 * time.Second

// CleanupContext returns a context that keeps ctx's values but not its
// cancellation and ends after CleanupWait. Cleanup runs even when the request
// or job that needs it was cancelled, and it still never waits without a
// deadline (the Atlas bounded-waits rule rejects context.Background and
// context.WithoutCancel at a wait). The caller must call the cancel function.
func CleanupContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), CleanupWait)
}
