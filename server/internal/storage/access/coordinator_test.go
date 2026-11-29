package access

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

// A handle that outlives the drain's deadline makes the operation busy, at
// the deadline and not later, and the barrier, once left, admits handles
// again.
func TestMaintenanceBarrierDrainIsBusyAtItsDeadline(t *testing.T) {
	coordinator := NewRepositoryAccessCoordinator()
	repositoryID := uuid.New()
	release := openHandleForTest(t, coordinator, repositoryID)
	defer release()

	barrier := coordinator.EnterMaintenance(repositoryID)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	started := time.Now()
	err := barrier.DrainContext(ctx)
	elapsed := time.Since(started)
	if !errors.Is(err, ErrRepositoryBusy) {
		t.Fatalf("drain with a handle still open = %v, want ErrRepositoryBusy", err)
	}
	if elapsed > time.Second {
		t.Fatalf("drain returned busy after %s, past its 50ms deadline", elapsed)
	}
	if _, err := coordinator.AdmitHandle(repositoryID); !errors.Is(err, ErrRepositoryBusy) {
		t.Fatalf("handle admitted while the busy barrier was still entered: %v", err)
	}
	barrier.Leave()
	barrier.Leave()
	next, err := coordinator.AdmitHandle(repositoryID)
	if err != nil {
		t.Fatalf("handle refused after the barrier was left: %v", err)
	}
	next()
}

// The lifecycle mutex excludes lifecycle operations from one another with a
// bounded wait, and a handle never touches it.
func TestLifecycleMutexWaitIsBoundedAndHandlesNeverTakeIt(t *testing.T) {
	coordinator := NewRepositoryAccessCoordinator()
	repositoryID := uuid.New()
	release := acquireLifecycleForTest(t, coordinator, repositoryID)

	handle, err := coordinator.AdmitHandle(repositoryID)
	if err != nil {
		t.Fatalf("a handle waited for or was refused by the lifecycle mutex: %v", err)
	}
	handle()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	started := time.Now()
	if next, err := coordinator.AcquireRepositoryLifecycleContext(ctx, []uuid.UUID{repositoryID}); err == nil {
		next()
		t.Fatal("a second lifecycle operation took the held mutex")
	} else if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("held lifecycle mutex = %v, want the context's deadline", err)
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("the lifecycle wait lasted %s, past its 20ms deadline", elapsed)
	}

	release()
	nextCtx, cancelNext := context.WithTimeout(context.Background(), time.Second)
	defer cancelNext()
	next, err := coordinator.AcquireRepositoryLifecycleContext(nextCtx, []uuid.UUID{repositoryID})
	if err != nil {
		t.Fatalf("the cancelled waiter leaked the lifecycle mutex: %v", err)
	}
	next()
}

// A queued Storage Location operation is not starved by child operations
// that keep taking the Location's mutex shared, and a cancelled Location
// operation stops holding them back.
func TestStorageLocationLifecycleMutexDoesNotStarveALocationOperation(t *testing.T) {
	coordinator := NewRepositoryAccessCoordinator()
	storageLocationID := uuid.New()
	releaseChild, err := coordinator.AcquireStorageLocationChildLifecycleContext(context.Background(), storageLocationID)
	if err != nil {
		t.Fatal(err)
	}

	type acquisition struct {
		release func()
		err     error
	}
	location := make(chan acquisition, 1)
	locationCtx, cancelLocation := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelLocation()
	go func() {
		release, err := coordinator.AcquireStorageLocationLifecycleContext(locationCtx, storageLocationID)
		location <- acquisition{release, err}
	}()
	waitForLifecycleWaiter(t, &coordinator.storageLocationGate(storageLocationID).lifecycle, lifecycleExclusive)

	laterCtx, cancelLater := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancelLater()
	if release, err := coordinator.AcquireStorageLocationChildLifecycleContext(laterCtx, storageLocationID); err == nil {
		release()
		t.Fatal("a later child operation bypassed a queued Location operation")
	}
	releaseChild()
	got := <-location
	if got.err != nil {
		t.Fatalf("queued Location operation: %v", got.err)
	}
	got.release()

	// A Location operation that gives up leaves nothing queued behind it.
	releaseChild, err = coordinator.AcquireStorageLocationChildLifecycleContext(context.Background(), storageLocationID)
	if err != nil {
		t.Fatal(err)
	}
	defer releaseChild()
	cancelledCtx, cancelCancelled := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancelCancelled()
	if release, err := coordinator.AcquireStorageLocationLifecycleContext(cancelledCtx, storageLocationID); err == nil {
		release()
		t.Fatal("a Location operation took the mutex while a child operation held it")
	}
	afterCtx, cancelAfter := context.WithTimeout(context.Background(), time.Second)
	defer cancelAfter()
	after, err := coordinator.AcquireStorageLocationChildLifecycleContext(afterCtx, storageLocationID)
	if err != nil {
		t.Fatalf("a child operation stayed blocked after the Location operation gave up: %v", err)
	}
	after()
}

func assertNotDone(t *testing.T, done <-chan error, message string) {
	t.Helper()
	select {
	case err := <-done:
		t.Fatalf("%s: %v", message, err)
	case <-time.After(30 * time.Millisecond):
	}
}

func waitForLifecycleWaiter(t *testing.T, lock *lifecycleLock, mode lifecycleMode) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		lock.mu.Lock()
		found := false
		for _, waiter := range lock.waiters {
			if waiter.mode == mode {
				found = true
				break
			}
		}
		lock.mu.Unlock()
		if found {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("lifecycle waiter did not enter the queue")
}

// openHandleForTest counts one open handle on the Repository, as an open
// Repository handle does, until the returned release.
func openHandleForTest(t testing.TB, coordinator *RepositoryAccessCoordinator, id uuid.UUID) func() {
	t.Helper()
	release, err := coordinator.AdmitHandle(id)
	if err != nil {
		t.Errorf("open a repository handle: %v", err)
		return func() {}
	}
	return release
}

// acquireLifecycleForTest takes the Repository's lifecycle mutex for a test.
func acquireLifecycleForTest(t testing.TB, coordinator *RepositoryAccessCoordinator, id uuid.UUID) func() {
	t.Helper()
	release, err := coordinator.AcquireRepositoryLifecycleContext(context.Background(), []uuid.UUID{id})
	if err != nil {
		t.Errorf("acquire repository lifecycle mutex: %v", err)
		return func() {}
	}
	return release
}
