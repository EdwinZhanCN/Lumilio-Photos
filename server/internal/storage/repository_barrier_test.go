package storage

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/google/uuid"

	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
	"server/internal/storage/storagestate"
)

// barrierTestRepository creates a regular Repository in the Default Storage
// Location for a barrier test.
func barrierTestRepository(t *testing.T, manager *DefaultRepositoryManager, directory string) Repository {
	t.Helper()
	ctx := context.Background()
	initializeDefaultStorageForTest(t, manager, filepath.Join(t.TempDir(), "default"))
	storageLocation, err := manager.queries.GetDefaultStorageLocation(ctx)
	if err != nil {
		t.Fatal(err)
	}
	created, err := manager.CreateRepository(ctx, CreateRepositorySpec{
		RequestID: "barrier-" + directory, Actor: "test", Name: directory, DirectoryName: directory,
		Role: storagestate.RepoRoleRegular, StorageLocationID: storageLocation.StorageLocationID.String(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return *created.Repository
}

// waitForCatalogMaintenance waits until the catalog row records the barrier.
func waitForCatalogMaintenance(t *testing.T, manager *DefaultRepositoryManager, id uuid.UUID) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		row, err := manager.queries.GetRepository(context.Background(), id)
		if err == nil && row.Reachability == storagestate.RepositoryReachabilityMaintenance {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatal("the catalog row never recorded the maintenance barrier")
}

// Removal is a barrier operation: while it waits for an open handle the
// catalog row says maintenance and a new handle is refused at once; once
// the handle closes the removal proceeds and commits.
func TestRemoveRepositoryDrainsOpenHandlesBeforeItCommits(t *testing.T) {
	_, manager := newCatalogRepositoryManager(t)
	repository := barrierTestRepository(t, manager, "drain-remove")
	held, err := manager.files.OpenContext(context.Background(), repository)
	if err != nil {
		t.Fatal(err)
	}

	removed := make(chan error, 1)
	go func() {
		_, err := manager.RemoveRepository(context.Background(), repository.RepoID.String(), LifecycleRequest{
			RequestID: "drain-remove", Actor: "test",
		})
		removed <- err
	}()
	waitForCatalogMaintenance(t, manager, repository.RepoID)
	started := time.Now()
	if opened, err := manager.files.OpenContext(context.Background(), repository); !errors.Is(err, ErrRepositoryBusy) {
		if err == nil {
			_ = opened.Close()
		}
		t.Fatalf("handle open while removal drains = %v, want ErrRepositoryBusy", err)
	}
	if elapsed := time.Since(started); elapsed > 100*time.Millisecond {
		t.Fatalf("refused handle open took %s", elapsed)
	}
	assertNotDone(t, removed, "removal committed while a handle was open")

	if err := held.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-removed:
		if err != nil {
			t.Fatalf("removal after the handle closed: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("removal did not proceed after the handle closed")
	}
	if _, err := manager.queries.GetRepository(context.Background(), repository.RepoID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("removed repository lookup = %v, want sql.ErrNoRows", err)
	}
}

// A handle that outlives the drain's deadline makes the removal busy; the
// catalog row and the barrier are handed back, the journal records the
// refusal, and handles open again.
func TestRemoveRepositoryIsBusyAtItsDrainDeadlineAndHandsTheBarrierBack(t *testing.T) {
	_, manager := newCatalogRepositoryManager(t)
	repository := barrierTestRepository(t, manager, "busy-remove")
	held, err := manager.files.OpenContext(context.Background(), repository)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	_, err = manager.RemoveRepository(ctx, repository.RepoID.String(), LifecycleRequest{
		RequestID: "busy-remove", Actor: "test",
	})
	if !errors.Is(err, ErrRepositoryBusy) {
		t.Fatalf("removal with a handle held past its deadline = %v, want ErrRepositoryBusy", err)
	}
	row, err := manager.queries.GetRepository(context.Background(), repository.RepoID)
	if err != nil {
		t.Fatal(err)
	}
	if row.Reachability != storagestate.RepositoryReachabilityActive || row.Activity != storagestate.RepositoryActivityIdle {
		t.Fatalf("row after a busy removal = %s/%s, want active/idle", row.Reachability, row.Activity)
	}
	operation, err := manager.queries.GetLifecycleOperationByRequestID(context.Background(), "busy-remove")
	if err != nil {
		t.Fatal(err)
	}
	if operation.Status != lifecycleStatusRolledBack {
		t.Fatalf("journal of a busy removal = %s, want %s", operation.Status, lifecycleStatusRolledBack)
	}
	reopened, err := manager.files.OpenContext(context.Background(), repository)
	if err != nil {
		t.Fatalf("handle open after the busy removal: %v", err)
	}
	_ = reopened.Close()
}

// Reconnect is a barrier operation whatever the destination's name rule: it
// records maintenance in the catalog, waits for the handle opened at the old
// path, and only then moves the row; the row ends active at the new path.
func TestReconnectRepositoryDrainsOpenHandlesBeforeItMovesTheRow(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows refuses to rename a directory while a handle inside it is open, so the external move this test makes cannot happen there")
	}
	_, manager := newCatalogRepositoryManager(t)
	ctx := context.Background()
	base := t.TempDir()
	initializeDefaultStorageForTest(t, manager, filepath.Join(base, "default"))
	diskA := externalLocation(t, manager, base, "disk-a")
	diskB := externalLocation(t, manager, base, "disk-b")
	repository := regularUnder(t, manager, diskA, "drain-reconnect")
	held, err := manager.files.OpenContext(ctx, repository)
	if err != nil {
		t.Fatal(err)
	}
	newPath := canonicalTestPath(t, moveTree(t, repository, diskB))

	reconnected := make(chan error, 1)
	go func() {
		_, err := manager.ReconnectRepository(ctx, repository.RepoID.String(), newPath, LifecycleRequest{
			RequestID: "drain-reconnect", Actor: "test", ConfirmationType: "update_location",
		})
		reconnected <- err
	}()
	waitForCatalogMaintenance(t, manager, repository.RepoID)
	assertNotDone(t, reconnected, "reconnect moved the row while a handle was open")
	row, err := manager.queries.GetRepository(ctx, repository.RepoID)
	if err != nil || row.Path != repository.Path {
		t.Fatalf("row moved before the drain: %#v err=%v", row, err)
	}

	if err := held.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-reconnected:
		if err != nil {
			t.Fatalf("reconnect after the handle closed: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("reconnect did not proceed after the handle closed")
	}
	row, err = manager.queries.GetRepository(ctx, repository.RepoID)
	if err != nil {
		t.Fatal(err)
	}
	if row.Path != newPath || row.Reachability != storagestate.RepositoryReachabilityActive {
		t.Fatalf("row after reconnect = %s %s, want %s active", row.Path, row.Reachability, newPath)
	}
}

// A busy reconnect hands the row back with the reachability it had.
func TestReconnectRepositoryIsBusyAtItsDrainDeadlineAndRestoresTheRow(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows refuses to rename a directory while a handle inside it is open, so the external move this test makes cannot happen there")
	}
	_, manager := newCatalogRepositoryManager(t)
	ctx := context.Background()
	base := t.TempDir()
	initializeDefaultStorageForTest(t, manager, filepath.Join(base, "default"))
	diskA := externalLocation(t, manager, base, "disk-a")
	diskB := externalLocation(t, manager, base, "disk-b")
	repository := regularUnder(t, manager, diskA, "busy-reconnect")
	held, err := manager.files.OpenContext(ctx, repository)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	newPath := canonicalTestPath(t, moveTree(t, repository, diskB))
	before, err := manager.queries.GetRepository(ctx, repository.RepoID)
	if err != nil {
		t.Fatal(err)
	}

	deadline, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	_, err = manager.ReconnectRepository(deadline, repository.RepoID.String(), newPath, LifecycleRequest{
		RequestID: "busy-reconnect", Actor: "test", ConfirmationType: "update_location",
	})
	if !errors.Is(err, ErrRepositoryBusy) {
		t.Fatalf("reconnect with a handle held past its deadline = %v, want ErrRepositoryBusy", err)
	}
	after, err := manager.queries.GetRepository(ctx, repository.RepoID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Path != before.Path || after.Reachability != before.Reachability {
		t.Fatalf("row after a busy reconnect = %s %s, want %s %s", after.Path, after.Reachability, before.Path, before.Reachability)
	}
}

// A crash after a removal committed its catalog maintenance but before the
// removal committed leaves the row in maintenance. Startup recovery hands
// it back, or every handle on the Repository would answer busy forever.
func TestRecoveryReleasesTheMaintenanceOfAnInterruptedRemoval(t *testing.T) {
	_, manager := newCatalogRepositoryManager(t)
	ctx := context.Background()
	repository := barrierTestRepository(t, manager, "crashed-remove")
	if _, _, err := manager.beginLifecycleOperation(ctx, lifecycleBeginInput{
		RequestID: "crashed-remove", Kind: lifecycleKindDetachRepository,
		Payload: detachRepositoryOperationPayload{
			RepositoryID: repository.RepoID.String(), Path: repository.Path, Name: repository.Name,
		},
		Actor: "test", TargetType: "repository", TargetID: ptrString(repository.RepoID.String()),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.queries.BeginRepositoryMaintenance(ctx, repo.BeginRepositoryMaintenanceParams{
		RepoID: repository.RepoID, UpdatedAt: dbtypes.NewTimestamp(time.Now().UTC()),
	}); err != nil {
		t.Fatal(err)
	}

	if err := manager.RecoverLifecycleOperations(ctx); err != nil {
		t.Fatal(err)
	}
	row, err := manager.queries.GetRepository(ctx, repository.RepoID)
	if err != nil {
		t.Fatal(err)
	}
	if row.Reachability == storagestate.RepositoryReachabilityMaintenance {
		t.Fatalf("recovery left the interrupted removal's maintenance on the row: %s/%s", row.Reachability, row.Activity)
	}
	opened, err := manager.files.OpenContext(ctx, toRepository(row))
	if err != nil {
		t.Fatalf("handle open after recovery: %v", err)
	}
	_ = opened.Close()
}

// A reconnect enters catalog maintenance before its journal begins. A crash
// in between leaves a maintenance row no journal owns; startup recovery ends
// it once every journal is settled.
func TestRecoveryReleasesMaintenanceNoJournalOwns(t *testing.T) {
	_, manager := newCatalogRepositoryManager(t)
	ctx := context.Background()
	repository := barrierTestRepository(t, manager, "unjournaled")
	if _, err := manager.queries.BeginRepositoryMaintenance(ctx, repo.BeginRepositoryMaintenanceParams{
		RepoID: repository.RepoID, UpdatedAt: dbtypes.NewTimestamp(time.Now().UTC()),
	}); err != nil {
		t.Fatal(err)
	}
	if err := manager.RecoverLifecycleOperations(ctx); err != nil {
		t.Fatal(err)
	}
	row, err := manager.queries.GetRepository(ctx, repository.RepoID)
	if err != nil {
		t.Fatal(err)
	}
	if row.Reachability == storagestate.RepositoryReachabilityMaintenance {
		t.Fatal("recovery left a maintenance row no journal owns")
	}
}
