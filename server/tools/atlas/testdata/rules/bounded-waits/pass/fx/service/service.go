package service

import (
	"context"
	"time"

	"fx/lease"
	"fx/repo"
	"fx/store"
)

// Handler forwards a request context; it has no caller in the module.
func Handler(ctx context.Context, l *lease.Lock) { _, _ = l.Acquire(ctx) }

// Bounded gives a detached context a deadline.
func Bounded(ctx context.Context, l *lease.Lock) {
	bounded, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	defer cancel()
	_, _ = l.Acquire(bounded)
}

// Cancellable waits on a context its owner can cancel.
func Cancellable(l *lease.Lock) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, _ = l.Acquire(ctx)
}

// Interface waits through a module interface on a bounded context.
func Interface(w store.Waiter) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = w.Wait(ctx)
}

// Read is not a wait for the writer.
func Read(q *repo.Queries) { _, _ = q.CountAssets(context.Background()) }
