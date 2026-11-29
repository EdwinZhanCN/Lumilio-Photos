package scan

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"server/internal/catalog/catalogtx"
	"server/internal/catalog/repo"
	"server/internal/storage/testfixture"
)

// parkingWriter parks the first catalog write of one operation at a gate,
// standing in for the commit coordinator's queue while the scan still holds
// its Repository handle.
type parkingWriter struct {
	inner     Writer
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

// A walk turn applies each directory through the catalog writer while it
// still holds the Repository handle it opened for the turn, so a lifecycle
// mutation queued during that wait waits for the writer too.
func TestScanWalkTurnReleasesTheRepositoryWhileItWaitsForTheWriter(t *testing.T) {
	testfixture.AccessPhase0(t, "Phase 4 closes the walk's handle before it waits for the commit coordinator")
	f := newFixture(t, 0)
	f.write(f.primary, "a.jpg", "walk")
	if _, _, err := f.scanner.Request(f.ctx, f.primary.RepoID, TriggerManual, "", "test", time.Time{}); err != nil {
		t.Fatal(err)
	}
	gate := testfixture.NewGate(t)
	f.scanner.writer = parkingWriter{inner: f.writer, gate: gate, operation: catalogtx.OperationRepositoryScanApplyDirectory}

	done := make(chan error, 1)
	go func() {
		_, err := f.scanner.RunTurn(f.ctx, f.primary.RepoID)
		done <- err
	}()
	gate.WaitParked(t)
	testfixture.RequireMutationGranted(t, f.files.AccessCoordinator(), "scan walk turn waiting for the catalog writer", f.primary.RepoID)
	gate.Release()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// A hash turn commits each hashed file through the catalog writer while it
// holds the Repository handle it hashed through.
func TestScanHashTurnReleasesTheRepositoryWhileItWaitsForTheWriter(t *testing.T) {
	testfixture.AccessPhase0(t, "Phase 4 closes the hash turn's handle before it waits for the commit coordinator")
	f := newFixture(t, 0)
	f.write(f.primary, "a.jpg", "hash")
	f.scan(f.primary)
	f.mustEntry(f.primary, "a.jpg", StatePendingHash)
	gate := testfixture.NewGate(t)
	f.scanner.writer = parkingWriter{inner: f.writer, gate: gate, operation: catalogtx.OperationRepositoryScanHashCommit}

	done := make(chan error, 1)
	go func() {
		_, err := f.scanner.HashTurn(f.ctx, f.primary.RepoID, MaxBatchRows)
		done <- err
	}()
	gate.WaitParked(t)
	testfixture.RequireMutationGranted(t, f.files.AccessCoordinator(), "scan hash turn waiting for the catalog writer", f.primary.RepoID)
	gate.Release()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	f.mustEntry(f.primary, "a.jpg", StatePresent)
}
