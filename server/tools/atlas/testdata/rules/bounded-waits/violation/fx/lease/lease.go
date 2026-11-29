package lease

import "context"

// Lock is a lease that waits until its context ends.
type Lock struct{ ready chan struct{} }

// Acquire waits for the lease.
func (l *Lock) Acquire(ctx context.Context) (func(), error) {
	select {
	case <-l.ready:
		return func() {}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
