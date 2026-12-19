package wait

import "sync"

// Queue is a bounded FIFO. Close ends it: Put and TryPut answer ErrClosed and
// false at once (amendment 333); Take drains what is left, then answers
// ErrClosed.
type Queue[T any] struct {
	mu     sync.Mutex
	cap    int
	items  []T
	closed bool
	ch     chan struct{} // closed and replaced on every change of state
}

// NewQueue makes a queue of the given capacity (at least 1).
func NewQueue[T any](capacity int) *Queue[T] {
	if capacity < 1 {
		capacity = 1
	}
	return &Queue[T]{cap: capacity, ch: make(chan struct{})}
}

// changed wakes every parked caller; q.mu is held.
func (q *Queue[T]) changed() {
	close(q.ch)
	q.ch = make(chan struct{})
}

// Put adds v, waiting for room until d ends.
func (q *Queue[T]) Put(d Deadline, v T) error {
	var res error
	err := d.await(func() (bool, <-chan struct{}) {
		q.mu.Lock()
		defer q.mu.Unlock()
		switch {
		case q.closed:
			res = ErrClosed
			return true, nil
		case len(q.items) < q.cap:
			q.items = append(q.items, v)
			q.changed()
			return true, nil
		}
		return false, q.ch
	})
	if err != nil {
		return err
	}
	return res
}

// TryPut adds v if there is room and the queue is open.
func (q *Queue[T]) TryPut(v T) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed || len(q.items) >= q.cap {
		return false
	}
	q.items = append(q.items, v)
	q.changed()
	return true
}

// Take removes the oldest item, waiting for one until d ends.
func (q *Queue[T]) Take(d Deadline) (T, error) {
	var v T
	var res error
	err := d.await(func() (bool, <-chan struct{}) {
		q.mu.Lock()
		defer q.mu.Unlock()
		if len(q.items) > 0 {
			v = q.items[0]
			var zero T
			q.items[0] = zero
			q.items = q.items[1:]
			q.changed()
			return true, nil
		}
		if q.closed {
			res = ErrClosed
			return true, nil
		}
		return false, q.ch
	})
	if err != nil {
		var zero T
		return zero, err
	}
	return v, res
}

// Close ends the queue and wakes every parked caller. Further calls do nothing.
func (q *Queue[T]) Close() {
	q.mu.Lock()
	defer q.mu.Unlock()
	if !q.closed {
		q.closed = true
		q.changed()
	}
}

// Len is the number of items waiting.
func (q *Queue[T]) Len() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.items)
}
