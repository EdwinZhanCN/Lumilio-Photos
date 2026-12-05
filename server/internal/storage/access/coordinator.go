package access

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
)

// ErrRepositoryBusy reports that a Repository refused a handle under a
// maintenance barrier, or that a lifecycle operation could not take its
// mutexes or drain its barrier before its deadline.
var ErrRepositoryBusy = errors.New("repository resource is busy")

// RepositoryLeaseWait bounds a lifecycle wait whose context has no deadline
// of its own: a wait for the lifecycle mutex, or a maintenance barrier's
// wait for open handles to close. A holder may itself be waiting for
// SQLite's writer; an unbounded wait turns any such cycle into a wedge,
// while a bounded one fails one retryable operation with ErrRepositoryBusy.
const RepositoryLeaseWait = 30 * time.Second

// RepositoryAccessCoordinator is the in-process access state of every
// Repository and Storage Location. It keeps two things apart:
//
//   - The maintenance barrier and the handle count. Opening a Repository handle
//     is admitted at once or refused with [ErrRepositoryBusy]: a handle never
//     waits for a Repository. A lifecycle operation that changes a path or an
//     identity enters maintenance ([RepositoryAccessCoordinator.EnterMaintenance]),
//     which refuses new handles, and then waits, with a deadline, for the
//     handles already open to close ([MaintenanceBarrier.DrainContext]).
//   - The lifecycle mutex. Lifecycle operations exclude one another through
//     it, with a bounded wait; handles never touch it. A Repository's mutex
//     is exclusive. A Storage Location's is shared by the lifecycle
//     operations of its child Repositories and exclusive for an operation on
//     the Location itself.
//
// The order of these resources against the others is in docs/architecture.md
// ("Lock order"): runtime ownership, then the lifecycle mutex, then the
// barrier.
type RepositoryAccessCoordinator struct {
	mu               sync.Mutex
	repositories     map[uuid.UUID]*repositoryGate
	storageLocations map[uuid.UUID]*storageLocationGate
}

// repositoryGate is one Repository's access state. maintenance, inFlight,
// and idle are guarded by the coordinator's mutex, which is held only to
// read or change them and never across a wait.
type repositoryGate struct {
	lifecycle lifecycleLock
	// maintenance counts the barriers that cover the Repository: its own,
	// and its Storage Location's.
	maintenance int
	// inFlight counts the open handles.
	inFlight int
	// idle is closed when inFlight reaches zero while a barrier drains.
	idle chan struct{}
}

// storageLocationGate is one Storage Location's access state. A Location has
// no handles of its own; its barrier covers its child Repositories.
type storageLocationGate struct {
	lifecycle   lifecycleLock
	maintenance int
}

func NewRepositoryAccessCoordinator() *RepositoryAccessCoordinator {
	return &RepositoryAccessCoordinator{
		repositories:     make(map[uuid.UUID]*repositoryGate),
		storageLocations: make(map[uuid.UUID]*storageLocationGate),
	}
}

func (c *RepositoryAccessCoordinator) repositoryLocked(id uuid.UUID) *repositoryGate {
	gate := c.repositories[id]
	if gate == nil {
		gate = &repositoryGate{}
		c.repositories[id] = gate
	}
	return gate
}

func (c *RepositoryAccessCoordinator) storageLocationLocked(id uuid.UUID) *storageLocationGate {
	gate := c.storageLocations[id]
	if gate == nil {
		gate = &storageLocationGate{}
		c.storageLocations[id] = gate
	}
	return gate
}

func (c *RepositoryAccessCoordinator) repositoryGate(id uuid.UUID) *repositoryGate {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.repositoryLocked(id)
}

func (c *RepositoryAccessCoordinator) storageLocationGate(id uuid.UUID) *storageLocationGate {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.storageLocationLocked(id)
}

// AdmitHandle counts one open handle on the Repository, or refuses it with
// ErrRepositoryBusy while a barrier covers the Repository. It never waits.
// The release it returns is idempotent.
func (c *RepositoryAccessCoordinator) AdmitHandle(id uuid.UUID) (func(), error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	gate := c.repositoryLocked(id)
	if gate.maintenance > 0 {
		return nil, fmt.Errorf("%w: repository is under maintenance", ErrRepositoryBusy)
	}
	gate.inFlight++
	var once sync.Once
	return func() {
		once.Do(func() {
			c.mu.Lock()
			defer c.mu.Unlock()
			gate.inFlight--
			if gate.inFlight == 0 && gate.idle != nil {
				close(gate.idle)
				gate.idle = nil
			}
		})
	}, nil
}

// StorageLocationInMaintenance reports whether a barrier covers the Storage
// Location. A handle whose current row names it is refused, whichever
// Repository it opens.
func (c *RepositoryAccessCoordinator) StorageLocationInMaintenance(id uuid.UUID) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	gate := c.storageLocations[id]
	return gate != nil && gate.maintenance > 0
}

// AcquireRepositoryLifecycleContext takes the lifecycle mutex of each
// Repository in stable UUID order. It waits until ctx ends, or at most
// RepositoryLeaseWait without a deadline, and then releases what it took and
// returns the context's error. Handles never take this mutex, so holding it
// excludes other lifecycle operations and the reconciler, not readers.
func (c *RepositoryAccessCoordinator) AcquireRepositoryLifecycleContext(ctx context.Context, ids []uuid.UUID) (func(), error) {
	if c == nil || len(ids) == 0 {
		return func() {}, nil
	}
	ordered := append([]uuid.UUID(nil), ids...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].String() < ordered[j].String() })
	releases := make([]func(), 0, len(ordered))
	releaseAll := func() {
		for i := len(releases) - 1; i >= 0; i-- {
			releases[i]()
		}
	}
	for index, id := range ordered {
		if index > 0 && id == ordered[index-1] {
			continue
		}
		release, err := c.repositoryGate(id).lifecycle.acquire(ctx, lifecycleExclusive)
		if err != nil {
			releaseAll()
			return nil, err
		}
		releases = append(releases, release)
	}
	return releaseAll, nil
}

// AcquireStorageLocationLifecycleContext takes a Storage Location's
// lifecycle mutex exclusively, for an operation on the Location itself, with
// the same bound as [RepositoryAccessCoordinator.AcquireRepositoryLifecycleContext].
func (c *RepositoryAccessCoordinator) AcquireStorageLocationLifecycleContext(ctx context.Context, id uuid.UUID) (func(), error) {
	if c == nil {
		return func() {}, nil
	}
	return c.storageLocationGate(id).lifecycle.acquire(ctx, lifecycleExclusive)
}

// AcquireStorageLocationChildLifecycleContext takes a Storage Location's
// lifecycle mutex shared, for a lifecycle operation on one of its child
// Repositories: such operations run side by side and exclude an operation on
// the Location. It is taken before any child Repository's mutex.
func (c *RepositoryAccessCoordinator) AcquireStorageLocationChildLifecycleContext(ctx context.Context, id uuid.UUID) (func(), error) {
	if c == nil {
		return func() {}, nil
	}
	return c.storageLocationGate(id).lifecycle.acquire(ctx, lifecycleShared)
}

// MaintenanceBarrier refuses new handles on the Repositories it covers until
// it is left. It is entered under the lifecycle mutex of everything it
// covers. Entering it does not wait; [MaintenanceBarrier.DrainContext] waits
// for the handles that were already open.
type MaintenanceBarrier struct {
	coordinator     *RepositoryAccessCoordinator
	repositories    []*repositoryGate
	storageLocation *storageLocationGate
	left            bool
}

// EnterMaintenance puts the Repositories under a maintenance barrier: from
// now on every handle open on them returns ErrRepositoryBusy. The caller
// leaves it with [MaintenanceBarrier.Leave], whatever happens.
func (c *RepositoryAccessCoordinator) EnterMaintenance(ids ...uuid.UUID) *MaintenanceBarrier {
	return c.enterMaintenance(nil, ids)
}

// EnterStorageLocationMaintenance puts a Storage Location and its child
// Repositories under one barrier. A handle on a child is refused, and so is
// any handle whose current row names the Location.
func (c *RepositoryAccessCoordinator) EnterStorageLocationMaintenance(storageLocationID uuid.UUID, children ...uuid.UUID) *MaintenanceBarrier {
	return c.enterMaintenance(&storageLocationID, children)
}

func (c *RepositoryAccessCoordinator) enterMaintenance(storageLocationID *uuid.UUID, ids []uuid.UUID) *MaintenanceBarrier {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	barrier := &MaintenanceBarrier{coordinator: c}
	if storageLocationID != nil {
		barrier.storageLocation = c.storageLocationLocked(*storageLocationID)
		barrier.storageLocation.maintenance++
	}
	seen := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		gate := c.repositoryLocked(id)
		gate.maintenance++
		barrier.repositories = append(barrier.repositories, gate)
	}
	return barrier
}

// ErrMaintenanceBarrierLeft reports a drain on a barrier that was already
// left.
var ErrMaintenanceBarrierLeft = errors.New("maintenance barrier was already left")

// DrainContext waits until no handle is open on any Repository the barrier
// covers. No new handle can open meanwhile, so the wait only shrinks. It
// ends with ctx, or at most RepositoryLeaseWait without a deadline, and then
// returns ErrRepositoryBusy: the lifecycle operation gives up instead of
// changing a path a handle still reads. The barrier stays entered either way.
func (b *MaintenanceBarrier) DrainContext(ctx context.Context) error {
	if b == nil {
		return nil
	}
	if ctx == nil {
		return errors.New("context is required")
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, RepositoryLeaseWait)
		defer cancel()
	}
	for {
		idle, open, err := b.nextIdle()
		if err != nil || idle == nil {
			return err
		}
		select {
		case <-idle:
		case <-ctx.Done():
			return fmt.Errorf("%w: %d repository handle(s) still open: %v", ErrRepositoryBusy, open, ctx.Err())
		}
	}
}

// nextIdle returns the idle channel of the first covered Repository that
// still has open handles, with the number of handles open, or nil once
// every covered Repository is drained.
func (b *MaintenanceBarrier) nextIdle() (<-chan struct{}, int, error) {
	c := b.coordinator
	c.mu.Lock()
	defer c.mu.Unlock()
	if b.left {
		return nil, 0, ErrMaintenanceBarrierLeft
	}
	var idle chan struct{}
	open := 0
	for _, gate := range b.repositories {
		if gate.inFlight == 0 {
			continue
		}
		open += gate.inFlight
		if idle == nil {
			if gate.idle == nil {
				gate.idle = make(chan struct{})
			}
			idle = gate.idle
		}
	}
	if idle == nil {
		return nil, 0, nil
	}
	return idle, open, nil
}

// Leave lifts the barrier. It is idempotent, so it can be deferred and also
// called once the operation has committed.
func (b *MaintenanceBarrier) Leave() {
	if b == nil {
		return
	}
	c := b.coordinator
	c.mu.Lock()
	defer c.mu.Unlock()
	if b.left {
		return
	}
	b.left = true
	for _, gate := range b.repositories {
		gate.maintenance--
	}
	if b.storageLocation != nil {
		b.storageLocation.maintenance--
	}
}

type lifecycleMode uint8

const (
	lifecycleShared lifecycleMode = iota
	lifecycleExclusive
)

type lifecycleWaiter struct {
	mode    lifecycleMode
	ready   chan struct{}
	granted bool
}

// lifecycleLock is the lifecycle mutex: a context-aware FIFO shared/exclusive
// lock. A queued exclusive waiter keeps later shared waiters behind it, so a
// Storage Location operation is not starved by a stream of child operations.
// Only lifecycle operations and the reconciler take it; a handle never does.
type lifecycleLock struct {
	mu        sync.Mutex
	shared    int
	exclusive bool
	waiters   []*lifecycleWaiter
}

// acquire waits for the lock until ctx ends. A context without a deadline
// waits at most RepositoryLeaseWait: every wait has a deadline, so a cycle
// through the lock fails one operation instead of wedging the Repository.
func (lock *lifecycleLock) acquire(ctx context.Context, mode lifecycleMode) (func(), error) {
	if ctx == nil {
		return nil, errors.New("context is required")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	waiter := &lifecycleWaiter{mode: mode, ready: make(chan struct{})}
	lock.mu.Lock()
	if len(lock.waiters) == 0 && lock.canAcquireLocked(mode) {
		lock.takeLocked(mode)
		lock.mu.Unlock()
		return lock.releaseFunc(mode), nil
	}
	lock.waiters = append(lock.waiters, waiter)
	lock.grantLocked()
	lock.mu.Unlock()

	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, RepositoryLeaseWait)
		defer cancel()
	}
	select {
	case <-waiter.ready:
		return lock.releaseFunc(mode), nil
	case <-ctx.Done():
		lock.mu.Lock()
		if waiter.granted {
			lock.putLocked(mode)
		} else {
			lock.removeWaiterLocked(waiter)
		}
		lock.grantLocked()
		lock.mu.Unlock()
		return nil, ctx.Err()
	}
}

func (lock *lifecycleLock) canAcquireLocked(mode lifecycleMode) bool {
	if lock.exclusive {
		return false
	}
	return mode == lifecycleShared || lock.shared == 0
}

func (lock *lifecycleLock) takeLocked(mode lifecycleMode) {
	if mode == lifecycleShared {
		lock.shared++
		return
	}
	lock.exclusive = true
}

func (lock *lifecycleLock) putLocked(mode lifecycleMode) {
	if mode == lifecycleShared {
		lock.shared--
		return
	}
	lock.exclusive = false
}

func (lock *lifecycleLock) releaseFunc(mode lifecycleMode) func() {
	released := false
	return func() {
		lock.mu.Lock()
		defer lock.mu.Unlock()
		if released {
			return
		}
		released = true
		lock.putLocked(mode)
		lock.grantLocked()
	}
}

func (lock *lifecycleLock) removeWaiterLocked(target *lifecycleWaiter) {
	for index, waiter := range lock.waiters {
		if waiter != target {
			continue
		}
		copy(lock.waiters[index:], lock.waiters[index+1:])
		lock.waiters[len(lock.waiters)-1] = nil
		lock.waiters = lock.waiters[:len(lock.waiters)-1]
		return
	}
}

func (lock *lifecycleLock) grantLocked() {
	if lock.exclusive || len(lock.waiters) == 0 {
		return
	}
	if lock.waiters[0].mode == lifecycleExclusive {
		if lock.shared != 0 {
			return
		}
		waiter := lock.popWaiterLocked()
		lock.exclusive = true
		waiter.granted = true
		close(waiter.ready)
		return
	}
	for len(lock.waiters) > 0 && lock.waiters[0].mode == lifecycleShared {
		waiter := lock.popWaiterLocked()
		lock.shared++
		waiter.granted = true
		close(waiter.ready)
	}
}

func (lock *lifecycleLock) popWaiterLocked() *lifecycleWaiter {
	waiter := lock.waiters[0]
	copy(lock.waiters, lock.waiters[1:])
	lock.waiters[len(lock.waiters)-1] = nil
	lock.waiters = lock.waiters[:len(lock.waiters)-1]
	return waiter
}
