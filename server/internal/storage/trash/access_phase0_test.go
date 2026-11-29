package trash

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"server/internal/catalog/catalogtx"
	"server/internal/catalog/repo"
	"server/internal/storage/scan"
	"server/internal/storage/testfixture"
)

// parkingWriter parks the first catalog write of one operation at a gate,
// standing in for the commit coordinator's queue while the trash still holds
// its Repository handles.
type parkingWriter struct {
	inner     scan.Writer
	gate      *testfixture.Gate
	operation catalogtx.Operation
}

func (w parkingWriter) WithTx(ctx context.Context, operation catalogtx.Operation, fn func(*sql.Tx, *repo.Queries) error) error {
	if operation == w.operation {
		if err := w.gate.Park(ctx); err != nil {
			return err
		}
	}
	return w.inner.WithTx(ctx, operation, fn)
}

// Trash expiry, the scheduled maintenance pass, purges each batch through the
// catalog writer while it holds the Repository handle it unlinked through.
func TestTrashExpiryReleasesTheRepositoryWhileItWaitsForTheWriter(t *testing.T) {
	testfixture.AccessPhase0(t, "Phase 4 closes the expiry pass's handle before it waits for the catalog writer")
	f := newFixture(t)
	repository := f.addRepository("photos")
	f.write(repository, "old.jpg", "an old photo")
	f.index(repository)
	old := f.assetAt(repository, "old.jpg")
	if _, err := f.trash.Delete(f.ctx, f.request(old)); err != nil {
		t.Fatal(err)
	}
	f.ageTrash(old, 31*24*time.Hour)
	gate := testfixture.NewGate(t)
	f.trash.writer = parkingWriter{inner: f.database, gate: gate, operation: catalogtx.OperationRepositoryRemove}

	done := make(chan error, 1)
	go func() {
		_, err := f.trash.Expire(f.ctx, 30*24*time.Hour)
		done <- err
	}()
	gate.WaitParked(t)
	testfixture.RequireMutationGranted(t, f.files.AccessCoordinator(), "trash expiry waiting for the catalog writer", repository.RepoID)
	gate.Release()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if f.assetExists(old) {
		t.Fatal("expiry did not purge the expired Asset")
	}
}
