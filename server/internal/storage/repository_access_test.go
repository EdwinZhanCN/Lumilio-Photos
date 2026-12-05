package storage

import (
	"context"
	"errors"
	"testing"
	"time"

	"server/internal/storage/access"
	"server/internal/storage/storagestate"

	"github.com/google/uuid"
)

// A handle open during maintenance is refused at once. It never queues
// behind the barrier: a context without a deadline would otherwise wait out
// access.RepositoryLeaseWait.
func TestHandleOpenFailsFastUnderTheMaintenanceBarrier(t *testing.T) {
	repository := createRepositoryFSTestRoot(t)
	coordinator := access.NewRepositoryAccessCoordinator()
	factory := NewRepositoryFSFactory(coordinator, nil)
	barrier := coordinator.EnterMaintenance(repository.RepoID)

	started := time.Now()
	opened, err := factory.OpenContext(context.Background(), repository)
	if err == nil {
		_ = opened.Close()
		t.Fatal("a handle opened under the maintenance barrier")
	}
	if !errors.Is(err, ErrRepositoryBusy) {
		t.Fatalf("handle open under the barrier = %v, want ErrRepositoryBusy", err)
	}
	if elapsed := time.Since(started); elapsed > 100*time.Millisecond {
		t.Fatalf("a refused handle open took %s; it must not wait", elapsed)
	}

	barrier.Leave()
	opened, err = factory.OpenContext(context.Background(), repository)
	if err != nil {
		t.Fatalf("handle open after the barrier was left: %v", err)
	}
	_ = opened.Close()
}

// A row the catalog records in maintenance is the persisted barrier: the
// open answers busy, not offline.
func TestHandleOpenOnACatalogMaintenanceRowIsBusy(t *testing.T) {
	repository := createRepositoryFSTestRoot(t)
	repository.Reachability = storagestate.RepositoryReachabilityMaintenance
	_, err := NewRepositoryFSFactory(access.NewRepositoryAccessCoordinator(), nil).OpenContext(context.Background(), repository)
	if !errors.Is(err, ErrRepositoryBusy) || errors.Is(err, ErrRepositoryOffline) {
		t.Fatalf("open of a maintenance row = %v, want ErrRepositoryBusy only", err)
	}
}

// The drain waits for the handles already open, and proceeds once they
// close.
func TestMaintenanceBarrierDrainWaitsForOpenHandlesToClose(t *testing.T) {
	repository := createRepositoryFSTestRoot(t)
	coordinator := access.NewRepositoryAccessCoordinator()
	factory := NewRepositoryFSFactory(coordinator, nil)
	first, err := factory.OpenContext(context.Background(), repository)
	if err != nil {
		t.Fatal(err)
	}
	second, err := factory.OpenContext(context.Background(), repository)
	if err != nil {
		t.Fatal(err)
	}

	barrier := coordinator.EnterMaintenance(repository.RepoID)
	defer barrier.Leave()
	drained := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		drained <- barrier.DrainContext(ctx)
	}()
	assertNotDone(t, drained, "the barrier drained while two handles were open")
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	assertNotDone(t, drained, "the barrier drained while one handle was open")
	if err := second.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-drained:
		if err != nil {
			t.Fatalf("drain after every handle closed: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("the barrier did not drain after every handle closed")
	}
}

// A barrier on a Storage Location covers its children: a child refuses new
// handles, the drain waits for a child's open handle, and a handle on any
// Repository whose row names the Location is refused too.
func TestStorageLocationBarrierCoversItsChildRepositories(t *testing.T) {
	child := createRepositoryFSTestRoot(t)
	other := createRepositoryFSTestRoot(t)
	storageLocationID := uuid.New()
	child.StorageLocationID = storageLocationID
	other.StorageLocationID = storageLocationID
	coordinator := access.NewRepositoryAccessCoordinator()
	factory := NewRepositoryFSFactory(coordinator, nil)
	open, err := factory.OpenContext(context.Background(), child)
	if err != nil {
		t.Fatal(err)
	}

	barrier := coordinator.EnterStorageLocationMaintenance(storageLocationID, child.RepoID)
	defer barrier.Leave()
	if _, err := factory.OpenContext(context.Background(), child); !errors.Is(err, ErrRepositoryBusy) {
		t.Fatalf("child handle under the Location barrier = %v, want ErrRepositoryBusy", err)
	}
	if _, err := factory.OpenContext(context.Background(), other); !errors.Is(err, ErrRepositoryBusy) {
		t.Fatalf("handle on a Repository in the Location = %v, want ErrRepositoryBusy", err)
	}
	drained := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		drained <- barrier.DrainContext(ctx)
	}()
	assertNotDone(t, drained, "the Location barrier drained while a child handle was open")
	if err := open.Close(); err != nil {
		t.Fatal(err)
	}
	if err := <-drained; err != nil {
		t.Fatalf("Location drain after the child handle closed: %v", err)
	}
	barrier.Leave()
	reopened, err := factory.OpenContext(context.Background(), other)
	if err != nil {
		t.Fatalf("handle after the Location barrier was left: %v", err)
	}
	_ = reopened.Close()
}

func assertNotDone(t *testing.T, done <-chan error, message string) {
	t.Helper()
	select {
	case err := <-done:
		t.Fatalf("%s: %v", message, err)
	case <-time.After(30 * time.Millisecond):
	}
}

// openHandleForTest counts one open handle on the Repository, as an open
// RepositoryFS does, until the returned release.
func openHandleForTest(t testing.TB, coordinator *access.RepositoryAccessCoordinator, id uuid.UUID) func() {
	t.Helper()
	release, err := coordinator.AdmitHandle(id)
	if err != nil {
		t.Errorf("open a repository handle: %v", err)
		return func() {}
	}
	return release
}

// acquireLifecycleForTest takes the Repository's lifecycle mutex for a test.
// A mutex the test never gets is reported, and the release it returns does
// nothing.
func acquireLifecycleForTest(t testing.TB, coordinator *access.RepositoryAccessCoordinator, id uuid.UUID) func() {
	t.Helper()
	release, err := coordinator.AcquireRepositoryLifecycleContext(context.Background(), []uuid.UUID{id})
	if err != nil {
		t.Errorf("acquire repository lifecycle mutex: %v", err)
		return func() {}
	}
	return release
}

// enterMaintenanceForTest runs the access half of a barrier lifecycle
// operation: the lifecycle mutex, the barrier, and a drain of at most a
// second. The release leaves the barrier and the mutex.
func enterMaintenanceForTest(t testing.TB, coordinator *access.RepositoryAccessCoordinator, id uuid.UUID) func() {
	t.Helper()
	releaseLifecycle := acquireLifecycleForTest(t, coordinator, id)
	barrier := coordinator.EnterMaintenance(id)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := barrier.DrainContext(ctx); err != nil {
		t.Errorf("drain the maintenance barrier: %v", err)
	}
	return func() {
		barrier.Leave()
		releaseLifecycle()
	}
}
