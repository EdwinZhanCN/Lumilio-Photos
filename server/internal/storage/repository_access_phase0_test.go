package storage

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
)

// accessPhase0 mirrors testfixture.AccessPhase0, which this package's own
// tests cannot import: the test fails until fixedBy lands and runs only with
// LUMILIO_ACCESS_PHASE0 set.
func accessPhase0(t *testing.T, fixedBy string) {
	t.Helper()
	if os.Getenv("LUMILIO_ACCESS_PHASE0") == "" {
		t.Skipf("repository-access Phase 0: fails until %s; set LUMILIO_ACCESS_PHASE0=1 to run it", fixedBy)
	}
}

// handleOpenWait bounds how long a handle open may take while the path under
// test is parked; an open that has nothing to wait for answers at once.
const handleOpenWait = time.Second

// requireOpenAnswers opens a handle on the Repository and fails the test if
// the open waited out its deadline, whether it was then granted or busy.
func requireOpenAnswers(t *testing.T, files *RepositoryFSFactory, repository repo.Repository, path string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), handleOpenWait)
	defer cancel()
	started := time.Now()
	opened, err := files.OpenContext(ctx, repository)
	if err == nil {
		_ = opened.Close()
	}
	if ctx.Err() != nil {
		t.Errorf("%s: a handle open waited out its %s deadline (%s): %v",
			path, handleOpenWait, time.Since(started).Round(time.Millisecond), err)
	}
}

// A lifecycle operation waits for SQLite's writer while it holds the
// Repository's lifecycle mutex, here a rename about to commit its catalog row
// while a long transaction holds the writer. A handle opened meanwhile must
// not wait for the operation, and so for that unrelated transaction: handles
// never take the lifecycle mutex. (Before Phase 2 the rename held an
// exclusive lease the handle queued behind.)
func TestHandleOpenDoesNotWaitForALifecycleOperationWaitingForTheWriter(t *testing.T) {
	database, manager := newCatalogRepositoryManager(t)
	ctx := context.Background()
	initializeDefaultStorageForTest(t, manager, filepath.Join(t.TempDir(), "default"))
	storageLocation, err := manager.queries.GetDefaultStorageLocation(ctx)
	if err != nil {
		t.Fatal(err)
	}
	created, err := manager.CreateRepository(ctx, CreateRepositorySpec{
		RequestID: "phase0-writer-create", Actor: "test", Name: "Writer", DirectoryName: "writer",
		Role: dbtypes.RepoRoleRegular, StorageLocationID: storageLocation.StorageLocationID.String(),
	})
	if err != nil {
		t.Fatal(err)
	}
	repository := *created.Repository

	// Another transaction holds SQLite's only writer, as the commit
	// coordinator does while it applies a batch.
	var writer *sql.Tx
	holdWriter := func() (err error) {
		writer, err = database.SQL.BeginTx(ctx, nil)
		return err
	}
	releaseWriter := func() {
		if writer != nil {
			_ = writer.Rollback()
			writer = nil
		}
	}
	t.Cleanup(releaseWriter)

	// Control: the open refreshes its row through the catalog's read pool,
	// so the held writer alone does not delay it; what follows is the lease.
	t.Run("writer held, no lifecycle operation", func(t *testing.T) {
		if err := holdWriter(); err != nil {
			t.Fatal(err)
		}
		defer releaseWriter()
		requireOpenAnswers(t, manager.files, repository, "handle open while another transaction holds the writer")
	})

	t.Run("rename waiting for the writer", func(t *testing.T) {
		atCommit := make(chan struct{})
		testHookBeforeRenameCatalogCommit = func() error {
			defer close(atCommit)
			return holdWriter()
		}
		t.Cleanup(func() { testHookBeforeRenameCatalogCommit = nil })
		renameCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		renamed := make(chan error, 1)
		go func() {
			_, err := manager.RenameRepository(renameCtx, repository.RepoID.String(), "Renamed", LifecycleRequest{RequestID: "phase0-writer-rename", Actor: "test"})
			renamed <- err
		}()
		select {
		case <-atCommit:
		case err := <-renamed:
			t.Fatalf("rename returned before its catalog commit: %v", err)
		}
		requireOpenAnswers(t, manager.files, repository, "handle open while a rename waits for the writer")
		releaseWriter()
		if err := <-renamed; err != nil {
			t.Fatalf("rename after the writer was released: %v", err)
		}
	})
}
