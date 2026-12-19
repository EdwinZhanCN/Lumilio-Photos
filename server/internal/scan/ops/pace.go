package ops

import (
	"math/rand/v2"
	"time"
)

// The batch sizing of a walk (legacy: scan/scanner.go): a batch is kept near
// the time one writer transaction may hold the writer, so a slow disk gets
// smaller batches instead of longer holds.
const (
	startBatchRows = 64
	minBatchRows   = 16
	batchTarget    = 10 * time.Millisecond
)

// Sizer adapts the walk's write batch to the measured cost per row: it halves
// after a transaction slower than the target and doubles after one well under
// it. The zero value starts at 64 rows. A walk turn owns one.
type Sizer struct{ rows int }

// Size is the rows of the next batch.
func (s *Sizer) Size() int {
	if s.rows == 0 {
		s.rows = startBatchRows
	}
	return s.rows
}

// Observe records that a batch of rows took took.
func (s *Sizer) Observe(rows int, took time.Duration, limit int) {
	cur := s.Size()
	switch {
	case took > batchTarget:
		s.rows = maxInt(minBatchRows, cur/2)
	case took < batchTarget/2 && rows >= cur:
		s.rows = minInt(limit, cur*2)
	}
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// PeriodicDelay is the next periodic full-scan delay: the interval with
// Syncthing's 3/4 to 5/4 jitter, so Repositories do not scan in lockstep
// (legacy: scan.PeriodicDelay). draw returns a number in [0, n].
func PeriodicDelay(interval time.Duration, draw func(n int64) int64) time.Duration {
	if interval <= 0 {
		return interval
	}
	return interval*3/4 + time.Duration(draw(int64(interval)/2))
}

// drawer is the generator the periodic loop draws its jitter from, seeded once
// per loop from the clock.
func drawer(seed uint64) func(n int64) int64 {
	r := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	return func(n int64) int64 { return r.Int64N(n + 1) }
}
