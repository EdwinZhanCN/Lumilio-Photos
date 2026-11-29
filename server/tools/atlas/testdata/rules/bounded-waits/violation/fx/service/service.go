package service

import (
	"context"

	"fx/lease"
	"fx/repo"
	"fx/store"
)

type key struct{}

// Direct waits on a context that never ends.
func Direct(l *lease.Lock) { _, _ = l.Acquire(context.Background()) }

// Todo waits on a placeholder context.
func Todo(l *lease.Lock) { _, _ = l.Acquire(context.TODO()) }

// Detached drops its caller's deadline.
func Detached(ctx context.Context, l *lease.Lock) { _, _ = l.Acquire(context.WithoutCancel(ctx)) }

// Valued adds a value to a context that never ends.
func Valued(l *lease.Lock) {
	_, _ = l.Acquire(context.WithValue(context.Background(), key{}, 1))
}

// Local passes a context that never ends through a variable.
func Local(l *lease.Lock) {
	ctx := context.Background()
	_, _ = l.Acquire(ctx)
}

// forward is not blamed: it passes on whatever its caller gave it.
func forward(ctx context.Context, l *lease.Lock) { _, _ = l.Acquire(ctx) }

// Caller gives forward a context that never ends.
func Caller(l *lease.Lock) { forward(context.Background(), l) }

// Interface waits through a module interface.
func Interface(w store.Waiter) { _ = w.Wait(context.Background()) }

// Write waits for the SQLite writer on a context that never ends.
func Write(q *repo.Queries) { _ = q.DeleteAsset(context.Background(), 1) }

// Read is not a wait for the writer.
func Read(q *repo.Queries) { _, _ = q.CountAssets(context.Background()) }
