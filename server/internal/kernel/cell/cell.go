// Package cell holds in-memory state that cannot wait (DESIGN 6.4). A Cell
// is the only mutex of the server: the literal given to Do runs alone on the
// value, and rule cell-leaf keeps it from waiting, transacting, touching a
// file or entering another cell, so a cell is a leaf of the wait order.
package cell

import "sync"

// Cell guards one value.
type Cell[T any] struct {
	mu sync.Mutex
	v  T
}

// New returns a cell holding v.
func New[T any](v T) *Cell[T] { return &Cell[T]{v: v} }

// Do runs f alone on the value and returns what f returns. A panic in f
// releases the cell and propagates.
func Do[T, R any](c *Cell[T], f func(*T) R) R {
	c.mu.Lock()
	defer c.mu.Unlock()
	return f(&c.v)
}
