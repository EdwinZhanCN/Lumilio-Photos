// Package access is the in-process access state of every Repository and
// Storage Location: runtime ownership of a path (an OS lock file), lifecycle
// leases and access barriers (DESIGN 6.6, resources 1 to 3). The decisions are
// the state tables of internal/repofs/states; this package holds their state
// in one cell, wakes waiters through one signal, and touches lock files only
// outside the cell.
package access

import (
	"errors"
	"fmt"

	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/native/hostfs"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/states"
)

var (
	// ErrBusy is repository/busy: a handle refused by a barrier, or a lease or
	// drain whose wait ended. It is repofs.ErrBusy, so one test matches both.
	ErrBusy = repofs.ErrBusy
	// ErrStopped: Quiesce ran; no lifecycle lease can be taken any more. It is
	// answered as repository/busy.
	ErrStopped = fmt.Errorf("access: the generation is quiescing: %w", ErrBusy)
	// ErrContended: another process holds the lock file of the path.
	ErrContended = errors.New("access: the path is owned by another process")
	// ErrNoLease: an ownership change was asked without a live lease.
	ErrNoLease = errors.New("access: ownership changes need a live lifecycle lease")
	// ErrBarrierLeft: a drain or commit on a barrier that was left.
	ErrBarrierLeft = errors.New("access: the barrier was already left")
	// ErrNotQuiesced: ReleaseAll without both proofs, or proofs of another coordinator.
	ErrNotQuiesced = errors.New("access: ownership is released only after Quiesce and a complete join")
)

type state struct {
	// seq is the cutover sequence: 0 when New makes the state, raised by one
	// by every Barrier.Commit (DESIGN 11, amendment 530).
	seq       uint64
	gates     map[id.ID]*states.Gate
	locations map[id.ID]int // barriers entered on a Storage Location
	leases    map[string]*states.Lease
	next      states.Ticket
	active    int // lifecycle calls in flight or leases held
	stopped   bool
	own       *states.Ownership
	locks     map[string]*hostfs.Lock
	lockSeq   uint64
	holders   map[string]struct{} // activity holders registered by WithActivity
}

// Coordinator is the access state of one generation. A quiesced coordinator is
// never reused (DESIGN 8.3, amendment 333).
type Coordinator struct {
	clock clock.Clock
	st    *cell.Cell[state]
	sig   wait.Signal // notified on every change a waiter may be waiting for
}

// New makes the coordinator of a generation: no gates, no leases, ownership off.
func New(c clock.Clock) *Coordinator {
	return &Coordinator{clock: c, st: cell.New(state{
		gates:     map[id.ID]*states.Gate{},
		locations: map[id.ID]int{},
		leases:    map[string]*states.Lease{},
		own:       states.NewOwnership(),
		locks:     map[string]*hostfs.Lock{},
		holders:   map[string]struct{}{},
	})}
}
