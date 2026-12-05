package storage

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"server/internal/catalog/repo"
	"server/internal/storage/access"
	"server/internal/storage/repocfg"
	"server/internal/storage/storagestate"

	"github.com/google/uuid"
	"go.uber.org/zap"
)

func reconcileTestManager(t *testing.T) *DefaultRepositoryManager {
	t.Helper()
	manager, err := NewRepositoryManager(nil, nil, nil, nil, zap.NewNop(), nil, nil)
	if err != nil {
		t.Fatalf("NewRepositoryManager: %v", err)
	}
	return manager
}

// writeRepositoryAt creates a repository directory carrying id and returns the
// database row that would represent it.
func writeRepositoryAt(t *testing.T, path string, id uuid.UUID) repo.Repository {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	config := repocfg.NewRepositoryConfig("Test Repo")
	config.ID = id.String()
	if err := config.SaveConfigToFile(path); err != nil {
		t.Fatalf("save config: %v", err)
	}
	return repo.Repository{
		RepoID:       id,
		Path:         path,
		Reachability: storagestate.RepositoryReachabilityActive,
	}
}

func TestInspectRepositoryOnDiskReportsActiveWhenIDMatches(t *testing.T) {
	manager := reconcileTestManager(t)
	id := uuid.New()
	row := writeRepositoryAt(t, filepath.Join(canonicalTempDir(t), "library"), id)

	status, config, _ := manager.inspectRepositoryOnDisk(row)

	if status != storagestate.RepositoryReachabilityActive {
		t.Fatalf("status = %q, want active", status)
	}
	if config == nil || config.ID != id.String() {
		t.Fatalf("config not returned for refresh: %+v", config)
	}
}

// An unplugged drive is offline, never error: the data is elsewhere, not gone.
func TestInspectRepositoryOnDiskReportsOfflineWhenPathMissing(t *testing.T) {
	manager := reconcileTestManager(t)
	id := uuid.New()
	row := repo.Repository{
		RepoID:       id,
		Path:         filepath.Join(canonicalTempDir(t), "unplugged", "library"),
		Reachability: storagestate.RepositoryReachabilityActive,
	}

	status, config, _ := manager.inspectRepositoryOnDisk(row)

	if status != storagestate.RepositoryReachabilityOffline {
		t.Fatalf("status = %q, want offline", status)
	}
	if config != nil {
		t.Fatal("offline repository must not refresh the config cache")
	}
}

// A different repository at the recorded path is not something the server may
// resolve on its own.
func TestInspectRepositoryOnDiskReportsErrorWhenIDDiffers(t *testing.T) {
	manager := reconcileTestManager(t)
	row := writeRepositoryAt(t, filepath.Join(canonicalTempDir(t), "library"), uuid.New())
	row.RepoID = uuid.New()

	status, config, _ := manager.inspectRepositoryOnDisk(row)

	if status != storagestate.RepositoryReachabilityIdentityError {
		t.Fatalf("status = %q, want identity_error", status)
	}
	if config != nil {
		t.Fatal("mismatched repository must not refresh the config cache")
	}
}

func TestInspectRepositoryOnDiskReportsErrorWhenConfigUnparseable(t *testing.T) {
	manager := reconcileTestManager(t)
	dir := filepath.Join(canonicalTempDir(t), "library")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".lumiliorepo"), []byte("not: [valid"), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
	row := repo.Repository{
		RepoID:       uuid.New(),
		Path:         dir,
		Reachability: storagestate.RepositoryReachabilityActive,
	}

	status, _, _ := manager.inspectRepositoryOnDisk(row)

	if status != storagestate.RepositoryReachabilityIdentityError {
		t.Fatalf("status = %q, want identity_error", status)
	}
}

// A remounted drive must come back on its own, without user action.
func TestInspectRepositoryOnDiskRecoversFromOffline(t *testing.T) {
	manager := reconcileTestManager(t)
	id := uuid.New()
	path := filepath.Join(canonicalTempDir(t), "library")
	row := repo.Repository{
		RepoID:       id,
		Path:         path,
		Reachability: storagestate.RepositoryReachabilityOffline,
	}

	if status, _, _ := manager.inspectRepositoryOnDisk(row); status != storagestate.RepositoryReachabilityOffline {
		t.Fatalf("status = %q, want offline before remount", status)
	}

	writeRepositoryAt(t, path, id)

	if status, _, _ := manager.inspectRepositoryOnDisk(row); status != storagestate.RepositoryReachabilityActive {
		t.Fatalf("status = %q, want active after remount", status)
	}
}

func reconcileLeaseTestManager(t *testing.T) (*DefaultRepositoryManager, *access.RepositoryAccessCoordinator) {
	t.Helper()
	coordinator := access.NewRepositoryAccessCoordinator()
	manager, err := NewRepositoryManager(nil, nil, nil, nil, zap.NewNop(), nil, NewRepositoryFSFactory(coordinator, nil))
	if err != nil {
		t.Fatalf("NewRepositoryManager: %v", err)
	}
	return manager, coordinator
}

// The periodic pass takes no lifecycle mutex when nothing changed: a pass
// on every tick would otherwise queue behind, and hold up, every lifecycle
// operation for nothing.
func TestReconcileRepositorySteadyStateTakesNoLifecycleLease(t *testing.T) {
	manager, coordinator := reconcileLeaseTestManager(t)
	id := uuid.New()
	row := writeRepositoryAt(t, filepath.Join(canonicalTempDir(t), "library"), id)
	_, config, _ := manager.inspectRepositoryOnDisk(row)
	row.Name, row.Config = config.Name, *config

	releaseLifecycle := acquireLifecycleForTest(t, coordinator, id)
	defer releaseLifecycle()
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()

	// queries is nil, so any attempt to write would panic.
	if err := manager.reconcileRepository(ctx, row); err != nil {
		t.Fatalf("steady-state reconcile waited for the lifecycle mutex: %v", err)
	}
}

// A pass that has something to write gives up on a Repository whose
// lifecycle mutex another operation holds instead of waiting without bound,
// and leaves nothing queued behind it. Handles never wait for the pass.
func TestReconcileRepositoryGivesUpOnABusyRepository(t *testing.T) {
	manager, coordinator := reconcileLeaseTestManager(t)
	id := uuid.New()
	row := writeRepositoryAt(t, filepath.Join(canonicalTempDir(t), "library"), id)
	row.Reachability = storagestate.RepositoryReachabilityOffline

	releaseLifecycle := acquireLifecycleForTest(t, coordinator, id)
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()

	if err := manager.reconcileRepository(ctx, row); !errors.Is(err, context.DeadlineExceeded) {
		releaseLifecycle()
		t.Fatalf("reconcile on a busy repository error = %v, want deadline exceeded", err)
	}
	releaseHandle := openHandleForTest(t, coordinator, id)
	releaseHandle()
	releaseLifecycle()
	nextCtx, cancelNext := context.WithTimeout(t.Context(), time.Second)
	defer cancelNext()
	releaseNext, err := coordinator.AcquireRepositoryLifecycleContext(nextCtx, []uuid.UUID{id})
	if err != nil {
		t.Fatalf("lifecycle mutex blocked after the reconcile gave up: %v", err)
	}
	releaseNext()
}

// A lifecycle operation owns maintenance until its journal commits or rolls
// back, so ordinary reachability reconciliation must not clear the barrier.
func TestReconcileRepositorySkipsMaintenance(t *testing.T) {
	manager := reconcileTestManager(t)
	row := repo.Repository{
		RepoID:       uuid.New(),
		Path:         filepath.Join(canonicalTempDir(t), "gone"),
		Reachability: storagestate.RepositoryReachabilityMaintenance,
		Activity:     storagestate.RepositoryActivityPaused,
	}

	// queries is nil, so any attempt to write would panic.
	if err := manager.reconcileRepository(t.Context(), row); err != nil {
		t.Fatalf("reconcileRepository returned error: %v", err)
	}
}
