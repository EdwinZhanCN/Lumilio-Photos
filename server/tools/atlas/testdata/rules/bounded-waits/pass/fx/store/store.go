package store

import (
	"context"

	"fx/lease"
)

// Waiter waits for something.
type Waiter interface {
	Wait(ctx context.Context) error
}

// LeaseWaiter waits for a lease.
type LeaseWaiter struct{ Lock *lease.Lock }

// Wait forwards its caller's context to the lease.
func (w LeaseWaiter) Wait(ctx context.Context) error {
	release, err := w.Lock.Acquire(ctx)
	if err == nil {
		release()
	}
	return err
}
